package fileworker

import (
	"context"
	"fmt"
	"net"
	"time"

	"google.golang.org/grpc"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Config 是文件节点 SDK 的本地配置。
//
// 结构与内置 fileworker 的配置同形，便于运维对照；业务自有配置（存储位置、
// 桶策略等）由实现者自管，SDK 不掺和。
type Config struct {
	node.Base

	// APIAddr 是 master 代理操作员文件请求时拨号用的地址（内网可达即可）。
	APIAddr string `json:"api_addr"`
	// ListenAPI 是操作员数据面的本地监听地址。SDK 不启动该 HTTP 服务，
	// 它供实现者绑定，并让 xt-package/1 安装脚本能按端口推导 public_addr_api。
	ListenAPI string `json:"listen_api,omitempty"`
	// ListenBeacon 是被控端数据面的本地监听地址（同上）。
	ListenBeacon string `json:"listen_beacon,omitempty"`
	// PublicAddrAPI 是浏览器直连操作员接口的地址。
	PublicAddrAPI string `json:"public_addr_api"`
	// PublicAddrBeacon 是被控端直连数据面的地址（写进任务内容）。
	PublicAddrBeacon string `json:"public_addr_beacon"`
	// Routes 是数据面随机路由（7 条，写进后门的 RAPI 配置）。
	Routes []string `json:"routes"`
}

// applyDefaults 补齐缺省项并校验。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("file_sdk")
	}
	if c.RPCListen == "" {
		c.RPCListen = "127.0.0.1:7920"
	}
	if c.ListenAPI == "" {
		c.ListenAPI = ":27002"
	}
	if c.ListenBeacon == "" {
		c.ListenBeacon = ":27003"
	}
	return nil
}

// Run 拉起一个文件节点：装载配置、确保密钥、启动 gRPC 服务，
// 直到 ctx 取消或收到退出信号。
//
// 这是最常见的入口：实现 Service 接口后一行调用即可。
//
// Run 会生成或复用本地配置文件（缺省 ./file_sdk.json），并在启动横幅里打印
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
			"操作员数据面：" + cfg.PublicAddrAPI,
			"被控端数据面：" + cfg.PublicAddrBeacon,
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
		ConfigPath: node.ConfigPath(".", "file"),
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

// New 装配一个已注册 FileWorkerService 的 gRPC 服务端，但不监听。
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
		cfgPath = node.ConfigPath(".", "file")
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
		if opts.APIAddr != "" {
			cfg.APIAddr = opts.APIAddr
		}
		if opts.PublicAddrAPI != "" {
			cfg.PublicAddrAPI = opts.PublicAddrAPI
		}
		if opts.PublicAddrBeacon != "" {
			cfg.PublicAddrBeacon = opts.PublicAddrBeacon
		}
		if len(opts.Routes) > 0 {
			cfg.Routes = opts.Routes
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
	if err := node.CheckFeatures(opts.Features, featureBindings(svc)); err != nil {
		return nil, nil, err
	}

	capability, err := node.CapabilityJSON(
		workersdk.BuiltinCapability(workersdk.CapKindFile),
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
	pb.RegisterFileWorkerServiceServer(srv, &server{
		svc:     svc,
		started: time.Now(),
		name:    cfg.Name,
		version: version,
		metaJSON: buildMeta(workersdk.FileMeta{
			APIAddr:          cfg.APIAddr,
			PublicAddrAPI:    cfg.PublicAddrAPI,
			PublicAddrBeacon: cfg.PublicAddrBeacon,
			Routes:           cfg.Routes,
			Features:         opts.Features,
		}),
		capability: capability,
		stats:      opts.Stats,
	})
	if err := node.VerifyContract(srv, "vb.FileWorkerService"); err != nil {
		return nil, nil, err
	}
	return srv, cfg, nil
}

// capabilityGates 把「可选接口是否实现」映射到能力清单里依赖它的操作。
//
// 内置 file 清单包含 file.curlkey.*，但这三个 RPC 是可选能力：只有实现
// CurlUploadGranter 的节点才真正提供它们。SDK 从自述清单里裁掉未实现的操作，
// 清单才与「实际实现的方法集」一致——否则 master 会把这些工具暴露给一个
// 调用必回 UNIMPLEMENTED 的节点。
func capabilityGates(svc Service) []node.CapabilityGate {
	_, hasCurl := svc.(CurlUploadGranter)
	_, hasCred := svc.(CredentialStore)
	return []node.CapabilityGate{
		{
			Capability:  "临时上传凭证（CurlUploadGranter）",
			Implemented: hasCurl,
			Ops: []string{
				"file.curlkey.create",
				"file.curlkey.list",
				"file.curlkey.revoke",
			},
		},
		{
			Capability:  "平台级凭据本（CredentialStore）",
			Implemented: hasCred,
			Ops: []string{
				"file.cred.list",
				"file.cred.get",
				"file.cred.put",
				"file.cred.del",
			},
		},
	}
}

// featureBindings 描述「行为特征 ↔ 能力实现」的对应关系，供启动期一致性校验。
//
// 数据面必需特征（cred_handshake_v1、fs_proto_v2）描述的是节点自身的数据面实现，
// 由使用者在 Options.Features 里显式声明，SDK 不代为推断；缺失时 master 对
// 文件 / 注入类任务 fail-closed（见 spec/rpc/fileworker.md §1/§8）。
//
// cred_store_v1 与实现绑定：实现了 CredentialStore 的节点必须声明它，
// 声明了就必须实现——master 据该特征 fail-closed 地判定能否编排凭据消费。
func featureBindings(svc Service) []node.FeatureBinding {
	_, hasCred := svc.(CredentialStore)
	return []node.FeatureBinding{
		{
			Feature:     workersdk.FeatureCredStoreV1,
			Capability:  "平台级凭据本（CredentialStore）",
			Implemented: hasCred,
		},
	}
}

// RegenKey 重新生成接入密钥：覆写 key.txt 并回写配置。
//
// 旋转后旧密钥立即失效：需重启本节点，并在 master 前端用新密钥重新添加该节点。
func RegenKey(configPath string) (string, error) {
	if configPath == "" {
		configPath = node.ConfigPath(".", "file")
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
