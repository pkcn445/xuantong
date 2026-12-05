// Package node 是五类 worker SDK 的共享脚手架：本地配置、接入密钥、
// gRPC 服务端装配、启动横幅与退出处理。
//
// 只服务于 sdk/ 内部：五个类型包各自调用这里的原语，把「节点类型 → 业务接口
// → gRPC 服务端」的类型专属部分留在各自的包里。第三方使用者不直接依赖本包。
//
// 底层能力全部复用 workersdk 与 rpc 两个底座包——本包不重写配置读写、密钥管理、
// 单令牌校验，只是把它们按 SDK 的使用方式串起来。
package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"xuantong/sdk/conformance"
	"xuantong/sdk/sysinfo"
	"xuantong/sdk/workersdk"
)

// Base 是 SDK 节点的本地配置骨架（各类型包在此基础上追加自己的字段）。
//
// 字段语义与内置 worker 的配置保持一致，便于运维对照：
//   - Name：节点名，master 台账按 (kind, name) 幂等更新；
//   - RPCListen：gRPC 监听地址（master 按需拨号的目标）；
//   - RPCAddr：对外可达地址，跨机部署时填真实 IP；
//   - PublicAddr：节点对浏览器/被控端可见的地址（进 meta_json）。
//
// 类型专属字段（路由路径、监听端口集合、转发区间等）由各类型包自行追加。
type Base struct {
	Name       string `json:"name"`
	RPCListen  string `json:"rpc_listen"`
	RPCAddr    string `json:"rpc_addr"`
	PublicAddr string `json:"public_addr"`
	Keys       Keys   `json:"keys"`
}

// Keys 是节点的密钥配置。
type Keys struct {
	// AccessKey 是本节点的接入密钥（master 调用时携带）。
	//
	// 缺省由 key.txt 生成；key.txt 是唯一事实来源，配置里的记录只在首启时作为种子。
	AccessKey string `json:"access_key"`
}

// Load 读取（或首次生成）节点本地配置。
//
// 复用 workersdk.LoadConfig：文件不存在时按 applyDefaults 生成并回写（0600，含密钥）。
// applyDefaults 负责补齐缺省项并校验，各类型包提供自己的实现。
//
// 配置路径的父目录不存在时自动创建——首次运行时目录往往还不存在。
func Load(path string, cfg any, applyDefaults func() error) (created bool, err error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return false, fmt.Errorf("创建配置目录 %s 失败：%w", dir, err)
		}
	}
	return workersdk.LoadConfig(path, cfg, applyDefaults)
}

// Save 把配置写回磁盘（0600：含密钥）。
func Save(path string, cfg any) error {
	return workersdk.SaveConfig(path, cfg)
}

// EnsureAccessKey 确保接入密钥文件存在并返回密钥。
//
// key.txt 与配置文件同目录，文件内容是唯一事实来源：文件缺失时按配置里的
// access_key 生成（配置也为空则随机生成 16 位），文件与配置不一致时以文件为准。
// created 为 true 表示本次新生成了密钥。
func EnsureAccessKey(configPath string, configured string) (accessKey string, created bool, err error) {
	return workersdk.EnsureAccessKey(workersdk.KeyPath(configPath), configured)
}

// RegenAccessKey 重新生成接入密钥并覆写 key.txt。
//
// 旋转后旧密钥立即失效：需重启本节点，并在 master 前端用新密钥重新添加该节点。
func RegenAccessKey(configPath string) (string, error) {
	return workersdk.RegenAccessKey(workersdk.KeyPath(configPath))
}

// ServerOpts 是 gRPC 服务端的装配参数。
type ServerOpts struct {
	// AccessKey 是本节点的接入密钥（master 调用时携带）。
	AccessKey string
}

// NewServer 装配 worker 的 gRPC 服务端：明文传输 + 单令牌校验。
//
// 服务端只认本节点的接入密钥；令牌为空时拒绝全部调用（fail-closed）。
func NewServer(opts ServerOpts) *grpc.Server {
	return workersdk.NewWorkerRPCServer(opts.AccessKey)
}

