// Package config 管理 master（服务中心）自己的配置（config.json）。
//
// master-worker 架构下各进程配置独立：每个进程在自己的目录里持有一份
// config.json（见 sdk/workersdk 的统一配置约定），本包只负责 master 一份。
package config

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"xuantong/sdk/util"
	"xuantong/sdk/workersdk"
)

// Config 是 master 的全部配置。
type Config struct {
	Master MasterConfig `json:"master"`
	Keys   Keys         `json:"keys"`
	SSL    SSLConfig    `json:"ssl"`
}

// DefaultRPCTimeoutSeconds 是 master 调用 worker 的缺省超时（秒）。
//
// 取 30 秒而非更短：主机列表这类调用在旧节点上会退化成整表拉取，
// 需要留出余量；超时值可按部署规模在配置里收紧。
const DefaultRPCTimeoutSeconds = 30

// LegacyConfigName 是 master 的旧配置文件名（相对工作目录）。
//
// 旧版把配置放在 Config/ 子目录里；统一配置约定后配置与二进制同目录，
// 启动时会自动认领旧文件（内容复制过来，旧文件留着便于回滚）。
const LegacyConfigName = workersdk.LegacyConfigPath

// MasterConfig 服务中心（master）配置：控制台 API、gRPC、用户库。
// 登录会话保存在 master 进程内置的内存会话存储中，不需要外部会话存储地址。
type MasterConfig struct {
	Listen      string `json:"listen"`       // 控制台 API 监听地址，如 :8080
	ConsolePath string `json:"console_path"` // 前端静态资源路径前缀，如 app
	DB          string `json:"db"`           // 用户/日志/worker 台账库，如 master.db
	BaiduYun    string `json:"baidu_yun"`    // 云函数回连地址（界面设置，编译后门时随请求下发给 http_bind_worker）
	// RPCTimeoutSeconds 是 master 调用 worker 的超时（秒）；0 或缺省取 DefaultRPCTimeoutSeconds。
	RPCTimeoutSeconds int `json:"rpc_timeout_seconds,omitempty"`
}

// RPCTimeout 返回 master 调用 worker 的超时时长。
func (c *Config) RPCTimeout() time.Duration {
	secs := c.Master.RPCTimeoutSeconds
	if secs <= 0 {
		secs = DefaultRPCTimeoutSeconds
	}
	return time.Duration(secs) * time.Second
}

// DefaultConsoleCertDir 是控制台自签证书的缺省目录。
//
// 证书目录与配置文件同处进程目录：统一配置约定后每个进程一个目录，
// 不再在目录里另起 Config/ 子目录。存量配置里该字段是已写死的具体值，
// 不受这个缺省值变化影响。
const DefaultConsoleCertDir = "./console-certs"

// SSLConfig 是控制台（master 的 HTTP 面）的传输安全配置。
//
// 控制台缺省以明文 HTTP 提供服务：加密与否由运维显式决定。
// 开启加密需要自签或自带证书，语义见各字段注释。
type SSLConfig struct {
	// Enabled 是"控制台是否加密"的开关，缺省为 false（明文）。
	//
	// 显式写 true 才开启加密：控制台一旦走 https，浏览器直连的数据面
	//（终端 WebSocket、文件直传）就成了混合内容并被浏览器拦截，
	// 默认部署下终端与文件收发会直接不可用——这个取舍留给运维，
	// 不由缺省值替他们做。
	Enabled bool `json:"enabled"`
	// CertFile 与 KeyFile 是运维自带的证书与私钥路径（内部 CA 签发的那种）。
	// 两者必须成对出现；都不给则由 master 自动生成自签证书。
	CertFile string `json:"cert_file,omitempty"`
	KeyFile  string `json:"key_file,omitempty"`
	// CertDir 是自动生成自签证书的目录。
	CertDir string `json:"cert_dir,omitempty"`
	// PublicHost 是操作员实际访问控制台用的主机名或 IP，
	// 会写进自签证书的名称条目（SAN），避免浏览器报"名字不匹配"。
	PublicHost string `json:"public_host,omitempty"`
}

// SSLEnabled 返回控制台是否加密（未配置时按关闭处理）。
func (c *Config) SSLEnabled() bool {
	return c.SSL.Enabled
}

// Keys master 侧密钥。
type Keys struct {
	SessionKey string `json:"session_key"` // 登录令牌加密密钥（16 位）
	SecureKey  string `json:"secure_key"`  // 存量密码与 worker 接入密钥的加密密钥（16 位）
}

