package builder

import (
	"bytes"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/util"
)

// TestLateralLeafCompilesWindows 断言 Windows 叶子模板（含命名管道服务器）
// 能带 LATERAL 配置真实编译。
func TestLateralLeafCompilesWindows(t *testing.T) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	linkKey := "efefefefefefefefefefefefefefefefefefefefefefefefefefefefefefefef"
	b := &Builder{
		Server: "127.0.0.1", Port: "27001",
		Control: []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"},
		ResourceServer: "127.0.0.1", ResourcePort: "27003",
		Data: []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		RSAPublicKey: "-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----\n",
		BeaconSalt:   "abababababababababababababababab",
		PayloadSecret: secret,
		Lateral: &LateralOptions{
			LinkID: "12121212121212121212121212121212", LinkKey: linkKey,
			Transport: "smb", Direction: "bind", Address: `\\.\pipe\msagent_ab12`, ConnectTimeout: 10, RetryInterval: 5,
		},
	}
	b.SetProfile(beaconprofile.Default())
	saltHex, keyHex, err := b.payloadMaterial()
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "Windows")
	if err := util.CopyDir(filepath.Join("beacons", "http", "Windows"), dst); err != nil {
		t.Fatal(err)
	}
	conf := b.genConfigHTTP("", "", profileImportPath("windows"), b.BeaconSalt, saltHex, keyHex)
	if err := os.WriteFile(filepath.Join(dst, "config", "conf.go"), []byte(conf), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dst, "leaf_windows.exe")
	cmd := exec.Command("go", "build", "-mod=vendor", "-o", out, ".")
	cmd.Dir = dst
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("编译 Windows 横向叶子失败：%v\n%s", err, o)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(bin, []byte(linkKey)) {
		t.Fatal("产物里缺少 link_key")
	}
}
