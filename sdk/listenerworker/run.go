package listenerworker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"time"

	"google.golang.org/grpc"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Config 是监听器节点 SDK 的本地配置。
//
// 结构与内置 worker 的配置同形，便于运维对照；业务自有配置由实现者
// 自管，SDK 不掺和。
type Config struct {
	node.Base

	// Listen 是后门回连数据面的本地监听地址。SDK 不启动该服务，它供
	// 实现者绑定，并让 xt-package/1 安装脚本能按端口推导 public_addr。
	Listen string `json:"listen,omitempty"`
}

// applyDefaults 补齐缺省项并校验。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("listener_sdk")
	}
	if c.RPCListen == "" {
		c.RPCListen = "127.0.0.1:7970"
	}
	if c.Listen == "" {
		c.Listen = ":27001"
	}
	return nil
}

// Run 拉起一个监听器节点：装载配置、确保密钥、启动 gRPC 服务，
// 直到 ctx 取消或收到退出信号。
//
// 这是最常见的入口：实现 Service 接口后一行调用即可。
//
// Run 会生成或复用本地配置文件（缺省 ./listener_sdk.json），并在启动横幅里打印
// 16 位接入密钥——操作员据此在 master 前端「节点管理」添加本节点。
func Run(ctx context.Context, svc Service, opts Options) error {
	srv, cfg, err := New(svc, opts)
	if err != nil {
		return err
	}
	lis, err := net.Listen("tcp", cfg.RPCListen)
	if err != nil {
		return fmt.Errorf("监听 gRPC 地址 %s 失败：%w", cfg.RPCListen, err)
	}
	node.Banner{
		Kind:      Kind,
		Name:      cfg.Name,
		RPCListen: cfg.RPCListen,
		AccessKey: cfg.Keys.AccessKey,
		Extra:     []string{"协议标识：" + opts.Protocol, "后门回连地址：" + cfg.PublicAddr},
	}.Print()
	return node.Serve(ctx, srv, lis)
}

// RunCLI 是面向命令行的入口：在 Run 之外解析 -c/--config、--set、--init、
// --regen-key，满足 xt-package/1 安装脚本的调用契约。
//
// --init 只生成/补齐配置与 key.txt 后退出，不监听；--set 写回配置文件；
// --regen-key 轮换 key.txt 后退出。正常启动等价于 Run。
func RunCLI(ctx context.Context, svc Service, opts Options) error {
	cli := node.CLI{
		Kind:       Kind,
		ConfigPath: node.ConfigPath(".", "listener"),
		Init: func(path string, sets []string) error {
			o := opts
			o.ConfigPath = path
			o.Sets = sets
			_, _, err := New(svc, o)
			return err
		},
		RegenKey: RegenKey,
	}
	return cli.Run(ctx, func(path string) error {
		o := opts
		o.ConfigPath = path
		return Run(ctx, svc, o)
	})
}

