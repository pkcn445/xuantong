package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

// maxToolResultRunes 限制单个工具结果的文本长度，避免大结果打爆 AI 上下文。
const maxToolResultRunes = 64 << 10

// maskedArgPlaceholder 是审批参数里凭证类字段的掩码占位符。
//
// 审批表（mcp_approval）永远只存这个占位符；真实值只在 master 进程内存里
// 保留到执行/拒绝/过期（见 pendingExecArgs）。
const maskedArgPlaceholder = "<已掩码>"

// maxPendingExecEntries 限制待批准参数在内存里的条数。
//
// 正常情况下未决审批远少于此；上限只是防止异常调用把内存撑大。
const maxPendingExecEntries = 256

// Config 是 MCP 服务的依赖注入（由 master 装配层提供）。
type Config struct {
	// SecretKey 是 master 的 secure_key，用于解密 mcp_key 的密文。
	SecretKey string
	// Version 是 serverInfo 中展示的 master 版本。
	Version string
	// ResolvePerms 按账号实时解析权限点（角色缓存由调用方维护）。
	ResolvePerms func(username string) map[string]bool
	// HasCapableNode 判断台账中是否存在声明了该操作的可用节点。
	// 为空时视为「不限制」（平台级操作）。
	HasCapableNode func(op *Op) bool
	// Audit 写执行日志（MCP 端点不在 /api/v1 审计组内，需显式记录）。
	Audit func(username, ip, action, targetID, content string, ok bool, message string)
	// Now 便于测试注入；为空时使用 time.Now。
	Now func() time.Time
}

// Server 是 MCP 服务实例。
type Server struct {
	cfg     Config
	Catalog *Catalog

	// pendingExec 保存待审批记录里被掩码的凭证类参数（只在本进程内存）。
	//
	// 审批表仍然只有掩码值；批准时从这里补齐后忠实重放。拒绝/超时/执行后删除，
	// master 重启即丢失——此时批准会 fail-closed 而不是拿占位符去执行。
	pendingMu   sync.Mutex
	pendingExec map[string]pendingExecArgs
}

// pendingExecArgs 是一条审批记录在内存里的完整凭证类参数。
type pendingExecArgs struct {
	values    map[string]interface{}
	expiresAt time.Time
}

// NewServer 构造 MCP 服务并注册内置的审批轮询工具。
func NewServer(cfg Config) *Server {
	s := &Server{cfg: cfg, Catalog: NewCatalog()}
	// 审批轮询工具只依赖 MCP 自身，构造期直接注册。
	_ = s.Catalog.Register(&Op{
		ID: "mcp.approval.status", Title: "查询审批状态",
		Description: "按 approval_id 查询危险操作审批的状态（pending/approved/rejected/expired）与执行结果。只能查询本 key 发起的记录。",
		Category:    "MCP 服务", Risk: workersdk.RiskSafe,
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"approval_id": {Type: "string", Description: "拦截时返回的审批标识"},
			},
			Required: []string{"approval_id"},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			id := argString(args, "approval_id")
			if id == "" {
				return nil, fmt.Errorf("approval_id 不能为空")
			}
			a, err := s.pollApproval(caller, id)
			if err != nil {
				return nil, err
			}
			return approvalView(a), nil
		},
	})
	_ = s.Catalog.Register(&Op{
		ID: "mcp.approval.list", Title: "列出本人近期审批记录",
		Description: "列出本 key 最近发起的审批记录，可按状态过滤，最多 20 条。",
		Category:    "MCP 服务", Risk: workersdk.RiskSafe,
		Params: workersdk.CapabilityParamSchema{
			Type: "object",
			Properties: map[string]workersdk.CapabilityParamProperty{
				"status": {Type: "string", Description: "状态过滤", Enum: []string{model.McpApprovalPending, model.McpApprovalApproved, model.McpApprovalRejected, model.McpApprovalExpired}},
			},
		},
		Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
			status := argString(args, "status")
			list, err := model.ListMcpApprovalsForKey(caller.KeyID, status, 20)
			if err != nil {
				return nil, fmt.Errorf("查询审批记录失败：%w", err)
			}
			views := make([]map[string]interface{}, 0, len(list))
			for i := range list {
				views = append(views, approvalView(&list[i]))
			}
			return map[string]interface{}{"approvals": views}, nil
		},
	})
	return s
}

// now 返回当前时间（测试可注入）。
func (s *Server) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

