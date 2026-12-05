// Package ptyworker 装配终端节点（pty_worker）：PtyWorkerService gRPC + 终端 WebSocket 数据面。
//
// 终端节点只做中继：浏览器与被控端各自直连本节点的终端 WebSocket 端点，
// 节点把两条连接按会话标识对接成双向管道，字节流不经 master。
//
// 本进程既不读 master 的配置，也不依赖 master 存活：启动时不注册，
// 由操作员在 master 前端按 IP、端口与终端输出的 16 位接入密钥添加节点，
// master 之后按需经 gRPC 回连本节点调用（平时不保持连接，见 docs/rpc-spec.md）。
package ptyworker

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"xuantong/internal/ptyworker/localcfg"
	"xuantong/internal/ptyworker/pty"
	"xuantong/internal/ptyworker/rpcserver"
	"xuantong/pkg/controlgin"
	"xuantong/pkg/model"
	xtversion "xuantong/pkg/version"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Version 是 pty_worker 版本号。
const Version = xtversion.Version

// Spec 是本 worker 实现的规范标识（随 GetStatus 上报，master 据此做版本路由）。
const Spec = "pty/v1"

// Options 是启动 pty_worker 所需的参数。
type Options struct {
	Local *localcfg.Config // 本地配置（pty_worker.json）
	Debug bool

	// ConfigPath 是本地配置文件路径（key.txt 与它同目录）；
	// 为空时按当前工作目录推导。
	ConfigPath string
}

// Run 启动 pty_worker，阻塞直到收到退出信号。
func Run(opts Options) error {
	cfg := opts.Local

	// 本节点自有库（仅系统日志）
	if _, err := model.Connect(cfg.DB, opts.Debug); err != nil {
		return fmt.Errorf("打开节点库失败：%w", err)
	}
	// WAL 定期 checkpoint：回收 -wal 日志文件，避免写入多的库日志无限增长。
	defer model.StartCheckpointLoop(model.DB)()
	if err := model.AutoMigrate(model.DB, model.PtyModels()...); err != nil {
		return fmt.Errorf("迁移节点库失败：%w", err)
	}

	// 会话管理器：按会话铸发双侧凭证，短 TTL 后自动回收
	sessions := pty.NewManager(0)
	sessions.SetLogger(func(path, msg string) {
		model.SystemLog("终端会话", msg)
	})

	// PtyWorkerService：master 按需回连本节点调用
	rpcSrv := &rpcserver.Server{
		Name:       cfg.Name,
		Version:    Version,
		Started:    time.Now(),
		Sessions:   sessions,
		PublicAddr: cfg.PublicAddrValue(),
		RoutePath:  cfg.RoutePath,
	}
	rpcSrv.SetLogger(func(path, msg string) {
		model.SystemLog("终端会话", msg)
	})

	// 先建立 gRPC 监听，确认端口可用后再打印接入密钥：密钥必须在服务可用后才输出。
	lis, err := net.Listen("tcp", cfg.RPCListen)
	if err != nil {
		return fmt.Errorf("监听 gRPC 失败：%w", err)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- runRPC(rpcSrv, opts, lis) }()
	go func() { errCh <- runTerminalPlane(sessions, opts) }()

	model.SystemLog("pty_worker 启动", "节点 "+cfg.Name)
	log.Printf("pty_worker %s 已启动（gRPC %s · 终端数据面 %s）", cfg.Name, cfg.RPCListen, cfg.Listen)
	workersdk.PrintAccessKeyFor(opts.ConfigPath, cfg.Keys.AccessKey)
	log.Printf("请在 master 前端“节点管理”添加节点：IP 填本机可达地址，端口填 %s，密钥填上面的 16 位串",
		gRPCPort(cfg.RPCListen))

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case s := <-sig:
		log.Println("收到退出信号，pty_worker 停止：", s)
		return nil
	}
}

// runRPC 启动 PtyWorkerService gRPC 服务（监听器已在 Run 中建好）。
// 单令牌：只认本节点的 16 位接入密钥（master 调用时携带）。
func runRPC(s *rpcserver.Server, opts Options, lis net.Listener) error {
	srv := workersdk.NewWorkerRPCServer(opts.Local.Keys.AccessKey)
	pb.RegisterPtyWorkerServiceServer(srv, s)
	return srv.Serve(lis)
}

// runTerminalPlane 启动终端数据面：随机路由上挂一个 WebSocket 端点，
// 未匹配路由一律回伪装拦截页（与其它 worker 的控制面外观一致）。
func runTerminalPlane(sessions *pty.Manager, opts Options) error {
	app := controlgin.New()
	app.GET(opts.Local.RoutePath, sessions.HandleWS)
	log.Println("终端数据面监听：", opts.Local.Listen, opts.Local.RoutePath)
	return workersdk.ServeHTTP(opts.Local.Listen, app, workersdk.ControlTimeout)
}

// gRPCPort 从监听地址中取出端口，供“前端添加节点”提示使用。
func gRPCPort(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil {
		return port
	}
	return listen
}
