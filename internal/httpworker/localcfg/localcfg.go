// Package localcfg 管理 http_bind_worker 自己的本地配置（http_bind_worker.json）与接入密钥（key.txt）。
//
// http_bind_worker 是 http 监视器 worker：路由、密钥、数据库、编译工具链都由自己持有，
// 既不读 master 的配置，也不依赖 master 存活；启动时不注册，由操作员在 master 前端添加节点。
// 首次运行在当前目录生成 http_bind_worker.json 与 key.txt，之后每次启动读取。
//
// key.txt 里是一个 16 位随机字符串（access_key），是 master 调用本节点 RPC 的凭据；
// worker 每次启动都会把它输出到终端，操作员在前端添加节点时录入。
package localcfg

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"xuantong/pkg/beaconprofile"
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
const LegacyConfigFile = "http_bind_worker.json"

// RemovedFlags 是本节点已移除的单项命令行覆盖参数 → 配置文件里的字段路径。
//
// 这些参数都改在配置文件里设置；注册它们只是为了给出可读的迁移提示
// （Go 的 flag 包默认只会报 "flag provided but not defined"）。
var RemovedFlags = workersdk.RemovedFlags{
	"name":        "name",
	"listen":      "listen",
	"public-addr": "public_addr",
	"rpc-listen":  "rpc_listen",
	"rpc-addr":    "rpc_addr",
	"protocol":    "protocol",
	"beacons-dir": "builder.beacons_dir",
}

// DefaultDBFile 是默认的库文件名。
const DefaultDBFile = "http_bind_worker.db"

// 旧版（c2worker）使用的文件名。升级时一次性更名到新名——
// 控制面路由在旧配置里已经生成，重新生成会让已编译的后门全部失联。
const (
	legacyConfigFile = "c2worker.json"
	legacyDBFile     = "c2worker.db"
	legacyBeaconsDir = "internal/c2worker/builder/beacons"
)

// Config 是 http_bind_worker 的全部本地配置。
type Config struct {
	Name       string   `json:"name"`        // 节点名（kind 内唯一，master 按名寻址）
	Protocol   string   `json:"protocol"`    // 指令传输协议：http（websocket/tcp 预留）
	Listen     string   `json:"listen"`      // 后门回连监听地址，如 :27001
	PublicAddr string   `json:"public_addr"` // 写入后门的公网地址，如 1.2.3.4:27001
	RPCListen  string   `json:"rpc_listen"`  // gRPC 监听地址，如 :7910
	RPCAddr    string   `json:"rpc_addr"`    // 本机可拨号地址（终端提示用，缺省取 rpc_listen）
	Route      string   `json:"route"`       // 随机路由前缀（首次生成时随机，存量配置原样复用）
	Routes     []string `json:"routes"`      // 控制面随机路由（6 条，写入后门 API）
	DB         string   `json:"db"`          // 本节点的主机/任务库
	CertDir    string   `json:"cert_dir"`    // 控制面自签证书与后门 RSA 私钥目录
	SleepTime  string   `json:"sleep_time"`  // 后门默认心跳秒数（与 profile.scheduler.sleep_seconds 同步）
	BaiduYun   string   `json:"baidu_yun"`   // 云函数回连地址（编译请求未指定时用，可留空）

	Profile beaconprofile.Profile `json:"profile"` // 控制面可塑形 profile（并入本配置，不单独落文件）

	// ProfileApplied 是上次实际生效的 profile 快照，由节点自己在启动时写入。
	//
	// 塑形配置由部署者在本机配置里维护，改动只在重启后生效。对称字段
	// （挂载前缀、信封字段名、编码、状态码等）一旦变更，存量载荷会失联——
	// 节点启动时拿它与当前 profile 比对，把失联后果写进系统日志。
	// 指针为 nil 表示还没有快照（首次启动），不做比对。
	ProfileApplied *beaconprofile.Profile `json:"profile_applied,omitempty"`

	Keys    Keys    `json:"keys"`
	Builder Builder `json:"builder"`
	Limits  Limits  `json:"limits"`
	Lateral Lateral `json:"lateral"`
}

