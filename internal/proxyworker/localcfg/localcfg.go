// Package localcfg 管理 proxy_worker 自己的本地配置（proxy_worker.json）与接入密钥（key.txt）。
//
// proxy_worker 是端口转发代理节点：统一管理多条固定目标转发，为每条转发绑定
// 操作员指定的监听端口并生成 16 位访问 key；后门凭 0xB5 任务主动出站连接本节点
// 的控制 WebSocket，外部客户端接入监听端口时经加密数据通道到达目标。
//
// 它不读 master 的配置，也不依赖 master 存活；启动时不注册，由操作员在 master
// 前端按 IP、gRPC 端口与终端输出的 16 位接入密钥添加节点。
//
// 首次运行在当前目录生成 proxy_worker.json 与 key.txt，之后每次启动读取。
package localcfg

import (
	"fmt"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"

	"xuantong/sdk/routes"
	"xuantong/sdk/util"
	"xuantong/sdk/workersdk"
)

// ConfigFile 是默认的配置文件名。
//
// 六个节点共用同一个配置文件名：每个进程在自己的目录里持有一份，
// 目录彼此独立所以名字不会撞，运维只需要记住「config.json」这一个名字。
const ConfigFile = workersdk.ConfigFileName

// LegacyConfigFile 是旧版配置文件名（升级时自动认领）。
const LegacyConfigFile = "proxy_worker.json"

// RemovedFlags 是本节点已移除的单项命令行覆盖参数 → 配置文件里的字段路径。
var RemovedFlags = workersdk.RemovedFlags{
	"name":                "name",
	"listen":              "listen",
	"public-addr":         "public_addr",
	"forward-bind":        "forward_bind",
	"forward-public-host": "forward_public_host",
	"port-min":            "port_min",
	"port-max":            "port_max",
	"rpc-listen":          "rpc_listen",
	"rpc-addr":            "rpc_addr",
}

// 转发端口区间的默认值。
//
// 缺省不再要求部署期为每条转发预留端口：区间只约束「允许绑定的范围」，
// 具体端口由节点按 ProbePort 推荐、操作员可改。存量配置显式写了
// port_min/port_max（例如 Docker 部署的 30000–30099）时沿用原值。
const (
	defaultPortMin = 20000
	defaultPortMax = 60000
)

// Config 是 proxy_worker 的全部本地配置。
type Config struct {
	Name       string `json:"name"`        // 节点名（kind 内唯一，master 按名寻址）
	Listen     string `json:"listen"`      // 控制/数据 HTTP 与 WebSocket 监听地址，如 :27006
	PublicAddr string `json:"public_addr"` // 数据面对外地址（后门拨号用），缺省由 listen 推导

	ForwardBind       string `json:"forward_bind"`        // 转发监听绑定地址，如 0.0.0.0
	ForwardPublicHost string `json:"forward_public_host"` // 外部访问转发端口时使用的对外主机；缺省取 public_addr 的 host
	PortMin           int    `json:"port_min"`            // 允许创建的监听端口下限
	PortMax           int    `json:"port_max"`            // 允许创建的监听端口上限

	RPCListen string `json:"rpc_listen"` // gRPC 监听地址，如 :7950
	RPCAddr   string `json:"rpc_addr"`   // master 拨号本节点的地址，缺省取 rpc_listen
	Route     string `json:"route"`      // 随机路由前缀（首次生成时随机，存量配置原样复用）
	RoutePath string `json:"route_path"` // 隧道端点路径（重启复用）
	DB        string `json:"db"`         // 本节点自有库（proxy_forward + system_log）

	Keys Keys `json:"keys"`
}

// Keys 是 proxy_worker 持有的密钥。
type Keys struct {
	// LocalKey 是本节点自持的落库加密密钥（16 位）：只用于加密本节点库里
	// 的转发密钥密文，不与任何其它进程共享、不需要跨节点对齐。
	LocalKey  string `json:"local_key"`
	AccessKey string `json:"access_key"` // 节点接入密钥，即 key.txt 内容（master 调用凭据）
}

// DialAddr 返回 master 拨号本节点的 gRPC 地址。
func (c *Config) DialAddr() string {
	if c.RPCAddr != "" {
		return c.RPCAddr
	}
	return dialableAddr(c.RPCListen)
}

// PublicAddrValue 返回数据面的对外可达地址（缺省由 listen 推导）。
func (c *Config) PublicAddrValue() string {
	if c.PublicAddr != "" {
		return c.PublicAddr
	}
	return workersdk.DefaultPublicAddr(c.Listen)
}

// ControlWSAddr 返回控制/数据隧道的对外 WebSocket 地址（不含查询串）。
// 地址形如 ws://1.2.3.4:27006/<prefix>/<uuid>；已带 scheme 的 public_addr
// 原样保留（便于将来走 wss 反代）。
func (c *Config) ControlWSAddr() string {
	addr := strings.TrimSpace(c.PublicAddrValue())
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr + c.RoutePath
	}
	return "ws://" + addr + c.RoutePath
}

