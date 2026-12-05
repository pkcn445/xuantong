package api

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/mcp"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// NewMcpServer 装配 MCP 服务：权限实时解析、节点能力过滤与显式审计都接在 Handler 上。
func (h *Handler) NewMcpServer(version string) (*mcp.Server, error) {
	srv := mcp.NewServer(mcp.Config{
		SecretKey:      h.Cfg.Keys.SecureKey,
		Version:        version,
		ResolvePerms:   h.permissionsOf,
		HasCapableNode: h.HasCapableMcpNode,
		Audit: func(username, ip, action, targetID, content string, ok bool, message string) {
			h.auditAs(username, ip, action, "mcp_tool", targetID, targetID, content, ok, message)
		},
	})
	if err := h.RegisterMcpTools(srv); err != nil {
		return nil, err
	}
	h.Mcp = srv
	return srv, nil
}

// McpStatus 返回 MCP 服务状态与统计（POST /api/v1/mcp/status，要 mcp:view）。
//
// 状态接口只报追加模式的**条数**，不回清单正文——清单按 spec 的要求归
// mcp:danger 管，走 /api/v1/mcp/danger/list。清单读不出来时按 0 条计：状态
// 接口只读，不因配置损坏而失败。
func (h *Handler) McpStatus(c *gin.Context) {
	setting := model.GetMcpSetting()
	keys, _ := model.ListMcpKeys()
	activeKeys := 0
	for i := range keys {
		if keys[i].Enabled {
			activeKeys++
		}
	}
	pending, _ := model.CountMcpApprovals(model.McpApprovalPending)
	total, _ := model.CountMcpApprovals("")
	extraCount := 0
	if entries, err := model.DangerPatternEntries(); err == nil {
		extraCount = len(entries)
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": gin.H{
		"enabled":               setting.Enabled,
		"approval_ttl_seconds":  setting.ApprovalTtlSeconds,
		"updated_by":            setting.UpdatedBy,
		"updated_at":            setting.UpdatedAt,
		"key_count":             activeKeys,
		"pending_count":         pending,
		"intercept_total":       total,
		"danger_pattern_count":  effectiveDangerPatternCount(extraCount),
		"builtin_pattern_count": builtinDangerPatternCount(),
	}})
}

// McpSettingUpdate 开关 MCP 服务、设置审批 TTL 与危险命令追加模式
// （POST /api/v1/mcp/setting，要 mcp:danger）。
//
// danger_patterns 是追加的正则清单：非法正则、条数或长度超限都会让整个保存
// 失败——既有配置保持不变，不写入半份坏清单。
//
// danger_patterns 是可选参数：不带这个字段的调用只改服务开关与 TTL，**不动**
// 已保存的追加清单（部分更新不许顺手清掉操作员配的规则）；带空数组表示显式
// 清空清单——但清空需要 confirm_clear 显式确认（见 dangerPatternClearGuard），
// 免得升级后残留的旧页面按旧逻辑提交空清单，把操作员配好的规则悄悄抹掉。
func (h *Handler) McpSettingUpdate(c *gin.Context) {
	var params struct {
		Enabled            *bool     `json:"enabled"`
		ApprovalTtlSeconds int       `json:"approval_ttl_seconds"`
		DangerPatterns     *[]string `json:"danger_patterns"`
		ConfirmClear       bool      `json:"confirm_clear"`
	}
	if err := c.ShouldBindJSON(&params); err != nil || params.Enabled == nil {
		failJSON(c, 400, "参数错误！")
		return
	}
	ttl := params.ApprovalTtlSeconds
	if ttl <= 0 {
		ttl = model.DefaultMcpApprovalTTLSeconds
	}
	if err := h.dangerPatternClearGuard(params.DangerPatterns, params.ConfirmClear); err != nil {
		h.audit(c, model.AuditActionMcpServiceToggle, "mcp", "service", "MCP 服务开关",
			"尝试清空危险命令追加模式", false, err.Error())
		failJSON(c, 400, err.Error())
		return
	}
	if params.DangerPatterns != nil {
		if _, err := model.ValidateDangerPatterns(*params.DangerPatterns); err != nil {
			h.audit(c, model.AuditActionMcpServiceToggle, "mcp", "service", "MCP 服务开关",
				"尝试修改危险命令追加模式", false, err.Error())
			failJSON(c, 400, err.Error())
			return
		}
	}
	operator := h.currentUser(c)
	if err := model.SaveMcpSetting(*params.Enabled, ttl, params.DangerPatterns, operator); err != nil {
		h.audit(c, model.AuditActionMcpServiceToggle, "mcp", "service", "MCP 服务开关", "尝试修改 MCP 服务开关", false, "保存失败")
		failJSON(c, 500, "保存失败！")
		return
	}
	state := "关闭"
	if *params.Enabled {
		state = "开启"
	}
	h.audit(c, model.AuditActionMcpServiceToggle, "mcp", "service", "MCP 服务开关", "MCP 服务"+state, true, "")
	okJSON(c, "MCP 服务已"+state+"！")
}

