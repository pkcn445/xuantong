// Package rpc 提供进程间 gRPC 通讯的公共设施：内部令牌鉴权拦截器与
// 自签证书工具。
//
// 进程间通讯**不做加密**：master 与各 worker 之间是明文 gRPC，节点身份
// 只由随请求携带的接入密钥承担。本包里的证书工具与进程间通讯无关，只服务
// 于两处仍然加密的链路——控制台对浏览器的 TLS（ssl.enabled）与后门控制面
// 的 HTTPS（profile.tls）。
package rpc

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/grpc/credentials"

	"xuantong/sdk/beaconcrypto"
)

// DefaultServerName 是客户端校验服务端证书时使用的固定名字，
// 会一并写入证书 SAN，避免各机器用 IP 互连时校验失败。
const DefaultServerName = "xuantong"

const (
	// caCommonName 是 CA 根证书的主体名。
	caCommonName = "xuantong-ca"

	// caValidityYears 是 CA 与服务端证书的有效期年数。
	caValidityYears = 10
)

// Certs 是一套证书的文件路径。
type Certs struct {
	CAFile     string
	CertFile   string
	KeyFile    string
	ServerName string
}

// selfSignCA 自签一张 CA 根证书。
func selfSignCA(key *ecdsa.PrivateKey) (*x509.Certificate, error) {
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: caCommonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(caValidityYears, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

// EnsureCerts 确保证书目录下存在可用的 CA 与服务端证书，不存在则生成。
// hosts 是额外要写入 SAN 的地址（各进程监听地址/公网地址）。
//
// 这是**随机自签**的一套：只用于控制台对浏览器的 TLS（证书指纹由运维
// 手工核对）与后门控制面 HTTPS，不参与进程间通讯。
func EnsureCerts(dir string, hosts []string) (*Certs, error) {
	c := &Certs{
		CAFile:     filepath.Join(dir, "ca.crt"),
		CertFile:   filepath.Join(dir, "server.crt"),
		KeyFile:    filepath.Join(dir, "server.key"),
		ServerName: DefaultServerName,
	}
	if fileExists(c.CAFile) && fileExists(c.CertFile) && fileExists(c.KeyFile) {
		return c, nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	caCert, err := selfSignCA(caKey)
	if err != nil {
		return nil, err
	}
	leafDER, keyDER, err := signLeaf(caKey, caCert, hosts)
	if err != nil {
		return nil, err
	}

	if err := writePem(c.CAFile, "CERTIFICATE", caCert.Raw); err != nil {
		return nil, err
	}
	if err := writePem(c.CertFile, "CERTIFICATE", leafDER); err != nil {
		return nil, err
	}
	if err := writePem(c.KeyFile, "EC PRIVATE KEY", keyDER); err != nil {
		return nil, err
	}
	return c, nil
}

// signLeaf 用 CA 签一张服务端证书，SAN 含固定服务端名与各监听地址。
func signLeaf(caKey *ecdsa.PrivateKey, caCert *x509.Certificate, hosts []string) (leafDER, keyDER []byte, err error) {
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	sans := leafSANs(hosts)
	leafTmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: DefaultServerName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(caValidityYears, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     sans,
	}
	for _, s := range sans {
		if ip := net.ParseIP(s); ip != nil {
			leafTmpl.IPAddresses = append(leafTmpl.IPAddresses, ip)
		}
	}
	leafDER, err = x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err = x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return nil, nil, err
	}
	return leafDER, keyDER, nil
}

// leafSANs 汇总服务端证书的名称条目：固定服务端名 + 各监听/公网地址。
func leafSANs(hosts []string) []string {
	sans := []string{DefaultServerName, "localhost", "127.0.0.1", "::1"}
	for _, h := range hosts {
		if h == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		if h != "" && h != "0.0.0.0" && h != "::" {
			sans = append(sans, h)
		}
	}
	return sans
}

// ServerCreds 返回服务端 TLS 凭据。
func (c *Certs) ServerCreds() (credentials.TransportCredentials, error) {
	return credentials.NewServerTLSFromFile(c.CertFile, c.KeyFile)
}

// ClientCreds 返回客户端 TLS 凭据，用自签 CA 校验服务端。
func (c *Certs) ClientCreds() (credentials.TransportCredentials, error) {
	return credentials.NewClientTLSFromFile(c.CAFile, c.ServerName)
}

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return big.NewInt(time.Now().UnixNano())
	}
	return n
}

func writePem(path, typ string, der []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return pem.Encode(f, &pem.Block{Type: typ, Bytes: der})
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// AddrHost 取出地址中的主机部分，供生成 SAN 使用。
func AddrHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

// AddrPort 取出地址中的端口部分。
func AddrPort(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return port
}

// AddrOf 根据监听地址拼出可拨号地址（监听 :7900 时补上主机）。
func AddrOf(host, listen string) string {
	if host == "" {
		host = "127.0.0.1"
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Sprintf("%s%s", host, listen)
	}
	return net.JoinHostPort(host, port)
}

// LocalPin 返回本进程服务端证书的 SPKI 指纹。
//
// 用于控制台证书指纹的呈现与计算：运维开启控制台加密后，用它与浏览器
// 或命令行取到的证书逐字符比对，确认连到的是这一台 master。
func LocalPin(c *Certs) (string, error) {
	if c == nil {
		return "", errors.New("证书未就绪")
	}
	return beaconcrypto.PinFromCertFile(c.CertFile)
}

// CertFingerprint 返回证书文件的 SPKI SHA-256 指纹（64 位十六进制）。
//
// 控制台的证书指纹按这个口径呈现：64 位十六进制，操作员可与浏览器或
// 命令行取到的证书计算结果逐字符比对。
func CertFingerprint(certFile string) (string, error) {
	if certFile == "" {
		return "", errors.New("证书文件路径为空")
	}
	return beaconcrypto.PinFromCertFile(certFile)
}

// ServerCredsOrNil 返回服务端 TLS 凭据；证书缺失时返回 nil（表示明文）。
func ServerCredsOrNil(c *Certs) credentials.TransportCredentials {
	if c == nil {
		return nil
	}
	creds, err := c.ServerCreds()
	if err != nil {
		return nil
	}
	return creds
}

// ClientCredsOrNil 返回客户端 TLS 凭据；证书缺失时返回 nil（表示明文）。
func ClientCredsOrNil(c *Certs) credentials.TransportCredentials {
	if c == nil {
		return nil
	}
	creds, err := c.ClientCreds()
	if err != nil {
		return nil
	}
	return creds
}
