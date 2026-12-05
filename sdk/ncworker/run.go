package ncworker

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"google.golang.org/grpc"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/routes"
	"xuantong/sdk/workersdk"
)

// Config 是 nc 节点 SDK 的本地配置。
//
// 结构与内置 nc_worker 的配置同形，便于运维对照；业务自有配置由实现者自管，
// SDK 不掺和。
type Config struct {
	node.Base

	// Listen 是操作员数据面的本地监听地址。SDK 不启动该 WebSocket 服务，
	// 它供实现者绑定，并让安装脚本能按端口推导 public_addr。
	Listen string `json:"listen,omitempty"`

	// RoutePath 是终端端点的随机路由路径，重启复用。
	RoutePath string `json:"route_path,omitempty"`

	// ShellPorts 是裸 TCP 反弹监听端口集合。
	ShellPorts []int `json:"shell_ports"`
}

// applyDefaults 补齐缺省项并校验。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("nc_sdk")
	}
	if c.RPCListen == "" {
		c.RPCListen = "127.0.0.1:7940"
	}
	if c.Listen == "" {
		c.Listen = ":27005"
	}
	if len(c.ShellPorts) == 0 {
		c.ShellPorts = []int{4444}
	}
	for _, p := range c.ShellPorts {
		if p <= 0 || p > 65535 {
			return fmt.Errorf("反弹监听端口非法：%d", p)
		}
	}
	// 终端端点只挂一条随机路由：重启必须复用同一路径。
	if c.RoutePath == "" {
		c.RoutePath = routes.Generate(routes.RandomPrefix(), 1)[0]
	} else if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("终端端点路径必须以 / 开头：%s", c.RoutePath)
	}
	return nil
}

// Run 拉起一个 nc 节点：装载配置、确保密钥、启动 gRPC 服务，
// 直到 ctx 取消或收到退出信号。
//
// 这是最常见的入口：实现 Service 接口后一行调用即可。
//
// Run 会生成或复用本地配置文件（缺省 ./nc_sdk.json），并在启动横幅里打印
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
		Extra: []string{
			"操作员终端端点：ws://" + cfg.PublicAddr + cfg.RoutePath,
			fmt.Sprintf("反弹监听端口：%v", cfg.ShellPorts),
		},
	}.Print()
	return node.Serve(ctx, srv, lis)
}

// RunCLI 是面向命令行的入口：解析 -c/--config、--set、--init、--regen-key，
// 满足 xt-package/1 安装脚本的调用契约。
//
// --init 只生成/补齐配置与 key.txt 后退出，不监听；正常启动等价于 Run。
func RunCLI(ctx context.Context, svc Service, opts Options) error {
	cli := node.CLI{
		Kind:       Kind,
		ConfigPath: node.ConfigPath(".", "nc"),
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

// New 装配一个已注册 NcWorkerService 的 gRPC 服务端，但不监听。
//
// 供自行管理进程生命周期（或把 gRPC 挂进既有服务）的使用者使用：
// 返回的服务端已带单令牌鉴权与能力声明，可直接 Serve。
//
// New 仍会生成或复用本地配置文件与 key.txt（master 调用需要接入密钥）。
func New(svc Service, opts Options) (*grpc.Server, *Config, error) {
	if svc == nil {
		return nil, nil, fmt.Errorf("业务实现不能为空")
	}
	cfg := &Config{}
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		cfgPath = node.ConfigPath(".", "nc")
	}
	created, err := node.Load(cfgPath, cfg, cfg.applyDefaults)
	if err != nil {
		return nil, nil, err
	}

	// Options 只在配置文件首次创建时作为初始值；已有配置以文件为准。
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
		if opts.RoutePath != "" {
			cfg.RoutePath = opts.RoutePath
		}
		if len(opts.ShellPorts) > 0 {
			cfg.ShellPorts = opts.ShellPorts
		}
	}

	// --set 最后生效，保证部署期注入不被 Options 覆盖。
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

	// 能力声明与实现的一致性由 SDK 在启动期把关。
	if err := node.CheckFeatures(opts.Features, featureBindings()); err != nil {
		return nil, nil, err
	}

	// nc 节点没有影响能力清单的可选接口（SessionReleaser 不改变清单），
	// gates 为空；仍走统一的「按实际实现裁剪 + 追加」入口。
	capability, err := node.CapabilityJSON(
		workersdk.BuiltinCapability(workersdk.CapKindNc),
		opts.ExtraCapability,
		nil,
	)
	if err != nil {
		return nil, nil, err
	}

	version := opts.Version
	if version == "" {
		version = workersdk.Version
	}
	srv := node.NewServer(node.ServerOpts{AccessKey: accessKey})
	pb.RegisterNcWorkerServiceServer(srv, &server{
		svc:        svc,
		started:    time.Now(),
		name:       cfg.Name,
		version:    version,
		metaJSON:   buildMeta(cfg.PublicAddr, cfg.RoutePath, cfg.ShellPorts),
		capability: capability,
		stats:      opts.Stats,
	})
	if err := node.VerifyContract(srv, "vb.NcWorkerService"); err != nil {
		return nil, nil, err
	}
	return srv, cfg, nil
}

// featureBindings 描述「行为特征 ↔ 能力实现」的对应关系，供启动期一致性校验。
//
// nc 节点当前没有需要使用者声明的行为特征，绑定表为空。
func featureBindings() []node.FeatureBinding {
	return nil
}

// RegenKey 重新生成接入密钥：覆写 key.txt 并回写配置。
//
// 旋转后旧密钥立即失效：需重启本节点，并在 master 前端用新密钥重新添加该节点。
func RegenKey(configPath string) (string, error) {
	if configPath == "" {
		configPath = node.ConfigPath(".", "nc")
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
