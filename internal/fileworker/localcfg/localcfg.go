// Package localcfg 管理 fileworker 自己的本地配置（fileworker.json）与接入密钥（key.txt）。
//
// fileworker 是文件管理 worker：对象存储、操作员接口、后门数据面都由自己持有，
// 既不读 master 的配置，也不依赖 master 存活；启动时不注册，由操作员在 master 前端添加节点。
// 首次运行在当前目录生成 fileworker.json 与 key.txt，之后每次启动读取。
package localcfg

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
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
const LegacyConfigFile = "fileworker.json"

// RemovedFlags 是本节点已移除的单项命令行覆盖参数 → 配置文件里的字段路径。
var RemovedFlags = workersdk.RemovedFlags{
	"name":               "name",
	"listen-api":         "listen_api",
	"listen-beacon":      "listen_beacon",
	"public-addr-api":    "public_addr_api",
	"public-addr-beacon": "public_addr_beacon",
	"rpc-listen":         "rpc_listen",
	"rpc-addr":           "rpc_addr",
	"storage-root":       "storage.local.root",
}

// DefaultTransferTTL 是临时访问凭据的默认有效期（秒）。
const DefaultTransferTTL = 600

// DefaultTempGCSec 是中转分区孤儿对象的默认保留时长（秒）。
//
// 取拉取凭据有效期上限（master 的 credentialTTL 钳制到 3600 秒）的两倍：
// 凭据过期后中转对象不可能再被取走，留出的余量只覆盖时钟偏差与慢查。
const DefaultTempGCSec = 7200

// DefaultCredentialLimit 是内存凭据表的默认容量上限（三类凭据共用）。
//
// 达上限再签发会自动淘汰最早创建且未被会话占用的一把。此前被控端类与操作员类
// 凭据没有上限（长期运行是无界增长），只有临时上传凭据有独立的 50 上限。
const DefaultCredentialLimit = 100

// 临时上传凭证（面向「只有 curl 的目标机」）的缺省值。
const (
	// DefaultCurlKeyTTL 是临时上传凭证的默认有效期（秒）。
	DefaultCurlKeyTTL = 600
	// DefaultCurlMaxBytes 是单次上传的体积上限（字节，64 MiB）。
	DefaultCurlMaxBytes = 64 << 20
	// DefaultCurlRouteLen 是临时上传端点路径随机段的长度。
	DefaultCurlRouteLen = 16
)

// Config 是 fileworker 的全部本地配置。
type Config struct {
	Name             string   `json:"name"`                 // 节点名（kind 内唯一，master 按名寻址）
	ListenAPI        string   `json:"listen_api"`           // 操作员上传下载（蓝色直连），如 :27002
	APIAddr          string   `json:"api_addr"`             // master 代理拨号的地址，缺省取 listen_api
	PublicAddrAPI    string   `json:"public_addr_api"`      // 返回给浏览器的操作员接口地址
	ListenBeacon     string   `json:"listen_beacon"`        // 后门文件收发（数据面），如 :27003
	PublicAddrBeacon string   `json:"public_addr_beacon"`   // 写入任务内容/后门配置的数据面地址
	RPCListen        string   `json:"rpc_listen"`           // gRPC 监听地址，如 :7920
	RPCAddr          string   `json:"rpc_addr"`             // 本机可拨号地址（终端提示用）
	Route            string   `json:"route"`                // 数据面随机路由前缀（首次生成时随机，存量配置原样复用）
	Routes           []string `json:"routes"`               // 数据面随机路由（7 条，写入后门 RAPI）
	DB               string   `json:"db"`                   // 元数据库
	CertDir          string   `json:"cert_dir"`             // 自签证书目录
	TransferTTL      int64    `json:"transfer_ttl_seconds"` // 临时访问凭据有效期（秒）
	// TempGCSeconds 是中转分区孤儿对象的保留时长（秒，<=0 取缺省 7200）。
	//
	// 中转对象正常由数据面「取走后删除」；编排中途失败或 master 崩溃时没有
	// 第二个删除者，这个保留期就是兜底回收的窗口。
	TempGCSeconds int64 `json:"temp_gc_seconds"`
	// CredentialLimit 是内存凭据表的容量上限（三类凭据共用，<=0 取缺省 100）。
	CredentialLimit int `json:"credential_limit"`

	// CurlRoute 是临时上传端点的路径随机段（16 位）。
	// 它**独立于** route/routes：后者是写进每个后门二进制的 RAPI 前缀，
	// 交给 curl 主机等于把后门命名空间一起交出去；而 routes[] 是与后门的硬契约，
	// 不能增删条目。
	CurlRoute string `json:"curl_route"`
	// CurlKeyTTL 是临时上传凭证的有效期（秒）。
	CurlKeyTTL int64 `json:"curl_key_ttl_seconds"`
	// CurlMaxBytes 是单次上传的体积上限（字节）。
	CurlMaxBytes int64 `json:"curl_max_bytes"`

	Storage Storage `json:"storage"`
	Keys    Keys    `json:"keys"`
}

// Storage 存储驱动配置。driver=local 时用 Local；接入 OSS 后 driver=oss 并填 OSS 段。
type Storage struct {
	Driver string            `json:"driver"`
	Local  LocalStorage      `json:"local"`
	OSS    map[string]string `json:"oss"`
}