// VerifyContract 校验已注册服务的固定 RPC 方法集。
//
// 在 RegisterXxxServer 之后、开始监听之前调用：SDK 注册的方法集必须与
// proto 契约逐项一致（名称、流式方向、数量）。不一致直接返回错误，节点
// 不得以不合规的方法集上线——这能挡住 SDK 升级漏注册、手工改注册之类的
// 回归；问题在启动期暴露，而不是等 master 调用时变成"节点离线"。
func VerifyContract(srv *grpc.Server, service string) error {
	if err := conformance.CheckServerService(srv, service); err != nil {
		return fmt.Errorf("固定 RPC 契约自检失败（%s）：%w", service, err)
	}
	return nil
}

// gracefulStopTimeout 是优雅停止的等待上限。
//
// gRPC 的 GracefulStop 会等所有在途调用结束，**包括流式调用**——一个挂住的
// 流（如经 GetObject 拉大对象）会让节点永远关不掉。超过此时限即强制
// Stop：宁可让在途调用异常终止，也不能让进程收不到退出信号。
//
// 声明为变量而非常量，便于单测把它调小。
var gracefulStopTimeout = 10 * time.Second

// Serve 在监听器上启动 gRPC 服务，直到 ctx 取消或收到退出信号。
//
// 收到退出信号后优雅停止（等待在途调用结束，最多等 gracefulStopTimeout），
// ctx 取消同样触发。
func Serve(ctx context.Context, srv *grpc.Server, lis net.Listener) error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(lis) }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	case <-sigCh:
	}
	stopGracefully(srv)
	return nil
}

// stopGracefully 限时优雅停止：先等在途调用结束，超时后强制停止。
//
// 超时分支只调 Stop 不等 GracefulStop 收尾：gRPC 的 Stop 会关闭全部连接与
// 传输（不等待 handler 返回），而 GracefulStop 会等所有 handler 结束——
// 一个不理会 ctx 的 handler 会让它永远不返回。gRPC 源码明确把「并发调 Stop
// 以中止超时的 GracefulStop」列为推荐做法。
func stopGracefully(srv *grpc.Server) {
	done := make(chan struct{})
	go func() {
		srv.GracefulStop()
		close(done)
	}()
	timer := time.NewTimer(gracefulStopTimeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		srv.Stop()
	}
}

// Banner 是节点启动时打印的信息。
type Banner struct {
	// Kind 是节点类型标识（http/pty/file/nc/proxy）。
	Kind string
	// Name 是节点名。
	Name string
	// RPCListen 是 gRPC 监听地址。
	RPCListen string
	// AccessKey 是 16 位接入密钥——操作员在 master 前端添加节点时需要它。
	AccessKey string
	// Extra 是类型专属的补充信息（如终端端点地址、监听端口）。
	Extra []string
}

// Print 打印启动横幅。
//
// 措辞与内置 worker 保持一致：操作员照着这段提示就能在 master 前端把节点加进来。
func (b Banner) Print() {
	log.Printf("%s 节点 %s 已启动（gRPC %s）", b.Kind, b.Name, b.RPCListen)
	for _, line := range b.Extra {
		log.Print(line)
	}
	log.Printf("16 位接入密钥：%s", b.AccessKey)
	log.Printf("请在 master 前端“节点管理”添加节点：IP 填本机可达地址，端口填 %s，密钥填上面的 16 位串",
		Port(b.RPCListen))
}

// Port 从监听地址中取出端口，供「前端添加节点」提示使用。
func Port(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil {
		return port
	}
	return listen
}

// DetailJSON 返回节点上报的平台资源摘要（进 WorkerStatus.detail_json）。
func DetailJSON() string {
	return sysinfo.DetailJSON()
}

// CapabilityGate 声明一组依赖某个可选能力实现的操作。
//
// SDK 组装自述清单时用它把「内置清单里有、但使用者的实现并不支持」的操作
// 裁掉：清单必须来自**实际实现的方法集**，否则 master 会把工具暴露给一个
// 调用必回 UNIMPLEMENTED 的节点（工具可见但用不了，还会把节点误标离线）。
type CapabilityGate struct {
	// Capability 是人读的能力名，用于启动期报错。
	Capability string
	// Implemented 表示使用者是否实现了对应的可选接口。
	Implemented bool
	// Ops 是该能力对应的操作 id 集合。
	Ops []string
}

