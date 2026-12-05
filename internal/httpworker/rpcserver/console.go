// console.go 实现内置监听器（http_bind_worker）的节点控制台命令。
//
// 命令集是节点私属运维面，不是第二条指令通道：对主机的指令仍走 SendCommand
// 任务链。除 queue cancel 外全部只读；queue cancel 只改节点自己的内存队列与
// 对应任务日志行的终态，不触碰任何主机。执行护栏（引号解析、固定 help、
// 单命令超时、panic 恢复、输出截断）复用 workersdk 执行器，与第三方监听器
// SDK 同一份实现。
package rpcserver

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// queueCancelMinPrefix 是 queue cancel 接受的任务 ID 前缀最小长度。
//
// 完整任务 ID 是 UUID（36 字符），控制台输出只展示前 8 位：8 位十六进制在
// 50 条队列里碰撞概率可以忽略，且正好是输出里可直接复制的长度。
const queueCancelMinPrefix = 8

// queueCancelResult 是取消成功后写回任务日志行的终态说明。
//
// 写进 result 而不是删行：主机执行日志窗口按 result 是否为空推导终态，
// 保留行既让窗口显示「已取消」，也留下这次取消的痕迹。
const queueCancelResult = "已取消：操作员在节点控制台取消了该未执行任务"

// consoleCommands 返回内置监听器的控制台命令集。
func (s *Server) consoleCommands() []workersdk.ConsoleCommand {
	return []workersdk.ConsoleCommand{
		{
			Name:    "status",
			Summary: "节点运行状态摘要（协议/版本/uptime/任务队列与内存）",
			Usage:   "status",
			Run:     s.consoleStatus,
		},
		{
			Name:    "hosts",
			Summary: "主机台账计数（在线/离线/总计）",
			Usage:   "hosts",
			Run:     s.consoleHosts,
		},
		{
			Name:    "sessions",
			Summary: "数据面会话摘要（活跃会话/上限/待确认握手）",
			Usage:   "sessions",
			Run:     s.consoleSessions,
		},
		{
			Name:    "queue",
			Summary: "查询节点待执行任务队列，或取消其中一条未执行任务",
			Usage:   "queue [list] | queue cancel <任务ID>",
			Run:     s.consoleQueue,
		},
		{
			Name:    "version",
			Summary: "节点版本与运行时信息",
			Usage:   "version",
			Run:     s.consoleVersion,
		},
	}
}

// consoleExecutor 懒构建本节点的执行器；构建失败（编程错误）时记日志并返回 nil。
func (s *Server) consoleExecutor() *workersdk.ConsoleExecutor {
	s.consoleOnce.Do(func() {
		reg, err := workersdk.NewConsoleRegistry(s.consoleCommands()...)
		if err != nil {
			s.log("/http_bind_worker/console", "内置控制台命令注册失败："+err.Error())
			return
		}
		s.consoleExec = workersdk.NewConsoleExecutor(reg, func(format string, args ...any) {
			// 节点侧日志只记命令行与操作员，绝不记输出正文。
			s.log("/http_bind_worker/console", fmt.Sprintf(format, args...))
		})
	})
	return s.consoleExec
}

// ConsoleExec 执行节点控制台命令（可选方法）。
//
// 业务失败以 ok=false + message 表达，绝不用 gRPC 错误码——错误码会被
// master 记为节点故障。
func (s *Server) ConsoleExec(ctx context.Context, req *pb.ConsoleExecReq) (*pb.ConsoleExecRsp, error) {
	ex := s.consoleExecutor()
	if ex == nil {
		return nil, status.Error(codes.Unimplemented, "该节点未实现节点控制台")
	}
	res := ex.Exec(ctx, req.GetCommand(), req.GetOperator())
	return &pb.ConsoleExecRsp{Ok: res.OK, Message: res.Message, Output: res.Output}, nil
}

// specIdent 返回规范标识（GetStatus 对外自述的 spec）。
func (s *Server) specIdent() string {
	if s.Protocol != "" {
		if !strings.Contains(s.Protocol, "/") {
			return s.Protocol + "/v1"
		}
		return s.Protocol
	}
	return "http/v1"
}

// consoleStatus 输出节点运行状态摘要。
func (s *Server) consoleStatus(_ context.Context, _ []string) (string, error) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	uptime := time.Since(s.Started).Round(time.Second)
	return fmt.Sprintf(
		"节点名称：%s\n协议标识：%s\n版本：%s\n运行时长：%s\n"+
			"在线主机：%d\n待取任务：%d/%d\n待确认握手：%d\n"+
			"goroutine：%d\n堆内存：%.1f MiB",
		s.Name, s.specIdent(), s.Version, uptime,
		s.countOnline(), s.Hosts.TaskCount(), hostmgr.MaxPendingTasks, s.Hosts.PendingCount(),
		runtime.NumGoroutine(), float64(mem.HeapAlloc)/(1<<20),
	), nil
}