// McpCallStats 返回 MCP 工具调用统计（POST /api/v1/mcp/stats，要 mcp:view）。
//
// 只读接口：不写执行日志（与 /mcp/status、/mcp/key/list 一致）。
func (h *Handler) McpCallStats(c *gin.Context) {
	var params struct {
		Days int `json:"days"`
	}
	_ = c.ShouldBindJSON(&params)
	days := params.Days
	if days <= 0 {
		days = mcpStatDefaultDays
	}
	if days > mcpStatMaxDays {
		days = mcpStatMaxDays
	}

	now := time.Now()
	dates := make([]string, 0, days)
	for i := days - 1; i >= 0; i-- {
		dates = append(dates, now.AddDate(0, 0, -i).Format("2006-01-02"))
	}

	totals, err := model.McpCallStatTotals()
	if err != nil {
		h.log(c.FullPath(), "读取 MCP 调用统计失败！"+err.Error())
		totals = model.McpCallStatSummary{}
	}
	byDate, err := model.McpCallStatByDates(dates)
	if err != nil {
		h.log(c.FullPath(), "读取 MCP 调用趋势失败！"+err.Error())
		byDate = map[string]model.McpCallStatSummary{}
	}
	ops, err := model.McpCallStatByOps()
	if err != nil {
		h.log(c.FullPath(), "读取 MCP 调用明细失败！"+err.Error())
		ops = []model.McpCallStatOpSummary{}
	}

	trendDays := make([]string, 0, days)
	successSeries := make([]int64, 0, days)
	failureSeries := make([]int64, 0, days)
	interceptSeries := make([]int64, 0, days)
	for _, date := range dates {
		trendDays = append(trendDays, mcpStatDayLabel(date))
		row := byDate[date]
		successSeries = append(successSeries, row.Success)
		failureSeries = append(failureSeries, row.Failure)
		interceptSeries = append(interceptSeries, row.Intercept)
	}

	today := byDate[now.Format("2006-01-02")]
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": gin.H{
		"total":        totals.Total,
		"success":      totals.Success,
		"failure":      totals.Failure,
		"intercept":    totals.Intercept,
		"success_rate": mcpSuccessRate(totals.Success, totals.Success+totals.Failure),
		"today": gin.H{
			"total":     today.Total,
			"success":   today.Success,
			"failure":   today.Failure,
			"intercept": today.Intercept,
		},
		"trend": gin.H{
			"days":      trendDays,
			"success":   successSeries,
			"failure":   failureSeries,
			"intercept": interceptSeries,
		},
		"ops":        ops,
		"days":       days,
		"updated_at": now.Unix(),
	}})
}

