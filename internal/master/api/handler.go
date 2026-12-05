// Package api 实现 master 的控制台接口。
//
// 职责划分（见 docs/rpc-spec.md）：
//   - 用户、角色、日志：本地库处理（master 持有内置会话存储与用户库）
//   - worker 台账：添加节点 + 台账展示 + 按需探活（/worker/*）
//   - 命令类：翻译成任务内容，经 ListenerWorkerService.SendCommand 中转给主机所在 worker
//   - 结果查询：经 ListenerWorkerService 代理取回 worker 本地库中的任务记录
//   - 文件类：元数据浏览/删除经 FileWorkerService RPC；文件字节流经 GrantOperatorAccess
//     签发临时凭证，浏览器直连文件 worker 收发（master 不中转文件数据）
//
// 响应格式与旧版保持一致，前端可原样使用。
package api

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/internal/master/termrelay"
	"xuantong/pkg/auth"
	"xuantong/pkg/captcha"
	"xuantong/pkg/config"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// Handler 持有控制台接口需要的依赖。
type Handler struct {
	Cfg      *config.Config
	Registry *registry.Registry
	Tokens   *auth.TokenService
	// Throttle 是登录失败限流器：按「账号 + 来源」计数，超限进冷却。
	// 零值不可用——装配期必须注入，否则登录接口没有爆破防护。
	Throttle *auth.LoginThrottle
	// CaptchaStore 签发与校验登录用图片验证码；CaptchaGate 记录口令连续失败
	// 次数，达到阈值后要求验证码。二者零值可用（首次使用时惰性构造），
	// 装配期注入便于测试替换实现。
	CaptchaStore *captcha.Store
	CaptchaGate  *auth.CaptchaGate
	captchaOnce  sync.Once
	Logf         func(path, msg string)
	// BootstrapFile 是初始口令引导文件路径：账号改过口令后要把它的条目删掉。
	BootstrapFile string
	// perms 解析并缓存「角色 -> 权限点集合」。零值可用（内部按需初始化 map），
	// 因此直接构造 Handler 的测试代码不必关心它。
	perms permResolver
	// Mcp 是 MCP 接入面，由 NewMcpServer 在装配期注入（测试可为零值）。
	Mcp *mcp.Server
	// relay 是 AI 终端中转管理器：master 自持操作员凭证直连 pty/nc 节点的终端
	// 端点。零值可用（首次使用时惰性构造），因此直接构造 Handler 的测试代码
	// 不必关心它。
	relay     *termrelay.Manager
	relayOnce sync.Once
}

// captchas 返回登录验证码存储与失败计数闸门（惰性构造，零值可用）。
//
// 采用惰性构造而不是强制注入：既有测试里有大量直接 `&api.Handler{...}`
// 的装配，登录相关字段不该让它们全部退化/失败；生产装配在 NewHandler 里
// 已注入，两条路径都拿到同一份进程内状态。
func (h *Handler) captchas() (*captcha.Store, *auth.CaptchaGate) {
	h.captchaOnce.Do(func() {
		if h.CaptchaStore == nil {
			h.CaptchaStore = captcha.NewStore()
		}
		if h.CaptchaGate == nil {
			h.CaptchaGate = auth.NewCaptchaGate()
		}
	})
	return h.CaptchaStore, h.CaptchaGate
}

// termRelay 返回中转管理器（惰性构造）。
func (h *Handler) termRelay() *termrelay.Manager {
	h.relayOnce.Do(func() {
		if h.relay == nil {
			h.relay = termrelay.NewManager()
		}
	})
	return h.relay
}

// StartRelayJanitor 启动中转的空闲回收协程（装配期调用一次）。
func (h *Handler) StartRelayJanitor(stop <-chan struct{}) {
	h.termRelay().StartJanitor(stop)
}

// NewHandler 构造控制台 handler。
func NewHandler(cfg *config.Config, reg *registry.Registry, tokens *auth.TokenService,
	logf func(path, msg string)) *Handler {
	return &Handler{
		Cfg: cfg, Registry: reg, Tokens: tokens, Logf: logf,
		Throttle:     auth.NewLoginThrottle(),
		CaptchaStore: captcha.NewStore(),
		CaptchaGate:  auth.NewCaptchaGate(),
		perms:        *newPermResolver(),
	}
}

func (h *Handler) log(path, msg string) {
	if h.Logf != nil {
		h.Logf(path, msg)
	}
}

