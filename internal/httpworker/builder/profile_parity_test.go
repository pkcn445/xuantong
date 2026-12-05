package builder

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestProfileFilesStayInSync 守护 profile 驱动的四棵树共享文件。
func TestProfileFilesStayInSync(t *testing.T) {
	trees := []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}

	// 纯逻辑文件四棵逐字节一致。
	for _, rel := range []string{
		filepath.Join("profile", "profile.go"),
		filepath.Join("tools", "beaconcrypto.go"),
		filepath.Join("core", "taskguard.go"),
		filepath.Join("core", "taskguard_test.go"),
	} {
		base := filepath.Join("beacons", "http", "Linux", rel)
		for _, tree := range trees[1:] {
			if !sameFile(t, base, filepath.Join("beacons", "http", tree, rel)) {
				t.Fatalf("%s 在 %s 树中不一致", rel, tree)
			}
		}
	}

	// 同 OS 两棵逐字节一致；跨 OS 仅 module 名不同。
	for _, rel := range []string{
		filepath.Join("core", "beaconproto.go"),
		filepath.Join("core", "schedule.go"),
		filepath.Join("config", "conf.go"),
	} {
		if !sameFile(t, filepath.Join("beacons", "http", "Linux", rel),
			filepath.Join("beacons", "http", "ShellCode", "Linux", rel)) {
			t.Fatalf("Linux 与 ShellCode/Linux 的 %s 必须一致", rel)
		}
		if !sameFile(t, filepath.Join("beacons", "http", "Windows", rel),
			filepath.Join("beacons", "http", "ShellCode", "Windows", rel)) {
			t.Fatalf("Windows 与 ShellCode/Windows 的 %s 必须一致", rel)
		}
		linux := readTemplateFile(t, filepath.Join("beacons", "http", "Linux", rel))
		windows := readTemplateFile(t, filepath.Join("beacons", "http", "Windows", rel))
		if strings.ReplaceAll(windows, "trojan_for_windows", "trojan_for_linux") != linux {
			t.Fatalf("%s 跨平台逻辑必须一致（仅 module 名可不同）", rel)
		}
	}
}

// TestProfileTemplatesUseSharedHelpers 守护控制面调用点没有退回旧协议。
func TestProfileTemplatesUseSharedHelpers(t *testing.T) {
	for _, tree := range []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"} {
		core := filepath.Join("beacons", "http", tree, "core")
		send := readTemplateFile(t, filepath.Join(core, "send.go"))
		for _, want := range []string{"func GetHostInfo() Hostinfo", "CurrentBeaconID()"} {
			if !strings.Contains(send, want) {
				t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
			}
		}
		proto := readTemplateFile(t, filepath.Join(core, "beaconproto.go"))
		for _, want := range []string{"func Handshake()", "func TimeSync()", "ErrReauth", "SealGCM"} {
			if !strings.Contains(proto, want) {
				t.Fatalf("%s/core/beaconproto.go 缺少 %q", tree, want)
			}
		}
		if strings.Contains(send, "PHPSESSION") || strings.Contains(send, "GetLive") {
			t.Fatalf("%s/core/send.go 仍包含旧控制面协议", tree)
		}
	}
}