// Handle 处理 POST /mcp。
func (s *Server) Handle(c *gin.Context) {
	if c.Request.Method != http.MethodPost {
		c.Header("Allow", http.MethodPost)
		c.Status(http.StatusMethodNotAllowed)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 4<<20+1))
	if err != nil {
		c.JSON(http.StatusOK, NewError(nil, ErrParse, "读取请求体失败", err.Error()))
		return
	}
	if len(raw) > 4<<20 {
		c.JSON(http.StatusOK, NewError(nil, ErrInvalidRequest, "请求体超过 4 MiB", nil))
		return
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		c.JSON(http.StatusOK, NewError(nil, ErrParse, "请求体为空", nil))
		return
	}

	// 批次请求不在支持范围（MCP 基础实现只处理单条）。
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		c.JSON(http.StatusOK, NewError(nil, ErrInvalidRequest, "不支持批量请求", nil))
		return
	}

	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		c.JSON(http.StatusOK, NewError(nil, ErrParse, "JSON 解析失败", err.Error()))
		return
	}
	if req.JSONRPC != JSONRPCVersion || strings.TrimSpace(req.Method) == "" {
		c.JSON(http.StatusOK, NewError(req.ID, ErrInvalidRequest, "非法的 JSON-RPC 2.0 请求", nil))
		return
	}

	// 通知：只需接受，不产生响应体。
	if req.IsNotification() {
		c.Status(http.StatusAccepted)
		return
	}

	auth, authErr := s.authorize(c)
	if authErr != nil {
		code := http.StatusUnauthorized
		c.JSON(code, NewError(req.ID, authErr.Code, authErr.Message, authErr.Data))
		return
	}

	// initialize 与 tools/* 受服务开关约束；ping 保留为健康检查。
	if req.Method != "ping" && req.Method != "initialize" {
		if req.Method == "tools/list" || req.Method == "tools/call" {
			if !model.GetMcpSetting().Enabled {
				c.JSON(http.StatusOK, NewError(req.ID, ErrServiceDisabled, "MCP 服务未开启，请在控制台「MCP 服务管理」中启用", nil))
				return
			}
		}
	}
	if req.Method == "initialize" && !model.GetMcpSetting().Enabled {
		c.JSON(http.StatusOK, NewError(req.ID, ErrServiceDisabled, "MCP 服务未开启，请在控制台「MCP 服务管理」中启用", nil))
		return
	}

	var rsp *Response
	switch req.Method {
	case "initialize":
		rsp = s.handleInitialize(req.ID, req.Params)
	case "ping":
		rsp = NewResult(req.ID, map[string]interface{}{})
	case "tools/list":
		rsp = s.handleToolsList(req.ID, auth.Caller)
	case "tools/call":
		rsp = s.handleToolsCall(c, req.ID, req.Params, auth)
	default:
		rsp = NewError(req.ID, ErrMethodNotFound, "不支持的方法："+req.Method, nil)
	}
	c.JSON(http.StatusOK, rsp)
}

func (s *Server) handleInitialize(id json.RawMessage, params json.RawMessage) *Response {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := SupportedProtocolVersions[0]
	for _, v := range SupportedProtocolVersions {
		if v == p.ProtocolVersion {
			version = v
			break
		}
	}
	return NewResult(id, map[string]interface{}{
		"protocolVersion": version,
		"capabilities":    map[string]interface{}{"tools": map[string]interface{}{}},
		"serverInfo":      map[string]interface{}{"name": "xuantong", "version": s.cfg.Version},
		"instructions": "玄同 C2 平台的 MCP 接入面。只读与常规工具直接执行；风险档为 dangerous 的删除/破坏类操作会被拦截，" +
			"返回 approval_id，需操作员在控制台「MCP 服务管理」中审批后，用 mcp.approval.status 轮询执行结果。",
	})
}

func (s *Server) handleToolsList(id json.RawMessage, caller Caller) *Response {
	tools := make([]map[string]interface{}, 0, len(s.Catalog.List()))
	for _, op := range s.Catalog.List() {
		if len(caller.CanAll(op.RequiredPerms())) > 0 || !s.capable(op) {
			continue
		}
		schema := interface{}(op.Params)
		if op.Params.Type == "" {
			// 无参数工具的 inputSchema 也要是合法的空 object schema。
			schema = map[string]interface{}{"type": "object"}
		}
		tools = append(tools, map[string]interface{}{
			"name":        op.ID,
			"description": toolDescription(op),
			"inputSchema": schema,
		})
	}
	return NewResult(id, map[string]interface{}{"tools": tools})
}

func toolDescription(op *Op) string {
	desc := op.Title
	if op.Description != "" {
		desc += "。" + op.Description
	}
	if op.Risk == workersdk.RiskDangerous {
		desc += "【危险操作：调用后不会立即执行，需操作员在控制台人工审批；返回 approval_id 后用 mcp.approval.status 轮询结果。】"
	}
	if op.RiskCheck != nil {
		desc += "【按调用参数判定：本次调用若命中危险命令模式，不会立即执行，会落待审批记录并返回 approval_id，需操作员在控制台人工审批。】"
	}
	return desc
}