// Lateral 是横向链路的本地配置（additive）。
type Lateral struct {
	// Route 是中继 WebSocket 的随机路径；与控制面 API[] 无关，不写入后门。
	Route             string `json:"route"`
	MaxLinks          int    `json:"max_links"`
	MaxDepth          int    `json:"max_depth"`
	MaxStreams        int    `json:"max_streams"`
	PendingTTLSeconds int    `json:"pending_ttl_seconds"`
	OfflineTTLSeconds int    `json:"offline_ttl_seconds"`
	Relay             Relay  `json:"relay"`
}

// Relay 是叶子数据面中转配置；默认关闭。
type Relay struct {
	Enabled           bool     `json:"enabled"`
	Allow             []string `json:"allow"`
	MaxStreams        int      `json:"max_streams"`
	MaxBytesPerStream int64    `json:"max_bytes_per_stream"`
}

// RelayAllowRule 是一条解析后的 `lateral.relay.allow` 白名单规则。
//
// 支持的写法（见 design §5）：
//
//   - CIDR：`10.0.0.0/8`，任意端口；
//   - CIDR:port：`10.0.0.0/8:27003`；
//   - host:port：`192.168.1.5:27003`；
//   - host:portStart-portEnd：`192.168.1.5:27003-27010`；
//   - *:port：`*:27003`，任意主机、指定端口（也接受端口段 `*:8000-8010`）。
//
// 裸 CIDR 表示任意端口；除此之外的裸地址必须显式写端口。
//
// IPv6 目标用 `[addr]:port`，IPv6 CIDR 用 `[cidr]:port`。host 写域名时只做
// 大小写不敏感的字面匹配（匹配阶段不解析 DNS，避免阻塞与解析漂移）；
// IP 与 CIDR 按地址比较。
type RelayAllowRule struct {
	wildcard  bool
	host      string
	ipnet     *net.IPNet
	portStart int
	portEnd   int
}

