// Package proxyworker 装配端口转发代理节点（proxy_worker）：
// ProxyWorkerService gRPC 控制面 + 控制/数据 WebSocket 隧道数据面 + 多条转发监听器。
//
// 本进程既不读 master 的配置，也不依赖 master 存活：启动时不注册，
// 由操作员在 master 前端按 IP、gRPC 端口与终端输出的 16 位接入密钥添加节点；
// master 之后按需经 gRPC 回连本节点调用（平时不保持连接，见 docs/rpc-spec.md）。
package proxyworker

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"xuantong/internal/proxyworker/forward"
	"xuantong/internal/proxyworker/localcfg"
	"xuantong/internal/proxyworker/rpcserver"
	"xuantong/pkg/controlgin"
	"xuantong/pkg/model"
	xtversion "xuantong/pkg/version"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Version 是 proxy_worker 版本号。
const Version = xtversion.Version

// Spec 是本 worker 实现的规范标识（随 GetStatus 上报）。
const Spec = "proxy/v1"

// Options 是启动 proxy_worker 所需的参数。
type Options struct {
	Local *localcfg.Config // 本地配置（proxy_worker.json）
	Debug bool

	// ConfigPath 是本地配置文件路径（key.txt 与它同目录）；
	// 为空时按当前工作目录推导。
	ConfigPath string
}

// Run 启动 proxy_worker，阻塞直到收到退出信号或某个监听器失败。
func Run(opts Options) error {
	cfg := opts.Local

	// 本节点自有库：proxy_forward + system_log
	if _, err := model.Connect(cfg.DB, opts.Debug); err != nil {
		return fmt.Errorf("打开节点库失败：%w", err)
	}
	// WAL 定期 checkpoint：回收 -wal 日志文件，避免写入多的库日志无限增长。
	defer model.StartCheckpointLoop(model.DB)()
	if err := model.AutoMigrate(model.DB, model.ProxyModels()...); err != nil {
		return fmt.Errorf("迁移节点库失败：%w", err)
	}

	mgr := forward.NewManager(forward.Config{
		LocalKey:      cfg.Keys.LocalKey,
		Bind:          cfg.ForwardBindValue(),
		PublicAddr:    cfg.PublicAddrValue(),
		RoutePath:     cfg.RoutePath,
		PublicHost:    cfg.ForwardPublicHostValue(),
		PortMin:       cfg.PortMin,
		PortMax:       cfg.PortMax,
		ReservedPorts: reservedPorts(cfg.Listen, cfg.RPCListen),
	})
	mgr.SetLogger(func(path, msg string) { model.SystemLog(path, msg) })
	defer mgr.Shutdown()
	if err := mgr.Restore(); err != nil {
		return fmt.Errorf("恢复转发记录失败：%w", err)
	}

	rpcSrv := &rpcserver.Server{
		Name:              cfg.Name,
		Version:           Version,
		Started:           time.Now(),
		Manager:           mgr,
		PublicAddr:        cfg.PublicAddrValue(),
		RoutePath:         cfg.RoutePath,
		ForwardBind:       cfg.ForwardBindValue(),
		ForwardPublicHost: cfg.ForwardPublicHostValue(),
		PortMin:           cfg.PortMin,
		PortMax:           cfg.PortMax,
	}
	rpcSrv.SetLogger(func(path, msg string) { model.SystemLog(path, msg) })

	// 先绑定 gRPC 与数据面，再打印接入密钥：密钥必须在服务真正可用后才输出。
	rpcLis, err := net.Listen("tcp", cfg.RPCListen)
	if err != nil {
		return fmt.Errorf("监听 gRPC 失败：%w", err)
	}
	httpLis, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		_ = rpcLis.Close()
		return fmt.Errorf("监听隧道数据面失败：%w", err)
	}

	errCh := make(chan error, 2)
	go func() { errCh <- runRPC(rpcSrv, opts, rpcLis) }()
	go func() { errCh <- runDataPlane(mgr, cfg, httpLis) }()

	model.SystemLog("proxy_worker 启动", "节点 "+cfg.Name)
	log.Printf("proxy_worker %s 已启动（gRPC %s · 隧道路由 %s · 转发绑定 %s:%d-%d）",
		cfg.Name, cfg.RPCListen, cfg.RoutePath, cfg.ForwardBindValue(), cfg.PortMin, cfg.PortMax)
	workersdk.PrintAccessKeyFor(opts.ConfigPath, cfg.Keys.AccessKey)
	log.Printf("请在 master 前端“节点管理”添加节点：IP 填本机可达地址，端口填 %s，密钥填上面的 16 位串",
		gRPCPort(cfg.RPCListen))
	log.Printf("控制隧道端点：%s", cfg.ControlWSAddr())
	log.Printf("外部访问转发端口时使用：%s:<监听端口>", cfg.ForwardPublicHostValue())

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case s := <-sig:
		log.Println("收到退出信号，proxy_worker 停止：", s)
		return nil
	}
}

// runRPC 启动 ProxyWorkerService gRPC 服务（监听器已在 Run 中建好）。
func runRPC(s *rpcserver.Server, opts Options, lis net.Listener) error {
	srv := workersdk.NewWorkerRPCServer(opts.Local.Keys.AccessKey)
	pb.RegisterProxyWorkerServiceServer(srv, s)
	return srv.Serve(lis)
}

// runDataPlane 启动控制/数据隧道数据面：随机路由上挂 HandleWS，
// 未匹配路由一律回伪装拦截页（与其它 worker 的控制面外观一致）。
//
// 同一随机路由下另挂一条换票端点（<route_path>/auth）：外部客户端凭
// 客户端凭据换一张绑定源 IP 的短期票据，才能使用转发端口。
func runDataPlane(mgr *forward.Manager, cfg *localcfg.Config, lis net.Listener) error {
	app := controlgin.New()
	app.GET(cfg.RoutePath, mgr.HandleWS)
	app.GET(cfg.RoutePath+"/auth", mgr.HandleClientAuth)
	log.Println("隧道数据面监听：", cfg.Listen, cfg.RoutePath)
	return workersdk.ServeHTTPOn(lis, app, workersdk.ControlTimeout)
}

// reservedPorts 收集节点自身占用的端口，避免转发监听与之冲突。
func reservedPorts(addrs ...string) map[int]struct{} {
	out := make(map[int]struct{}, len(addrs))
	for _, addr := range addrs {
		if _, port, err := net.SplitHostPort(addr); err == nil {
			if n, err := strconv.Atoi(port); err == nil {
				out[n] = struct{}{}
			}
		}
	}
	return out
}

// gRPCPort 从监听地址中取出端口，供“前端添加节点”提示使用。
func gRPCPort(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil {
		return port
	}
	return listen
}