// interceptMessage 组装拦截提示；命中原因（hit）非空时一并说明。
func interceptMessage(op *Op, a *model.McpApproval, hit string) string {
	base := fmt.Sprintf(
		"已拦截：%s（%s）属于危险操作，需操作员在控制台人工审批。approval_id=%s，请在数秒后使用 mcp.approval.status 轮询结果（记录在 %d 秒内有效）。",
		op.Title, op.ID, a.Id, a.ExpiresAt-a.RequestedAt)
	if hit == "" {
		return base
	}
	return fmt.Sprintf(
		"已拦截：%s（%s）属于危险操作（命中：%s），需操作员在控制台人工审批。approval_id=%s，请在数秒后使用 mcp.approval.status 轮询结果（记录在 %d 秒内有效）。",
		op.Title, op.ID, hit, a.Id, a.ExpiresAt-a.RequestedAt)
}

func (s *Server) handleToolsCall(c *gin.Context, id json.RawMessage, params json.RawMessage, auth *Authorized) *Response {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		return NewError(id, ErrInvalidParams, "tools/call 缺少 name 或参数不是对象", nil)
	}
	op, ok := s.Catalog.Get(p.Name)
	if !ok {
		return NewError(id, ErrToolNotFound, "工具不存在："+p.Name, nil)
	}
	if missing := auth.Caller.CanAll(op.RequiredPerms()); len(missing) > 0 {
		s.audit(auth, model.AuditActionMcpToolCall, op, "权限不足", false, "绑定账号缺少权限点 "+strings.Join(missing, "、"))
		s.countCall(op, model.McpCallOutcomeFailure)
		return NewError(id, ErrPermissionDenied, "绑定账号缺少该工具所需权限："+strings.Join(missing, "、"), nil)
	}
	if !s.capable(op) {
		s.countCall(op, model.McpCallOutcomeFailure)
		return NewError(id, ErrToolNotFound, "当前台账中没有支持该工具的节点，或节点能力清单未声明该操作", nil)
	}
	args, err := decodeArgs(p.Arguments)
	if err != nil {
		s.countCall(op, model.McpCallOutcomeFailure)
		return NewError(id, ErrInvalidParams, "arguments 必须是 JSON 对象", err.Error())
	}
	if err := validateArgs(op, args); err != nil {
		s.countCall(op, model.McpCallOutcomeFailure)
		return NewError(id, ErrInvalidParams, err.Error(), nil)
	}
	// 前置门控：在判定风险档之前。门控失败不创建审批记录——
	// 条件不满足的调用不该占住审批队列，批准后也只会失败。
	if op.Precheck != nil {
		if err := op.Precheck(args); err != nil {
			s.audit(auth, model.AuditActionMcpToolCall, op, "前置校验未通过", false, err.Error())
			s.countCall(op, model.McpCallOutcomeFailure)
			return NewError(id, ErrToolNotFound, err.Error(), nil)
		}
	}

	// 有效风险档 = 静态声明（注册表里的 Risk）或按次判定（RiskCheck）的结果。
	// 判定发生在参数校验之后、执行之前。
	dangerous := op.Risk == workersdk.RiskDangerous
	hit := ""
	if op.RiskCheck != nil {
		flag, reason, err := op.RiskCheck(args)
		if err != nil {
			// 判定入参不合法：拒绝调用，不创建审批记录。
			s.audit(auth, model.AuditActionMcpToolCall, op, "风险判定失败", false, err.Error())
			s.countCall(op, model.McpCallOutcomeFailure)
			return NewError(id, ErrInvalidParams, err.Error(), nil)
		}
		if flag {
			dangerous = true
			hit = strings.TrimSpace(reason)
		}
	}

	if dangerous {
		a, err := s.createApproval(auth, op, args, hit)
		if err != nil {
			s.audit(auth, model.AuditActionMcpToolCall, op, "创建审批失败", false, err.Error())
			s.countCall(op, model.McpCallOutcomeFailure)
			return NewError(id, ErrInternal, "创建审批记录失败", err.Error())
		}
		s.audit(auth, model.AuditActionMcpIntercept, op,
			auditContentOf(op, args, "已拦截待审批 approval_id="+a.Id), true, "")
		// 被拦截的工具并未执行：单独记为拦截，既不算成功也不算失败。
		s.countCall(op, model.McpCallOutcomeIntercept)
		return NewResult(id, textResult(interceptMessage(op, a, hit), false))
	}

	result, execErr := s.execute(c.Request.Context(), op, auth.Caller, args)
	if execErr != nil {
		s.audit(auth, model.AuditActionMcpToolCall, op,
			auditContentOf(op, args, "执行失败"), false, execErr.Error())
		s.countCall(op, model.McpCallOutcomeFailure)
		return NewResult(id, textResult("执行失败："+execErr.Error(), true))
	}
	s.audit(auth, model.AuditActionMcpToolCall, op, auditContentOf(op, args, "调用工具"), true, "")
	s.countCall(op, model.McpCallOutcomeSuccess)
	return NewResult(id, textResult(renderJSON(result), false))
}

