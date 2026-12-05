package master

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/config"
	pbrpc "xuantong/sdk/rpc"
)

// testConsoleConfig 造一份只与控制台 TLS 有关的最小配置。
//
// 加密默认是关的（运维显式开启），所以这里显式打开——本文件测的是加密路径。
func testConsoleConfig(certDir string) *config.Config {
	cfg := &config.Config{}
	cfg.Master.Listen = ":8080"
	cfg.Master.ConsolePath = "app"
	cfg.SSL.Enabled = true
	cfg.SSL.CertDir = certDir
	cfg.SSL.PublicHost = "console.example.com"
	cfg.Normalize()
	return cfg
}

// TestPrepareConsoleCertGeneratesWithPublicHost 未自带证书时 MUST 生成自签证书，
// 且证书的名称条目含对外主机名（否则浏览器报"名字不匹配"）。
func TestPrepareConsoleCertGeneratesWithPublicHost(t *testing.T) {
	dir := t.TempDir()
	cfg := testConsoleConfig(dir)

	cert, err := PrepareConsoleCert(cfg)
	if err != nil {
		t.Fatalf("准备证书失败：%v", err)
	}
	if cert.CertFile == "" || cert.KeyFile == "" {
		t.Fatalf("证书路径为空：%+v", cert)
	}
	if len(cert.Pin) != 64 {
		t.Fatalf("指纹长度 = %d，期望 64：%q", len(cert.Pin), cert.Pin)
	}
	for _, f := range []string{cert.CertFile, cert.KeyFile} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("证书文件不存在：%s（%v）", f, err)
		}
	}

	// 解析证书，确认 SAN 里有对外主机名。
	raw, err := os.ReadFile(cert.CertFile)
	if err != nil {
		t.Fatalf("读取证书失败：%v", err)
	}
	pair, err := tls.X509KeyPair(raw, mustRead(t, cert.KeyFile))
	if err != nil {
		t.Fatalf("解析证书失败：%v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatalf("解析证书内容失败：%v", err)
	}
	found := false
	for _, name := range leaf.DNSNames {
		if name == "console.example.com" {
			found = true
		}
	}
	if !found {
		t.Fatalf("证书名称条目应含对外主机名，实际：%v", leaf.DNSNames)
	}
}

