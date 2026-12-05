package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"xuantong/sdk/workersdk"
)

// Args 是工具调用的参数（JSON 对象解码后的键值）。
type Args map[string]interface{}

// Caller 是一次工具调用的身份与权限快照。
type Caller struct {
	Username string
	KeyID    string
	Perms    map[string]bool
}

// Can 判断调用方是否具备权限点（空权限点表示无需额外权限）。
func (c Caller) Can(key string) bool {
	if key == "" {
		return true
	}
	return c.Perms != nil && c.Perms[key]
}

// CanAll 判断调用方是否具备全部权限点；返回缺失的权限点列表（空表示全部具备）。
func (c Caller) CanAll(keys []string) []string {
	var missing []string
	for _, key := range keys {
		if !c.Can(key) {
			missing = append(missing, key)
		}
	}
	return missing
}

// Executor 执行一个工具操作。返回结果会编码为 JSON 文本回给 AI。
// err 表示业务失败（以 isError 结果返回），不是协议错误。
type Executor func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error)

// Op 是 master 内置工具注册表的一项。
type Op struct {
	ID          string
	Title       string
	Description string
	Category    string
	Risk        string // safe / normal / dangerous
	PermKey     string // 所需权限点；空表示仅凭有效 key
	// ExtraPerms 是附加的权限点：工具涉及多个业务域时必须全部成立，
	// 例如文件投递既要主机侧 host:op 也要文件侧 file:op。
	ExtraPerms []string
	// RequiredKinds 是操作依赖的节点类型：台账中必须存在至少一个该类型节点，
	// 且该节点的能力清单（或内置缺省清单）声明了该操作 id。
	// 为空表示平台级操作（不依赖 worker）。
	RequiredKinds []string
	Params        workersdk.CapabilityParamSchema
	Executor      Executor
	// Precheck 是执行前的门控：参数校验通过后、判定风险档之前调用。
	// 返回错误时拒绝本次调用，且**不创建审批记录**。
	//
	// 用途是「按台账状态决定这次调用有没有意义」：例如工具要求节点自述支持
	// 某项能力、而节点尚未升级——这时调用方不该拿到 approval_id 去占一条
	// 审批队列，审批通过后也只会失败。
	Precheck func(args Args) error
	// AuditArgs 提取写入执行日志的业务参数摘要；为空时用缺省的 sanitizeArgs。
	//
	// 工具可以自定义摘要的组织方式（例如把命令、路径、对象 key 拼成一句话），
	// 但脱敏是统一要求：凭证类参数与 base64 正文由缺省实现掩码，
	// 自定义实现也必须保证不把秘密写进日志。
	AuditArgs func(args Args) string
	// RiskCheck 是按次风险判定：工具级 Risk 描述的是「这类操作通常多危险」，
	// 而命令类工具的绝大多数调用是无害的侦察动作，整体标成 dangerous 会让
	// 每条命令都落审批、审批队列被淹没。
	//
	// 声明判定函数的工具在参数校验通过后、执行前调用它：命中则该次调用走
	// 既有的危险操作拦截路径（落审批记录、返回 approval_id、计一次拦截），
	// 未命中则直接执行。
	//
	// 返回值：dangerous 表示本次调用是否应被拦截；hit 是命中原因（会回给
	// 调用方与审批人，必须可读且不含凭证）；err 是参数级错误——此时拒绝
	// 调用且不创建审批记录。
	//
	// 批准后执行不再重新判定：审批人看到并批准的就是那一条命令，重判只会
	// 引入「批准瞬间规则变更导致执行内容与批准内容不一致」的歧义。
	RiskCheck func(args Args) (dangerous bool, hit string, err error)
	// Timeout 是单次执行的超时；为空按 30 秒（载荷编译类可设 10 分钟）。
	Timeout time.Duration
}

// RequiredPerms 返回该工具需要的全部权限点（PermKey 在前，附加权限点去重追加）。
func (o *Op) RequiredPerms() []string {
	if o == nil {
		return nil
	}
	out := make([]string, 0, 1+len(o.ExtraPerms))
	seen := make(map[string]struct{}, 1+len(o.ExtraPerms))
	if key := strings.TrimSpace(o.PermKey); key != "" {
		out = append(out, key)
		seen[key] = struct{}{}
	}
	for _, key := range o.ExtraPerms {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	return out
}

// Catalog 是工具注册表（进程内，构造期注册，之后只读）。
type Catalog struct {
	mu    sync.RWMutex
	ops   map[string]*Op
	order []string
}

// NewCatalog 构造空注册表。
func NewCatalog() *Catalog {
	return &Catalog{ops: map[string]*Op{}}
}

// Register 注册一个操作；id 重复、风险档非法或缺少执行器时返回错误。
func (c *Catalog) Register(op *Op) error {
	if op == nil || strings.TrimSpace(op.ID) == "" {
		return fmt.Errorf("操作 id 不能为空")
	}
	switch op.Risk {
	case workersdk.RiskSafe, workersdk.RiskNormal, workersdk.RiskDangerous:
	default:
		return fmt.Errorf("操作 %s 的风险档非法：%q", op.ID, op.Risk)
	}
	if op.Executor == nil {
		return fmt.Errorf("操作 %s 缺少执行器", op.ID)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, dup := c.ops[op.ID]; dup {
		return fmt.Errorf("操作 id 重复：%s", op.ID)
	}
	c.ops[op.ID] = op
	c.order = append(c.order, op.ID)
	return nil
}

// Get 按 id 取操作。
func (c *Catalog) Get(id string) (*Op, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	op, ok := c.ops[id]
	return op, ok
}

// List 返回全部操作（按注册顺序）。
func (c *Catalog) List() []*Op {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]*Op, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.ops[id])
	}
	return out
}

// IDs 返回全部操作 id（排序后，便于查询与测试）。
func (c *Catalog) IDs() []string {
	ids := make([]string, 0, len(c.order))
	for _, id := range c.order {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