// countCall 累加一次 MCP 工具调用的计数。
//
// 统计是旁路观测：写库失败只记进程日志，绝不影响该次调用的结果。
// 计数只按操作 id 归集，不含 key、token、会话凭证与调用参数。
func (s *Server) countCall(op *Op, outcome string) {
	if op == nil {
		return
	}
	date := s.now().Format("2006-01-02")
	if err := model.RecordMcpCallStat(date, op.ID, outcome); err != nil {
		log.Printf("记录 MCP 调用统计失败（%s %s）：%v", op.ID, outcome, err)
	}
}

// execute 在调用方权限上下文中执行操作，带超时。
func (s *Server) execute(parent context.Context, op *Op, caller Caller, args Args) (map[string]interface{}, error) {
	timeout := op.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	return op.Executor(ctx, caller, args)
}

// approvalExecArgs 取批准后执行所用的参数：优先用完整业务参数，存量记录
// 没有该列时回落到脱敏摘要（既有行为，参数本就短，实际无损）。
func approvalExecArgs(a *model.McpApproval) string {
	if full := strings.TrimSpace(a.ArgsExecJSON); full != "" {
		return full
	}
	return a.ArgsJSON
}

// ExecuteApproved 由审批处理器调用：按绑定账号的当前权限重新校验后执行。
func (s *Server) ExecuteApproved(op *Op, username, argsJSON string) (map[string]interface{}, error) {
	perms := s.cfg.ResolvePerms(username)
	caller := Caller{Username: username, Perms: perms}
	if missing := caller.CanAll(op.RequiredPerms()); len(missing) > 0 {
		return nil, fmt.Errorf("绑定账号 %s 已不具备该操作所需权限（%s），未执行", username, strings.Join(missing, "、"))
	}
	args, err := decodeArgs(json.RawMessage(argsJSON))
	if err != nil {
		return nil, fmt.Errorf("审批参数不可解析：%w", err)
	}
	if err := validateArgs(op, args); err != nil {
		return nil, err
	}
	// 前置门控同样在批准后执行：审批到执行之间节点可能已被换回旧版本，
	// 门控不过就不该执行。
	if op.Precheck != nil {
		if err := op.Precheck(args); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeoutOf(op))
	defer cancel()
	return op.Executor(ctx, caller, args)
}

// ---------- 鉴权 ----------

// Authorized 是鉴权通过的调用上下文。
type Authorized struct {
	Key    *model.McpKey
	Caller Caller
	IP     string
}

// authorize 校验 Bearer key：存在、启用、绑定账号仍存在。
// 扫描全部启用 key 并做常量时间比较，避免通过响应时间判断 key 前缀。
func (s *Server) authorize(c *gin.Context) (*Authorized, *ErrorObject) {
	header := strings.TrimSpace(c.GetHeader("Authorization"))
	const prefix = "bearer "
	raw := ""
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		raw = strings.TrimSpace(header[len(prefix):])
	}
	if raw == "" {
		return nil, &ErrorObject{Code: ErrUnauthorized, Message: "缺少 Authorization: Bearer <MCP key>"}
	}

	keys, err := model.ListMcpKeys()
	if err != nil {
		log.Println("查询 MCP key 失败：", err)
		return nil, &ErrorObject{Code: ErrInternal, Message: "服务内部错误"}
	}
	var matched *model.McpKey
	for i := range keys {
		k := &keys[i]
		if !k.Enabled {
			continue
		}
		plain := crypto.AESDecrypt(k.KeyCipher, s.cfg.SecretKey)
		if plain == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(plain), []byte(raw)) == 1 {
			matched = k
			// 不提前退出：保持扫描时间与 key 位置无关。
		}
	}
	if matched == nil {
		return nil, &ErrorObject{Code: ErrUnauthorized, Message: "MCP key 无效或已禁用"}
	}
	user, err := model.FindUser(matched.BoundUsername)
	if err != nil || user == nil {
		return nil, &ErrorObject{Code: ErrUnauthorized, Message: "key 绑定账号不存在，请联系管理员移除该 key"}
	}
	perms := s.cfg.ResolvePerms(matched.BoundUsername)
	_ = model.TouchMcpKey(matched.Id)
	return &Authorized{
		Key:    matched,
		IP:     c.ClientIP(),
		Caller: Caller{Username: matched.BoundUsername, KeyID: matched.Id, Perms: perms},
	}, nil
}

