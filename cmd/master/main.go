// master（服务中心）进程入口。
//
// 职责（见 docs/rpc-spec.md）：
//   - webUI 接口：登录、用户管理、日志、命令中转、结果代理、文件编排
//   - 用户/鉴权域：唯一持有内置会话存储（登录令牌）与用户库的进程
//   - worker 台账：节点由操作员在前端按 IP、端口与 16 位接入密钥添加后落库（重启不丢）；
//     master→worker 的全部业务调用按需拨号、用完即关（平时不保持连接）
//   - 不监听进程间 gRPC：MasterService 已下线，master 只被 worker 之外的一方调用
//
// 命令不在本进程执行：一律经 ListenerWorkerService 中转给主机所在 http_bind_worker。
package main

import (
	"flag"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"xuantong/internal/master"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/model"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/workersdk"
)

func main() {
	// 配置路径：-c 与 --config 等价，缺省是工作目录下的 config.json。
	var configPath string
	workersdk.RegisterConfigFlags(flag.CommandLine, &configPath)
	// 通用字段覆盖：--set <JSON路径>=<值>，可重复。
	var sets workersdk.SetList
	workersdk.RegisterSetFlag(flag.CommandLine, &sets)
	initOnly := flag.Bool("init", false, "只生成/补齐 master 配置并打印部署信息后退出（不启动会话存储、不建库、不生成证书）")
	force := flag.Bool("force", false, "配合 --init：先备份现有配置为 config.json.bak，再重写并轮换密钥")
	sessionKey := flag.String("session-key", "", "登录令牌 AES 密钥（16 位），仅 --init 生成/重写时生效")
	secureKey := flag.String("secure-key", "", "口令与台账密文密钥（16 位），仅 --init 生成/重写时生效")
	_ = flag.String("rpc-token", "", "已废弃：部署级共享令牌已取消，各节点只认自己的 16 位接入密钥")
	adminPassword := flag.String("admin-password", "", "管理员初始口令（也可用环境变量 XT_ADMIN_PASSWORD）：首次创建管理员或 --reset-admin-password 时生效")
	resetAdmin := flag.Bool("reset-admin-password", false, "重置管理员口令并写入引导文件后退出（请在 master 停止时执行）")
	publicHost := flag.String("public-host", "", "控制台对外可达的主机名或 IP（写进控制台证书的名称条目），覆盖配置里的 ssl.public_host")
	consoleCertDir := flag.String("console-cert-dir", "", "控制台自签证书目录，覆盖配置里的 ssl.cert_dir（容器部署应指向持久卷）")
	debug := flag.Bool("debug", false, "打开 SQL 调试日志")
	flag.Parse()

	// 先校验覆盖值，避免在磁盘上留下半成品配置。
	if workersdk.FlagPassed("session-key") && len(*sessionKey) != 16 {
		log.Fatalln("--session-key 必须为 16 位")
	}
	if workersdk.FlagPassed("secure-key") && len(*secureKey) != 16 {
		log.Fatalln("--secure-key 必须为 16 位")
	}
	if workersdk.FlagPassed("rpc-token") {
		log.Fatalln("--rpc-token 已移除：部署级共享令牌已取消，各节点只认自己的 16 位接入密钥")
	}
	// 环境变量是容器部署里最顺手的注入方式，命令行优先级更高。
	if !workersdk.FlagPassed("admin-password") {
		*adminPassword = strings.TrimSpace(os.Getenv("XT_ADMIN_PASSWORD"))
	}
	if workersdk.FlagPassed("admin-password") && strings.TrimSpace(*adminPassword) != "" {
		if err := auth.ValidatePassword(*adminPassword, "admin"); err != nil {
			log.Fatalln("管理员口令不合规：", err)
		}
	}

	if *initOnly {
		runInit(configPath, *force, *sessionKey, *secureKey, *publicHost, *consoleCertDir, sets)
		return
	}

	cfg, err := config.LoadWithSets(configPath, sets)
	if err != nil {
		log.Fatalln(err)
	}

	// 命令行指定的对外主机名覆盖配置里的 ssl.public_host：
	// 它决定自签证书的名称条目，也决定启动输出里给出的访问地址。
	if host := strings.TrimSpace(*publicHost); host != "" {
		cfg.SSL.PublicHost = host
	}
	// 同理，证书目录可由命令行覆盖（容器部署把它指向持久卷）。
	if dir := strings.TrimSpace(*consoleCertDir); dir != "" {
		cfg.SSL.CertDir = dir
	}

	if *resetAdmin {
		runResetAdminPassword(cfg, configPath, *adminPassword)
		return
	}

	if err := master.Run(master.Options{
		Config:        cfg,
		Debug:         *debug,
		ConfigPath:    configPath,
		AdminPassword: *adminPassword,
	}); err != nil {
		log.Fatalln("master 启动失败：", err)
	}
}