// ParseRelayAllow 解析并校验白名单条目；任一条非法即返回错误（fail-closed）。
func ParseRelayAllow(entries []string) ([]RelayAllowRule, error) {
	rules := make([]RelayAllowRule, 0, len(entries))
	for i, entry := range entries {
		rule, err := parseRelayAllowEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条 %q：%w", i+1, strings.TrimSpace(entry), err)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// AllowRules 解析本节点配置的白名单；未启用中转时返回空（调用方按拒绝处理）。
func (r Relay) AllowRules() ([]RelayAllowRule, error) {
	return ParseRelayAllow(r.Allow)
}

// Validate 校验 relay 段：白名单条目必须能被解析。非法条目让节点在启动期
// 失败，而不是运行时静默忽略——运维以为放行的目标被拒会很难排查。
func (r Relay) Validate() error {
	if _, err := ParseRelayAllow(r.Allow); err != nil {
		return err
	}
	return nil
}

// MatchRelayAllow 判断目标 `host:port` 是否命中任一条白名单规则。
//
// target MUST 是形如 `host:port` / `[ipv6]:port` 的精确地址；解析不了
// 一律按未命中处理（fail-closed）。
func MatchRelayAllow(rules []RelayAllowRule, target string) bool {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(target))
	if err != nil || strings.TrimSpace(host) == "" {
		return false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	for _, rule := range rules {
		if rule.match(host, port) {
			return true
		}
	}
	return false
}

func (r RelayAllowRule) match(host string, port int) bool {
	if port < r.portStart || port > r.portEnd {
		return false
	}
	if r.wildcard {
		return true
	}
	if r.ipnet != nil {
		ip := net.ParseIP(strings.Trim(host, "[]"))
		return ip != nil && r.ipnet.Contains(ip)
	}
	return strings.EqualFold(r.host, host)
}

// parseRelayAllowEntry 解析一条白名单条目。
func parseRelayAllowEntry(entry string) (RelayAllowRule, error) {
	e := strings.TrimSpace(entry)
	if e == "" {
		return RelayAllowRule{}, fmt.Errorf("条目为空")
	}
	if strings.ContainsAny(e, " \t\r\n") {
		return RelayAllowRule{}, fmt.Errorf("含空白字符")
	}
	host, portPart, hasPort, err := splitAllowHostPort(e)
	if err != nil {
		return RelayAllowRule{}, err
	}
	start, end, err := parseAllowPortRange(portPart)
	if err != nil {
		return RelayAllowRule{}, err
	}
	rule := RelayAllowRule{portStart: start, portEnd: end}
	switch {
	case host == "*":
		// 通配主机必须带端口：裸 `*` 等于放行全部目标，属于明显误写。
		if !hasPort {
			return RelayAllowRule{}, fmt.Errorf("通配主机 * 必须指定端口")
		}
		rule.wildcard = true
	case strings.Contains(host, "/"):
		_, ipnet, perr := net.ParseCIDR(host)
		if perr != nil {
			return RelayAllowRule{}, fmt.Errorf("CIDR 非法：%q", host)
		}
		rule.ipnet = ipnet
	default:
		if strings.ContainsAny(host, "*[]|") {
			return RelayAllowRule{}, fmt.Errorf("主机名非法：%q", host)
		}
		if !hasPort {
			// 无端口的裸地址没有意义（不表示任意端口），要求显式写端口：
			// 误写会静默放大放行范围。任意端口只允许用裸 CIDR 表达。
			return RelayAllowRule{}, fmt.Errorf("主机 %q 缺少端口（任意端口请用 CIDR）", host)
		}
		if ip := net.ParseIP(host); ip != nil {
			rule.ipnet = singleIPNet(ip)
			return rule, nil
		}
		if len(host) > 253 {
			return RelayAllowRule{}, fmt.Errorf("主机名过长")
		}
		rule.host = strings.ToLower(host)
	}
	return rule, nil
}

// splitAllowHostPort 拆出条目里的主机与端口段。
//
// hasPort 区分「显式写了端口」与「裸 CIDR（任意端口）」两种情况。
func splitAllowHostPort(e string) (host, portPart string, hasPort bool, err error) {
	if strings.HasPrefix(e, "[") {
		idx := strings.LastIndexByte(e, ']')
		if idx < 0 {
			return "", "", false, fmt.Errorf("缺少 ]")
		}
		host = e[1:idx]
		rest := e[idx+1:]
		if host == "" {
			return "", "", false, fmt.Errorf("主机为空")
		}
		switch {
		case rest == "":
			return host, "", false, nil
		case strings.HasPrefix(rest, ":") && len(rest) > 1:
			return host, rest[1:], true, nil
		default:
			return "", "", false, fmt.Errorf("IPv6 地址格式应为 [地址]:端口")
		}
	}
	switch strings.Count(e, ":") {
	case 0:
		return e, "", false, nil
	case 1:
		i := strings.IndexByte(e, ':')
		host, portPart = e[:i], e[i+1:]
		if host == "" || portPart == "" {
			return "", "", false, fmt.Errorf("host:port 不完整")
		}
		return host, portPart, true, nil
	default:
		// 无方括号的裸 IPv6 CIDR（如 2001:db8::/64）按任意端口受理；
		// 裸 IPv6 地址与带端口的 IPv6 都要求方括号写法。
		if _, _, perr := net.ParseCIDR(e); perr == nil {
			return e, "", false, nil
		}
		return "", "", false, fmt.Errorf("IPv6 地址请用 [地址]:端口 形式")
	}
}

// parseAllowPortRange 解析端口段：空 = 任意端口；`80`；`8000-8100`。
func parseAllowPortRange(s string) (start, end int, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 1, 65535, nil
	}
	parts := strings.SplitN(s, "-", 2)
	start, err = strconv.Atoi(parts[0])
	if err != nil || start < 1 || start > 65535 {
		return 0, 0, fmt.Errorf("端口非法：%q", s)
	}
	end = start
	if len(parts) == 2 {
		end, err = strconv.Atoi(parts[1])
		if err != nil || end < 1 || end > 65535 || end < start {
			return 0, 0, fmt.Errorf("端口段非法：%q", s)
		}
	}
	return start, end, nil
}

// singleIPNet 把一个 IP 表示成 /32 或 /128 网段，便于与 CIDR 统一匹配。
func singleIPNet(ip net.IP) *net.IPNet {
	if v4 := ip.To4(); v4 != nil {
		return &net.IPNet{IP: v4, Mask: net.CIDRMask(32, 32)}
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)}
}

