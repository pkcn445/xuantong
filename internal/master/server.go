// Package master 装配 master（服务中心）进程：
// 控制台 API（节点管理/用户/日志/命令中转/结果代理/文件编排）+ worker 台账。
//
// master 是唯一持有内置会话存储（登录令牌）与用户库的进程；它与各 worker 之间的
// 交互全部经 gRPC 完成，且只在用户操作时按需拨号（平时不保持连接）。
// 节点由操作员在前端按 IP、端口与 16 位接入密钥添加，worker 启动时不注册
// （见 docs/rpc-spec.md）。
package master

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/api"
	"xuantong/internal/master/registry"
	"xuantong/internal/master/webui"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/httplimit"
	"xuantong/pkg/model"
	xtversion "xuantong/pkg/version"
	pbrpc "xuantong/sdk/rpc"
)

// Version 是 master 版本号（与发布包、SDK、控制台统一）。
const Version = xtversion.Version

// MaxRequestBody 是控制台 API 的请求体上限。
//
// 文件字节流不经 master——操作员直传走 filegrant 铸发的临时凭证直连 fileworker，
// master 这里只转发 JSON 元数据，4 MiB 绰绰有余。
const MaxRequestBody = 4 << 20

// Options 是启动 master 所需的参数。
type Options struct {
	Config   *config.Config
	Certs    *pbrpc.Certs
	Debug    bool
	Insecure bool // 关闭 gRPC TLS（仅本机调试）
	// ConfigPath 是配置文件路径：初始口令引导文件按它定位（同目录）。
	ConfigPath string
	// AdminPassword 是运维显式指定的管理员口令（命令行或环境变量）。
	// 为空时自动生成随机口令。
	AdminPassword string
}

// Run 启动 master，阻塞直到收到退出信号。
func Run(opts Options) error {
	// 用户、日志与 worker 台账库
	if _, err := model.Connect(opts.Config.Master.DB, opts.Debug); err != nil {
		return fmt.Errorf("打开用户库失败：%w", err)
	}
	// 启动中途失败时关闭库连接：Windows 上未关闭的 SQLite 句柄会阻止
	// 临时目录清理。监听器起来后不在这里关闭——进程退出会回收，避免与
	// 仍在处理请求的 goroutine 抢 DB。
	closeDBOnReturn := true
	defer func() {
		if closeDBOnReturn {
			if sqlDB, err := model.DB.DB(); err == nil {
				_ = sqlDB.Close()
			}
		}
	}()
	// WAL 定期 checkpoint：回收 -wal 日志文件，避免写入多的库日志无限增长。
	// 停止函数先于上面的关库 defer 执行（defer 后进先出）。
	defer model.StartCheckpointLoop(model.DB)()
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		return fmt.Errorf("迁移用户库失败：%w", err)
	}
	if model.Init_db() {
		return fmt.Errorf("初始化默认角色失败")
	}
	// 台账迁移：旧版 c2 类型的指令控制节点更名为监听器节点类别
	// （就地改写，不新建记录；规范标识由 c2/v1 改为 http/v1）。
	if n, err := model.MigrateWorkerKind("c2", registry.KindListener, "c2/v1", "http/v1"); err != nil {
		log.Printf("迁移旧版 worker 台账失败：%v", err)
	} else if n > 0 {
		log.Printf("已迁移 %d 条旧版 worker 台账：kind c2 → %s", n, registry.KindListener)
	}
	// 台账迁移：http 类别更名为监听器节点类别（协议身份改由规范标识承载，
	// 规范标识原样保留）。操作员无需重新添加节点、无需更换密钥。
	if n, err := model.RenameWorkerKind("http", registry.KindListener); err != nil {
		log.Printf("迁移 http 类别 worker 台账失败：%v", err)
	} else if n > 0 {
		log.Printf("已迁移 %d 条 worker 台账：kind http → %s（规范标识保持不变）", n, registry.KindListener)
	}
	// 台账清理：websocket_bind_worker 骨架已下线（终端能力独立为 pty_worker）。
	// 该骨架从未承载业务，记录直接删除；pty_worker 是新进程、持有新密钥，
	// 需操作员在前端重新添加，因此不做类型迁移。
	if n, err := model.DeleteWorkersByKind("ws"); err != nil {
		log.Printf("清理旧版 ws 节点台账失败：%v", err)
	} else if n > 0 {
		log.Printf("已清理 %d 条旧版 worker 台账：kind ws（websocket_bind_worker 已下线）", n)
	}

	// 内置会话存储：登录令牌只保存在本进程内存，随 master 启停。
	// 存储是进程内的数据结构，不监听任何端口，也不依赖外部中间件。
	store := auth.NewSessionStore()
	if store == nil {
		return fmt.Errorf("内置会话存储不可用：会话存储未初始化")
	}
	tokens := auth.New(opts.Config.Keys.SessionKey, store)

	// 初始口令：管理员账号不存在时创建（随机口令），存量账号仍用公开默认
	// 口令时轮换。口令明文只落引导文件。
	if err := bootstrapCredentials(opts.Config, tokens, opts.ConfigPath, opts.AdminPassword); err != nil {
		return err
	}

	// 控制台证书：TLS 开启时必须准备好。准备失败即终止启动，
	// 绝不回落成明文监听——"控制台起来了但是明文"是不可见的降级。
	var consoleCert *ConsoleCert
	if opts.Config.SSLEnabled() {
		cert, err := PrepareConsoleCert(opts.Config)
		if err != nil {
			return err
		}
		consoleCert = cert
	}

	// worker 台账：操作员添加节点时落库，业务调用按需拨号
	reg := registry.New(opts.Config.Keys.SecureKey)
	defer reg.Close()

	handler := api.NewHandler(opts.Config, reg, tokens,
		func(path, msg string) { model.SystemLog(path, msg) })
	// 改密后要能清掉引导文件里对应账号的条目。
	handler.BootstrapFile = auth.BootstrapPath(opts.ConfigPath)

	// MCP 接入面：工具目录、key 鉴权与审批。审批清理协程随进程退出。
	mcpSrv, err := handler.NewMcpServer(Version)
	if err != nil {
		return fmt.Errorf("装配 MCP 服务失败：%w", err)
	}
	mcpStop := make(chan struct{})
	defer close(mcpStop)
	mcpSrv.StartJanitor(mcpStop)

	// AI 终端中转：空闲会话由本进程回收（进程退出时全部失效）。
	handler.StartRelayJanitor(mcpStop)

	errCh := make(chan error, 1)
	// 从这里开始监听器可能处理请求，交给进程退出回收 DB 连接。
	closeDBOnReturn = false
	go func() { errCh <- runConsole(handler, tokens, opts, consoleCert) }()

	model.SystemLog("服务中心启动", "控制台 "+opts.Config.Master.Listen)
	log.Printf("master 已启动（控制台 %s）", opts.Config.Master.Listen)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case s := <-sig:
		log.Println("收到退出信号，master 停止：", s)
		return nil
	}
}