// consoleHosts 输出主机台账计数。
func (s *Server) consoleHosts(_ context.Context, _ []string) (string, error) {
	total := 0
	if s.DB != nil {
		var n int64
		if err := s.DB.Model(&model.HostInfo{}).Count(&n).Error; err == nil {
			total = int(n)
		}
	}
	online := s.countOnline()
	return fmt.Sprintf("总计：%d 台\n在线：%d 台\n离线：%d 台", total, online, total-online), nil
}

// consoleSessions 输出数据面会话摘要。
func (s *Server) consoleSessions(_ context.Context, _ []string) (string, error) {
	return fmt.Sprintf(
		"会话总数（含离线）：%d\n会话上限：%d\n待确认握手：%d\n待取任务：%d/%d",
		s.Hosts.SessionCount(), s.Hosts.MaxSessions(), s.Hosts.PendingCount(),
		s.Hosts.TaskCount(), hostmgr.MaxPendingTasks,
	), nil
}

// consoleVersion 输出版本与运行时信息。
func (s *Server) consoleVersion(_ context.Context, _ []string) (string, error) {
	return fmt.Sprintf(
		"节点版本：%s\n协议标识：%s\nGo 运行时：%s %s/%s",
		s.Version, s.specIdent(), runtime.Version(), runtime.GOOS, runtime.GOARCH,
	), nil
}

// consoleQueue 是 queue 命令入口：查队列或取消一条未执行任务。
func (s *Server) consoleQueue(_ context.Context, args []string) (string, error) {
	action := "list"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "list":
		if len(args) > 1 {
			return "", fmt.Errorf("用法：queue [list]")
		}
		return s.renderQueue(), nil
	case "cancel":
		if len(args) != 2 {
			return "", fmt.Errorf("用法：queue cancel <任务ID>（可先用 queue 查看队列）")
		}
		return s.cancelQueuedTask(args[1])
	default:
		return "", fmt.Errorf("未知子命令：%s（用法：queue [list] | queue cancel <任务ID>）", action)
	}
}

// renderQueue 渲染节点待执行任务队列（只读）。
//
// 通过 hostmgr.Manager.Pending 取快照：快照是任务副本，渲染期间队列可以继续
// 被下发/取走/取消，不会读到半更新的状态。输出不含任务内容正文与任何凭据。
func (s *Server) renderQueue() string {
	pending := s.Hosts.Pending()
	var b strings.Builder
	fmt.Fprintf(&b, "节点任务队列：%d/%d 条（按入队顺序；每台主机一次心跳取走一条）\n",
		len(pending), hostmgr.MaxPendingTasks)
	if len(pending) == 0 {
		b.WriteString("队列为空：当前没有待执行任务。\n")
		fmt.Fprintf(&b, "取消未执行任务：queue cancel <任务ID>（支持唯一前缀，至少 %d 位）", queueCancelMinPrefix)
		return b.String()
	}

	names := s.hostNames(pending)
	rows := make([][]string, 0, len(pending))
	for i, p := range pending {
		rows = append(rows, []string{
			fmt.Sprintf("%d", i+1),
			shortTaskID(p.Task.ID),
			hostLabel(p.HostID, names),
			queueCell(p.Task.Type),
			queueCell(p.Task.Operator),
			queueTime(p.Task.Time),
			formatQueueBytes(len(p.Task.Content)),
		})
	}
	b.WriteString(renderConsoleTable(
		[]string{"#", "任务ID", "主机", "类型", "操作员", "入队时间", "大小"}, rows))
	fmt.Fprintf(&b, "说明：只展示任务元数据，不展示任务内容与凭据。\n"+
		"取消未执行任务：queue cancel <任务ID>（支持唯一前缀，至少 %d 位）", queueCancelMinPrefix)
	return b.String()
}