// currentUser 取当前操作员用户名。
func (h *Handler) currentUser(c *gin.Context) string {
	if v, ok := c.Get("username"); ok {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return "未知用户"
}

// currentRole 取当前操作员在令牌里的角色名。
//
// 令牌里的角色名是签发时的快照，只用于展示（如顶栏的角色显示），不是权限判定的
// 依据：权限一律按操作员当前的角色记录实时解析（见 perm.go）。
func (h *Handler) currentRole(c *gin.Context) string {
	if v, ok := c.Get("role"); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// rpcTimeout 返回 master 调用 worker 的超时时长。
//
// 取自 master 配置 master.rpc_timeout_seconds（缺省 config.DefaultRPCTimeoutSeconds）。
// 配置为空时（测试装配）回落缺省值。
func (h *Handler) rpcTimeout() time.Duration {
	if h.Cfg == nil {
		return time.Duration(config.DefaultRPCTimeoutSeconds) * time.Second
	}
	return h.Cfg.RPCTimeout()
}

// callHost 定位主机所在 http_bind_worker 并按需拨号调用（master→worker，用完即关）。
//
// 节点以 NOT_FOUND 应答表示「这台主机不归我管」：归属映射可能已经失效（主机
// 换过归属节点、或节点侧已把它移除）。此时重新解析一次归属——**只有解析出另一台
// 节点**才说明映射被证伪（主机搬走了），改投那台重试；解析不出别的节点说明主机
// 确实不存在，保留原映射并如实回报 NOT_FOUND。
func (h *Handler) callHost(ctx context.Context, hostID string, fn func(pb.ListenerWorkerServiceClient) error) error {
	name, err := h.Registry.Locate(ctx, hostID)
	if err != nil {
		return err
	}
	err = h.Registry.CallListener(ctx, name, fn)
	if grpcstatus.Code(err) != codes.NotFound {
		return err
	}
	h.Registry.ForgetHost(hostID)
	other, locateErr := h.Registry.Locate(ctx, hostID)
	if locateErr != nil || other == name {
		// 主机确实不在任何节点上：恢复原映射（它仍是最可能的归属），
		// 并把节点给出的 NOT_FOUND 如实回给调用方。
		h.Registry.RememberHost(hostID, name)
		return err
	}
	return h.Registry.CallListener(ctx, other, fn)
}

// callHostOptional 与 callHost 相同，但把节点的 UNIMPLEMENTED 视为「不支持该
// 可选能力」：调用方按业务错误处理，master 不把它记成节点离线。
func (h *Handler) callHostOptional(ctx context.Context, hostID string, fn func(pb.ListenerWorkerServiceClient) error) error {
	name, err := h.Registry.Locate(ctx, hostID)
	if err != nil {
		return err
	}
	err = h.Registry.CallListenerOptional(ctx, name, fn)
	if grpcstatus.Code(err) != codes.NotFound {
		return err
	}
	h.Registry.ForgetHost(hostID)
	other, locateErr := h.Registry.Locate(ctx, hostID)
	if locateErr != nil || other == name {
		h.Registry.RememberHost(hostID, name)
		return err
	}
	return h.Registry.CallListenerOptional(ctx, other, fn)
}

// sendTaskEx 把任务中转给主机所在 worker：定位归属 -> SendCommand。
// operator 写入 worker 侧任务日志，便于审计到具体操作人。
//
// 第三个返回值是本次任务的稳定标识（任务日志 UUID）：新 worker 经 Ack.task_id 回传，
// 旧 worker 不填该字段时为空，调用方按任务日志降级查询。
func (h *Handler) sendTaskEx(hostID, taskType, content, operator string) (bool, string, string) {
	if hostID == "" || taskType == "" {
		return false, "参数错误！", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.callHost(ctx, hostID, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		ack, err = client.SendCommand(ctx, &pb.SendCommandReq{
			HostId: hostID, Type: taskType, Content: content, Operator: operator,
		})
		return err
	})
	if err != nil {
		log.Println("命令中转失败：", err)
		return false, "主机所在节点不可用", ""
	}
	if !ack.Ok {
		return false, ack.Message, ""
	}
	if err := model.RecordTaskStat(time.Now().Format("2006-01-02")); err != nil {
		log.Println("记录任务统计失败：", err)
	}
	return true, "下达任务成功！请耐心等待任务执行！", ack.TaskId
}

// sendTask 保留旧签名：只返回成功与否与提示文案。
func (h *Handler) sendTask(hostID, taskType, content, operator string) (bool, string) {
	ok, msg, _ := h.sendTaskEx(hostID, taskType, content, operator)
	return ok, msg
}

// task 是各命令类 handler 的公共收尾：中转任务并按结果写响应。
// 响应附带本次任务的稳定标识 task_id（旧 worker 为空时省略该字段）。
func (h *Handler) task(c *gin.Context, hostID, taskType, content string) {
	ok, msg, taskID := h.sendTaskEx(hostID, taskType, content, h.currentUser(c))
	if !ok {
		failJSON(c, 400, msg)
		return
	}
	if taskID == "" {
		okJSON(c, msg)
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": msg, "task_id": taskID})
}

// taskQuery 是任务结果查询的过滤条件（空值表示不限）。
type taskQuery struct {
	TaskID string // 精确任务标识（任务日志 UUID）
	Type   string // 任务类型码，如 0xA1
}

// filterTaskResults 在 master 侧按条件过滤任务结果。
//
// worker 侧过滤只是减少传输的优化，master 必须再过滤一次：旧 worker 忽略新字段
// 时会回全量结果，不能把别的任务混进精确查询。
func filterTaskResults(results []*pb.TaskResult, q taskQuery) []*pb.TaskResult {
	out := make([]*pb.TaskResult, 0, len(results))
	for _, r := range results {
		if r == nil {
			continue
		}
		if q.TaskID != "" && r.Id != q.TaskID {
			continue
		}
		if q.Type != "" && r.Type != q.Type {
			continue
		}
		out = append(out, r)
	}
	return out
}

// okJSON 是成功响应（与旧版一致）。
func okJSON(c *gin.Context, message string) {
	c.JSON(200, gin.H{"code": 200, "message": message})
}

// failJSON 是业务失败响应。
func failJSON(c *gin.Context, code int, message string) {
	c.JSON(200, gin.H{"code": code, "message": message})
}