// TestPrepareConsoleCertKeyPermission 私钥文件 MUST 是 0600。
func TestPrepareConsoleCertKeyPermission(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	dir := t.TempDir()
	cert, err := PrepareConsoleCert(testConsoleConfig(dir))
	if err != nil {
		t.Fatalf("准备证书失败：%v", err)
	}
	info, err := os.Stat(cert.KeyFile)
	if err != nil {
		t.Fatalf("读取私钥属性失败：%v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("私钥权限 = %o，期望 600", perm)
	}
}

// TestPrepareConsoleCertReusesExisting 二次准备 MUST 复用同一份证书（指纹不变）。
//
// 证书随重启轮换会让操作员核对的指纹失效，这正是要消灭的事。
func TestPrepareConsoleCertReusesExisting(t *testing.T) {
	dir := t.TempDir()
	cfg := testConsoleConfig(dir)

	first, err := PrepareConsoleCert(cfg)
	if err != nil {
		t.Fatalf("准备证书失败：%v", err)
	}
	second, err := PrepareConsoleCert(cfg)
	if err != nil {
		t.Fatalf("二次准备证书失败：%v", err)
	}
	if first.Pin != second.Pin {
		t.Fatalf("证书不应被轮换：%q vs %q", first.Pin, second.Pin)
	}
	if first.CertFile != second.CertFile {
		t.Fatalf("证书路径不一致：%q vs %q", first.CertFile, second.CertFile)
	}
}

// TestPrepareConsoleCertUsesProvidedCert 运维自带证书时 MUST 原样使用。
func TestPrepareConsoleCertUsesProvidedCert(t *testing.T) {
	certs, err := pbrpc.EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	cfg := testConsoleConfig(t.TempDir())
	cfg.SSL.CertFile = certs.CertFile
	cfg.SSL.KeyFile = certs.KeyFile

	cert, err := PrepareConsoleCert(cfg)
	if err != nil {
		t.Fatalf("准备证书失败：%v", err)
	}
	if cert.CertFile != certs.CertFile || cert.KeyFile != certs.KeyFile {
		t.Fatalf("应原样使用自带证书：%+v", cert)
	}
	want, err := pbrpc.CertFingerprint(certs.CertFile)
	if err != nil {
		t.Fatalf("计算指纹失败：%v", err)
	}
	if cert.Pin != want {
		t.Fatalf("指纹不符：%q vs %q", cert.Pin, want)
	}
}

// TestPrepareConsoleCertRejectsMissingCert 证书文件缺失时 MUST 报错，
// 且绝不能回落成"没有证书就明文监听"。
func TestPrepareConsoleCertRejectsMissingCert(t *testing.T) {
	cfg := testConsoleConfig(t.TempDir())
	cfg.SSL.CertFile = filepath.Join(t.TempDir(), "missing.crt")
	cfg.SSL.KeyFile = filepath.Join(t.TempDir(), "missing.key")

	if _, err := PrepareConsoleCert(cfg); err == nil {
		t.Fatal("证书文件不存在时应报错")
	}
}

// TestPrepareConsoleCertRejectsMismatchedPair 证书与私钥不配对时 MUST 报错。
func TestPrepareConsoleCertRejectsMismatchedPair(t *testing.T) {
	certsA, err := pbrpc.EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	certsB, err := pbrpc.EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	cfg := testConsoleConfig(t.TempDir())
	cfg.SSL.CertFile = certsA.CertFile
	cfg.SSL.KeyFile = certsB.KeyFile

	if _, err := PrepareConsoleCert(cfg); err == nil {
		t.Fatal("证书与私钥不配对应报错")
	}
}

// TestConsoleURLUsesPublicHost 访问地址 MUST 用对外主机名 + https。
func TestConsoleURLUsesPublicHost(t *testing.T) {
	cfg := testConsoleConfig(t.TempDir())
	got := consoleURL(cfg, true)
	if !strings.HasPrefix(got, "https://console.example.com:8080/app/") {
		t.Fatalf("访问地址 = %q，期望以 https://console.example.com:8080/app/ 开头", got)
	}
	if plain := consoleURL(cfg, false); !strings.HasPrefix(plain, "http://") {
		t.Fatalf("明文地址 = %q，期望以 http:// 开头", plain)
	}
}

// TestConsoleHostFallsBackToListenAddr 未配置对外主机名时 MUST 回落到监听地址。
func TestConsoleHostFallsBackToListenAddr(t *testing.T) {
	cfg := testConsoleConfig(t.TempDir())
	cfg.SSL.PublicHost = ""
	cfg.Master.Listen = "127.0.0.1:8080"
	if got := consoleHost(cfg); got != "127.0.0.1" {
		t.Fatalf("对外主机名 = %q，期望 127.0.0.1", got)
	}
	cfg.Master.Listen = ":8080"
	if got := consoleHost(cfg); got != "localhost" {
		t.Fatalf("对外主机名 = %q，期望 localhost", got)
	}
}

// TestHSTSOnlyUnderTLS TLS 模式下响应 MUST 带 HSTS 头，明文模式 MUST 不带。
//
// 明文模式下加 HSTS 会把浏览器后续访问锁到 https，而那个端口根本不存在，
// 控制台会直接不可用。
func TestHSTSOnlyUnderTLS(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tlsApp := newConsoleMiddleware("app", &ConsoleCert{CertFile: "a.crt", KeyFile: "a.key"})
	tlsSrv := httptest.NewTLSServer(tlsApp)
	defer tlsSrv.Close()

	client := tlsSrv.Client()
	resp, err := client.Get(tlsSrv.URL + "/app/")
	if err != nil {
		t.Fatalf("https 请求失败：%v", err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Strict-Transport-Security"); got == "" {
		t.Fatal("TLS 模式下响应应带 Strict-Transport-Security")
	}

	plainApp := newConsoleMiddleware("app", nil)
	plainSrv := httptest.NewServer(plainApp)
	defer plainSrv.Close()

	resp2, err := plainSrv.Client().Get(plainSrv.URL + "/app/")
	if err != nil {
		t.Fatalf("http 请求失败：%v", err)
	}
	defer resp2.Body.Close()
	if got := resp2.Header.Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("明文模式不应带 HSTS 头，实际 %q", got)
	}
}

// TestConsoleStartupOutput 含 https 地址与 64 位指纹。
func TestConsoleStartupOutput(t *testing.T) {
	dir := t.TempDir()
	cfg := testConsoleConfig(dir)
	cert, err := PrepareConsoleCert(cfg)
	if err != nil {
		t.Fatalf("准备证书失败：%v", err)
	}
	logs := captureLog(t)
	logConsoleStartup(cfg, cert)
	out := logs.String()
	if !strings.Contains(out, "https://") {
		t.Fatalf("启动输出应含 https 地址，实际：%q", out)
	}
	if !regexp.MustCompile(`[0-9a-f]{64}`).MatchString(out) {
		t.Fatalf("启动输出应含 64 位证书指纹，实际：%q", out)
	}
}

// TestConsoleStartupOutputPlaintext 明文模式 MUST 明确提示控制台未加密。
func TestConsoleStartupOutputPlaintext(t *testing.T) {
	logs := captureLog(t)
	logConsoleStartup(testConsoleConfig(t.TempDir()), nil)
	out := logs.String()
	if !strings.Contains(out, "未加密") {
		t.Fatalf("明文模式启动输出应提示未加密，实际：%q", out)
	}
	if strings.Contains(out, "https://") {
		t.Fatalf("明文模式不应给出 https 地址，实际：%q", out)
	}
}

// TestRunAbortsWhenConsoleCertMissing 证书不可用时 MUST 终止启动，
// 且不留下被占用的监听端口——"控制台起来了但是明文"是不可见的降级。
func TestRunAbortsWhenConsoleCertMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	listen := freeAddr(t)

	cfg := &config.Config{}
	cfg.Master.Listen = listen
	cfg.Master.DB = filepath.Join(dir, "master.db")
	cfg.Keys.SessionKey = "0123456789abcdef"
	cfg.Keys.SecureKey = "fedcba9876543210"
	cfg.SSL.Enabled = true
	cfg.SSL.CertFile = filepath.Join(dir, "missing.crt")
	cfg.SSL.KeyFile = filepath.Join(dir, "missing.key")
	cfg.Normalize()

	err := Run(Options{Config: cfg, ConfigPath: filepath.Join(dir, "master.json")})
	if err == nil {
		t.Fatal("证书缺失时应返回错误")
	}
	if !strings.Contains(err.Error(), "证书") {
		t.Fatalf("错误信息应说明证书问题，实际：%v", err)
	}
	if conn, derr := net.DialTimeout("tcp", listen, 300*time.Millisecond); derr == nil {
		_ = conn.Close()
		t.Fatalf("启动失败后 %s 不应被监听", listen)
	}
}

// TestDefaultDeploymentIsPlaintext 缺省部署 MUST 提供明文控制台。
//
// 控制台一旦走 https，浏览器直连的终端（ws://）与文件直传（http://）
// 就成了混合内容并被浏览器全部拦截——默认部署下这两个功能直接不可用。
func TestDefaultDeploymentIsPlaintext(t *testing.T) {
	if config.Default().SSLEnabled() {
		t.Fatal("缺省部署应以明文提供控制台")
	}
}

// freeAddr 取一个当前空闲的回环地址（端口随后可能被抢占，测试里够用）。
func freeAddr(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("获取空闲端口失败：%v", err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()
	return addr
}

// mustRead 读文件并在失败时终止测试。
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	return data
}

// 断言 http 客户端可用（避免导入被裁剪时报错）。
var _ = http.StatusOK