// Load 读取并校验 master 配置。
func Load(path string) (*Config, error) {
	return LoadWithSets(path, nil)
}

// LoadWithSets 读取并校验 master 配置，并应用 --set 覆盖。
//
// 目标配置缺失时先认领旧配置（Config/master.json）：绝不能新建一份空配置
// ——那意味着 session_key / secure_key 重新生成，既有登录态与台账里的
// 接入密钥密文全部解不开。
//
// 覆盖值非法时直接返回错误，配置文件保持原样；有覆盖时会写回配置文件，
// 使配置始终是唯一事实来源。
func LoadWithSets(path string, sets []string) (*Config, error) {
	if _, adopted, err := workersdk.AdoptLegacyConfig(path, LegacyConfigName); err != nil {
		return nil, err
	} else if adopted {
		log.Printf("已认领旧配置文件为 %s（旧文件保留，可删除）", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("配置文件加载失败：%w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("配置文件解析失败：%w", err)
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if len(sets) > 0 {
		if err := workersdk.ApplySets(&cfg, sets); err != nil {
			return nil, err
		}
		// 覆盖可能把配置改成非法值：写盘前再校验一次。
		if err := cfg.Validate(); err != nil {
			return nil, err
		}
		if err := cfg.Save(path); err != nil {
			return nil, err
		}
	}
	if err := EnsurePrivatePermissions(path); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// EnsurePrivatePermissions 把含密钥的 master 配置收紧为 0600。
//
// 历史版本的发版包把仓库里的 Config/master.json 原样拷到目标机，权限是
// 0664：同机任何用户都能读到 secure_key，进而解开 master.db 里的口令与
// 接入密钥密文。新部署由 --init 生成 0600 文件，这条检查负责纠正存量部署
// 的宽松权限。
//
// 无法收紧时拒绝启动：继续用一把别人读得到的密钥启动，等于把翻库的
// 成本降到零。Windows 不保留 POSIX 权限位，跳过。
func EnsurePrivatePermissions(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("检查配置文件权限失败：%w", err)
	}
	perm := info.Mode().Perm()
	if perm&0077 == 0 {
		return nil
	}
	if err := os.Chmod(path, 0600); err != nil {
		return fmt.Errorf("配置文件 %s 权限为 %o（其他用户可读）且无法收紧为 0600：%w", path, perm, err)
	}
	log.Printf("配置文件权限已从 %o 收紧为 0600：%s", perm, path)
	return nil
}

// Normalize 补齐缺省值。
//
// 只在内存里补，不回写磁盘：存量配置文件不需要为了升级而改动，
// 缺省本身就是我们要的行为（控制台默认明文）。
func (c *Config) Normalize() {
	// 关闭 TLS 时不补证书目录：那个字段此时没有意义，
	// 写进去只会让"这个部署是明文的"这件事看起来没那么明显。
	if c.SSLEnabled() && c.SSL.CertFile == "" && c.SSL.KeyFile == "" && c.SSL.CertDir == "" {
		c.SSL.CertDir = DefaultConsoleCertDir
	}
}

// Default 返回一份可直接启动的 master 缺省配置：会话与台账密钥均为
// crypto/rand 随机值，仅用于 --init 引导；正常启动仍要求配置文件已存在。
func Default() *Config {
	return &Config{
		Master: MasterConfig{
			Listen:      ":8080",
			ConsolePath: "app",
			DB:          "master.db",
		},
		Keys: Keys{
			SessionKey: util.RandomKey(16),
			SecureKey:  util.RandomKey(16),
		},
		SSL: SSLConfig{
			Enabled: false,
			CertDir: DefaultConsoleCertDir,
		},
	}
}

// Save 校验后把配置写入磁盘（0600：含登录与台账加密密钥），父目录不存在时自动创建。
func (c *Config) Save(path string) error {
	c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("创建配置目录失败：%w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0600)
}

// Bootstrap 生成或补齐 master 配置（供 --init 使用）。
//
//   - 文件不存在：写入一份 Default 配置，written=true；
//   - 文件存在且 force=false：读取并校验后返回，不修改磁盘；但两个密钥
//     留空时按无密钥模板处理——用密码学随机源补齐并写回（written=true），
//     密钥非空时原样保留（幂等，不轮换）；
//   - 文件存在且 force=true：先备份为 <path>.bak，再写入新的 Default 配置。
//
// 目标文件缺失时先认领旧配置（Config/master.json）：--init 绝不能用一份新的
// 随机密钥配置把既有的 session_key / secure_key 换掉。
//
// sets 是 --set 通用覆盖：在写盘之前完成解析与校验——覆盖值非法时直接报错，
// 既不写新配置也不改已有配置。覆盖值生效时会写回配置文件（配置始终是唯一事实来源）。
//
// 「补齐空密钥」是为了让发版包里的无密钥 config.json 开箱可用：包内模板的
// 两个密钥是空串，目标机首个 --init 生成逐部署不同的随机值。长度非 16 的
// 密钥不在此列——那是真实配置损坏，交给 Validate 报错，绝不静默替换（替换
// 会让既有登录态与台账里的接入密钥密文全部解不开）。
//
// 正常启动不走本函数，仍由 Load 强制要求配置文件存在。
func Bootstrap(path string, force bool, sets []string) (cfg *Config, written bool, err error) {
	if _, adopted, err := workersdk.AdoptLegacyConfig(path, LegacyConfigName); err != nil {
		return nil, false, err
	} else if adopted {
		log.Printf("已认领旧配置文件为 %s（旧文件保留，可删除）", path)
	}
	data, readErr := os.ReadFile(path)
	switch {
	case readErr == nil:
		if !force {
			cfg = &Config{}
			if err := json.Unmarshal(data, cfg); err != nil {
				return nil, false, fmt.Errorf("配置文件解析失败（%s）：%w", path, err)
			}
			cfg.Normalize()
			filled := cfg.fillEmptyKeys()
			if err := cfg.Validate(); err != nil {
				return nil, false, err
			}
			if err := workersdk.ApplySets(cfg, sets); err != nil {
				return nil, false, err
			}
			if err := cfg.Validate(); err != nil {
				return nil, false, err
			}
			if err := EnsurePrivatePermissions(path); err != nil {
				return nil, false, err
			}
			if filled {
				log.Printf("配置里的密钥为空，已生成随机值（逐部署不同）：%s", path)
			}
			if len(sets) > 0 || filled {
				if err := cfg.Save(path); err != nil {
					return nil, false, err
				}
				return cfg, true, nil
			}
			return cfg, false, nil
		}
		if err := os.WriteFile(path+".bak", data, 0600); err != nil {
			return nil, false, fmt.Errorf("备份现有配置失败：%w", err)
		}
	case os.IsNotExist(readErr):
		// 全新部署，直接生成
	default:
		return nil, false, fmt.Errorf("配置文件读取失败：%w", readErr)
	}

	cfg = Default()
	if err := workersdk.ApplySets(cfg, sets); err != nil {
		return nil, false, err
	}
	if err := cfg.Save(path); err != nil {
		return nil, false, err
	}
	return cfg, true, nil
}

// fillEmptyKeys 给留空的密钥补上 16 位随机值，返回是否发生了补齐。
//
// 只处理空串：发版包里的 config.json 是无密钥模板，两个密钥按约定留空。
func (c *Config) fillEmptyKeys() bool {
	filled := false
	if c.Keys.SessionKey == "" {
		c.Keys.SessionKey = util.RandomKey(16)
		filled = true
	}
	if c.Keys.SecureKey == "" {
		c.Keys.SecureKey = util.RandomKey(16)
		filled = true
	}
	return filled
}

// Validate 校验 master 配置的必填项与密钥长度。
func (c *Config) Validate() error {
	if c.Master.Listen == "" {
		return fmt.Errorf("master.listen 不能为空")
	}
	if c.Master.DB == "" {
		return fmt.Errorf("master.db 不能为空")
	}
	for name, key := range map[string]string{
		"session_key": c.Keys.SessionKey, "secure_key": c.Keys.SecureKey,
	} {
		if len(key) != 16 {
			return fmt.Errorf("%s 必须为 16 位", name)
		}
	}
	// 控制台证书：自带证书必须成对出现，只给一个就是配错了，
	// 静默忽略一半会让运维以为用了自己的证书、实际还在用自签的。
	if (c.SSL.CertFile == "") != (c.SSL.KeyFile == "") {
		return fmt.Errorf("ssl.cert_file 与 ssl.key_file 必须成对出现")
	}
	if c.SSLEnabled() && c.SSL.CertFile == "" && c.SSL.CertDir == "" {
		return fmt.Errorf("ssl.cert_dir 不能为空（未指定 ssl.cert_file 时用于自动生成自签证书）")
	}
	return nil
}
