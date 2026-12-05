package builder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLateralExecTemplatesStayInSync 守护 0xB8/0xB9 的四棵树一致性：
// 平台内两棵树逐字节一致；send.go 分派与 caps 声明齐全。
func TestLateralExecTemplatesStayInSync(t *testing.T) {
	for _, pair := range [][2]string{
		{"Linux", "ShellCode/Linux"},
		{"Windows", "ShellCode/Windows"},
	} {
		for _, f := range []string{"core/lateralexec.go", "core/token.go", "core/relay.go"} {
			a := filepath.Join("beacons", "http", pair[0], f)
			b := filepath.Join("beacons", "http", pair[1], f)
			if !sameFile(t, a, b) {
				t.Fatalf("%s 与 %s 必须逐字节一致", a, b)
			}
		}
		// 0xB8 的 temp 对象与 trojan 桶是同一份二进制字节（不是 0xB4 的
		// hex 文本）：拉取 MUST 按原始字节拼接并直接校验 sha256。这条断言
		// 防止再退回 hex 解码导致实机投递报「非法 hex 字符」。
		for _, tree := range []string{pair[0], pair[1]} {
			src, err := os.ReadFile(filepath.Join("beacons", "http", tree, "core/lateralexec.go"))
			if err != nil {
				t.Fatal(err)
			}
			code := string(src)
			for _, banned := range []string{"HttpPullToMemory(", "appendHex(", "lateralAppendHex("} {
				if strings.Contains(code, banned) {
					t.Fatalf("%s/core/lateralexec.go 的 0xB8 拉取不得复用 hex 解码路径（%s）", tree, banned)
				}
			}
			if !strings.Contains(code, "lateralExecPull(") {
				t.Fatalf("%s/core/lateralexec.go 缺少按原始字节拉取的 lateralExecPull", tree)
			}
			// 0xB9 make 的 LogonUser 必须按登录类型选提供者：
			// LOGON32_LOGON_NEW_CREDENTIALS 只受 WINNT50 支持，传 DEFAULT 会
			// 回 1367「invalid logon type」（Windows 实机验证发现）。
			tokSrc, err := os.ReadFile(filepath.Join("beacons", "http", tree, "core/token.go"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(tree, "Windows") && !strings.Contains(string(tokSrc), "logonProvider(logonType)") {
				t.Fatalf("%s/core/token.go 的 LogonUser 未按登录类型选择提供者", tree)
			}
		}
	}
	trees := map[string][]string{
		"linux":   {"Linux", "ShellCode/Linux"},
		"windows": {"Windows", "ShellCode/Windows"},
	}
	for plat, names := range trees {
		for _, tree := range names {
			send, err := os.ReadFile(filepath.Join("beacons", "http", tree, "core/send.go"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{`task_type == "0xB8"`, `task_type == "0xB9"`, "LateralExec(", "LateralToken("} {
				if !strings.Contains(string(send), want) {
					t.Fatalf("%s/core/send.go 缺少 %q", tree, want)
				}
			}
			capsWant := "lateral_exec_ssh_v1"
			if plat == "windows" {
				capsWant = "lateral_exec_psexec_v1"
				if !strings.Contains(string(send), "token_ops_v1") {
					t.Fatalf("%s/core/send.go 缺少 token_ops_v1 能力声明", tree)
				}
			}
			if !strings.Contains(string(send), capsWant) {
				t.Fatalf("%s/core/send.go 缺少 %s 能力声明", tree, capsWant)
			}
		}
	}
}
