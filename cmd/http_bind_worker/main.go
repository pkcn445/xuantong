// http_bind_worker（C2 指令控制 worker）进程入口。
//
// 它是一个完整独立的 C2（master-worker 架构里的 worker）：
//   - 指令传输：按本地配置的 protocol 启用对应监听器（当前实现 http）
//   - 与后门通讯：上线、心跳、下达指令、存储执行结果（全部在本机完成）
//   - 生成后门：编译管理器在本机执行（go / garble / upx / Mangle）
//   - 实时能力：超级终端由 websocket_bind_worker 承载，本进程不提供终端会话
//
// 它不读 master 的配置、也不依赖 master 存活：首次运行自动生成
// http_bind_worker.json 与 key.txt，启动后不注册，由操作员在 master 前端
// 按 IP、端口与终端输出的 16 位接入密钥添加节点（master 按需回连本节点，
// 平时不保持连接，见 docs/rpc-spec.md）。
package main

import (
	"flag"
	"log"
	"path/filepath"

	"xuantong/internal/httpworker"
	"xuantong/internal/httpworker/localcfg"
	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/workersdk"
)

func main() {
	// 配置路径：-c 与 --config 等价，缺省是工作目录下的 config.json。
	var configPath string
	workersdk.RegisterConfigFlags(flag.CommandLine, &configPath)
	// 通用字段覆盖：--set <JSON路径>=<值>，可重复。
	var sets workersdk.SetList
	workersdk.RegisterSetFlag(flag.CommandLine, &sets)
	// 已移除的单项覆盖参数：注册它们只是为了给出可读的迁移提示。
	workersdk.RegisterRemovedFlags(flag.CommandLine, localcfg.RemovedFlags)
	initOnly := flag.Bool("init", false, "只生成/补齐本地配置与接入密钥并打印部署信息后退出（不启动监听、数据库与证书）")
	regenKey := flag.Bool("regen-key", false, "重新生成节点接入密钥并退出（重启后需在 master 前端重新添加节点）")
	debug := flag.Bool("debug", false, "打开 SQL 调试日志")
	_ = flag.String("rpc-token", "", "已废弃：部署级共享令牌已取消，各节点只认自己的 16 位接入密钥")
	_ = flag.String("beacon-key", "", "已废弃：部署级通讯密钥已取消，各节点不再需要对齐 keys.key")
	flag.Parse()

	// 先校验覆盖值，避免在磁盘上留下半成品配置。
	if workersdk.FlagPassed("rpc-token") {
		log.Fatalln("--rpc-token 已移除：部署级共享令牌已取消，各节点只认自己的 16 位接入密钥")
	}
	if workersdk.FlagPassed("beacon-key") {
		log.Fatalln("--beacon-key 已移除：部署级通讯密钥已取消，各节点的会话密钥与流密钥由节点自行铸发")
	}
	if err := workersdk.CheckRemovedFlags(localcfg.RemovedFlags); err != nil {
		log.Fatalln(err)
	}

	cfg, _, err := localcfg.LoadOrCreate(configPath, sets...)
	if err != nil {
		log.Fatalln(err)
	}

	if *regenKey {
		if err := cfg.RegenKey(configPath); err != nil {
			log.Fatalln("重置接入密钥失败：", err)
		}
		log.Printf("接入密钥已重置，新密钥见 %s（重启本节点后需在 master 前端用新密钥重新添加）", localcfg.KeyPath(configPath))
		return
	}

	if *initOnly {
		printInitSummary(cfg, configPath)
		return
	}

	log.Printf("节点 %s（协议 %s）· 控制面 %s · gRPC %s · 库 %s",
		cfg.Name, cfg.Protocol, cfg.Listen, cfg.DialAddr(), cfg.DB)
	log.Printf("接入密钥文件：%s", localcfg.KeyPath(configPath))

	if err := httpworker.Run(httpworker.Options{
		Local:      cfg,
		Debug:      *debug,
		ConfigPath: configPath,
	}); err != nil {
		log.Fatalln("http_bind_worker 启动失败：", err)
	}
}

// printInitSummary 输出离线引导结果；密钥只出现在终端与 0600 配置/密钥文件中。
func printInitSummary(cfg *localcfg.Config, configPath string) {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		abs = configPath
	}
	log.Printf("配置已就绪：%s", abs)
	log.Printf("节点 %s（协议 %s）· 控制面 %s · gRPC %s · 库 %s",
		cfg.Name, cfg.Protocol, cfg.Listen, cfg.DialAddr(), cfg.DB)
	log.Printf("16 位接入密钥：%s", cfg.Keys.AccessKey)
	log.Printf("接入密钥文件：%s", localcfg.KeyPath(configPath))
	log.Printf("路由前缀：/%s/（%d 条）", cfg.Route, len(cfg.Routes))
	log.Printf("profile：mount_prefix=%s encoding=%s sleep=%ds jitter=%d%% tls=%v",
		cfg.Profile.MountPrefix, cfg.Profile.Encoding,
		cfg.Profile.Scheduler.SleepSeconds, cfg.Profile.Scheduler.JitterPercent,
		cfg.Profile.TLS.Enabled)
	// 载荷证明模式与绑定策略直接决定"存量载荷还能不能上线"，写出来给操作员看。
	log.Printf("载荷身份校验：proof=%s（%s）bind=%s（%s）",
		cfg.Profile.Crypto.PayloadProof, proofModeHint(cfg.Profile.Crypto.PayloadProof),
		cfg.Profile.Crypto.PayloadBind, bindModeHint(cfg.Profile.Crypto.PayloadBind))
	log.Printf("提示：RSA 私钥、beacon salt 与 TLS pin 在首次正常启动时生成（--init 不生成）")
	log.Printf("提示：监听器秘密 keys.payload_secret 同样在首次正常启动时生成，绝不轮换")
}

// proofModeHint 说明载荷证明模式的含义（配置项本身是 JSON，容不下注释）。
func proofModeHint(mode string) string {
	if mode == beaconprofile.PayloadProofOptional {
		return "接受无证明的旧握手，过渡期用"
	}
	return "握手必须带有效载荷证明，存量载荷需重新编译"
}

// bindModeHint 说明绑定策略的含义。
func bindModeHint(mode string) string {
	if mode == beaconprofile.PayloadBindStrict {
		return "同一载荷同时只允许一个主机标识"
	}
	return "同一载荷可对应多个主机标识"
}
