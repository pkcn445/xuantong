package builder

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/util"
)

func TestGenConfigRendersProfileAndCrypto(t *testing.T) {
	p := beaconprofile.Default()
	p.MountPrefix = "/assets/v2"
	p.Encoding = "hex"
	p.Padding.MaxBytes = 32
	p.Transport.UserAgent = "Mozilla/5.0 \"quoted\"\\line\nnext"
	p.Transport.Headers = map[string]string{"Z-Header": "z", "A-Header": "a"}
	p.Crypto.BeaconSalt = strings.Repeat("ab", 16)
	p.Scheduler.KillDate = "2027-01-02"
	p.Scheduler.WorkingHours.Enabled = true
	p.Scheduler.WorkingHours.Start = "09:30"
	p.Scheduler.WorkingHours.End = "18:00"
	p.Scheduler.WorkingHours.Days = []int{1, 2, 3, 4, 5}

	b := &Builder{
		Server:         "1.2.3.4",
		Port:           "27001",
		Control:        []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"},
		ResourceServer: "5.6.7.8",
		ResourcePort:   "27003",
		Data:           []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		RSAPublicKey:   "-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----\n",
		BeaconSalt:     strings.Repeat("ab", 16),
		TLSEnabled:     true,
		TLSPin:         strings.Repeat("cd", 32),
	}
	b.SetProfile(p)
	src := b.genConfigHTTP("", "", profileImportPath("windows"), b.BeaconSalt, strings.Repeat("11", 16), strings.Repeat("22", 32))
	if _, err := parser.ParseFile(token.NewFileSet(), "conf.go", src, 0); err != nil {
		t.Fatalf("生成的配置不是合法 Go：%v\n%s", err, src)
	}
	for _, want := range []string{
		`import "trojan_for_windows/profile"`,
		`MountPrefix: "/assets/v2"`,
		`Encoding: "hex"`,
		`PaddingMaxBytes: 32`,
		`TLSEnabled: true`,
		`TLSPinSHA256: "` + strings.Repeat("cd", 32) + `"`,
		`"A-Header": "a", "Z-Header": "z"`,
		`KillUnix:`,
		`WorkStartMin: 570`,
		`WorkEndMin: 1080`,
		`WorkDaysMask: 62`,
		`RSA_PUBLIC_KEY=`,
		`BEACON_SALT=`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("生成配置缺少 %q\n%s", want, src)
		}
	}
	if strings.Contains(src, `"quoted"`) {
		t.Fatal("UA 中的引号未被安全转义")
	}
}

// TestGeneratedConfigCompiles 把生成配置写入模板副本并真实编译 config 包，
// 防止字段名/导入路径与模板 profile 结构漂移。
func TestGeneratedConfigCompiles(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "Windows")
	if err := util.CopyDir(filepath.Join("beacons", "http", "Windows"), dst); err != nil {
		t.Fatalf("复制模板失败: %v", err)
	}
	p := beaconprofile.Default()
	p.Crypto.BeaconSalt = strings.Repeat("ab", 16)
	b := &Builder{
		Server:         "127.0.0.1",
		Port:           "27001",
		Control:        []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"},
		ResourceServer: "127.0.0.1",
		ResourcePort:   "27003",
		Data:           []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		RSAPublicKey:   "-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----\n",
		BeaconSalt:     p.Crypto.BeaconSalt,
	}
	b.SetProfile(p)
	conf := b.genConfigHTTP("", "", profileImportPath("windows"), b.BeaconSalt, strings.Repeat("11", 16), strings.Repeat("22", 32))
	if err := os.WriteFile(filepath.Join(dst, "config", "conf.go"), []byte(conf), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-mod=vendor", "./config")
	cmd.Dir = dst
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成配置编译失败: %v\n%s\n--- conf.go ---\n%s", err, out, conf)
	}
}

func TestCheckProfileRejectsMissingMaterial(t *testing.T) {
	b := &Builder{}
	b.SetProfile(beaconprofile.Default())
	if err := b.checkProfile(); err == nil {
		t.Fatal("缺少 RSA 公钥时应拒绝生成")
	}
	b.RSAPublicKey = "pub"
	if err := b.checkProfile(); err == nil {
		t.Fatal("缺少 beacon salt 时应拒绝生成")
	}
	b.BeaconSalt = strings.Repeat("ab", 16)
	p := b.Profile()
	p.TLS.Enabled = true
	b.SetProfile(p)
	if err := b.checkProfile(); err == nil {
		t.Fatal("TLS 缺少 pin 时应拒绝生成")
	}
	b.TLSPin = strings.Repeat("cd", 32)
	if err := b.checkProfile(); err != nil {
		t.Fatalf("材料齐全时不应报错：%v", err)
	}
}

func TestGoStringArrayEscapes(t *testing.T) {
	got := goStringArray([]string{`a"b`, `c\d`})
	if !strings.Contains(got, `"a\"b"`) || !strings.Contains(got, `"c\\d"`) {
		t.Fatalf("数组未安全转义：%s", got)
	}
}
