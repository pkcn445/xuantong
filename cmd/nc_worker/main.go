// nc_worker（nc 监听器节点）进程入口。
//
// 它在部署配置的多个裸 TCP 端口上接管 nc 反弹 shell，把每个连接登记为一条主机记录；
// 操作员在 master 前端选择该节点后，浏览器凭 master 铸发的一次性凭证直连本进程的
// 终端 WebSocket 端点，字节流不经 master。
//
// 它不读 master 的配置、也不依赖 master 存活：首次运行自动生成
// nc_worker.json 与 key.txt，启动后由操作员在 master 前端按 IP、gRPC 端口与
// 终端输出的 16 位接入密钥添加节点。
package main

import (
	"flag"
	"log"
	"path/filepath"

	"xuantong/internal/ncworker"
	"xuantong/internal/ncworker/localcfg"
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
	flag.Parse()

	// 先校验覆盖值，避免在磁盘上留下半成品配置。
	if workersdk.FlagPassed("rpc-token") {
		log.Fatalln("--rpc-token 已移除：部署级共享令牌已取消，各节点只认自己的 16 位接入密钥")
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

	log.Printf("节点 %s · gRPC %s · 操作员数据面 %s · 反弹端口 %v · 库 %s",
		cfg.Name, cfg.DialAddr(), cfg.Listen, cfg.ShellPorts, cfg.DB)
	log.Printf("接入密钥文件：%s", localcfg.KeyPath(configPath))
	log.Printf("操作员终端端点：%s", cfg.OperatorWSAddr())

	if err := ncworker.Run(ncworker.Options{
		Local:      cfg,
		Debug:      *debug,
		ConfigPath: configPath,
	}); err != nil {
		log.Fatalln("nc_worker 启动失败：", err)
	}
}

// printInitSummary 输出离线引导结果；密钥只出现在终端与 0600 配置/密钥文件中。
func printInitSummary(cfg *localcfg.Config, configPath string) {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		abs = configPath
	}
	log.Printf("配置已就绪：%s", abs)
	log.Printf("节点 %s · gRPC %s · 操作员数据面 %s · 反弹端口 %v · 库 %s",
		cfg.Name, cfg.DialAddr(), cfg.Listen, cfg.ShellPorts, cfg.DB)
	log.Printf("16 位接入密钥：%s", cfg.Keys.AccessKey)
	log.Printf("接入密钥文件：%s", localcfg.KeyPath(configPath))
	log.Printf("路由前缀：/%s/ · 操作员终端端点：%s", cfg.Route, cfg.RoutePath)
}