// runResetAdminPassword 重置管理员口令并写入引导文件。
//
// 单独跑这个流程的前提是 master 已停止：会话存在 master 进程内存里，
// master 还在跑时旧令牌不会因为口令被改而失效。
func runResetAdminPassword(cfg *config.Config, configPath, password string) {
	if _, err := model.Connect(cfg.Master.DB, false); err != nil {
		log.Fatalln("打开用户库失败：", err)
	}
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		log.Fatalln("迁移用户库失败：", err)
	}
	if addr := cfg.Master.Listen; addr != "" {
		if conn, err := net.DialTimeout("tcp", dialAddr(addr), 500*time.Millisecond); err == nil {
			_ = conn.Close()
			log.Printf("警告：%s 上似乎已有服务在监听，请先停止 master 再重置口令，否则已签发的会话仍然有效", addr)
		}
	}
	if password == "" {
		password = auth.GeneratePassword(auth.GeneratedPasswordLength)
	}
	if _, err := model.EnsureAdminUser(cfg.Keys.SecureKey, password); err != nil {
		log.Fatalln("创建管理员账号失败：", err)
	}
	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		log.Fatalln("计算口令哈希失败：", err)
	}
	if err := model.UpdatePassword("admin", passwordHash); err != nil {
		log.Fatalln("重置管理员口令失败：", err)
	}
	bootstrapPath := auth.BootstrapPath(configPath)
	if err := auth.WriteBootstrapEntries(bootstrapPath, []auth.BootstrapEntry{
		{Username: "admin", Password: password},
	}); err != nil {
		log.Fatalln("写引导文件失败：", err)
	}
	log.Printf("管理员口令已重置，初始口令引导文件：%s", bootstrapPath)
}

// dialAddr 把监听地址补成可拨号地址（监听 :8080 时补 127.0.0.1）。
func dialAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// runInit 执行 master 的离线配置引导：不启动会话存储、不打开数据库、不生成证书。
func runInit(configPath string, force bool, sessionKey, secureKey, publicHost, consoleCertDir string, sets workersdk.SetList) {
	existed := false
	if _, err := os.Stat(configPath); err == nil {
		existed = true
	}

	cfg, written, err := config.Bootstrap(configPath, force, sets)
	if err != nil {
		log.Fatalln(err)
	}
	if written {
		if sessionKey != "" {
			cfg.Keys.SessionKey = sessionKey
		}
		if secureKey != "" {
			cfg.Keys.SecureKey = secureKey
		}
		// 控制台 TLS：对外主机名决定证书的名称条目，证书目录决定证书落哪。
		// 两者写进配置而不是只留在命令行，容器重启后仍用同一套证书。
		if host := strings.TrimSpace(publicHost); host != "" {
			cfg.SSL.PublicHost = host
		}
		if dir := strings.TrimSpace(consoleCertDir); dir != "" {
			cfg.SSL.CertDir = dir
		}
		if err := cfg.Save(configPath); err != nil {
			log.Fatalln("保存配置失败：", err)
		}
	} else if sessionKey != "" || secureKey != "" ||
		strings.TrimSpace(publicHost) != "" || strings.TrimSpace(consoleCertDir) != "" {
		log.Printf("提示：配置已存在，--session-key/--secure-key/--public-host/--console-cert-dir 未写入；" +
			"如需重写请加 --force（--set 覆盖已写回配置）")
	}

	abs, err := filepath.Abs(configPath)
	if err != nil {
		abs = configPath
	}
	if written {
		log.Printf("配置已就绪（新生成或补齐了空密钥）：%s", abs)
	} else {
		log.Printf("配置已存在且完整，未修改：%s", abs)
	}
	log.Printf("控制台监听 %s · 库 %s", cfg.Master.Listen, cfg.Master.DB)
	// 控制台默认以明文 HTTP 提供服务：加密与否由运维在配置里显式决定
	//（ssl.enabled=true 才加密，证书在首次启动时生成到 ssl.cert_dir）。
	host := strings.TrimSpace(cfg.SSL.PublicHost)
	if host == "" {
		host = "<对外主机名>"
	}
	if cfg.SSLEnabled() {
		log.Printf("控制台访问地址：https://%s:%s/%s/（证书将在首次启动时生成于 %s）",
			host, pbrpc.AddrPort(cfg.Master.Listen), strings.Trim(cfg.Master.ConsolePath, "/"), cfg.SSL.CertDir)
	} else {
		log.Printf("控制台访问地址：http://%s:%s/%s/（明文；如需加密请在配置中写 ssl.enabled=true）",
			host, pbrpc.AddrPort(cfg.Master.Listen), strings.Trim(cfg.Master.ConsolePath, "/"))
	}
	// 管理员初始口令由首次启动随机生成，经引导文件交付，不打印明文。
	log.Printf("管理员初始口令：首次启动时随机生成，写入 %s（仅授权用户可读），不在此打印", auth.BootstrapPath(configPath))
	if force && existed {
		log.Printf("警告：原配置已备份为 %s；secure_key 已轮换，既有登录态与 worker 台账中的接入密钥密文将失效", configPath+".bak")
	}
	if !written && !force {
		log.Printf("提示：如需重写并轮换密钥，请加 --force（会先备份为 %s）", configPath+".bak")
	}
}