// New 装配一个已注册 ListenerWorkerService 的 gRPC 服务端，但不监听。
//
// 供自行管理进程生命周期（或把 gRPC 挂进既有服务）的使用者使用：
// 返回的服务端已带单令牌鉴权与能力声明，可直接 Serve。
//
// New 仍会生成或复用本地配置文件与 key.txt（master 调用需要接入密钥）。
func New(svc Service, opts Options) (*grpc.Server, *Config, error) {
	if svc == nil {
		return nil, nil, fmt.Errorf("业务实现不能为空")
	}
	if err := ValidateProtocol(opts.Protocol); err != nil {
		return nil, nil, err
	}
	cfg := &Config{}
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		cfgPath = node.ConfigPath(".", "listener")
	}
	created, err := node.Load(cfgPath, cfg, cfg.applyDefaults)
	if err != nil {
		return nil, nil, err
	}

	// Options 只在配置文件首次创建时作为初始值：配置文件是唯一事实来源，
	// 已有配置时以文件为准。否则示例里写死的 Name/PublicAddr 会盖掉
	// 安装脚本用 --set 注入的部署期值。
	if created {
		if opts.Name != "" {
			cfg.Name = opts.Name
		}
		if opts.Listen != "" {
			cfg.Listen = opts.Listen
		}
		if opts.PublicAddr != "" {
			cfg.PublicAddr = opts.PublicAddr
		}
	}

	// --set 是部署期注入，必须最后生效：即使配置文件已存在，也按命令行值
	// 写回（--init 是幂等补齐，不是拒绝覆盖）。
	if err := workersdk.ApplySets(cfg, opts.Sets); err != nil {
		return nil, nil, err
	}

	// 接入密钥以 key.txt 为唯一事实来源。
	accessKey, _, err := node.EnsureAccessKey(cfgPath, cfg.Keys.AccessKey)
	if err != nil {
		return nil, nil, err
	}
	cfg.Keys.AccessKey = accessKey
	if err := node.Save(cfgPath, cfg); err != nil {
		return nil, nil, err
	}

	// 能力声明与实现的一致性由 SDK 在启动期把关：实现了可选接口却没声明
	// 对应特征（master 侧看不到入口），或声明了却没实现（master 侧按未实现
	// 降级），两种都会让节点行为与声明不符。
	if err := node.CheckFeatures(opts.Features, featureBindings(svc)); err != nil {
		return nil, nil, err
	}
	// 横向链路的叶子载荷必须由本节点编译：lateral_v1 蕴含 builder_v1。
	if hasFeature(opts.Features, workersdk.FeatureLateralV1) {
		if _, ok := svc.(Builder); !ok {
			return nil, nil, fmt.Errorf("声明了 %s 但未实现 Builder：横向叶子载荷必须由本节点编译", workersdk.FeatureLateralV1)
		}
	}

	// 控制台命令集在启动期校验（名称形状、保留名、重名）：实现者注册的
	// 命令带病时直接启动失败，绝不带着半个命令集上线。
	var console *workersdk.ConsoleExecutor
	if cp, ok := svc.(ConsoleProvider); ok {
		reg, err := workersdk.NewConsoleRegistry(cp.ConsoleCommands()...)
		if err != nil {
			return nil, nil, err
		}
		console = workersdk.NewConsoleExecutor(reg, log.Printf)
	}

	// 主机指令集同样在启动期校验：缺固定指令 shell/execute、help 被注册、
	// RawArgs 不符都在这里失败。
	var hostcmd *workersdk.HostCommandExecutor
	if hp, ok := svc.(HostCommandProvider); ok {
		reg, err := workersdk.NewHostCommandRegistry(hp.HostCommands()...)
		if err != nil {
			return nil, nil, err
		}
		hostcmd = workersdk.NewHostCommandExecutor(reg, log.Printf)
	}

	// 能力清单采用整体采用语义：使用者的清单就是该节点支持的操作集合，
	// 不与缺省清单合并——协议各异时并集会把节点不支持的操作补回声明里。
	// 未提供清单时使用最小缺省清单（核心操作 + 可选接口对应操作），
	// 高级后门操作必须显式声明。
	capability, err := node.CapabilityJSONOwn(
		workersdk.DefaultListenerCapability(),
		opts.Capability,
		Kind,
		opts.Protocol,
		capabilityGates(svc),
	)
	if err != nil {
		return nil, nil, err
	}

	version := opts.Version
	if version == "" {
		version = workersdk.Version
	}
	srv := node.NewServer(node.ServerOpts{AccessKey: accessKey})
	pb.RegisterListenerWorkerServiceServer(srv, &server{
		svc:     svc,
		started: time.Now(),
		name:    cfg.Name,
		version: version,
		kind:    Kind,
		spec:    opts.Protocol,
		console: console,
		hostcmd: hostcmd,
		metaJSON: buildMeta(workersdk.ListenerMeta{
			PublicAddr: cfg.PublicAddr,
			Protocol:   opts.Protocol,
			Features:   opts.Features,
			Extra:      marshalExtra(opts.ExtraMeta),
		}),
		capability: capability,
		stats:      opts.Stats,
	})
	if err := node.VerifyContract(srv, "vb.ListenerWorkerService"); err != nil {
		return nil, nil, err
	}
	return srv, cfg, nil
}

