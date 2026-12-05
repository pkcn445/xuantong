// 控制台传输层的 TLS 支持。
//
// 控制台是平台里权限最高的一条链路：登录令牌与之后每个请求都走它。
// 这一段曾经是全仓唯一不加密的链路，本文件把它补上——
// 证书来源、指纹口径、HSTS 与访问地址的可观测性。
package master

import (
	"crypto/tls"
	"fmt"
	"net"
	"strings"

	"xuantong/pkg/config"
	pbrpc "xuantong/sdk/rpc"
)

// ConsoleCert 描述控制台实际使用的证书。
type ConsoleCert struct {
	// CertFile 与 KeyFile 是提供 TLS 服务的证书与私钥路径。
	CertFile string
	KeyFile  string
	// Pin 是证书的 SPKI SHA-256 指纹（64 位十六进制），与节点证书指纹同口径。
	Pin string
}

// PrepareConsoleCert 按配置准备控制台证书。
//
// 运维自带 ssl.cert_file/ssl.key_file 时原样使用（只读，不改写它的内容）；
// 都没给时在 ssl.cert_dir 里生成或复用自签证书，名称条目写入对外主机名。
//
// 证书不可用一律返回错误——控制台"没起来"是可见故障，
// "起来了但是明文"是不可见的降级，后者正是要消灭的东西。
func PrepareConsoleCert(cfg *config.Config) (*ConsoleCert, error) {
	if cfg == nil {
		return nil, fmt.Errorf("配置为空")
	}
	// 自带证书：先确认能加载（证书与私钥必须配对），再算指纹。
	if cfg.SSL.CertFile != "" || cfg.SSL.KeyFile != "" {
		if _, err := tls.LoadX509KeyPair(cfg.SSL.CertFile, cfg.SSL.KeyFile); err != nil {
			return nil, fmt.Errorf("加载控制台证书失败（%s / %s）：%w",
				cfg.SSL.CertFile, cfg.SSL.KeyFile, err)
		}
		pin, err := pbrpc.CertFingerprint(cfg.SSL.CertFile)
		if err != nil {
			return nil, fmt.Errorf("计算控制台证书指纹失败：%w", err)
		}
		return &ConsoleCert{
			CertFile: cfg.SSL.CertFile,
			KeyFile:  cfg.SSL.KeyFile,
			Pin:      pin,
		}, nil
	}
	// 自签证书：已存在则复用（不随重启轮换），否则生成。
	hosts := []string{cfg.SSL.PublicHost, cfg.Master.Listen}
	certs, err := pbrpc.EnsureCerts(cfg.SSL.CertDir, hosts)
	if err != nil {
		return nil, fmt.Errorf("准备控制台证书失败：%w", err)
	}
	pin, err := pbrpc.LocalPin(certs)
	if err != nil {
		return nil, fmt.Errorf("计算控制台证书指纹失败：%w", err)
	}
	return &ConsoleCert{
		CertFile: certs.CertFile,
		KeyFile:  certs.KeyFile,
		Pin:      pin,
	}, nil
}

// consoleHost 猜控制台对外可达的主机名。
//
// 优先用配置的 public_host（操作员实际在浏览器里敲的地址），
// 否则用监听地址里的主机部分，再兜底 localhost。
func consoleHost(cfg *config.Config) string {
	if h := strings.TrimSpace(cfg.SSL.PublicHost); h != "" {
		return h
	}
	if h := pbrpc.AddrHost(cfg.Master.Listen); h != "" && h != "0.0.0.0" && h != "::" {
		return h
	}
	return "localhost"
}

// consoleURL 拼出控制台访问地址。
func consoleURL(cfg *config.Config, secure bool) string {
	scheme := "http"
	if secure {
		scheme = "https"
	}
	host := consoleHost(cfg)
	addr := host
	if _, port, err := net.SplitHostPort(cfg.Master.Listen); err == nil && port != "" {
		addr = net.JoinHostPort(host, port)
	}
	path := strings.Trim(cfg.Master.ConsolePath, "/")
	if path == "" {
		path = "app"
	}
	return fmt.Sprintf("%s://%s/%s/", scheme, addr, path)
}