// CapabilityJSON 组装节点上报的能力清单：按实际实现裁剪后的内置清单 ⊕ 使用者追加项。
//
// base 是该类型的内置清单，extra 是使用者追加的操作声明（可为 nil），
// gates 描述「哪些内置操作依赖使用者的可选接口实现」。
//
// 未实现的可选能力对应的内置操作会被裁掉（例如文件节点未实现
// CurlUploadGranter 时不声明 file.curlkey.*）；使用者在 extra 里显式声明
// 这些操作则直接报错——声明与实现不一致必须挡在节点上线之前。
//
// 合并后必须通过 workersdk.ValidateCapabilityManifest 校验——不合规的清单
// 会被 master 侧静默丢弃并回落内置清单，SDK 在启动期就报错更早暴露问题。
//
// 返回的清单中 Worker.Kind 与 Worker.Spec 取自 base（类型包的固定标识），
// 使用者的追加项只贡献 operations。
//
// 追加项不得与保留的内置清单用同一个操作 id：合并时**内置清单优先**
// （master 侧组装工具目录时同样以节点自述为准），冲突项会被丢弃。
// 那意味着使用者的声明形同虚设——这里直接报错，让问题在启动期暴露。
func CapabilityJSON(base *workersdk.CapabilityManifest, extra *workersdk.CapabilityManifest, gates []CapabilityGate) (string, error) {
	if base == nil {
		return "", errors.New("内置能力清单为空")
	}
	base = filterCapabilityGates(base, gates)
	if err := checkCapabilityGates(extra, gates); err != nil {
		return "", err
	}
	if err := checkCapabilityCollision(base, extra); err != nil {
		return "", err
	}
	merged := workersdk.MergeCapability(base, extra)
	if err := workersdk.ValidateCapabilityManifest(merged); err != nil {
		return "", fmt.Errorf("能力清单不合法：%w", err)
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return "", fmt.Errorf("能力清单序列化失败：%w", err)
	}
	return string(raw), nil
}

// CapabilityJSONOwn 组装节点上报的能力清单：**整体采用**语义。
//
// 与 CapabilityJSON（按实现裁剪后的内置清单 ⊕ 追加项的并集）不同，这里的
// provided 就是节点上报的完整清单——不与任何内置清单合并。协议可插拔的节点
// 需要这种语义：内置监听器清单含注入、进程克隆等操作，不同协议的后门未必支持，
// 并集会把节点实际不支持的操作补回声明里，让工具目录暴露不可用的能力。
//
// provided 为 nil 时取 base（基础清单）作为完整清单，并把它的类别标识与规范
// 标识改写为节点的身份——基础清单描述的是标准业务操作集合，与协议无关。
// 基础清单同样先按 gates 裁剪：使用者的实现不支持的依赖可选接口的操作
// 不会被自述；provided 里显式声明这类操作则报错。
//
// 校验：类别标识须为 kind、规范标识须等于 spec（两者都取自节点的固定身份），
// 且清单须通过 xt-caps/v1 约束——不合规的清单会被 master 静默丢弃并回落内置
// 清单，在启动期报错更早暴露问题。
func CapabilityJSONOwn(base *workersdk.CapabilityManifest, provided *workersdk.CapabilityManifest, kind, spec string, gates []CapabilityGate) (string, error) {
	m := provided
	if err := checkCapabilityGates(m, gates); err != nil {
		return "", err
	}
	if m == nil {
		if base == nil {
			return "", errors.New("能力清单为空")
		}
		own := *filterCapabilityGates(base, gates)
		own.Worker = workersdk.CapabilityWorker{Kind: kind, Spec: spec}
		m = &own
	}
	if m == nil {
		return "", errors.New("能力清单为空")
	}
	if m.Worker.Kind != kind {
		return "", fmt.Errorf("能力清单自述的节点类别 %q 与本节点类别 %q 不一致", m.Worker.Kind, kind)
	}
	if m.Worker.Spec != spec {
		return "", fmt.Errorf("能力清单自述的规范标识 %q 与本节点协议标识 %q 不一致", m.Worker.Spec, spec)
	}
	if err := workersdk.ValidateCapabilityManifest(m); err != nil {
		return "", fmt.Errorf("能力清单不合法：%w", err)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("能力清单序列化失败：%w", err)
	}
	return string(raw), nil
}

