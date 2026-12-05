// Package tempgc 兜底回收中转分区（temp）里的孤儿对象与注入分发物。
//
// 中转分区按「取走后删除」运行：正常路径下对象由数据面在完成拉取时删除。
// 但编排中途失败（确认产物 / 铸发拉取凭据 / 下发任一步失败）、master 在推送后
// 崩溃，或任务下发后目标主机再也没来取件时，对象没有第二个删除者；temp 桶
// 不登记元数据，操作员在控制台看不到也点不到删除，几十 MB 的载荷就这样永久
// 占着文件节点磁盘。
//
// 这里按对象最后修改时间做兜底清扫：超过保留期（缺省 2 小时）的对象一律删除。
// 保留期取拉取凭据有效期上限（1 小时，见 master 的 credentialTTL）的两倍——
// 凭据过期后该对象不可能再被取走，留出的余量只覆盖时钟偏差与慢查。
//
// 注入分发物（对象 key 以 storage.DispatchKeyPrefix 开头）另有两套更严的规则：
//   - 30 分钟自动失效：注入取件凭据的有效期被钳制在 30 分钟内（见 master 的
//     注入凭据钳制），凭据先于分发物失效，取件方拿到的是明确的失败而非挂起。
//   - 分区内容量封顶 100 MiB：超限时从最老的分发物开始淘汰；单份分发物自身
//     超过上限时照常落地并清空全部更老的分发物，磁盘短时超额并在日志留痕。
package tempgc

import (
	"fmt"
	"sort"
	"time"

	"xuantong/internal/fileworker/storage"
)

const (
	// DefaultTTL 是孤儿对象的缺省保留时长。
	DefaultTTL = 2 * time.Hour

	// Interval 是周期清扫的间隔。
	Interval = 5 * time.Minute

	// DispatchTTL 是注入分发物的失效时长。
	//
	// 分发物自最后修改时间起满此时长即失效并被清理。取件凭据的有效期被钳制
	// 在同一量级内，凭据先于分发物失效——不会出现「凭据仍然有效、载荷已被
	// 清理」的错配窗口。
	DispatchTTL = 30 * time.Minute

	// DispatchMaxBytes 是中转分区内注入分发物的合计字节上限。
	//
	// 超限时从最后修改时间最老的分发物开始淘汰，直到回到上限以内。单份分发物
	// 自身超过上限时按「新的覆盖最老的」语义保留它并清空全部更老的，磁盘短时
	// 超额并留痕——拒绝落地会让这次注入直接失败，而失败原因要穿过数据面才能
	// 回到操作员。
	DispatchMaxBytes int64 = 100 << 20 // 100 MiB
)

// Result 是一次清扫的结果，两类删除分开记账以便日志区分原因。
type Result struct {
	// Expired 是超过各自保留期被删除的对象：分发物按 DispatchTTL，其余中转
	// 对象按调用方给的保留期。
	Expired []storage.ObjectInfo
	// Evicted 是超出分发物容量上限被淘汰的对象。
	Evicted []storage.ObjectInfo
}

// Sweep 清理中转分区：先按各自保留期删除过期对象，再对注入分发物做容量封顶。
//
// 返回值区分两类删除：Expired 是超过保留期被删的，Evicted 是超出分发物容量
// 上限被淘汰的。单个对象删除失败不影响其它对象，首个失败原因随返回值给出：
// 清扫是后台兜底，这一轮失败下一轮再试即可。
func Sweep(st storage.Driver, ttl time.Duration, now time.Time) (Result, error) {
	var res Result
	if st == nil {
		return res, nil
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	objs, err := st.List(storage.BucketTemp, "")
	if err != nil {
		return res, fmt.Errorf("列出中转分区失败：%w", err)
	}
	var firstErr error
	for _, o := range objs {
		limit := ttl
		if storage.IsDispatchKey(o.Key) {
			limit = DispatchTTL
		}
		if now.Sub(o.ModTime) < limit {
			continue
		}
		if err := st.Delete(storage.BucketTemp, o.Key); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("删除 %s 失败：%w", o.Key, err)
			}
			continue
		}
		res.Expired = append(res.Expired, o)
	}
	// 时效清理先跑：容量核算看到的是仍然有效的分发物集合。
	evicted, err := EnforceCapacity(st)
	res.Evicted = evicted
	if err != nil && firstErr == nil {
		firstErr = err
	}
	return res, firstErr
}

