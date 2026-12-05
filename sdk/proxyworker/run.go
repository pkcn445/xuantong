package proxyworker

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

// Config 是代理节点 SDK 的本地配置。
//
// 结构与内置 proxy_worker 的配置同形，便于运维对照；业务自有配置由实现者自管，
// SDK 不掺和。
type Config struct {
	node.Base

	// Listen 是控制/数据隧道的本地监听地址。SDK 不启动该 WebSocket 服务，
	// 它供实现者绑定，并让安装脚本能按端口推导 public_addr。
	Listen string `json:"listen,omitempty"`

	// RoutePath 是控制/数据隧道端点的随机路由路径，重启复用。
	RoutePath string `json:"route_path,omitempty"`

	// ForwardBind 是转发监听端口的绑定地址。
	ForwardBind string `json:"forward_bind"`
	// ForwardPublicHost 是操作员访问转发端口时使用的对外主机名。
	ForwardPublicHost string `json:"forward_public_host"`
	// PortMin 与 PortMax 是允许创建的监听端口区间。
	PortMin int `json:"port_min"`
	PortMax int `json:"port_max"`
}

// applyDefaults 补齐缺省项并校验。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("proxy_sdk")
	}
	if c.RPCListen == "" {
		c.RPCListen = "127.0.0.1:7950"
	}
	if c.Listen == "" {
		c.Listen = ":27006"
	}
	if c.ForwardBind == "" {
		c.ForwardBind = "0.0.0.0"
	}
	if c.PortMin <= 0 {
		c.PortMin = 30000
	}
	if c.PortMax <= 0 {
		c.PortMax = 30099
	}
	if c.PortMax < c.PortMin {
		return fmt.Errorf("转发端口区间非法：min=%d max=%d", c.PortMin, c.PortMax)
	}
	// 隧道端点只挂一条随机路由：重启必须复用同一路径。
	if c.RoutePath == "" {
		c.RoutePath = routes.Generate(routes.RandomPrefix(), 1)[0]
	} else if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("隧道端点路径必须以 / 开头：%s", c.RoutePath)
	}
	return nil
}

// Run 拉起一个代理节点：装载配置、确保密钥、启动 gRPC 服务，
// 直到 ctx 取消或收到退出信号。
//
// 这是最常见的入口：实现 Service 接口后一行调用即可。
//
// Run 会生成或复用本地配置文件（缺省 ./proxy_sdk.json），并在启动横幅里打印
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
			"控制隧道端点：ws://" + cfg.PublicAddr + cfg.RoutePath,
			fmt.Sprintf("转发监听：%s，端口区间 %d-%d", cfg.ForwardBind, cfg.PortMin, cfg.PortMax),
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
		ConfigPath: node.ConfigPath(".", "proxy"),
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

// New 装配一个已注册 ProxyWorkerService 的 gRPC 服务端，但不监听。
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
		cfgPath = node.ConfigPath(".", "proxy")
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
		if opts.ForwardBind != "" {
			cfg.ForwardBind = opts.ForwardBind
		}
		if opts.ForwardPublicHost != "" {
			cfg.ForwardPublicHost = opts.ForwardPublicHost
		}
		if opts.PortMin > 0 {
			cfg.PortMin = opts.PortMin
		}
		if opts.PortMax > 0 {
			cfg.PortMax = opts.PortMax
		}
	}

	// --set 最后生效，保证部署期注入不被 Options 覆盖。
	if err := workersdk.ApplySets(cfg, opts.Sets); err != nil {
		return nil, nil, err
	}
	if cfg.PortMax < cfg.PortMin {
		return nil, nil, fmt.Errorf("转发端口区间非法：min=%d max=%d", cfg.PortMin, cfg.PortMax)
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
	if err := node.CheckFeatures(opts.Features, featureBindings(svc)); err != nil {
		return nil, nil, err
	}

	// 代理节点能力清单按实际实现的可选接口裁剪：未实现的方法对应操作会被
	// 裁掉（master 据此对老节点 fail-closed），使用者可在 ExtraCapability 里
	// 追加自己的操作声明。
	capability, err := node.CapabilityJSON(
		workersdk.BuiltinCapability(workersdk.CapKindProxy),
		opts.ExtraCapability,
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
	pb.RegisterProxyWorkerServiceServer(srv, &server{
		svc:     svc,
		started: time.Now(),
		name:    cfg.Name,
		version: version,
		metaJSON: buildMeta(workersdk.ProxyMeta{
			PublicAddr:        cfg.PublicAddr,
			RoutePath:         cfg.RoutePath,
			ForwardBind:       cfg.ForwardBind,
			ForwardPublicHost: cfg.ForwardPublicHost,
			PortMin:           cfg.PortMin,
			PortMax:           cfg.PortMax,
			Features:          opts.Features,
		}),
		capability: capability,
		stats:      opts.Stats,
	})
	if err := node.VerifyContract(srv, "vb.ProxyWorkerService"); err != nil {
		return nil, nil, err
	}
	return srv, cfg, nil
}

// featureBindings 描述「行为特征 ↔ 能力实现」的对应关系，供启动期一致性校验。
//
// SOCKS5 动态目标是数据面能力（监听口实现不在 SDK 范围内），由使用者自行
// 声明 FeatureSocksV1，不做实现绑定；端口探测与互联通道由可选接口承载，
// 声明与实现必须一致。
func featureBindings(svc Service) []node.FeatureBinding {
	_, portProber := svc.(PortProber)
	_, upstream := svc.(UpstreamLinkProvider)
	return []node.FeatureBinding{
		{Feature: workersdk.FeaturePortProbeV1, Capability: "端口探测（PortProber）", Implemented: portProber},
		{Feature: workersdk.FeatureUpstreamV1, Capability: "代理互联通道（UpstreamLinkProvider）", Implemented: upstream},
	}
}

// capabilityGates 描述能力清单里哪些操作依赖使用者的可选接口实现。
//
// 未实现的可选能力对应操作会被裁掉：master 据此对旧节点 fail-closed，
// 不展示点了会 UNIMPLEMENTED 的入口。
func capabilityGates(svc Service) []node.CapabilityGate {
	_, portProber := svc.(PortProber)
	_, prober := svc.(ForwardTargetProber)
	_, upstream := svc.(UpstreamLinkProvider)
	return []node.CapabilityGate{
		{
			Capability:  "端口探测（PortProber）",
			Implemented: portProber,
			Ops:         []string{"proxy.port.recommend", "proxy.port.check"},
		},
		{
			Capability:  "目标探测（ForwardTargetProber）",
			Implemented: prober,
			Ops:         []string{"proxy.forward.probe"},
		},
		{
			Capability:  "代理互联通道（UpstreamLinkProvider）",
			Implemented: upstream,
			Ops:         []string{"proxy.link.list", "proxy.link.create", "proxy.link.remove"},
		},
	}
}

// RegenKey 重新生成接入密钥：覆写 key.txt 并回写配置。
//
// 旋转后旧密钥立即失效：需重启本节点，并在 master 前端用新密钥重新添加该节点。
func RegenKey(configPath string) (string, error) {
	if configPath == "" {
		configPath = node.ConfigPath(".", "proxy")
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