// ApplyDefaults 补齐横向链路缺省值。
func (l *Lateral) ApplyDefaults() {
	if l.Route == "" {
		l.Route = "/" + routes.RandomPrefix() + "/" + util.CreateUUID()
	}
	if l.MaxLinks <= 0 {
		l.MaxLinks = 64
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = 4
	}
	if l.MaxStreams <= 0 {
		l.MaxStreams = 32
	}
	if l.PendingTTLSeconds <= 0 {
		l.PendingTTLSeconds = 3600
	}
	if l.OfflineTTLSeconds <= 0 {
		l.OfflineTTLSeconds = 86400
	}
	if l.Relay.MaxStreams <= 0 {
		l.Relay.MaxStreams = 16
	}
	if l.Relay.MaxBytesPerStream <= 0 {
		l.Relay.MaxBytesPerStream = 1 << 30
	}
}

// Limits 是监听器自身的容量上限。
//
// 这两个值与部署规模相关（管多少台受控主机、监听器是否暴露在公网），
// 因此做成可配置项，而不是写死在代码里。它们不进 profile——profile 会渲染进
// 后门配置，与监听器自身的容量无关。
type Limits struct {
	// MaxSessions 是内存中的活跃会话数上限；超限时淘汰最久未见心跳者。
	MaxSessions int `json:"max_sessions"`
	// MaxHosts 是受控主机台账的行数上限；超限时先清理最久未上线的离线主机行，
	// 仍放不下则拒绝为新标识建行。
	MaxHosts int `json:"max_hosts"`
}

// 容量上限的缺省值。
const (
	// DefaultMaxSessions 是活跃会话数缺省上限。
	DefaultMaxSessions = 4096
	// DefaultMaxHosts 是受控主机台账行数缺省上限。
	DefaultMaxHosts = 20000
)

// Keys 是 http_bind_worker 持有的密钥。
type Keys struct {
	AccessKey string `json:"access_key"` // 节点接入密钥，即 key.txt 内容（master 调用凭据）
	// PayloadSecret 是监听器秘密（32 字节随机，hex 存储）：编译期用它从
	// 载荷标识派生载荷密钥，握手时用它重新派生并校验载荷证明。
	//
	// 它只保存在本节点配置里，不进后门配置、不进 GetStatus 的 meta_json、
	// 不进日志。**绝不轮换**：轮换会让全部存量载荷的证明校验失败。
	PayloadSecret string `json:"payload_secret"`
}

// Builder 是后门编译工具链配置（编译在本节点执行）。
type Builder struct {
	Go         string `json:"go"`
	Garble     string `json:"garble"`
	UPX        string `json:"upx"`
	Mangle     string `json:"mangle"`
	BeaconsDir string `json:"beacons_dir"` // 模板目录，缺省为本节点可执行文件旁的 beacons/
	MingwGCC   string `json:"mingw_gcc"`
	MingwStrip string `json:"mingw_strip"`
	// GoLegacy 是兼容 Windows 7 / Server 2008R2 / 2012 的旧版 Go（≤1.21）。
	//
	// Go 1.21 起链接器把 PE 子系统版本钉到 10.0，Win7(6.1)/2012(6.3) 在加载
	// 阶段直接拒绝运行；用 1.20 编译出的二进制子系统是 6.1，可在 Win7~Win11
	// 全系运行。为空表示未配置，老系统选项不可选。
	GoLegacy string `json:"go_legacy"`
	// LegacyWindows 为 true 时，所有 Windows 载荷（后门与横向叶子）默认走
	// GoLegacy；为 false 时由生成页的「兼容旧系统」编译选项逐次决定。
	//
	// 横向叶子没有生成页选项，老系统横向必须依赖这个默认值。
	LegacyWindows bool `json:"legacy_windows"`
}

