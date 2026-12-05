// Package localcfg 管理 pty_worker 自己的本地配置（pty_worker.json）与接入密钥（key.txt）。
//
// pty_worker 是终端节点：承载超级终端会话中继——浏览器与被控端各自直连本进程的
// 终端 WebSocket 端点，本进程把两条连接对接成双向管道（字节流不经 master）。
//
// 既不读 master 的配置，也不依赖 master 存活；启动时不注册，由操作员在 master 前端
// 按 IP、端口与终端输出的 16 位接入密钥添加节点。
// 首次运行在当前目录生成 pty_worker.json 与 key.txt，之后每次启动读取。
package localcfg

import (
	"fmt"
	"log"
	"strings"

	"xuantong/sdk/routes"
	"xuantong/sdk/workersdk"
)

// ConfigFile 是默认的配置文件名。
//
// 六个节点共用同一个配置文件名：每个进程在自己的目录里持有一份，
// 目录彼此独立所以名字不会撞，运维只需要记住「config.json」这一个名字。
const ConfigFile = workersdk.ConfigFileName

// LegacyConfigFile 是旧版配置文件名（升级时自动认领）。
const LegacyConfigFile = "pty_worker.json"

// RemovedFlags 是本节点已移除的单项命令行覆盖参数 → 配置文件里的字段路径。
var RemovedFlags = workersdk.RemovedFlags{
	"name":        "name",
	"listen":      "listen",
	"public-addr": "public_addr",
	"rpc-listen":  "rpc_listen",
	"rpc-addr":    "rpc_addr",
}

// Config 是 pty_worker 的全部本地配置。
type Config struct {
	Name       string `json:"name"`        // 节点名（kind 内唯一，master 按名寻址）
	Listen     string `json:"listen"`      // 终端数据面监听地址，如 :27004
	PublicAddr string `json:"public_addr"` // 对外可达地址（浏览器与被控端拨号用），缺省取 listen
	RPCListen  string `json:"rpc_listen"`  // gRPC 监听地址，如 :7930
	RPCAddr    string `json:"rpc_addr"`    // 本机可拨号地址（终端提示用，缺省取 rpc_listen）
	Route      string `json:"route"`       // 随机路由前缀（首次生成时随机，存量配置原样复用）
	RoutePath  string `json:"route_path"`  // 终端端点路径（重启复用，保证已下发的会话地址不失效）
	DB         string `json:"db"`          // 本节点自有库

	Keys Keys `json:"keys"`
}

// Keys 是 pty_worker 持有的密钥。
type Keys struct {
	AccessKey string `json:"access_key"` // 节点接入密钥，即 key.txt 内容（master 调用凭据）
}

// DialAddr 返回 master 拨号本节点的 gRPC 地址。
func (c *Config) DialAddr() string {
	if c.RPCAddr != "" {
		return c.RPCAddr
	}
	return dialableAddr(c.RPCListen)
}

// TerminalWSAddr 返回终端端点的对外 WebSocket 地址（不含查询串）。
// 浏览器与被控端各自拼 ?id=<会话ID>&type=c|t&key=<凭证> 接入。
//
// 地址形如 ws://1.2.3.4:27004/pty/<uuid>：scheme 固定 ws（终端数据面走明文，
// 与 fileworker 操作员直传面现状一致），路径是本节点的随机路由。
func (c *Config) TerminalWSAddr() string {
	addr := strings.TrimSpace(c.PublicAddrValue())
	if addr == "" {
		return ""
	}
	// 已带 scheme 的原样保留（便于将来走 wss 反代）
	if strings.Contains(addr, "://") {
		return addr + c.RoutePath
	}
	return "ws://" + addr + c.RoutePath
}

// PublicAddrValue 返回对外可达地址（缺省由 listen 推导）。
func (c *Config) PublicAddrValue() string {
	if c.PublicAddr != "" {
		return c.PublicAddr
	}
	return workersdk.DefaultPublicAddr(c.Listen)
}

// dialableAddr 把 ":7930" 这类仅监听地址补成可拨号地址（缺省 127.0.0.1）；
// 跨机部署必须在配置里显式写 rpc_addr。
func dialableAddr(listen string) string {
	if strings.HasPrefix(listen, ":") {
		return "127.0.0.1" + listen
	}
	return listen
}

// LoadOrCreate 读取本地配置；不存在则生成一份，并确保 key.txt 存在。
// keyCreated 为 true 表示本次新生成了接入密钥。sets 是 --set 通用覆盖。
//
// 升级路径：目标配置不存在而旧版配置文件在，则认领旧文件——认领是复制，
// 旧文件原地保留（回滚到旧版本二进制时它读的还是旧文件名）。
func LoadOrCreate(path string, sets ...string) (cfg *Config, keyCreated bool, err error) {
	if _, adopted, err := workersdk.AdoptLegacyConfig(path, LegacyConfigFile); err != nil {
		return nil, false, err
	} else if adopted {
		log.Printf("已认领旧配置文件为 %s（旧文件保留，可删除）", path)
	}
	cfg = &Config{}
	if _, err := workersdk.LoadConfigWithSets(path, cfg, cfg.applyDefaults, sets); err != nil {
		return nil, false, err
	}
	accessKey, keyCreated, err := workersdk.EnsureAccessKey(workersdk.KeyPath(path), cfg.Keys.AccessKey)
	if err != nil {
		return nil, false, err
	}
	if accessKey != cfg.Keys.AccessKey {
		cfg.Keys.AccessKey = accessKey
		if err := cfg.Save(path); err != nil {
			return nil, false, err
		}
	}
	return cfg, keyCreated, nil
}

// Save 把配置写回磁盘（0600：含接入密钥）。
func (c *Config) Save(path string) error {
	return workersdk.SaveConfig(path, c)
}

// RegenKey 重新生成接入密钥：更新配置并覆写 key.txt。
// 旋转后旧密钥立即失效；重启本节点后需在 master 前端用新密钥重新添加。
func (c *Config) RegenKey(path string) error {
	key, err := workersdk.RegenAccessKey(workersdk.KeyPath(path))
	if err != nil {
		return err
	}
	c.Keys.AccessKey = key
	return c.Save(path)
}

// applyDefaults 补齐缺省项。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("pty_worker")
	}
	if c.Listen == "" {
		c.Listen = ":27004"
	}
	if c.RPCListen == "" {
		c.RPCListen = ":7930"
	}
	if c.DB == "" {
		c.DB = "pty_worker.db"
	}
	if c.Route == "" {
		// 已有终端端点路径时从中回填前缀，避免前缀与存量地址不一致；
		// 只有路径也为空（全新配置）时才生成随机前缀。
		if c.RoutePath != "" {
			c.Route = routes.PrefixOf(c.RoutePath)
		}
		if c.Route == "" {
			c.Route = routes.RandomPrefix()
		}
	}
	// 终端端点只挂 1 条随机路由：重启必须复用同一路径，
	// 否则已下发给被控端的会话地址会失效。
	if c.RoutePath == "" {
		c.RoutePath = routes.Generate(c.Route, 1)[0]
	} else if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("终端端点路径必须以 / 开头：%s", c.RoutePath)
	}
	return nil
}

// KeyPath 返回与配置文件同目录的 key.txt 路径（对外透传，便于入口日志）。
func KeyPath(configPath string) string {
	return workersdk.KeyPath(configPath)
}