// EnforceCapacity 对中转分区里的注入分发物做容量封顶：合计字节数超过上限时，
// 从最后修改时间最老的分发物开始淘汰，直到回到上限以内。返回被淘汰的对象。
//
// 新分发物落地时 MUST 立即调用它（落地即核算）；周期清扫是兜底，兼顾节点重启
// 前后累积的超额。
//
// 最新的一份分发物永远不淘汰：单份分发物自身超过上限时（Windows 全量载荷
// 的体积摆在那里），按「新的覆盖最老的」语义保留它并清空全部更老的，磁盘
// 短时超额。额度只统计分发物——插件包等其它中转对象不计入，也不被淘汰，
// 否则一次插件上传就能挤掉全部注入分发物。
func EnforceCapacity(st storage.Driver) ([]storage.ObjectInfo, error) {
	if st == nil {
		return nil, nil
	}
	objs, err := st.List(storage.BucketTemp, "")
	if err != nil {
		return nil, fmt.Errorf("列出中转分区失败：%w", err)
	}
	dispatches := make([]storage.ObjectInfo, 0, len(objs))
	var total int64
	for _, o := range objs {
		if !storage.IsDispatchKey(o.Key) {
			continue
		}
		dispatches = append(dispatches, o)
		total += o.Size
	}
	if total <= DispatchMaxBytes {
		return nil, nil
	}
	// 按最后修改时间升序：最老的先淘汰。稳定排序让同一时刻的对象保持列举顺序。
	sort.SliceStable(dispatches, func(i, j int) bool {
		return dispatches[i].ModTime.Before(dispatches[j].ModTime)
	})
	var evicted []storage.ObjectInfo
	var firstErr error
	for i := 0; i < len(dispatches) && total > DispatchMaxBytes; i++ {
		// 只剩一份时它就是最新那份：单份自身超限，保留它并停手。
		if i == len(dispatches)-1 {
			break
		}
		o := dispatches[i]
		if err := st.Delete(storage.BucketTemp, o.Key); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("淘汰 %s 失败：%w", o.Key, err)
			}
			continue
		}
		total -= o.Size
		evicted = append(evicted, o)
	}
	return evicted, firstErr
}

// Start 启动周期清扫协程（进程生命周期内常驻，无停止语义）。
//
// 启动时先扫一轮：节点重启后能立刻回收上一轮留下的孤儿对象，不必等第一个
// 周期到点。logf 为空时静默。
func Start(st storage.Driver, ttl time.Duration, logf func(string)) {
	if st == nil {
		return
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if logf == nil {
		logf = func(string) {}
	}
	go func() {
		sweep := func() {
			res, err := Sweep(st, ttl, time.Now())
			if err != nil {
				logf("中转分区清扫失败：" + err.Error())
			}
			logResult(logf, res)
		}
		sweep()
		for range time.Tick(Interval) {
			sweep()
		}
	}()
}

// logResult 把清扫结果渲染成日志行。
//
// 两类删除的原因不同，日志要能区分：时效到期删除与容量淘汰删除各说各的。
// 日志只记对象 key、字节数与最后修改时间，不含凭据、密钥或路由。
func logResult(logf func(string), res Result) {
	if logf == nil {
		return
	}
	for _, o := range res.Expired {
		if storage.IsDispatchKey(o.Key) {
			logf(fmt.Sprintf("回收过期注入分发物 %s（%d 字节，最后修改 %s）",
				o.Key, o.Size, o.ModTime.Format("2006-01-02 15:04:05")))
			continue
		}
		logf(fmt.Sprintf("回收中转分区孤儿对象 %s（%d 字节，最后修改 %s）",
			o.Key, o.Size, o.ModTime.Format("2006-01-02 15:04:05")))
	}
	for _, o := range res.Evicted {
		logf(fmt.Sprintf("容量淘汰注入分发物 %s（%d 字节，最后修改 %s），上限 %d 字节",
			o.Key, o.Size, o.ModTime.Format("2006-01-02 15:04:05"), DispatchMaxBytes))
	}
}