// DialAddr 返回 master 拨号本节点的 gRPC 地址。
func (c *Config) DialAddr() string {
	if c.RPCAddr != "" {
		return c.RPCAddr
	}
	return dialableAddr(c.RPCListen)
}

// dialableAddr 把 ":7910" 这类仅监听地址补成可拨号地址（缺省 127.0.0.1）；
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
// 升级路径：目标配置不存在而旧版配置文件在，则先认领旧文件再读取——
// 认领是复制，旧文件原地保留（回滚到旧版本二进制时它读的还是旧文件名），
// 控制面路由沿用旧值（路由一变，已编译的后门会全部失联）。
func LoadOrCreate(path string, sets ...string) (cfg *Config, keyCreated bool, err error) {
	if _, adopted, err := workersdk.AdoptLegacyConfig(path, LegacyConfigFile, legacyConfigFile); err != nil {
		return nil, false, err
	} else if adopted {
		log.Printf("已认领旧配置文件为 %s（旧文件保留，可删除）", path)
	}
	cfg = &Config{}
	if _, err := workersdk.LoadConfigWithSets(path, cfg, cfg.applyDefaults, sets); err != nil {
		return nil, false, err
	}
	// 库文件随配置走：旧配置里记的是 c2worker.db，升级时一次性更名
	dbPath, err := migrateLegacyDB(cfg.DB)
	if err != nil {
		return nil, false, err
	}
	if dbPath != cfg.DB {
		cfg.DB = dbPath
		if err := cfg.Save(path); err != nil {
			return nil, false, err
		}
	}
	// 旧配置里的模板目录指向改名前的仓库路径，改名后已失效
	if fixed, ok := migrateLegacyBeaconsDir(cfg.Builder.BeaconsDir); ok {
		cfg.Builder.BeaconsDir = fixed
		if err := cfg.Save(path); err != nil {
			return nil, false, err
		}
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

// migrateLegacyBeaconsDir 把旧配置里指向改名前仓库路径的模板目录换成新路径。
// 旧配置里的 ./internal/c2worker/builder/beacons 在目录更名后已不存在，
// 照抄会导致编译时找不到模板树。
func migrateLegacyBeaconsDir(dir string) (string, bool) {
	if dir == "" || !strings.Contains(dir, legacyBeaconsDir) {
		return dir, false
	}
	if _, err := os.Stat(dir); err == nil {
		return dir, false // 旧路径仍存在，无需改
	}
	fixed := strings.Replace(dir, legacyBeaconsDir, "internal/httpworker/builder/beacons", 1)
	if _, err := os.Stat(fixed); err != nil {
		return dir, false // 新路径也不存在，交给缺省探测
	}
	log.Printf("已迁移模板目录：%s → %s", dir, fixed)
	return fixed, true
}

// migrateLegacyDB 把旧版库文件一次性更名到新名（含 WAL 边车文件）。
// 库内表名不变，升级后主机与任务历史原样保留。返回迁移后的库路径。
func migrateLegacyDB(dbPath string) (string, error) {
	if filepath.Base(dbPath) != legacyDBFile {
		return dbPath, nil // 自定义库名，无需迁移
	}
	newPath := filepath.Join(filepath.Dir(dbPath), DefaultDBFile)
	if _, err := os.Stat(newPath); err == nil {
		return newPath, nil // 新库已存在（升级过一轮），直接用
	}
	if _, err := os.Stat(dbPath); err != nil {
		return newPath, nil // 旧库不存在（全新安装），用新名
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		old := dbPath + suffix
		if _, err := os.Stat(old); err != nil {
			continue
		}
		if err := os.Rename(old, newPath+suffix); err != nil {
			return "", fmt.Errorf("迁移旧库文件 %s 失败：%w", old, err)
		}
	}
	log.Printf("已迁移旧库文件：%s → %s", dbPath, newPath)
	return newPath, nil
}

// Save 把配置写回磁盘（0600：含后门通讯密钥与接入密钥）。
func (c *Config) Save(path string) error {
	return workersdk.SaveConfig(path, c)
}

// PatchConfig 只改配置文件里的一个字段：读回磁盘上的配置 → 改 → 写回。
//
// 节点运行期回写配置必须走这里而不是整份覆盖：配置文件是运维的主编辑面，
// 整份覆盖会把运维在运行期间的手工修改吞掉——塑形配置段尤其经不起，
// 改完发现被悄悄改回去会让人以为自己记错了。
//
// 文件还不存在时以 fallback 为基底（首启尚未落盘的场景）。
func PatchConfig(path string, fallback *Config, patch func(cfg *Config) error) error {
	cfg := &Config{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, cfg); err != nil {
			return fmt.Errorf("配置文件解析失败：%w", err)
		}
	case os.IsNotExist(err):
		if fallback != nil {
			*cfg = *fallback
		}
	default:
		return fmt.Errorf("读取配置文件失败：%w", err)
	}
	if err := patch(cfg); err != nil {
		return err
	}
	return workersdk.SaveConfig(path, cfg)
}

// EnsureBeaconSalt 在正常启动时生成 16 字节随机 salt（32 hex）。
// `--init` 不调用本方法：离线引导只写配置，不生成控制面密钥材料。
func (c *Config) EnsureBeaconSalt() (bool, error) {
	if c.Profile.Crypto.BeaconSalt != "" {
		return false, nil
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return false, err
	}
	c.Profile.Crypto.BeaconSalt = hex.EncodeToString(buf)
	return true, nil
}

// RSAKeyFile 返回控制面握手 RSA 私钥路径。
func (c *Config) RSAKeyFile() string {
	if c.Profile.Crypto.RSAKeyFile != "" {
		return c.Profile.Crypto.RSAKeyFile
	}
	return filepath.Join(c.CertDir, "beacon_rsa.pem")
}

// EnsurePayloadSecret 在正常启动时生成监听器秘密（32 字节随机，hex 存储）。
//
// `--init` 不调用本方法：离线引导只写配置，不生成控制面密钥材料。
// 已有值时原样保留——监听器秘密**绝不轮换**，轮换会让全部存量载荷失效。
func (c *Config) EnsurePayloadSecret() (bool, error) {
	if c.Keys.PayloadSecret != "" {
		return false, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return false, err
	}
	c.Keys.PayloadSecret = hex.EncodeToString(buf)
	return true, nil
}

// PayloadSecretBytes 返回监听器秘密的原始字节；缺失或长度不符时返回错误。
func (c *Config) PayloadSecretBytes() ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(c.Keys.PayloadSecret))
	if err != nil {
		return nil, fmt.Errorf("keys.payload_secret 不是合法十六进制")
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("keys.payload_secret 必须是 32 字节（%d 位 hex）", len(raw)*2)
	}
	return raw, nil
}