// filterCapabilityGates 返回按已实现能力裁剪后的清单副本；base 不被修改。
//
// 未实现的能力对应的操作整条剔除——这是「清单来自实际实现的方法集」的落点。
func filterCapabilityGates(base *workersdk.CapabilityManifest, gates []CapabilityGate) *workersdk.CapabilityManifest {
	if base == nil || len(gates) == 0 {
		return base
	}
	omitted := make(map[string]struct{})
	for _, g := range gates {
		if g.Implemented {
			continue
		}
		for _, id := range g.Ops {
			omitted[id] = struct{}{}
		}
	}
	if len(omitted) == 0 {
		return base
	}
	out := *base
	out.Operations = make([]workersdk.CapabilityOperation, 0, len(base.Operations))
	for _, op := range base.Operations {
		if _, skip := omitted[op.ID]; skip {
			continue
		}
		out.Operations = append(out.Operations, op)
	}
	return &out
}

// checkCapabilityGates 检出「未实现可选能力却显式声明了对应操作」的清单项。
//
// 未实现的能力对应的内置操作会被 filterCapabilityGates 裁掉；如果使用者又在
// 追加项（或整体自述清单）里把它们加回来，等于绕过裁剪重新制造「工具可见但
// 调用必回 UNIMPLEMENTED」的故障，这里直接拒绝启动。
func checkCapabilityGates(m *workersdk.CapabilityManifest, gates []CapabilityGate) error {
	if m == nil || len(gates) == 0 {
		return nil
	}
	claimed := make(map[string]struct{}, len(m.Operations))
	for _, op := range m.Operations {
		claimed[op.ID] = struct{}{}
	}
	for _, g := range gates {
		if g.Implemented {
			continue
		}
		for _, id := range g.Ops {
			if _, ok := claimed[id]; ok {
				return fmt.Errorf("能力清单声明了操作 %q，但节点未实现对应能力（%s）——"+
					"该操作会被 master 暴露给一个调用必回 UNIMPLEMENTED 的节点；"+
					"请实现该可选接口，或从清单里去掉这个操作", id, g.Capability)
			}
		}
	}
	return nil
}

// checkCapabilityCollision 检出追加项与内置清单同 id 的操作。
//
// 同 id 时内置清单优先（workersdk.MergeCapability 的既定语义，master 侧
// 组装工具目录时也是同一规则），追加项会被整条丢弃。允许它静默通过等于
// 让使用者的声明悄悄失效，因此这里显式拒绝。
func checkCapabilityCollision(base, extra *workersdk.CapabilityManifest) error {
	if extra == nil {
		return nil
	}
	builtin := make(map[string]struct{}, len(base.Operations))
	for _, op := range base.Operations {
		builtin[op.ID] = struct{}{}
	}
	for _, op := range extra.Operations {
		if _, dup := builtin[op.ID]; dup {
			return fmt.Errorf("追加的能力操作 %q 与内置清单的同 id 操作冲突："+
				"合并时内置清单优先，追加项会被丢弃；请换一个操作 id", op.ID)
		}
	}
	return nil
}

// CheckFeatures 校验行为特征声明与可选能力接口的实现是否一致。
//
// features 是使用者在 Options 里声明的行为特征；bindings 是「特征 → 是否实现」
// 的对应关系。两个方向都要查：
//   - 声明了特征却没实现对应能力 → master 侧会按未实现处理（fail-closed），
//     表现为「节点声明了却用不了」，属于实现者与声明不一致；
//   - 实现了能力却没声明特征 → master 侧不展示对应入口，能力被白白浪费。
//
// 任何不一致都让启动失败，把问题挡在节点上线之前。
func CheckFeatures(features []string, bindings []FeatureBinding) error {
	declared := make(map[string]bool, len(features))
	for _, f := range features {
		declared[f] = true
	}
	for _, b := range bindings {
		want := declared[b.Feature]
		switch {
		case want && !b.Implemented:
			return fmt.Errorf("声明了行为特征 %q 但未实现对应能力（%s）", b.Feature, b.Capability)
		case !want && b.Implemented:
			return fmt.Errorf("实现了能力 %s 但未声明行为特征 %q", b.Capability, b.Feature)
		}
	}
	return nil
}

// FeatureBinding 描述一个行为特征与它对应的能力实现的关系。
type FeatureBinding struct {
	// Feature 是行为特征标识（如 workersdk.FeatureBuilderV1）。
	Feature string
	// Capability 是能力的人读名称，用于报错信息。
	Capability string
	// Implemented 表示使用者的实现是否具备该能力。
	Implemented bool
}

// ConfigPath 在配置路径缺省时给出按类型命名的缺省文件名。
func ConfigPath(dir, kind string) string {
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, kind+"_sdk.json")
}
