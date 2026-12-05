package mcp

import (
	"testing"
	"time"

	"xuantong/pkg/model"
)

// callStatCounts 读取当前计数表的三类计数与总数。
func callStatCounts(t *testing.T) model.McpCallStatSummary {
	t.Helper()
	totals, err := model.McpCallStatTotals()
	if err != nil {
		t.Fatalf("读取调用计数失败：%v", err)
	}
	return totals
}

func TestMcpCallStatCountsEachOutcome(t *testing.T) {
	env := setupMCPTest(t)

	// 1) 只读工具执行成功。
	postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"host.echo","arguments":{"text":"hi"}}}`)

	// 2) 缺少必填参数 -> 失败。
	postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"host.echo","arguments":{}}}`)

	// 3) 危险工具被拦截 -> 拦截。
	postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"host.delete_test","arguments":{"path":"/tmp/x"}}}`)

	// 4) 未注册的工具 -> 不计数。
	postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"host.not_exist","arguments":{}}}`)

	totals := callStatCounts(t)
	if totals.Success != 1 || totals.Failure != 1 || totals.Intercept != 1 {
		t.Fatalf("计数不符：%+v", totals)
	}
	if totals.Total != 3 {
		t.Fatalf("总调用数应为 3（未知工具不计入），实际 %d", totals.Total)
	}

	// 按操作 id 归集：host.echo 成功 1 失败 1，host.delete_test 拦截 1。
	ops, err := model.McpCallStatByOps()
	if err != nil {
		t.Fatalf("读取操作明细失败：%v", err)
	}
	if len(ops) != 2 {
		t.Fatalf("应有 2 个操作 id 的计数，实际 %d：%+v", len(ops), ops)
	}
	byID := map[string]model.McpCallStatOpSummary{}
	for _, op := range ops {
		byID[op.OpId] = op
	}
	if byID["host.echo"].Success != 1 || byID["host.echo"].Failure != 1 {
		t.Fatalf("host.echo 计数不符：%+v", byID["host.echo"])
	}
	if byID["host.delete_test"].Intercept != 1 {
		t.Fatalf("host.delete_test 计数不符：%+v", byID["host.delete_test"])
	}
}

func TestMcpCallStatUsesLocalDate(t *testing.T) {
	env := setupMCPTest(t)
	postRPC(t, env.router, testMcpKey,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"host.echo","arguments":{"text":"hi"}}}`)

	today := time.Now().Format("2006-01-02")
	byDate, err := model.McpCallStatByDates([]string{today})
	if err != nil {
		t.Fatalf("按日期读取失败：%v", err)
	}
	if byDate[today].Success != 1 {
		t.Fatalf("计数未落在本地日期 %s 上：%+v", today, byDate)
	}
}