// ListenerCertFiles 返回 profile 指定的 TLS 证书；为空时由调用方回退 pbrpc 证书。
func (c *Config) ListenerCertFiles() (certFile, keyFile string) {
	return c.Profile.TLS.CertFile, c.Profile.TLS.KeyFile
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

// applyDefaults 补齐缺省项并做基本校验；返回错误说明配置不可用。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("http_bind_worker")
	}
	if c.Protocol == "" {
		c.Protocol = "http"
	}
	if c.Listen == "" {
		c.Listen = ":27001"
	}
	if c.RPCListen == "" {
		c.RPCListen = ":7910"
	}
	if c.Route == "" {
		// 已有路由时从首条路由回填前缀，避免前缀与存量路由不一致；
		// 只有路由也为空（全新配置）时才生成随机前缀。
		if len(c.Routes) > 0 {
			c.Route = routes.PrefixOf(c.Routes[0])
		}
		if c.Route == "" {
			c.Route = routes.RandomPrefix()
		}
	}
	switch {
	case len(c.Routes) == 0:
		c.Routes = routes.Generate(c.Route, routes.ControlCount)
	case len(c.Routes) != routes.ControlCount:
		// 路由条数不符时绝不静默重生成：路由一变，已编译的后门会全部失联，
		// 且后门侧只会拿到伪装页、没有任何报错。让用户自己决定怎么修。
		return fmt.Errorf("控制面路由应为 %d 条，当前 %d 条；如需重新生成请清空 routes 字段",
			routes.ControlCount, len(c.Routes))
	}
	if c.DB == "" {
		c.DB = "http_bind_worker.db"
	}
	if c.CertDir == "" {
		// 证书目录与配置同处进程目录：统一配置约定后每个进程一个目录，
		// 不再在目录里另起 Config/ 子目录。
		c.CertDir = "./certs"
	}
	// profile 并入本配置：profile 存在时优先，旧 sleep_time 只作为首次升级的输入。
	profilePresent := c.Profile.Present()
	c.Profile.ApplyDefaults()
	if !profilePresent {
		if sec, err := strconv.Atoi(strings.TrimSpace(c.SleepTime)); err == nil && sec >= 1 {
			c.Profile.Scheduler.SleepSeconds = sec
		}
	}
	c.Profile.Normalize()
	if err := c.Profile.Validate(); err != nil {
		return fmt.Errorf("profile 配置非法：%w", err)
	}
	c.SleepTime = strconv.Itoa(c.Profile.Scheduler.SleepSeconds)
	if c.PublicAddr == "" {
		c.PublicAddr = workersdk.DefaultPublicAddr(c.Listen)
	}
	if c.Builder.Go == "" {
		c.Builder.Go = "go"
	}
	if c.Builder.Garble == "" {
		c.Builder.Garble = "garble"
	}
	if c.Builder.UPX == "" {
		c.Builder.UPX = "upx"
	}
	if c.Builder.Mangle == "" {
		c.Builder.Mangle = "Mangle"
	}
	if c.Builder.MingwGCC == "" {
		c.Builder.MingwGCC = "x86_64-w64-mingw32-gcc"
	}
	if c.Builder.MingwStrip == "" {
		c.Builder.MingwStrip = "x86_64-w64-mingw32-strip"
	}
	if c.Builder.BeaconsDir == "" {
		c.Builder.BeaconsDir = defaultBeaconsDir()
	}
	// 容量上限：缺失或非正数时套用缺省值。既有配置里显式写过的值保持不变。
	if c.Limits.MaxSessions <= 0 {
		c.Limits.MaxSessions = DefaultMaxSessions
	}
	if c.Limits.MaxHosts <= 0 {
		c.Limits.MaxHosts = DefaultMaxHosts
	}
	c.Lateral.ApplyDefaults()
	if err := c.Lateral.Relay.Validate(); err != nil {
		return fmt.Errorf("lateral.relay 配置非法：%w", err)
	}
	return nil
}

