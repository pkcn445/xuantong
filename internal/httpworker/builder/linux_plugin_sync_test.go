package builder

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestLinuxPluginTemplatesStayInSync guards the "two Linux template trees" rule:
// memfd_exec.go must be byte-identical, and neither plugin.go may write plugins to disk.
func TestLinuxPluginTemplatesStayInSync(t *testing.T) {
	linuxDir := filepath.Join("beacons", "http", "Linux", "core")
	shellDir := filepath.Join("beacons", "http", "ShellCode", "Linux", "core")

	if !sameFile(t, filepath.Join(linuxDir, "memfd_exec.go"), filepath.Join(shellDir, "memfd_exec.go")) {
		t.Fatalf("memfd_exec.go differs between Linux and ShellCode/Linux templates")
	}
	if !sameFile(t, filepath.Join(linuxDir, "plugin_exec.go"), filepath.Join(shellDir, "plugin_exec.go")) {
		t.Fatalf("plugin_exec.go differs between Linux and ShellCode/Linux templates")
	}
	// 0xAB 插件治理的运行中插件登记表与终止语义是跨平台契约的一部分，
	// 同平台两棵树必须一字不差。
	if !sameFile(t, filepath.Join(linuxDir, "pluginctl.go"), filepath.Join(shellDir, "pluginctl.go")) {
		t.Fatalf("pluginctl.go differs between Linux and ShellCode/Linux templates")
	}

	for _, dir := range []string{linuxDir, shellDir} {
		data, err := os.ReadFile(filepath.Join(dir, "plugin.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"os.OpenFile", "os.Remove(", "/tmp/"} {
			if bytes.Contains(data, []byte(forbidden)) {
				t.Fatalf("%s must not contain %q (plugin loading must stay off-disk)", dir, forbidden)
			}
		}
		for _, required := range []string{"DownPluginBytes", "memfdLoad", "runMemfd"} {
			if !bytes.Contains(data, []byte(required)) {
				t.Fatalf("%s must use %s", dir, required)
			}
		}
	}
}