// LocalStorage 本地驱动配置。
type LocalStorage struct {
	Root string `json:"root"`
}

// Keys 是 fileworker 持有的密钥。
type Keys struct {
	AccessKey string `json:"access_key"` // 节点接入密钥，即 key.txt 内容（master 调用凭据）
	// CredSecret 是凭据本的加密密钥材料（32 字节随机，hex 存储）。
	//
	// 与接入密钥相互独立：`--regen-key` 是运维常规动作（节点需重新登记），
	// 不该连带毁掉凭据本。**绝不轮换**——轮换或清空会使全部凭据不可解密
	// （与监听器 keys.payload_secret 同级约定）。
	CredSecret string `json:"cred_secret"`
}

// EnsureCredSecret 在正常启动时生成凭据本密钥材料（32 字节随机，hex 存储）。
//
// `--init` 不调用本方法：离线引导只写配置，不生成密钥材料。
// 已有值时原样保留——凭据本密钥绝不轮换，轮换会让全部存量凭据不可解密。
func (c *Config) EnsureCredSecret() (bool, error) {
	if c.Keys.CredSecret != "" {
		return false, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return false, err
	}
	c.Keys.CredSecret = hex.EncodeToString(buf)
	return true, nil
}

// CredSecretBytes 返回凭据本密钥材料的原始字节；缺失或长度不符时返回错误。
func (c *Config) CredSecretBytes() ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(c.Keys.CredSecret))
	if err != nil {
		return nil, fmt.Errorf("keys.cred_secret 不是合法十六进制")
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("keys.cred_secret 必须是 32 字节（%d 位 hex）", len(raw)*2)
	}
	return raw, nil
}

// DialAddr 返回 master/对等 worker 拨号本节点的 gRPC 地址。
func (c *Config) DialAddr() string {
	if c.RPCAddr != "" {
		return c.RPCAddr
	}
	return dialableAddr(c.RPCListen)
}

// dialableAddr 把 ":7920" 这类仅监听地址补成可拨号地址（缺省 127.0.0.1）；
// 跨机部署必须在配置里显式写 rpc_addr。
func dialableAddr(listen string) string {
	if strings.HasPrefix(listen, ":") {
		return "127.0.0.1" + listen
	}
	return listen
}

// APIDialAddr 返回 master 代理操作员请求时拨号的地址。
func (c *Config) APIDialAddr() string {
	if c.APIAddr != "" {
		return c.APIAddr
	}
	return dialableAddr(c.ListenAPI)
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

// Save 把配置写回磁盘（0600：含后门通讯密钥与接入密钥）。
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

// KeyPath 返回与配置文件同目录的 key.txt 路径（对外透传，便于入口日志）。
func KeyPath(configPath string) string {
	return workersdk.KeyPath(configPath)
}

// applyDefaults 补齐缺省项并做基本校验；返回错误说明配置不可用。
func (c *Config) applyDefaults() error {
	if c.Name == "" {
		c.Name = workersdk.DefaultName("file")
	}
	if c.ListenAPI == "" {
		c.ListenAPI = ":27002"
	}
	if c.ListenBeacon == "" {
		c.ListenBeacon = ":27003"
	}
	if c.RPCListen == "" {
		c.RPCListen = ":7920"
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
		c.Routes = routes.Generate(c.Route, routes.DataCount)
	case len(c.Routes) != routes.DataCount:
		// 路由条数不符时绝不静默重生成：路由一变，已编译的后门会全部失联。
		return fmt.Errorf("数据面路由应为 %d 条，当前 %d 条；如需重新生成请清空 routes 字段",
			routes.DataCount, len(c.Routes))
	}
	if c.DB == "" {
		c.DB = "fileworker.db"
	}
	if c.PublicAddrAPI == "" {
		c.PublicAddrAPI = workersdk.DefaultPublicAddr(c.ListenAPI)
	}
	if c.PublicAddrBeacon == "" {
		c.PublicAddrBeacon = workersdk.DefaultPublicAddr(c.ListenBeacon)
	}
	if c.TransferTTL <= 0 {
		c.TransferTTL = DefaultTransferTTL
	}
	if c.TempGCSeconds <= 0 {
		c.TempGCSeconds = DefaultTempGCSec
	}
	// 临时上传端点的路径随机段：缺省生成后即落盘（LoadConfig 末尾必定 SaveConfig），
	// 重启复用——否则已发出去的 curl 地址会在重启后失效。
	if c.CurlRoute == "" {
		c.CurlRoute = util.RandomKey(DefaultCurlRouteLen)
	}
	if c.CurlKeyTTL <= 0 {
		c.CurlKeyTTL = DefaultCurlKeyTTL
	}
	if c.CurlMaxBytes <= 0 {
		c.CurlMaxBytes = DefaultCurlMaxBytes
	}
	if c.Storage.Driver == "" {
		c.Storage.Driver = "local"
	}
	if c.Storage.Local.Root == "" {
		c.Storage.Local.Root = "./data"
	}
	if c.CredentialLimit <= 0 {
		c.CredentialLimit = DefaultCredentialLimit
	}
	return nil
}