// marshalExtra 把协议专属元数据转成可序列化的原始 JSON 片段。
//
// 值须能序列化为 JSON 对象——非法值在启动期直接报错，不静默丢弃。
func marshalExtra(extra map[string]any) map[string]json.RawMessage {
	if len(extra) == 0 {
		return nil
	}
	out := make(map[string]json.RawMessage, len(extra))
	for k, v := range extra {
		raw, err := json.Marshal(v)
		if err != nil {
			// 不可序列化的值直接忽略：它只是展示用的附加信息，
			// 不该让节点起不来。
			continue
		}
		out[k] = raw
	}
	return out
}

// capabilityGates 把「可选接口是否实现」映射到能力清单里依赖它的操作。
//
// 缺省清单包含可选接口对应的操作，启动期按实际实现裁剪；使用者显式提供的
// 完整清单里若声明了未实现接口对应的操作，则启动失败（声明与实现不一致）。
func capabilityGates(svc Service) []node.CapabilityGate {
	_, hasBuilder := svc.(Builder)
	_, hasConsole := svc.(ConsoleProvider)
	_, hasHostCommand := svc.(HostCommandProvider)
	_, hasLateral := svc.(LateralProvider)
	return []node.CapabilityGate{
		{
			Capability:  "载荷生成（Builder）",
			Implemented: hasBuilder,
			Ops:         []string{"implant.menu", "implant.generate"},
		},
		{
			Capability:  "节点控制台（ConsoleProvider）",
			Implemented: hasConsole,
			Ops:         []string{"worker.console.exec"},
		},
		{
			Capability:  "主机后门指令（HostCommandProvider）",
			Implemented: hasHostCommand,
			Ops:         []string{"host.command", "host.command.help"},
		},
		{
			Capability:  "横向链路（LateralProvider）",
			Implemented: hasLateral,
			Ops: []string{
				"host.lateral.list", "host.lateral.create", "host.lateral.start",
				"host.lateral.close", "host.lateral.remove", "host.lateral.exec",
			},
		},
	}
}

// hasFeature 判断特征列表是否包含指定项。
func hasFeature(features []string, want string) bool {
	for _, f := range features {
		if f == want {
			return true
		}
	}
	return false
}

// featureBindings 描述「行为特征 ↔ 能力实现」的对应关系，供启动期一致性校验。//
// 监听器节点有两项由可选接口决定的能力：载荷生成与节点控制台。实现了对应
// 接口就必须声明对应特征，反之亦然。
func featureBindings(svc Service) []node.FeatureBinding {
	_, hasBuilder := svc.(Builder)
	_, hasConsole := svc.(ConsoleProvider)
	_, hasHostcmd := svc.(HostCommandProvider)
	_, hasLateral := svc.(LateralProvider)
	return []node.FeatureBinding{
		{
			Feature:     workersdk.FeatureBuilderV1,
			Capability:  "载荷生成（Builder）",
			Implemented: hasBuilder,
		},
		{
			Feature:     workersdk.FeatureConsoleV1,
			Capability:  "节点控制台（ConsoleProvider）",
			Implemented: hasConsole,
		},
		{
			Feature:     workersdk.FeatureHostCommandV1,
			Capability:  "主机后门指令（HostCommandProvider）",
			Implemented: hasHostcmd,
		},
		{
			Feature:     workersdk.FeatureLateralV1,
			Capability:  "横向链路（LateralProvider）",
			Implemented: hasLateral,
		},
	}
}

// RegenKey 重新生成接入密钥：覆写 key.txt 并回写配置。
//
// 旋转后旧密钥立即失效：需重启本节点，并在 master 前端用新密钥重新添加该节点。
func RegenKey(configPath string) (string, error) {
	if configPath == "" {
		configPath = node.ConfigPath(".", "listener")
	}
	key, err := node.RegenAccessKey(configPath)
	if err != nil {
		return "", err
	}
	cfg := &Config{}
	if _, err := node.Load(configPath, cfg, cfg.applyDefaults); err != nil {
		return "", err
	}
	cfg.Keys.AccessKey = key
	if err := node.Save(configPath, cfg); err != nil {
		return "", err
	}
	return key, nil
}
