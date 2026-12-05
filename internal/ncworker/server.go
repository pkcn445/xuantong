// Package ncworker 装配 nc 监听器节点（nc_worker）：
// NcWorkerService gRPC 控制面 + 多端口裸 TCP 接管 + 操作员终端 WebSocket 数据面。
//
// 本进程既不读 master 的配置，也不依赖 master 存活：启动时不注册，
// 由操作员在 master 前端按 IP、gRPC 端口与终端输出的 16 位接入密钥添加节点；
// master 之后按需经 gRPC 回连本节点调用（平时不保持连接，见 docs/rpc-spec.md）。
package ncworker

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"xuantong/internal/ncworker/hub"
	"xuantong/internal/ncworker/localcfg"
	"xuantong/internal/ncworker/rpcserver"
	"xuantong/pkg/controlgin"
	"xuantong/pkg/model"
	xtversion "xuantong/pkg/version"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Version 是 nc_worker 版本号。
const Version = xtversion.Version

// Spec 是本 worker 实现的规范标识（随 GetStatus 上报）。
const Spec = "nc/v1"

// Options 是启动 nc_worker 所需的参数。
type Options struct {
	Local *localcfg.Config // 本地配置（nc_worker.json）
	Debug bool

	// ConfigPath 是本地配置文件路径（key.txt 与它同目录）；
	// 为空时按当前工作目录推导。
	ConfigPath string
}

// shellListener 是一个已绑定的反弹端口监听器。
type shellListener struct {
	ln   net.Listener
	port int
}

// Run 启动 nc_worker，阻塞直到收到退出信号或某个监听器失败。
func Run(opts Options) error {
	cfg := opts.Local

	// 本节点自有库：nc_host + system_log
	if _, err := model.Connect(cfg.DB, opts.Debug); err != nil {
		return fmt.Errorf("打开节点库失败：%w", err)
	}
	// WAL 定期 checkpoint：回收 -wal 日志文件，避免写入多的库日志无限增长。
	defer model.StartCheckpointLoop(model.DB)()
	if err := model.AutoMigrate(model.DB, model.NcModels()...); err != nil {
		return fmt.Errorf("迁移节点库失败：%w", err)
	}
	// 进程重启后旧连接已不存在：把遗留在线记录一次性置离线，避免虚假在线。
	if n, err := model.MarkAllNcHostsOffline(time.Now().Unix()); err != nil {
		log.Println("清理遗留在线记录失败：", err)
	} else if n > 0 {
		log.Printf("已把 %d 条遗留在线主机记录置为离线", n)
	}

	mgr := hub.NewManager(cfg.Scrollback(), cfg.OperatorTTL(), cfg.ShellPorts)
	defer mgr.Close()
	mgr.SetLogger(func(path, msg string) {
		model.SystemLog(path, msg)
	})

	rpcSrv := &rpcserver.Server{
		Name:       cfg.Name,
		Version:    Version,
		Started:    time.Now(),
		Manager:    mgr,
		PublicAddr: cfg.PublicAddrValue(),
		RoutePath:  cfg.RoutePath,
	}
	rpcSrv.SetLogger(func(path, msg string) {
		model.SystemLog(path, msg)
	})

	// 先把所有端口绑定好，再打印接入密钥：密钥必须在服务真正可用后才输出。
	rpcLis, err := net.Listen("tcp", cfg.RPCListen)
	if err != nil {
		return fmt.Errorf("监听 gRPC 失败：%w", err)
	}
	httpLis, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		_ = rpcLis.Close()
		return fmt.Errorf("监听操作员数据面失败：%w", err)
	}
	var shellLns []shellListener
	for _, port := range cfg.ShellPorts {
		addr := net.JoinHostPort(cfg.ShellBind, fmt.Sprintf("%d", port))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			_ = rpcLis.Close()
			_ = httpLis.Close()
			for _, sl := range shellLns {
				_ = sl.ln.Close()
			}
			return fmt.Errorf("监听反弹端口 %s 失败：%w", addr, err)
		}
		shellLns = append(shellLns, shellListener{ln: ln, port: port})
	}

	errCh := make(chan error, 2+len(shellLns))
	go func() { errCh <- runRPC(rpcSrv, opts, rpcLis) }()
	go func() { errCh <- runOperatorPlane(mgr, cfg, httpLis) }()
	for _, sl := range shellLns {
		sl := sl
		go func() { errCh <- mgr.AcceptLoop(sl.ln, sl.port) }()
	}

	model.SystemLog("nc_worker 启动", "节点 "+cfg.Name)
	log.Printf("nc_worker %s 已启动（gRPC %s · 操作员数据面 %s · 反弹端口 %v）",
		cfg.Name, cfg.RPCListen, cfg.Listen, cfg.ShellPorts)
	workersdk.PrintAccessKeyFor(opts.ConfigPath, cfg.Keys.AccessKey)
	log.Printf("请在 master 前端“节点管理”添加节点：IP 填本机可达地址，端口填 %s，密钥填上面的 16 位串",
		gRPCPort(cfg.RPCListen))
	log.Printf("操作员终端端点：%s", cfg.OperatorWSAddr())

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case s := <-sig:
		log.Println("收到退出信号，nc_worker 停止：", s)
		return nil
	}
}

// runRPC 启动 NcWorkerService gRPC 服务（监听器已在 Run 中建好）。
// 单令牌：只认本节点的 16 位接入密钥（master 调用时携带）。
func runRPC(s *rpcserver.Server, opts Options, lis net.Listener) error {
	srv := workersdk.NewWorkerRPCServer(opts.Local.Keys.AccessKey)
	pb.RegisterNcWorkerServiceServer(srv, s)
	return srv.Serve(lis)
}

// runOperatorPlane 启动操作员数据面：随机路由上挂一个终端 WebSocket 端点，
// 未匹配路由一律回伪装拦截页（与其它 worker 的控制面外观一致）。
func runOperatorPlane(mgr *hub.Manager, cfg *localcfg.Config, lis net.Listener) error {
	app := controlgin.New()
	app.GET(cfg.RoutePath, mgr.HandleWS)
	log.Println("操作员数据面监听：", cfg.Listen, cfg.RoutePath)
	return workersdk.ServeHTTPOn(lis, app, workersdk.ControlTimeout)
}

// gRPCPort 从监听地址中取出端口，供“前端添加节点”提示使用。
func gRPCPort(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil {
		return port
	}
	return listen
}