// runConsole 启动控制台 HTTP 服务：API + 前端静态资源 + 伪装页。
//
// consoleCert 非空时以 TLS 提供服务并附带 HSTS 头；为 nil 时是明文模式
// （缺省形态：ssl.enabled 未开启，浏览器直连的数据面因此不会被按混合内容拦截）。
func runConsole(h *api.Handler, tokens *auth.TokenService, opts Options, consoleCert *ConsoleCert) error {
	// 前端静态资源挂在 /<console_path> 下（与旧版一致）
	consolePath := opts.Config.Master.ConsolePath
	if consolePath == "" {
		consolePath = "app"
	}

	app := newConsoleMiddleware(consolePath, consoleCert)
	registerConsole(app, h, tokens)

	// 路由权限自检：每条受保护路由都必须声明权限点，且声明的权限点都在目录里。
	// 不满足即拒绝启动——权限声明漏了会让接口裸奔在"只要求登录"的水平上。
	if err := api.AuditPermRoutes(app.Routes()); err != nil {
		return fmt.Errorf("路由权限声明自检失败：%w", err)
	}
	log.Println("路由权限声明自检通过")

	logConsoleStartup(opts.Config, consoleCert)
	if consoleCert != nil {
		return serveTLS(opts.Config.Master.Listen, app, consoleCert.CertFile, consoleCert.KeyFile)
	}
	return serveHTTP(opts.Config.Master.Listen, app, "控制台")
}

// logConsoleStartup 打印控制台的访问地址与证书指纹。
//
// TLS 模式给出 https 地址与 SPKI 指纹（沿用节点证书指纹的呈现格式，
// 操作员只需要学会一种比对方式）；明文模式明确提示控制台未加密——
// 这个降级必须是显式的、看得见的。
func logConsoleStartup(cfg *config.Config, consoleCert *ConsoleCert) {
	if consoleCert != nil {
		log.Printf("控制台访问地址：%s", consoleURL(cfg, true))
		log.Printf("证书指纹（SHA-256/SPKI）：%s", consoleCert.Pin)
		log.Println("控制台监听（TLS）：", cfg.Master.Listen)
		return
	}
	log.Printf("控制台访问地址：%s", consoleURL(cfg, false))
	log.Println("警告：控制台当前未加密（ssl.enabled=false），登录令牌在链路上是明文")
	log.Println("控制台监听（明文）：", cfg.Master.Listen)
}

