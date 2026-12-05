package builder

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/util"
)

// TestPayloadMaterialNeverLeaksSecret 断言编译产物里**只有派生出的载荷密钥**，
// 监听器秘密本身绝不进产物字节。
//
// 做法：用一份已知的监听器秘密走真实的编译路径生成配置、编译 Linux 模板树，
// 再在产物字节里检索秘密的字面量（不存在）与载荷密钥的字面量（存在）。
//
// 这条一旦被打破，监听器秘密就随每个产物分发到受控端——任何拿到产物的人
// 都能算出任意载荷的证明，载荷身份校验形同虚设。
func TestPayloadMaterialNeverLeaksSecret(t *testing.T) {
	secret := bytes.Repeat([]byte{0x5a}, 32)
	b := &Builder{
		Server:         "127.0.0.1",
		Port:           "27001",
		Control:        []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"},
		ResourceServer: "127.0.0.1",
		ResourcePort:   "27003",
		Data:           []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		RSAPublicKey:   "-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----\n",
		BeaconSalt:     strings.Repeat("ab", 16),
		PayloadSecret:  secret,
	}
	b.SetProfile(beaconprofile.Default())
	if err := b.checkProfile(); err != nil {
		t.Fatalf("profile 材料不齐：%v", err)
	}

	saltHex, keyHex, err := b.payloadMaterial()
	if err != nil {
		t.Fatalf("生成载荷材料失败：%v", err)
	}
	if len(saltHex) != 32 || len(keyHex) != 64 {
		t.Fatalf("载荷材料长度不对：salt=%d key=%d", len(saltHex), len(keyHex))
	}
	// 载荷标识每次编译都重新随机生成：两次调用不得得到同一个标识。
	salt2, _, err := b.payloadMaterial()
	if err != nil {
		t.Fatalf("生成载荷材料失败：%v", err)
	}
	if salt2 == saltHex {
		t.Fatal("载荷标识被复用：两次编译必须得到不同的标识")
	}

	conf := b.genConfigHTTP("", "", profileImportPath("linux"), b.BeaconSalt, saltHex, keyHex)
	if strings.Contains(conf, "5a5a5a5a") {
		t.Fatal("生成的配置里出现了监听器秘密")
	}

	dst := filepath.Join(t.TempDir(), "Linux")
	if err := util.CopyDir(filepath.Join("beacons", "http", "Linux"), dst); err != nil {
		t.Fatalf("复制模板失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dst, "config", "conf.go"), []byte(conf), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dst, "beacon_linux")
	cmd := exec.Command("go", "build", "-mod=vendor", "-o", out, ".")
	cmd.Dir = dst
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("编译模板树失败：%v\n%s", err, o)
	}

	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("读取产物失败：%v", err)
	}
	if bytes.Contains(bin, []byte(strings.Repeat("5a", 32))) {
		t.Fatal("产物里出现了监听器秘密")
	}
	if !bytes.Contains(bin, []byte(keyHex)) {
		t.Fatal("产物里应包含派生出的载荷密钥")
	}
	if !bytes.Contains(bin, []byte(saltHex)) {
		t.Fatal("产物里应包含载荷标识")
	}
}