// McpKeyList 列出 MCP key（POST /api/v1/mcp/key/list，要 mcp:view）。不回显明文或密文。
func (h *Handler) McpKeyList(c *gin.Context) {
	keys, err := model.ListMcpKeys()
	if err != nil {
		failJSON(c, 500, "查询失败！")
		return
	}
	out := make([]gin.H, 0, len(keys))
	for i := range keys {
		k := &keys[i]
		out = append(out, gin.H{
			"id": k.Id, "remark": k.Remark, "bound_username": k.BoundUsername,
			"created_by": k.CreatedBy, "created_at": k.CreatedAt,
			"last_used_at": k.LastUsedAt, "enabled": k.Enabled,
		})
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": out})
}

// McpKeyAdd 创建 MCP key（POST /api/v1/mcp/key/add，要 mcp:danger）。
// 绑定当前操作员账号；16 位明文只在本响应回显一次。
func (h *Handler) McpKeyAdd(c *gin.Context) {
	var params struct {
		Remark string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&params)
	operator := h.currentUser(c)
	plain := util.RandomKey(16)
	cipher := crypto.AESEncrypt(plain, h.Cfg.Keys.SecureKey)
	if cipher == "" {
		failJSON(c, 500, "生成 key 失败（secure_key 是否合法？）")
		return
	}
	k := &model.McpKey{
		Id: util.CreateUUID(), KeyCipher: cipher, BoundUsername: operator,
		Remark: strings.TrimSpace(params.Remark), CreatedBy: operator,
		CreatedAt: time.Now().Unix(), Enabled: true,
	}
	if err := model.CreateMcpKey(k); err != nil {
		h.audit(c, model.AuditActionMcpKeyAdd, "mcp_key", k.Id, params.Remark, "创建 MCP key（绑定 "+operator+"）", false, "保存失败")
		failJSON(c, 500, "保存失败！")
		return
	}
	h.audit(c, model.AuditActionMcpKeyAdd, "mcp_key", k.Id, k.Remark, "创建 MCP key（绑定 "+operator+"）", true, "")
	// 明文只在这一次响应中出现，日志与列表均不回显。
	c.JSON(200, gin.H{"code": 200, "message": "创建成功！请立即复制，关闭后无法再次查看。", "data": gin.H{
		"id": k.Id, "key": plain, "remark": k.Remark,
		"bound_username": operator, "created_at": k.CreatedAt,
	}})
}

// McpKeyDel 移除 MCP key（POST /api/v1/mcp/key/del，要 mcp:danger）。
func (h *Handler) McpKeyDel(c *gin.Context) {
	var params struct {
		Id string `json:"id"`
	}
	_ = c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	k, err := model.GetMcpKey(params.Id)
	if err != nil {
		failJSON(c, 400, "key 不存在！")
		return
	}
	if err := model.DeleteMcpKey(params.Id); err != nil {
		h.audit(c, model.AuditActionMcpKeyDel, "mcp_key", params.Id, k.Remark, "移除 MCP key", false, "删除失败")
		failJSON(c, 500, "删除失败！")
		return
	}
	h.audit(c, model.AuditActionMcpKeyDel, "mcp_key", params.Id, k.Remark, "移除 MCP key（绑定 "+k.BoundUsername+"）", true, "")
	okJSON(c, "删除成功！")
}

// McpApprovalList 分页列出拦截/审批记录（POST /api/v1/mcp/approval/list，要 mcp:view）。
func (h *Handler) McpApprovalList(c *gin.Context) {
	var params struct {
		Status   string `json:"status"`
		OpId     string `json:"op_id"`
		Page     int    `json:"page"`
		PageSize int    `json:"page_size"`
	}
	_ = c.ShouldBindJSON(&params)
	list, total, err := model.ListMcpApprovals(params.Status, params.OpId, params.Page, params.PageSize)
	if err != nil {
		failJSON(c, 500, "查询失败！")
		return
	}
	out := make([]gin.H, 0, len(list))
	for i := range list {
		a := &list[i]
		item := gin.H{
			"id": a.Id, "op_id": a.OpId, "bound_username": a.BoundUsername,
			"status": a.Status, "requested_at": a.RequestedAt, "expires_at": a.ExpiresAt,
			"decided_by": a.DecidedBy, "decided_at": a.DecidedAt,
			"message": a.Message,
		}
		if strings.TrimSpace(a.ArgsJSON) != "" {
			if json.Valid([]byte(a.ArgsJSON)) {
				item["args"] = json.RawMessage(a.ArgsJSON)
			} else {
				item["args"] = a.ArgsJSON
			}
		}
		// 完整业务参数（凭证类仍为掩码）：审批人看到的命令全文与批准后执行的
		// 内容一致，摘要里的截断不影响判断。
		if full := strings.TrimSpace(a.ArgsExecJSON); full != "" {
			if json.Valid([]byte(full)) {
				item["args_exec"] = json.RawMessage(full)
			} else {
				item["args_exec"] = full
			}
		}
		if strings.TrimSpace(a.ResultJSON) != "" {
			if json.Valid([]byte(a.ResultJSON)) {
				item["result"] = json.RawMessage(a.ResultJSON)
			}
		}
		out = append(out, item)
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": gin.H{
		"total": total, "items": out,
	}})
}