// ---------- 审批 ----------

// stashPendingExec 把审批参数里被掩码的凭证类字段保存到进程内存。
//
// 只保存「审批表里会被掩码」的字段（isCredentialParam）；业务参数在 args_exec
// 里本来就是完整值，不需要重复占内存。没有凭证类字段时不留任何内存副本。
func (s *Server) stashPendingExec(id string, op *Op, args Args, expiresAt time.Time) {
	if op == nil || id == "" {
		return
	}
	values := make(map[string]interface{})
	for name := range op.Params.Properties {
		if !isCredentialParam(name) {
			continue
		}
		if v, ok := args[name]; ok {
			values[name] = v
		}
	}
	if len(values) == 0 {
		return
	}
	now := s.now()
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if s.pendingExec == nil {
		s.pendingExec = make(map[string]pendingExecArgs)
	}
	s.sweepPendingExecLocked(now)
	for len(s.pendingExec) >= maxPendingExecEntries {
		s.evictOldestPendingExecLocked()
	}
	s.pendingExec[id] = pendingExecArgs{values: values, expiresAt: expiresAt}
}

// takePendingExec 取出并删除一条审批的完整凭证参数。
func (s *Server) takePendingExec(id string) (map[string]interface{}, bool) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	entry, ok := s.pendingExec[id]
	if ok {
		delete(s.pendingExec, id)
	}
	return entry.values, ok
}

// dropPendingExec 删除一条审批的完整凭证参数（拒绝 / 超时 / 执行后）。
func (s *Server) dropPendingExec(id string) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	delete(s.pendingExec, id)
}

// sweepPendingExecLocked 清掉已过期的待执行参数；调用方必须持有锁。
func (s *Server) sweepPendingExecLocked(now time.Time) {
	for id, entry := range s.pendingExec {
		if !entry.expiresAt.IsZero() && now.After(entry.expiresAt) {
			delete(s.pendingExec, id)
		}
	}
}

// evictOldestPendingExecLocked 在达到上限时淘汰最早过期的一条；调用方必须持有锁。
func (s *Server) evictOldestPendingExecLocked() {
	oldestID := ""
	var oldest time.Time
	for id, entry := range s.pendingExec {
		if oldestID == "" || entry.expiresAt.Before(oldest) {
			oldestID, oldest = id, entry.expiresAt
		}
	}
	if oldestID != "" {
		delete(s.pendingExec, oldestID)
	}
}

// replaceMaskedCredentialArgs 用内存里的真实值替换 args_exec 中的掩码占位符。
//
// 返回 ok=false 表示参数里有凭证字段被掩码、但内存值已不存在（master 重启、
// 记录过旧或内存被淘汰）——此时必须 fail-closed：绝不能拿占位符当凭据执行。
func (s *Server) replaceMaskedCredentialArgs(id string, op *Op, argsJSON string) (string, bool) {
	args, err := decodeArgs(json.RawMessage(argsJSON))
	if err != nil {
		return "", false
	}
	pending, _ := s.takePendingExec(id)
	missing := false
	for name := range op.Params.Properties {
		if !isCredentialParam(name) {
			continue
		}
		v, exists := args[name]
		if !exists {
			continue
		}
		sval, isStr := v.(string)
		if !isStr || sval != maskedArgPlaceholder {
			continue // 非字符串或未被掩码：按存下来的原值执行
		}
		real, ok := pending[name]
		if !ok {
			missing = true
			continue
		}
		args[name] = real
	}
	if missing {
		return "", false
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return "", false
	}
	return string(raw), true
}