// ForwardBindValue 返回转发监听的绑定地址。
func (c *Config) ForwardBindValue() string {
	if strings.TrimSpace(c.ForwardBind) == "" {
		return "0.0.0.0"
	}
	return strings.TrimSpace(c.ForwardBind)
}

// ForwardPublicHostValue 返回外部访问转发端口时使用的对外主机：
// 优先使用配置值；缺省取 public_addr 的 host 部分；若 host 为空或通配地址
// （0.0.0.0 / ::），回退到本机出口 IP，避免列表展示不可访问的地址。
func (c *Config) ForwardPublicHostValue() string {
	if h := strings.TrimSpace(c.ForwardPublicHost); h != "" {
		return h
	}
	addr := strings.TrimSpace(c.PublicAddrValue())
	if addr != "" {
		if strings.Contains(addr, "://") {
			if u, err := url.Parse(addr); err == nil && u.Hostname() != "" {
				return u.Hostname()
			}
		}
		if host, _, err := net.SplitHostPort(addr); err == nil && host != "" && host != "0.0.0.0" && host != "::" {
			return host
		}
	}
	return workersdk.OutboundIP()
}

// AccessAddr 返回某监听端口的外部访问地址 host:port。
func (c *Config) AccessAddr(port int) string {
	return net.JoinHostPort(c.ForwardPublicHostValue(), strconv.Itoa(port))
}

// Validate 校验配置：监听地址合法、端口区间合法、路由路径以 / 开头、
// 后门通讯密钥为 16 位（AESEncrypt 对非 16 位会 panic）。
func (c *Config) Validate() error {
	if _, err := portOf(c.Listen); err != nil {
		return fmt.Errorf("数据面监听地址非法（%s）：%w", c.Listen, err)
	}
	if _, err := portOf(c.RPCListen); err != nil {
		return fmt.Errorf("gRPC 监听地址非法（%s）：%w", c.RPCListen, err)
	}
	if strings.TrimSpace(c.ForwardBindValue()) == "" {
		return fmt.Errorf("转发绑定地址不能为空")
	}
	if c.PortMin < 1 || c.PortMin > 65535 {
		return fmt.Errorf("转发端口下限 %d 超出 1–65535", c.PortMin)
	}
	if c.PortMax < 1 || c.PortMax > 65535 {
		return fmt.Errorf("转发端口上限 %d 超出 1–65535", c.PortMax)
	}
	if c.PortMin > c.PortMax {
		return fmt.Errorf("转发端口下限 %d 大于上限 %d", c.PortMin, c.PortMax)
	}
	if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("隧道端点路径必须以 / 开头：%s", c.RoutePath)
	}
	if len(c.Keys.LocalKey) != 16 {
		return fmt.Errorf("节点本地密钥 keys.local_key 必须为 16 位（当前 %d 位）", len(c.Keys.LocalKey))
	}
	return nil
}

// PortInRange 判断端口是否在配置区间内。
func (c *Config) PortInRange(port int) bool {
	return port >= c.PortMin && port <= c.PortMax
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
	if err := cfg.Validate(); err != nil {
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
		c.Name = workersdk.DefaultName("proxy_worker")
	}
	if c.Listen == "" {
		c.Listen = ":27006"
	}
	if c.ForwardBind == "" {
		c.ForwardBind = "0.0.0.0"
	}
	if c.PortMin <= 0 {
		c.PortMin = defaultPortMin
	}
	if c.PortMax <= 0 {
		c.PortMax = defaultPortMax
	}
	if c.RPCListen == "" {
		c.RPCListen = ":7950"
	}
	if c.DB == "" {
		c.DB = "proxy_worker.db"
	}
	if c.Route == "" {
		if c.RoutePath != "" {
			c.Route = routes.PrefixOf(c.RoutePath)
		}
		if c.Route == "" {
			c.Route = routes.RandomPrefix()
		}
	}
	if c.RoutePath == "" {
		c.RoutePath = routes.Generate(c.Route, 1)[0]
	} else if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("隧道端点路径必须以 / 开头：%s", c.RoutePath)
	}
	if c.Keys.LocalKey == "" {
		// 节点本地密钥：只保护本节点库里的转发密钥密文，首启随机生成后固定。
		c.Keys.LocalKey = util.RandomKey(16)
	}
	return nil
}

// KeyPath 返回与配置文件同目录的 key.txt 路径（对外透传，便于入口日志）。
func KeyPath(configPath string) string {
	return workersdk.KeyPath(configPath)
}

// portOf 从 "host:port" 中取端口。
func portOf(listen string) (int, error) {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return 0, fmt.Errorf("端口 %q 不是整数", port)
	}
	if n < 1 || n > 65535 {
		return 0, fmt.Errorf("端口 %d 超出 1–65535", n)
	}
	return n, nil
}

// dialableAddr 把 ":7950" 这类仅监听地址补成可拨号地址（缺省 127.0.0.1）。
func dialableAddr(listen string) string {
	if strings.HasPrefix(listen, ":") {
		return "127.0.0.1" + listen
	}
	return listen
}