// McpApprovalDecide 批准或拒绝一条记录（POST /api/v1/mcp/approval/decide，要 mcp:op）。
//
// 审批人还必须持有该操作对应的业务权限点（纵深防御）：只具备 mcp:op 不足以
// 批准自己无权执行的操作。
func (h *Handler) McpApprovalDecide(c *gin.Context) {
	var params struct {
		Id       string `json:"id"`
		Decision string `json:"decision"` // approve / reject
		Message  string `json:"message"`
	}
	if err := c.ShouldBindJSON(&params); err != nil || params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	if params.Decision != "approve" && params.Decision != "reject" {
		failJSON(c, 400, "decision 必须为 approve 或 reject")
		return
	}
	a, err := model.GetMcpApproval(params.Id)
	if err != nil {
		failJSON(c, 400, "审批记录不存在！")
		return
	}
	op, ok := h.Mcp.Catalog.Get(a.OpId)
	if !ok {
		failJSON(c, 400, "操作未在 master 注册，无法处理！")
		return
	}
	// mcp:op 已由 PermGuard 校验；这里再校验底层业务权限点（含附加权限点）。
	if missing := h.missingPerms(c, op.RequiredPerms()); len(missing) > 0 {
		failJSON(c, 403, "缺少该操作所需的业务权限："+strings.Join(missing, "、"))
		return
	}
	action := model.AuditActionMcpApprove
	if params.Decision == "reject" {
		action = model.AuditActionMcpReject
	}
	decided, err := h.Mcp.DecideApproval(params.Id, params.Decision, h.currentUser(c))
	if err != nil {
		if decided != nil && decided.Status != model.McpApprovalPending {
			// 状态已变化（批准后执行失败 / 被他人处理 / 超时）：如实记录结果。
			h.audit(c, action, "mcp_approval", params.Id, a.OpId, "处理审批（状态 "+decided.Status+"）", false, err.Error())
			c.JSON(200, gin.H{"code": 400, "message": err.Error(), "data": gin.H{
				"status": decided.Status,
			}})
			return
		}
		h.audit(c, action, "mcp_approval", params.Id, a.OpId, "处理审批", false, err.Error())
		failJSON(c, 400, err.Error())
		return
	}
	h.audit(c, action, "mcp_approval", params.Id, a.OpId, "处理审批（发起账号 "+a.BoundUsername+"）", true, params.Message)
	c.JSON(200, gin.H{"code": 200, "message": "处理成功！", "data": gin.H{
		"id": decided.Id, "status": decided.Status, "message": decided.Message,
	}})
}

// ---------- 调用统计 ----------

// 调用统计的趋势窗口（自然日）：缺省 7 天，上限 30 天。
const (
	mcpStatDefaultDays = 7
	mcpStatMaxDays     = 30
)

// mcpSuccessRate 计算调用成功率（百分数，保留一位小数）。
//
// 分母只算已执行的调用（成功 + 失败）：被拦截的调用尚未执行，既不算成功也不算失败。
func mcpSuccessRate(success, executed int64) float64 {
	if executed <= 0 {
		return 0
	}
	return math.Round(float64(success)/float64(executed)*1000) / 10
}

// mcpStatDayLabel 把 YYYY-MM-DD 转成 M/D 标签（与仪表盘趋势一致）。
func mcpStatDayLabel(date string) string {
	d, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%d/%d", int(d.Month()), d.Day())
}
