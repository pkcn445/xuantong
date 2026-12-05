// Package localcfg 管理 nc_worker 自己的本地配置（nc_worker.json）与接入密钥（key.txt）。
//
// nc_worker 是 nc 监听器节点：在部署配置的多个裸 TCP 端口上接管 nc 反弹 shell，
// 并为操作员提供独立的 HTTP/WebSocket 终端数据面。它不读 master 的配置，也不依赖
// master 存活；启动时不注册，由操作员在 master 前端按 IP、gRPC 端口与终端输出的
// 16 位接入密钥添加节点。
//
// 首次运行在当前目录生成 nc_worker.json 与 key.txt，之后每次启动读取。
package localcfg

import (
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	"xuantong/sdk/routes"
	"xuantong/sdk/workersdk"
)

// ConfigFile 是默认的配置文件名。
//
// 六个节点共用同一个配置文件名：每个进程在自己的目录里持有一份，
// 目录彼此独立所以名字不会撞，运维只需要记住「config.json」这一个名字。
const ConfigFile = workersdk.ConfigFileName

// LegacyConfigFile 是旧版配置文件名（升级时自动认领）。
const LegacyConfigFile = "nc_worker.json"

// RemovedFlags 是本节点已移除的单项命令行覆盖参数 → 配置文件里的字段路径。
var RemovedFlags = workersdk.RemovedFlags{
	"name":        "name",
	"listen":      "listen",
	"public-addr": "public_addr",
	"shell-bind":  "shell_bind",
	"shell-ports": "shell_ports",
	"rpc-listen":  "rpc_listen",
	"rpc-addr":    "rpc_addr",
}

// 凭证与滚动缓存的默认值/边界。
const (
	defaultOperatorTTL = 60 * time.Second
	minOperatorTTL     = 10 * time.Second
	maxOperatorTTL     = 10 * time.Minute
	defaultScrollback  = 64 * 1024
	minScrollback      = 4 * 1024
	maxScrollback      = 4 * 1024 * 1024
)

// Config 是 nc_worker 的全部本地配置。
type Config struct {
	Name       string `json:"name"`        // 节点名（kind 内唯一，master 按名寻址）
	Listen     string `json:"listen"`      // 操作员 HTTP/WS 数据面监听地址，如 :27005
	PublicAddr string `json:"public_addr"` // 操作员数据面对外地址（浏览器拨号用），缺省取 listen

	ShellBind  string `json:"shell_bind"`  // 裸 TCP 反弹监听绑定地址，如 0.0.0.0
	ShellPorts []int  `json:"shell_ports"` // 裸 TCP 反弹监听端口，可多个

	RPCListen string `json:"rpc_listen"` // gRPC 监听地址，如 :7940
	RPCAddr   string `json:"rpc_addr"`   // master 拨号本节点的地址，缺省取 rpc_listen
	Route     string `json:"route"`      // 随机路由前缀（首次生成时随机，存量配置原样复用）
	RoutePath string `json:"route_path"` // 终端端点路径（重启复用）
	DB        string `json:"db"`         // 本节点自有库（nc_host + system_log）

	OperatorTTLSeconds int `json:"operator_ttl_seconds"` // 操作员凭证配对窗口
	ScrollbackBytes    int `json:"scrollback_bytes"`     // 每连接输出滚动缓存上限

	Keys Keys `json:"keys"`
}

// Keys 是 nc_worker 持有的密钥。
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

// PublicAddrValue 返回操作员数据面的对外可达地址（缺省由 listen 推导）。
func (c *Config) PublicAddrValue() string {
	if c.PublicAddr != "" {
		return c.PublicAddr
	}
	return workersdk.DefaultPublicAddr(c.Listen)
}

// OperatorWSAddr 返回终端端点的对外 WebSocket 地址（不含查询串）。
// 地址形如 ws://1.2.3.4:27005/nc/<uuid>：scheme 固定 ws（与 pty/file 的操作员面现状一致），
// 路径是本节点的随机路由。已带 scheme 的 public_addr 原样保留（便于将来走 wss 反代）。
func (c *Config) OperatorWSAddr() string {
	addr := strings.TrimSpace(c.PublicAddrValue())
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr + c.RoutePath
	}
	return "ws://" + addr + c.RoutePath
}

// ShellListenAddrs 返回所有反弹端口的监听地址（bind:port）。
func (c *Config) ShellListenAddrs() []string {
	out := make([]string, 0, len(c.ShellPorts))
	for _, port := range c.ShellPorts {
		out = append(out, net.JoinHostPort(c.ShellBind, strconv.Itoa(port)))
	}
	return out
}