// DevBeaconsDir 是仓库开发态下模板树的位置（mise run backend-http_bind_worker 直接跑源码时用）。
const DevBeaconsDir = "./internal/httpworker/builder/beacons"

// defaultBeaconsDir 返回模板根目录默认值，按"发布态优先"的顺序探测：
//  1. 可执行文件同级的 beacons/（打包发布后的布局）
//  2. 当前目录下的 beacons/
//  3. 仓库源码里的 internal/httpworker/builder/beacons（go run 开发态）
func defaultBeaconsDir() string {
	candidates := []string{"./beacons", DevBeaconsDir}
	if exe, err := executablePath(); err == nil {
		candidates = append([]string{filepath.Join(filepath.Dir(exe), "beacons")}, candidates...)
	}
	for _, dir := range candidates {
		if st, err := statDir(dir); err == nil && st {
			return dir
		}
	}
	return "./beacons"
}

// KeyPath 返回与配置文件同目录的 key.txt 路径（对外透传，便于入口日志）。
func KeyPath(configPath string) string {
	return workersdk.KeyPath(configPath)
}

// executablePath / statDir 是对 os 包的薄包装（保持本文件依赖精简）。
func executablePath() (string, error) { return os.Executable() }

func statDir(dir string) (bool, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	return st.IsDir(), nil
}

// SplitPublicAddr 拆分 "host:port"，容错无端口的输入。
func SplitPublicAddr(addr string) (string, string) {
	if i := strings.LastIndexByte(addr, ':'); i >= 0 {
		return addr[:i], addr[i+1:]
	}
	return addr, ""
}
