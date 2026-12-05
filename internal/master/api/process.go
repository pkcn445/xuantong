package api

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/processlist"
	pb "xuantong/sdk/proto"
)

// hasCap 判断逗号分隔的 caps 是否包含指定能力（精确匹配，避免子串误判）。
func hasCap(caps, name string) bool {
	for _, item := range strings.Split(caps, ",") {
		if strings.TrimSpace(item) == name {
			return true
		}
	}
	return false
}

// processCache 决定进程缓存的格式，并返回 v2 原文与旧格式字符串。
// 判定顺序：process_json 可解析 -> v2；process 首字符 { 且可解析 -> v2（旧 worker）；
// caps 声明 proc_list_v2 -> v2（尚无快照）；否则 legacy。
func processCache(info *pb.HostInfoMsg) (format, rawJSON, legacy string) {
	if info == nil {
		return "legacy", "", ""
	}
	legacy = info.Process
	if info.ProcessJson != "" {
		if snap, err := processlist.Parse(info.ProcessJson); err == nil {
			if legacy == "" {
				legacy = processlist.LegacyString(snap)
			}
			return "v2", info.ProcessJson, legacy
		}
	}
	if processlist.IsJSON(info.Process) {
		if snap, err := processlist.Parse(info.Process); err == nil {
			// 旧 worker 可能把 v2 原文直接存进 process；派生旧格式供旧调用方读取。
			return "v2", info.Process, processlist.LegacyString(snap)
		}
	}
	// 有旧格式缓存时按 legacy 展示，避免 caps 声明 v2 但快照实际不可用时误报。
	if legacy != "" {
		return "legacy", "", legacy
	}
	if hasCap(info.Caps, "proc_list_v2") {
		return "v2", "", legacy
	}
	return "legacy", "", legacy
}

// KillProcess 终止主机进程（0xAA）。
func (h *Handler) KillProcess(c *gin.Context) {
	if !h.requirePerm(c, PermHostDanger) {
		return
	}
	var params struct {
		Id  string `json:"id"`
		Pid string `json:"pid"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || params.Pid == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	pid, err := strconv.Atoi(params.Pid)
	if err != nil || pid <= 0 || pid > 1<<31-1 {
		failJSON(c, 400, "PID 必须为正整数")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var info *pb.HostInfoMsg
	err = h.callHost(ctx, params.Id, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		info, err = client.GetHostInfo(ctx, &pb.HostIdReq{HostId: params.Id})
		return err
	})
	if err != nil {
		failJSON(c, 500, "查询主机信息错误")
		return
	}
	if !info.Online {
		failJSON(c, 400, "主机不在线")
		return
	}
	if !hasCap(info.Caps, "proc_kill_v1") {
		failJSON(c, 400, "该主机后门版本过旧，请重新生成后门")
		return
	}
	if self, err := strconv.Atoi(info.CurrentProcess); err == nil && self == pid {
		failJSON(c, 400, "不能终止后门自身进程")
		return
	}
	osType := strings.ToLower(info.OsType)
	if strings.Contains(osType, "win") && (pid == 0 || pid == 4) {
		failJSON(c, 400, "不能终止系统进程")
		return
	}
	if strings.Contains(osType, "linux") && pid == 1 {
		failJSON(c, 400, "不能终止系统进程")
		return
	}
	if pids := processlist.PIDs(info.Process); len(pids) > 0 && !pids[int32(pid)] {
		failJSON(c, 400, "目标 PID 不在最近一次进程列表中，请刷新后重试")
		return
	}
	h.task(c, params.Id, "0xAA", strconv.Itoa(pid))
}
