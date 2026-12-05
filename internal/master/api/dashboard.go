package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/sysinfo"
)

// workerStats 是仪表盘的节点统计。
type workerStats struct {
	Total   int            `json:"total"`
	Online  int            `json:"online"`
	Offline int            `json:"offline"`
	ByKind  map[string]int `json:"byKind"`
}

// hostStats 是仪表盘的主机统计。
type hostStats struct {
	Total   int `json:"total"`
	Online  int `json:"online"`
	Offline int `json:"offline"`
}

// commandStats 是仪表盘的任务下发统计。
type commandStats struct {
	Today int64 `json:"today"`
	Total int64 `json:"total"`
}

// trendData 是最近 7 个自然日的趋势；缺失日期以 null 表示。
type trendData struct {
	Days     []string      `json:"days"`
	HostsUp  []interface{} `json:"hostsUp"`
	CmdCount []interface{} `json:"cmdCount"`
}

// overviewStat 汇总仪表盘的四组核心指标。
type overviewStat struct {
	Worker  workerStats  `json:"worker"`
	Host    hostStats    `json:"host"`
	Session int          `json:"session"`
	Command commandStats `json:"command"`
	Build   int          `json:"build"`
}

// overviewResponse 是 /c2/dashboard/overview 的 data 部分。
type overviewResponse struct {
	Stat        overviewStat   `json:"stat"`
	OSDist      map[string]int `json:"osDist"`
	Trend       trendData      `json:"trend"`
	Unavailable []string       `json:"unavailable"`
	UpdatedAt   int64          `json:"updatedAt"`
}

// aggregatedHost 是聚合过程中保留的最小主机信息。
type aggregatedHost struct {
	Worker string
	OS     string
	Online bool
}

// SysInfo 返回 master 所在主机的资源快照（需登录）。
func (h *Handler) SysInfo(c *gin.Context) {
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": sysinfo.Snapshot()})
}

// DashboardOverview 聚合节点、主机、任务、产物与趋势数据（需登录）。
func (h *Handler) DashboardOverview(c *gin.Context) {
	workers := h.Registry.List("")
	hosts, unavailable := h.aggregateHosts()

	now := time.Now()
	today := now.Format("2006-01-02")
	total, day, err := model.TaskStatTotals(today)
	if err != nil {
		h.log(c.FullPath(), "读取任务统计失败！"+err.Error())
		total, day = 0, 0
	}

	builds := h.countBuilds(c.Request.Context())
	online := countOnline(hosts)
	if err := model.UpsertDashboardDaily(today, len(hosts), online); err != nil {
		h.log(c.FullPath(), "写入仪表盘快照失败！"+err.Error())
	}

	dates := last7Dates(now)
	taskMap, err := model.TaskStatByDates(dates)
	if err != nil {
		h.log(c.FullPath(), "读取任务趋势失败！"+err.Error())
		taskMap = map[string]int64{}
	}
	dailyMap, err := model.DashboardDailyByDates(dates)
	if err != nil {
		h.log(c.FullPath(), "读取主机快照失败！"+err.Error())
		dailyMap = map[string]model.DashboardDaily{}
	}

	resp := buildOverview(overviewInput{
		Workers: workers, Hosts: hosts, Unavailable: unavailable,
		TaskTotal: total, TaskToday: day, Builds: builds,
		Trend: buildTrend(taskMap, dailyMap, now), UpdatedAt: now.Unix(),
	})
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": resp})
}

// aggregateHosts 遍历所有 http 节点取主机；单节点失败只记入 unavailable。
func (h *Handler) aggregateHosts() ([]aggregatedHost, []string) {
	workers := h.Registry.List(registry.KindListener)
	var hosts []aggregatedHost
	unavailable := make([]string, 0)
	for _, w := range workers {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var list *pb.HostList
		err := h.Registry.CallListener(ctx, w.Name, func(client pb.ListenerWorkerServiceClient) error {
			var err error
			list, err = client.ListHosts(ctx, &pb.Empty{})
			return err
		})
		cancel()
		if err != nil {
			unavailable = append(unavailable, w.Name)
			continue
		}
		for _, m := range list.GetHosts() {
			h.Registry.RememberHost(m.Id, w.Name)
			hosts = append(hosts, aggregatedHost{Worker: w.Name, OS: m.OsType, Online: m.Online})
		}
	}
	return hosts, unavailable
}