// newConsoleMiddleware 装配控制台的基础中间件链与静态资源路由。
//
// HSTS 只在 TLS 下附带：明文模式下加它会让浏览器把后续访问强制锁到 https，
// 而那个端口根本不存在，控制台直接不可用。
func newConsoleMiddleware(consolePath string, consoleCert *ConsoleCert) *gin.Engine {
	app := gin.New()
	// 请求体上限必须排在读取请求体的中间件之前：
	// 审计中间件挂在 /api/v1 组上（见 console.go），而 gin 的父组中间件
	// 先于子组执行，所以限流要挂在 app 级才拦得住审计中间件的无界读取。
	app.Use(gin.Recovery(), cors(), httplimit.LimitBody(MaxRequestBody), staticCache(consolePath))
	if consoleCert != nil {
		app.Use(hsts())
	}
	// 默认不信任任何代理上报的 X-Forwarded-For：
	// c.ClientIP() 会写进执行日志的来源 IP，默认可信会让审计日志可被伪造。
	// 部署在反向代理之后时，在此显式配置可信代理网段。
	app.SetTrustedProxies(nil)
	app.NoRoute(noRoute)
	mountConsoleAssets(app, consolePath)
	return app
}

// mountConsoleAssets 挂载控制台前端资源。
//
// 资源来自二进制内嵌（见 internal/master/webui）：控制台只依赖单个可执行
// 文件，发版包不必再带一份前端目录，也不会出现"二进制与磁盘产物版本错位"。
// 编译 master 之前没构建前端时给提示页，而不是让控制台变成一片 404。
func mountConsoleAssets(app *gin.Engine, consolePath string) {
	fsys, ok := webui.Assets()
	if !ok {
		log.Println("警告：master 二进制里没有内嵌前端资源（编译前未构建前端），控制台将显示提示页；" +
			"执行 ./build.sh frontend 后重新编译 master")
		mountAssetsPrompt(app, consolePath)
		return
	}
	mountAssets(app, consolePath, fsys)
}

// mountAssets 把前端资源挂在 /<console_path> 下。
func mountAssets(app *gin.Engine, consolePath string, fsys http.FileSystem) {
	app.StaticFS("/"+consolePath, fsys)
}

// mountAssetsPrompt 挂"前端资源未内嵌"提示页。
//
// 用 503 而不是 404：404 会被未匹配路由的伪装页接走，操作员只会看到一张
// 无意义的假页面，完全看不出是构建漏了前端。
func mountAssetsPrompt(app *gin.Engine, consolePath string) {
	prompt := func(c *gin.Context) {
		c.Data(http.StatusServiceUnavailable, "text/html; charset=utf-8", []byte(webui.NotBuiltPage))
	}
	app.GET("/"+consolePath+"/*filepath", prompt)
	app.HEAD("/"+consolePath+"/*filepath", prompt)
}

// hsts 让浏览器在后续访问中只用加密方式连接控制台。
func hsts() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Strict-Transport-Security", "max-age=31536000")
		c.Next()
	}
}

// serveHTTP 启动带超时的 HTTP 服务。
//
// 超时是 Slowloris 的基本防御：没有 ReadHeaderTimeout 时，少数慢速连接
// 就能长期占住 goroutine 与 fd。
func serveHTTP(addr string, handler http.Handler, tag string) error {
	return newConsoleServer(addr, handler).ListenAndServe()
}

// serveTLS 启动带超时的 HTTPS 服务。
func serveTLS(addr string, handler http.Handler, certFile, keyFile string) error {
	return newConsoleServer(addr, handler).ListenAndServeTLS(certFile, keyFile)
}

// newConsoleServer 构造带超时的控制台 HTTP 服务。
func newConsoleServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

// staticCache 为控制台静态资源设置缓存策略。
//
// index.html 引用的是带内容哈希的入口 chunk，必须每次回源校验，否则重新发版后
// 浏览器会拿着旧 index.html 去加载已被删除的旧 chunk，表现为“偶发点不开菜单”
// （Failed to fetch dynamically imported module）。/assets/ 下的文件名带哈希，
// 内容随名变化，可以放心长缓存。
func staticCache(consolePath string) gin.HandlerFunc {
	base := "/" + strings.Trim(consolePath, "/")
	assets := base + "/assets/"
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		switch {
		case strings.HasPrefix(p, assets):
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		case p == base || p == base+"/" || strings.HasSuffix(p, "/index.html"):
			c.Header("Cache-Control", "no-store")
		}
		c.Next()
	}
}
