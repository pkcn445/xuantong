package builder

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"xuantong/pkg/beaconprofile"
	"xuantong/sdk/util"
)

var beaconSaltPattern = regexp.MustCompile(`var BEACON_SALT="([0-9a-f]*)"`)

// TestShellcodeConfUsesBuildLevelBeaconSalt 保证每次构建写入的 BeaconSalt 独立：
// 注入/克隆出的实例要与在跑的后门算出不同的 beacon_id，否则实例拿不到任务。
func TestShellcodeConfUsesBuildLevelBeaconSalt(t *testing.T) {
	listenerSalt := strings.Repeat("ab", 16)
	b := &Builder{
		Server:         "127.0.0.1",
		Port:           "27001",
		Control:        []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f"},
		ResourceServer: "127.0.0.1",
		ResourcePort:   "27003",
		Data:           []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		RSAPublicKey:   "-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----\n",
		BeaconSalt:     listenerSalt,
		PayloadSecret:  []byte("0123456789abcdef0123456789abcdef"),
	}
	b.SetProfile(beaconprofile.Default())

	salts := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		dir := filepath.Join(t.TempDir(), "Windows")
		if err := util.CopyDir(filepath.Join("beacons", "http", "Windows"), dir); err != nil {
			t.Fatalf("复制模板失败: %v", err)
		}
		if _, err := b.writeShellcodeConf(dir, profileImportPath("windows")); err != nil {
			t.Fatalf("写配置失败: %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "config", "conf.go"))
		if err != nil {
			t.Fatal(err)
		}
		m := beaconSaltPattern.FindStringSubmatch(string(raw))
		if m == nil {
			t.Fatalf("配置里没有 BEACON_SALT：\n%s", raw)
		}
		if len(m[1]) != 32 {
			t.Fatalf("构建级 BeaconSalt 长度应为 32 hex，实际 %d：%s", len(m[1]), m[1])
		}
		if m[1] == listenerSalt {
			t.Fatal("构建级 BeaconSalt 复用了监听器级的盐")
		}
		salts = append(salts, m[1])
	}
	if salts[0] == salts[1] {
		t.Fatalf("两次构建写入了同一个 BeaconSalt：%s", salts[0])
	}
	if b.BeaconSalt != listenerSalt {
		t.Fatalf("监听器级 BeaconSalt 被改写：%s", b.BeaconSalt)
	}
}

// TestBuildBeaconSaltIsRandom 保证构建级盐每次都是新的随机值。
func TestBuildBeaconSaltIsRandom(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		salt, err := buildBeaconSalt()
		if err != nil {
			t.Fatalf("生成失败: %v", err)
		}
		if len(salt) != 32 {
			t.Fatalf("盐长度应为 32 hex，实际 %d", len(salt))
		}
		if seen[salt] {
			t.Fatalf("生成了重复的盐：%s", salt)
		}
		seen[salt] = true
	}
}