// createApproval 落一条待审批记录。
//
// ArgsJSON 是脱敏摘要（列表与日志展示用，字符串截断到 512 字符）；ArgsExecJSON
// 是完整业务参数（凭证类参数仍掩码，业务参数不截断），供批准后忠实重放——
// 摘要被截断过，按它执行会执行一条被截断的命令。
//
// 被掩码的凭证类参数另存一份**只在本进程内存**的真实值（stashPendingExec），
// 批准时补齐；审批表里永远没有明文。
//
// hit 是按次判定的命中原因，写进 Message：待审批期间它就是给审批人看的
// 「为什么被拦」。
func (s *Server) createApproval(auth *Authorized, op *Op, args Args, hit string) (*model.McpApproval, error) {
	ttl := model.GetMcpSetting().ApprovalTtlSeconds
	now := s.now().Unix()
	a := &model.McpApproval{
		Id:            model.NewMcpApprovalId(),
		KeyId:         auth.Key.Id,
		BoundUsername: auth.Caller.Username,
		OpId:          op.ID,
		ArgsJSON:      sanitizeArgs(op, args),
		ArgsExecJSON:  execArgs(op, args),
		Status:        model.McpApprovalPending,
		RequestedAt:   now,
		ExpiresAt:     now + int64(ttl),
	}
	if hit != "" {
		a.Message = "命中危险规则：" + hit
	}
	if err := model.CreateMcpApproval(a); err != nil {
		return nil, err
	}
	s.stashPendingExec(a.Id, op, args, time.Unix(a.ExpiresAt, 0))
	return a, nil
}

// DecideApproval 处理一条审批记录。
//
// decision 为 approve 或 reject。批准时先 CAS 抢占记录（保证只执行一次），
// 再以绑定账号的当前权限执行；执行结果回填记录。错误只表示本次操作未成功，
// 记录状态以返回的记录为准。
func (s *Server) DecideApproval(id, decision, approver string) (*model.McpApproval, error) {
	a, err := model.GetMcpApproval(id)
	if err != nil {
		return nil, fmt.Errorf("审批记录不存在")
	}
	if a.Status != model.McpApprovalPending {
		return a, fmt.Errorf("审批记录已处理（状态：%s）", a.Status)
	}
	if a.ExpiresAt <= s.now().Unix() {
		_, _ = model.DecideMcpApproval(a.Id, model.McpApprovalExpired, "", "", "审批超时自动拒绝")
		a.Status = model.McpApprovalExpired
		s.dropPendingExec(a.Id)
		return a, fmt.Errorf("审批已超时")
	}
	op, ok := s.Catalog.Get(a.OpId)
	if !ok {
		_, _ = model.DecideMcpApproval(a.Id, model.McpApprovalRejected, approver, "", "操作未在 master 注册")
		a.Status = model.McpApprovalRejected
		s.dropPendingExec(a.Id)
		return a, fmt.Errorf("操作 %s 未在 master 注册，已拒绝", a.OpId)
	}

	if decision == "reject" {
		won, err := model.DecideMcpApproval(a.Id, model.McpApprovalRejected, approver, "", "操作员拒绝执行")
		if err != nil {
			return nil, err
		}
		if !won {
			a, _ = model.GetMcpApproval(id)
			return a, fmt.Errorf("审批记录已被其他操作员处理")
		}
		a.Status = model.McpApprovalRejected
		a.DecidedBy = approver
		s.dropPendingExec(a.Id)
		return a, nil
	}

	// 先原子抢占，再执行；并发批准只有一个能抢到。
	won, err := model.DecideMcpApproval(a.Id, model.McpApprovalApproved, approver, "", "")
	if err != nil {
		return nil, err
	}
	if !won {
		a, _ = model.GetMcpApproval(id)
		return a, fmt.Errorf("审批记录已被其他操作员处理")
	}
	// 凭证类参数在审批表里是掩码，真实值只在内存；取不到就必须 fail-closed，
	// 不能把占位符当凭据执行（否则会像旧实现一样写入一条假凭据）。
	execArgsJSON, ok := s.replaceMaskedCredentialArgs(a.Id, op, approvalExecArgs(a))
	if !ok {
		msg := "审批参数中的凭据明文已随 master 重启丢失，未执行；请重新发起该操作"
		_ = model.UpdateMcpApprovalResult(a.Id, "", msg)
		a.Status = model.McpApprovalApproved
		a.DecidedBy = approver
		a.Message = msg
		s.auditApproved(op, a, approver, false, msg)
		return a, fmt.Errorf("%s", msg)
	}
	result, execErr := s.ExecuteApproved(op, a.BoundUsername, execArgsJSON)
	if execErr != nil {
		_ = model.UpdateMcpApprovalResult(a.Id, "", "执行失败："+execErr.Error())
		a.Status = model.McpApprovalApproved
		a.DecidedBy = approver
		a.Message = "执行失败：" + execErr.Error()
		s.auditApproved(op, a, approver, false, execErr.Error())
		return a, fmt.Errorf("已批准，但执行失败：%v", execErr)
	}
	raw, _ := json.Marshal(result)
	_ = model.UpdateMcpApprovalResult(a.Id, clipJSON(string(raw)), "")
	a.Status = model.McpApprovalApproved
	a.DecidedBy = approver
	a.ResultJSON = clipJSON(string(raw))
	s.auditApproved(op, a, approver, true, "")
	return a, nil
}

