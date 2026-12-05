package builder

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/util"
)

// TestLateralLeafCompiles 断言带 LATERAL 配置的 Linux 叶子模板能真实编译，
// 且 link_key 被写进产物、监听器秘密不被写进产物。
func TestLateralLeafCompiles(t *testing.T) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	linkKey := "abababababababababababababababababababababababababababababababab"
	b := &Builder{
		Server: "127.0.0.1", Port: "27001",
		Control: []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"},
		ResourceServer: "127.0.0.1", ResourcePort: "27003",
		Data: []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		RSAPublicKey: "-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----\n",
		BeaconSalt:   "abababababababababababababababab",
		PayloadSecret: secret,
		Lateral: &LateralOptions{
			LinkID: "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd", LinkKey: linkKey,
			Transport: "tcp", Direction: "bind", Address: ":4444", ConnectTimeout: 10, RetryInterval: 5,
		},
	}
	b.SetProfile(beaconprofile.Default())
	saltHex, keyHex, err := b.payloadMaterial()
	if err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "Linux")
	if err := util.CopyDir(filepath.Join("beacons", "http", "Linux"), dst); err != nil {
		t.Fatal(err)
	}
	conf := b.genConfigHTTP("", "", profileImportPath("linux"), b.BeaconSalt, saltHex, keyHex)
	if err := os.WriteFile(filepath.Join(dst, "config", "conf.go"), []byte(conf), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dst, "leaf_linux")
	cmd := exec.Command("go", "build", "-mod=vendor", "-o", out, ".")
	cmd.Dir = dst
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("编译横向叶子失败：%v\n%s", err, o)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(bin, []byte(linkKey)) {
		t.Fatal("产物里缺少 link_key")
	}
	if bytes.Contains(bin, []byte(hex.EncodeToString(secret))) {
		t.Fatal("产物里出现了监听器秘密")
	}
	// 叶子必须走链路：产物里应出现 LATERAL 的 link id。
	if !bytes.Contains(bin, []byte("cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd")) {
		t.Fatal("产物里缺少 link_id")
	}
}
