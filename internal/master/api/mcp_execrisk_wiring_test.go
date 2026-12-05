package api

import (
	"strings"
	"testing"

	"xuantong/internal/master/mcp"
	"xuantong/pkg/model"
)

// modelSaveMcpSettingWithPatterns 保存一条只带追加模式的 MCP 配置（测试用）。
func modelSaveMcpSettingWithPatterns(t *testing.T, patterns ...string) error {
	t.Helper()
	return model.SaveMcpSetting(true, 600, &patterns, "admin")
}

// TestCommandToolsRiskCheckWired 断言命令类工具都挂了按次危险判定：
// 危险命令命中并带可读原因，常规命令不命中。
func TestCommandToolsRiskCheckWired(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)

	for _, id := range []string{"host.cmd", "host.terminal.relay.exec", "nc.relay.exec", "worker.console.exec"} {
		op, ok := cat.Get(id)
		if !ok {
			t.Fatalf("工具 %s 未注册", id)
		}
		if op.RiskCheck == nil {
			t.Fatalf("工具 %s 未挂按次风险判定", id)
		}

		dangerous, hit, err := op.RiskCheck(mcp.Args{"command": "rm -rf /var/data"})
		if err != nil {
			t.Fatalf("%s 判定报错：%v", id, err)
		}
		if !dangerous || hit == "" {
			t.Fatalf("%s 未拦截危险命令（命中：%q）", id, hit)
		}
		if !strings.Contains(hit, "规则") {
			t.Fatalf("%s 的命中原因不可读：%q", id, hit)
		}

		dangerous, hit, err = op.RiskCheck(mcp.Args{"command": "ls -l /var/log"})
		if err != nil {
			t.Fatalf("%s 判定报错：%v", id, err)
		}
		if dangerous {
			t.Fatalf("%s 误伤常规命令（命中：%q）", id, hit)
		}
	}
}

// TestHostCommandRiskCheckWired 断言 host.command 只对 shell/execute 载荷套用
// shell 危险模式，自定义指令不误伤。
func TestHostCommandRiskCheckWired(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	op, ok := cat.Get("host.command")
	if !ok || op.RiskCheck == nil {
		t.Fatal("host.command 未注册或未挂按次风险判定")
	}
	dangerous, hit, err := op.RiskCheck(mcp.Args{"command": "shell rm -rf /var/data"})
	if err != nil || !dangerous || hit == "" {
		t.Fatalf("shell 危险载荷应命中：dangerous=%v hit=%q err=%v", dangerous, hit, err)
	}
	dangerous, _, err = op.RiskCheck(mcp.Args{"command": "nosuch rm -rf /var/data"})
	if err != nil || dangerous {
		t.Fatalf("自定义指令不应套 shell 正则：dangerous=%v err=%v", dangerous, err)
	}
}

// TestCommandToolsRiskCheckUsesConsolePatterns 断言控制台追加的模式对命令类
// 工具同样生效（内置清单 + 追加清单合并判定）。
func TestCommandToolsRiskCheckUsesConsolePatterns(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)

	if err := modelSaveMcpSettingWithPatterns(t, `mysqldump\s+--all-databases`); err != nil {
		t.Fatalf("保存追加模式失败：%v", err)
	}
	defer func() {
		_ = modelSaveMcpSettingWithPatterns(t, "")
	}()

	op, _ := cat.Get("host.cmd")
	dangerous, hit, err := op.RiskCheck(mcp.Args{"command": "mysqldump --all-databases"})
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if !dangerous {
		t.Fatalf("控制台追加模式未命中：%q", hit)
	}
}
