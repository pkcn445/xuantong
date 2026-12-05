// proxy_worker（端口转发 / SOCKS5 代理节点）进程入口。
//
// 它统一管理多条代理转发：操作员在 master 前端「代理管理」中指定监听端口
// （可让节点自动推荐空闲端口）与出口方式，master 向本节点申请 16 位转发 key
// 并作为 0xB5 任务下发给后门；后门主动出站连接本节点的控制 WebSocket，
// 外部客户端接入监听端口时经加密数据通道到达目标。
//
// 转发支持三种出口（不依赖后门时无需 0xB5）：
//   - beacon：后门拨目标（缺省，存量语义）；
//   - worker：本节点本机拨目标；
//   - upstream：经「代理节点互联通道」由上游代理节点的 SOCKS5 出口拨目标。
//
// 监听口支持两种模式：固定目标（裸 TCP + 源 IP 票据）与 SOCKS5（RFC1928
// CONNECT 动态目标，用户名/口令或来源 IP 票据认证）。
//
// 它不读 master 的配置、也不依赖 master 存活：首次运行自动生成
// config.json 与 key.txt，启动后由操作员在 master 前端按 IP、gRPC 端口与
// 终端输出的 16 位接入密钥添加节点。
package main

import (
	"flag"
	"log"
	"path/filepath"

	"xuantong/internal/proxyworker"
	"xuantong/internal/proxyworker/localcfg"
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

	log.Printf("节点 %s · gRPC %s · 隧道数据面 %s · 转发绑定 %s:%d-%d · 库 %s",
		cfg.Name, cfg.DialAddr(), cfg.Listen, cfg.ForwardBindValue(), cfg.PortMin, cfg.PortMax, cfg.DB)
	log.Printf("接入密钥文件：%s", localcfg.KeyPath(configPath))
	log.Printf("控制隧道端点：%s", cfg.ControlWSAddr())
	log.Printf("转发模式：固定目标 port / SOCKS5 动态目标 socks5 · 出口 beacon（后门）/ worker（本机）/ upstream（互联通道）")
	log.Printf("外部访问转发端口时使用：%s:<监听端口>（端口区间 %d-%d，可由节点自动推荐空闲端口）",
		cfg.ForwardPublicHostValue(), cfg.PortMin, cfg.PortMax)
	log.Printf("外部客户端接入：先 GET %s/auth?forward_id=<ID> 换票（请求头 %s），或 SOCKS5 用户名/口令认证",
		cfg.RoutePath, "X-VB-Fwd-Key")

	if err := proxyworker.Run(proxyworker.Options{
		Local:      cfg,
		Debug:      *debug,
		ConfigPath: configPath,
	}); err != nil {
		log.Fatalln("proxy_worker 启动失败：", err)
	}
}

// printInitSummary 输出离线引导结果；密钥只出现在终端与 0600 配置/密钥文件中。
func printInitSummary(cfg *localcfg.Config, configPath string) {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		abs = configPath
	}
	log.Printf("配置已就绪：%s", abs)
	log.Printf("节点 %s · gRPC %s · 隧道数据面 %s · 转发绑定 %s:%d-%d · 库 %s",
		cfg.Name, cfg.DialAddr(), cfg.Listen, cfg.ForwardBindValue(), cfg.PortMin, cfg.PortMax, cfg.DB)
	log.Printf("16 位接入密钥：%s", cfg.Keys.AccessKey)
	log.Printf("接入密钥文件：%s", localcfg.KeyPath(configPath))
	log.Printf("路由前缀：/%s/ · 控制隧道端点：%s", cfg.Route, cfg.ControlWSAddr())
	log.Printf("外部访问转发端口时使用：%s:<监听端口>（端口区间 %d-%d，SOCKS5 转发按协议接入）",
		cfg.ForwardPublicHostValue(), cfg.PortMin, cfg.PortMax)
	log.Printf("转发出口：beacon（后门，需 0xB5）/ worker（本节点本机拨号）/ upstream（经代理互联通道）")
}