// auditApproved 记录审批通过后的真实执行结果。
//
// 只写执行日志，不重复计调用统计：拦截时已按「被拦截」计过一次，
// 执行阶段再计一次会把同一次操作数成两次。
func (s *Server) auditApproved(op *Op, a *model.McpApproval, approver string, ok bool, message string) {
	if s.cfg.Audit == nil || op == nil || a == nil {
		return
	}
	content := "审批后执行（审批人 " + approver + "）"
	if summary := strings.TrimSpace(a.ArgsJSON); summary != "" {
		content += " " + summary
	}
	if !ok {
		content += "：执行失败"
	}
	s.cfg.Audit(a.BoundUsername, "", model.AuditActionMcpToolCall, op.ID, content+"（MCP："+op.ID+"）", ok, message)
}

// pollApproval 读取本 key 发起的审批记录（读时懒过期）。
func (s *Server) pollApproval(caller Caller, id string) (*model.McpApproval, error) {
	a, err := model.GetMcpApproval(id)
	if err != nil || a.KeyId != caller.KeyID || a.BoundUsername != caller.Username {
		return nil, fmt.Errorf("未找到该审批记录")
	}
	if a.Status == model.McpApprovalPending && a.ExpiresAt <= s.now().Unix() {
		_, _ = model.DecideMcpApproval(a.Id, model.McpApprovalExpired, "", "", "审批超时自动拒绝")
		a.Status = model.McpApprovalExpired
		s.dropPendingExec(a.Id)
	}
	return a, nil
}

// StartJanitor 启动审批过期清理协程，直到 stop 关闭。
func (s *Server) StartJanitor(stop <-chan struct{}) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if n, err := model.ExpireMcpApprovals(s.now().Unix()); err == nil && n > 0 {
					log.Printf("MCP 审批过期清理：%d 条", n)
				}
				// 同步清掉内存里的过期凭证参数：数据库记录过期后它们不再有用。
				s.pendingMu.Lock()
				s.sweepPendingExecLocked(s.now())
				s.pendingMu.Unlock()
			}
		}
	}()
}

// ---------- 工具函数 ----------

func (s *Server) capable(op *Op) bool {
	if len(op.RequiredKinds) == 0 || s.cfg.HasCapableNode == nil {
		return true
	}
	return s.cfg.HasCapableNode(op)
}

func (s *Server) audit(auth *Authorized, action string, op *Op, content string, ok bool, message string) {
	if s.cfg.Audit == nil {
		return
	}
	s.cfg.Audit(auth.Caller.Username, auth.IP, action, op.ID, content+"（MCP："+op.ID+"）", ok, message)
}

func timeoutOf(op *Op) time.Duration {
	if op.Timeout > 0 {
		return op.Timeout
	}
	return 30 * time.Second
}

func decodeArgs(raw json.RawMessage) (Args, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return Args{}, nil
	}
	var args Args
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}
	if args == nil {
		args = Args{}
	}
	return args, nil
}