// cancelQueuedTask 取消一条尚未被主机取走的待执行任务。
//
// 前缀唯一命中 → 原子从内存队列移除 → 把任务日志行的 result 置为已取消
// （保留行，供主机执行日志展示终态）。任何失败都以可读错误回报，不谎报成功。
func (s *Server) cancelQueuedTask(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if len(prefix) < queueCancelMinPrefix {
		return "", fmt.Errorf("任务ID 前缀至少 %d 位（先执行 queue 查看队列）", queueCancelMinPrefix)
	}
	var matches []hostmgr.PendingTask
	for _, p := range s.Hosts.Pending() {
		if strings.HasPrefix(p.Task.ID, prefix) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("未找到待执行任务：%s（可能已被主机取走或已取消；用 queue 查看当前队列）", prefix)
	case 1:
		// 继续往下取消
	default:
		return "", fmt.Errorf("前缀 %s 匹配到 %d 条待执行任务，请提供更长的前缀", prefix, len(matches))
	}
	target := matches[0]
	task, ok := s.Hosts.Cancel(target.Task.ID)
	if !ok {
		// 列出与取消之间任务被心跳取走：如实回报，不假装成功。
		return "", fmt.Errorf("任务 %s 已被主机取走，无法取消", target.Task.ID)
	}
	if s.DB != nil {
		if err := s.DB.Model(&model.TaskLog{}).Where("id = ?", task.ID).
			Update("result", queueCancelResult).Error; err != nil {
			s.log("/http_bind_worker/queue", "取消任务后写任务日志失败："+err.Error())
		}
	}
	s.log("/http_bind_worker/queue", "取消未执行任务 "+task.ID+"（主机 "+target.HostID+"）")
	return fmt.Sprintf(
		"已取消任务 %s\n主机：%s\n类型：%s\n操作员：%s\n入队时间：%s\n该任务不会被执行。",
		task.ID, hostLabel(target.HostID, s.hostNames([]hostmgr.PendingTask{target})),
		queueCell(task.Type), queueCell(task.Operator), queueTime(task.Time),
	), nil
}

// hostNames 批量取主机名（只读展示用）；库不可用时返回空表。
func (s *Server) hostNames(pending []hostmgr.PendingTask) map[string]string {
	out := make(map[string]string, len(pending))
	if s.DB == nil || len(pending) == 0 {
		return out
	}
	ids := make([]string, 0, len(pending))
	seen := make(map[string]bool, len(pending))
	for _, p := range pending {
		if seen[p.HostID] {
			continue
		}
		seen[p.HostID] = true
		ids = append(ids, p.HostID)
	}
	var hosts []model.HostInfo
	if err := s.DB.Select("id", "hostname").Where("id IN ?", ids).Find(&hosts).Error; err != nil {
		return out
	}
	for _, h := range hosts {
		if h.Hostname != "" {
			out[h.Id] = h.Hostname
		}
	}
	return out
}

// shortTaskID 截取任务 ID 前 8 位（queue cancel 的最小前缀长度）。
func shortTaskID(id string) string {
	if len(id) <= queueCancelMinPrefix {
		return id
	}
	return id[:queueCancelMinPrefix]
}

// hostLabel 拼「主机 ID 前 8 位(主机名)」；主机名未知时只给短 ID。
func hostLabel(hostID string, names map[string]string) string {
	short := hostID
	if len(short) > 8 {
		short = short[:8]
	}
	if name := names[hostID]; name != "" {
		return short + "(" + name + ")"
	}
	return short
}

// queueCell 把空字段显示为 '-'，避免表格出现难以分辨的空白单元格。
func queueCell(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}

// queueTime 把入队秒级时间戳格式化为 MM-DD HH:MM:SS。
func queueTime(sec int64) string {
	if sec <= 0 {
		return "-"
	}
	return time.Unix(sec, 0).Format("01-02 15:04:05")
}

// formatQueueBytes 把任务内容大小格式化为 B / KiB / MiB。
func formatQueueBytes(n int) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
}

// renderConsoleTable 渲染等宽文本表格：按显示宽度补空格（CJK 记 2 列），
// 列之间空 2 格。控制台是行式文本，没有 HTML 表格可用。
func renderConsoleTable(header []string, rows [][]string) string {
	width := make([]int, len(header))
	for i, h := range header {
		width[i] = consoleDisplayWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if w := consoleDisplayWidth(cell); w > width[i] {
				width[i] = w
			}
		}
	}
	var b strings.Builder
	writeRow := func(cells []string) {
		for i, cell := range cells {
			b.WriteString(cell)
			if i < len(cells)-1 {
				b.WriteString(strings.Repeat(" ", width[i]-consoleDisplayWidth(cell)+2))
			}
		}
		b.WriteString("\n")
	}
	writeRow(header)
	for _, row := range rows {
		writeRow(row)
	}
	return b.String()
}

// consoleDisplayWidth 估算字符串在等宽字体下的显示列数：CJK 等宽字符记 2 列，
// 其余记 1 列。只用于表格对齐，不追求完整的 East Asian Width 实现。
func consoleDisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r >= 0x2E80 {
			w += 2
			continue
		}
		w++
	}
	return w
}