// countBuilds 统计缺省文件节点上的后门产物数量；不可用时按 0 处理。
func (h *Handler) countBuilds(parent context.Context) int {
	w, err := h.Registry.ResolveFile("")
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	var rsp *pb.ListFileMetaRsp
	err = h.Registry.CallFile(ctx, w.Name, func(client pb.FileWorkerServiceClient) error {
		var err error
		rsp, err = client.ListFileMeta(ctx, &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_TROJAN})
		return err
	})
	if err != nil {
		return 0
	}
	return len(rsp.Items)
}

// buildOverview 是纯函数，便于不依赖 RPC 的单元测试。
func buildOverview(in overviewInput) overviewResponse {
	stats := workerStats{ByKind: map[string]int{
		registry.KindListener: 0, registry.KindPty: 0, registry.KindFile: 0, registry.KindNc: 0, registry.KindProxy: 0,
	}}
	for _, w := range in.Workers {
		stats.Total++
		stats.ByKind[w.Kind]++
		if w.LastError == "" {
			stats.Online++
		} else {
			stats.Offline++
		}
	}

	hosts := hostStats{Total: len(in.Hosts)}
	osDist := map[string]int{"Windows": 0, "Linux": 0, "Other": 0}
	for _, host := range in.Hosts {
		if host.Online {
			hosts.Online++
		} else {
			hosts.Offline++
		}
		osDist[osBucket(host.OS)]++
	}

	unavailable := in.Unavailable
	if unavailable == nil {
		unavailable = []string{}
	}
	return overviewResponse{
		Stat: overviewStat{
			Worker: stats, Host: hosts, Session: hosts.Online,
			Command: commandStats{Today: in.TaskToday, Total: in.TaskTotal},
			Build:   in.Builds,
		},
		OSDist:      osDist,
		Trend:       in.Trend,
		Unavailable: unavailable,
		UpdatedAt:   in.UpdatedAt,
	}
}

// overviewInput 是 buildOverview 的输入。
type overviewInput struct {
	Workers     []model.Worker
	Hosts       []aggregatedHost
	Unavailable []string
	TaskTotal   int64
	TaskToday   int64
	Builds      int
	Trend       trendData
	UpdatedAt   int64
}

// osBucket 把大致的 os_type 归入展示用的三类。
func osBucket(osType string) string {
	s := strings.ToLower(strings.TrimSpace(osType))
	switch {
	case strings.Contains(s, "windows") || strings.HasPrefix(s, "win"):
		return "Windows"
	case strings.Contains(s, "linux"), containsAny(s, "ubuntu", "debian", "centos", "alpine", "fedora", "rhel", "rocky"):
		return "Linux"
	default:
		return "Other"
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func countOnline(hosts []aggregatedHost) int {
	n := 0
	for _, h := range hosts {
		if h.Online {
			n++
		}
	}
	return n
}

// last7Dates 返回含今天在内的最近 7 个自然日（YYYY-MM-DD）。
func last7Dates(now time.Time) []string {
	out := make([]string, 0, 7)
	for i := 6; i >= 0; i-- {
		out = append(out, now.AddDate(0, 0, -i).Format("2006-01-02"))
	}
	return out
}

// buildTrend 组装趋势；缺失日期保持 nil，前端显示为空档。
func buildTrend(tasks map[string]int64, daily map[string]model.DashboardDaily, now time.Time) trendData {
	td := trendData{
		Days:     make([]string, 0, 7),
		HostsUp:  make([]interface{}, 0, 7),
		CmdCount: make([]interface{}, 0, 7),
	}
	for i := 6; i >= 0; i-- {
		d := now.AddDate(0, 0, -i)
		key := d.Format("2006-01-02")
		td.Days = append(td.Days, fmt.Sprintf("%d/%d", int(d.Month()), d.Day()))
		if v, ok := tasks[key]; ok {
			td.CmdCount = append(td.CmdCount, v)
		} else {
			td.CmdCount = append(td.CmdCount, nil)
		}
		if row, ok := daily[key]; ok {
			td.HostsUp = append(td.HostsUp, row.HostsOnline)
		} else {
			td.HostsUp = append(td.HostsUp, nil)
		}
	}
	return td
}