// OperatorTTL 返回操作员凭证配对窗口（已按边界收敛）。
func (c *Config) OperatorTTL() time.Duration {
	ttl := time.Duration(c.OperatorTTLSeconds) * time.Second
	if ttl < minOperatorTTL {
		return minOperatorTTL
	}
	if ttl > maxOperatorTTL {
		return maxOperatorTTL
	}
	return ttl
}

// Scrollback 返回每连接的输出滚动缓存上限（已按边界收敛）。
func (c *Config) Scrollback() int {
	n := c.ScrollbackBytes
	if n < minScrollback {
		return defaultScrollback
	}
	if n > maxScrollback {
		return maxScrollback
	}
	return n
}

// ParseShellPorts 解析命令行/配置里的端口列表，支持 "4444,5555"、":4444"、
// "0.0.0.0:4444" 等写法；返回去重后的端口（保序）。
func ParseShellPorts(raw string) ([]int, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) == 0 {
		return nil, fmt.Errorf("反弹端口不能为空")
	}
	seen := make(map[int]bool, len(fields))
	out := make([]int, 0, len(fields))
	for _, field := range fields {
		p := strings.TrimSpace(field)
		if p == "" {
			continue
		}
		if i := strings.LastIndexByte(p, ':'); i >= 0 {
			p = p[i+1:]
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("反弹端口 %q 不是整数", field)
		}
		if n < 1 || n > 65535 {
			return nil, fmt.Errorf("反弹端口 %d 超出 1–65535", n)
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("反弹端口不能为空")
	}
	return out, nil
}

// Validate 校验端口配置：至少一个反弹端口、范围合法、不重复，
// 且不得与操作员数据面/gRPC 端口冲突。
func (c *Config) Validate() error {
	opPort, err := portOf(c.Listen)
	if err != nil {
		return fmt.Errorf("操作员数据面监听地址非法（%s）：%w", c.Listen, err)
	}
	rpcPort, err := portOf(c.RPCListen)
	if err != nil {
		return fmt.Errorf("gRPC 监听地址非法（%s）：%w", c.RPCListen, err)
	}
	if len(c.ShellPorts) == 0 {
		return fmt.Errorf("至少需要一个反弹监听端口")
	}
	seen := make(map[int]bool, len(c.ShellPorts))
	for _, p := range c.ShellPorts {
		if p < 1 || p > 65535 {
			return fmt.Errorf("反弹端口 %d 超出 1–65535", p)
		}
		if seen[p] {
			return fmt.Errorf("反弹端口 %d 重复", p)
		}
		if p == opPort {
			return fmt.Errorf("反弹端口 %d 与操作员数据面端口冲突", p)
		}
		if p == rpcPort {
			return fmt.Errorf("反弹端口 %d 与 gRPC 端口冲突", p)
		}
		seen[p] = true
	}
	if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("终端端点路径必须以 / 开头：%s", c.RoutePath)
	}
	return nil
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
		c.Name = workersdk.DefaultName("nc_worker")
	}
	if c.Listen == "" {
		c.Listen = ":27005"
	}
	if c.ShellBind == "" {
		c.ShellBind = "0.0.0.0"
	}
	if len(c.ShellPorts) == 0 {
		c.ShellPorts = []int{4444}
	}
	if c.RPCListen == "" {
		c.RPCListen = ":7940"
	}
	if c.DB == "" {
		c.DB = "nc_worker.db"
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
	// 终端端点只挂 1 条随机路由：重启必须复用同一路径。
	if c.RoutePath == "" {
		c.RoutePath = routes.Generate(c.Route, 1)[0]
	} else if !strings.HasPrefix(c.RoutePath, "/") {
		return fmt.Errorf("终端端点路径必须以 / 开头：%s", c.RoutePath)
	}
	if c.OperatorTTLSeconds <= 0 {
		c.OperatorTTLSeconds = int(defaultOperatorTTL / time.Second)
	}
	if c.ScrollbackBytes <= 0 {
		c.ScrollbackBytes = defaultScrollback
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

// dialableAddr 把 ":7940" 这类仅监听地址补成可拨号地址（缺省 127.0.0.1）。
func dialableAddr(listen string) string {
	if strings.HasPrefix(listen, ":") {
		return "127.0.0.1" + listen
	}
	return listen
}