// validateArgs 按注册表声明的参数 schema 做必填与基础类型校验。
func validateArgs(op *Op, args Args) error {
	for _, name := range op.Params.Required {
		if _, ok := args[name]; !ok {
			return fmt.Errorf("缺少必填参数：%s", name)
		}
	}
	for name, prop := range op.Params.Properties {
		v, ok := args[name]
		if !ok || v == nil {
			continue
		}
		switch prop.Type {
		case "string":
			if _, ok := v.(string); !ok {
				return fmt.Errorf("参数 %s 必须是字符串", name)
			}
		case "integer", "number":
			if _, ok := v.(float64); !ok {
				return fmt.Errorf("参数 %s 必须是数字", name)
			}
			if prop.Type == "integer" {
				f, _ := v.(float64)
				if f != float64(int64(f)) {
					return fmt.Errorf("参数 %s 必须是整数", name)
				}
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("参数 %s 必须是布尔值", name)
			}
		case "array":
			if _, ok := v.([]interface{}); !ok {
				return fmt.Errorf("参数 %s 必须是数组", name)
			}
		case "object":
			if _, ok := v.(map[string]interface{}); !ok {
				return fmt.Errorf("参数 %s 必须是对象", name)
			}
		}
		if len(prop.Enum) > 0 {
			sv, _ := v.(string)
			found := false
			for _, e := range prop.Enum {
				if e == sv {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("参数 %s 的取值不在允许范围内", name)
			}
		}
	}
	return nil
}

// sanitizeArgs 按参数 schema 白名单提取参数摘要，字符串截断、base64 内容省略、
// 凭证类参数掩码。
func sanitizeArgs(op *Op, args Args) string {
	out := make(map[string]interface{})
	for name := range op.Params.Properties {
		v, ok := args[name]
		if !ok {
			continue
		}
		if s, ok := v.(string); ok {
			if strings.Contains(strings.ToLower(name), "base64") {
				out[name] = fmt.Sprintf("<已省略 base64 内容，%d 字节>", len(s))
				continue
			}
			if isCredentialParam(name) {
				out[name] = maskedArgPlaceholder
				continue
			}
			out[name] = clipRunes(s, 512)
			continue
		}
		out[name] = v
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return clipJSON(string(raw))
}

// maxExecArgValueBytes 是单个业务参数值的兜底上限：正常业务参数只有几十
// 字节（命令、路径、PID），这个上限只用于防止将来新增的工具把超大正文灌进
// 审批表。超限时截断该值而不是整段 JSON——整段截断会产出非法 JSON，
// 批准后连参数都解不出来。
const maxExecArgValueBytes = 1 << 20

// execArgs 按参数 schema 白名单提取完整业务参数：凭证类参数沿用掩码规则，
// 业务参数不截断（批准后要按原文执行，不能执行一条被截断过的命令）。
func execArgs(op *Op, args Args) string {
	out := make(map[string]interface{})
	for name := range op.Params.Properties {
		v, ok := args[name]
		if !ok {
			continue
		}
		if s, ok := v.(string); ok {
			if isCredentialParam(name) {
				out[name] = maskedArgPlaceholder
				continue
			}
			if len(s) > maxExecArgValueBytes {
				out[name] = s[:maxExecArgValueBytes] + "…（参数正文超长，已截断）"
				continue
			}
			out[name] = s
			continue
		}
		out[name] = v
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// isCredentialParam 判断参数名是否属于凭证类（值不可进日志）。
//
// 覆盖 token、密钥、口令、会话凭证与直传地址：这些值即便被截断，
// 留在日志与审批摘要里也是泄露。
func isCredentialParam(name string) bool {
	lower := strings.ToLower(name)
	for _, bad := range []string{
		"token", "secret", "password", "passwd", "access_key", "key_cipher",
		"session_key", "credential", "ws_addr", "ws_url", "api_addr", "private_key",
		"curl_key", "upload_key",
	} {
		if strings.Contains(lower, bad) {
			return true
		}
	}
	return false
}

// auditArgsOf 返回工具调用的参数摘要（已脱敏）。
//
// 工具可用 Op.AuditArgs 自定义摘要格式；缺省按参数 schema 汇总。
func auditArgsOf(op *Op, args Args) string {
	if op == nil {
		return ""
	}
	if op.AuditArgs != nil {
		return op.AuditArgs(args)
	}
	return sanitizeArgs(op, args)
}

// auditContentOf 组装写进执行日志的内容：normal 及以上档位带上业务参数摘要
// （命令、PID、路径、对象 key、节点名），只读工具只留操作名。
func auditContentOf(op *Op, args Args, prefix string) string {
	content := prefix
	if op == nil || op.Risk == workersdk.RiskSafe {
		return content
	}
	summary := strings.TrimSpace(auditArgsOf(op, args))
	if summary == "" || summary == "{}" {
		return content
	}
	return content + " " + summary
}

func approvalView(a *model.McpApproval) map[string]interface{} {
	view := map[string]interface{}{
		"approval_id":  a.Id,
		"op_id":        a.OpId,
		"status":       a.Status,
		"requested_at": a.RequestedAt,
		"expires_at":   a.ExpiresAt,
		"decided_by":   a.DecidedBy,
		"decided_at":   a.DecidedAt,
		"message":      a.Message,
	}
	if strings.TrimSpace(a.ResultJSON) != "" {
		var result interface{}
		if err := json.Unmarshal([]byte(a.ResultJSON), &result); err == nil {
			view["result"] = result
		} else {
			view["result"] = a.ResultJSON
		}
	}
	return view
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func textResult(text string, isError bool) *toolCallResult {
	return &toolCallResult{Content: []toolContent{{Type: "text", Text: text}}, IsError: isError}
}

func renderJSON(v interface{}) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return clipJSON(string(raw))
}

func clipJSON(s string) string {
	return clipRunes(s, maxToolResultRunes)
}

func clipRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	return string(r[:limit]) + fmt.Sprintf("\n…（结果已截断，原文共 %d 字符；请缩小查询范围）", len(r))
}

func argString(args Args, key string) string {
	v, _ := args[key].(string)
	return strings.TrimSpace(v)
}
