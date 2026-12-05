package model

import (
	"testing"
)

func TestMcpCallStatRecordAndTotals(t *testing.T) {
	setupStatDB(t)
	today := "2026-11-11"

	// 同一操作重复计数只自增，不插入重复行。
	for i := 0; i < 3; i++ {
		if err := RecordMcpCallStat(today, "host.cmd", McpCallOutcomeSuccess); err != nil {
			t.Fatalf("记录成功计数失败：%v", err)
		}
	}
	if err := RecordMcpCallStat(today, "host.cmd", McpCallOutcomeFailure); err != nil {
		t.Fatalf("记录失败计数失败：%v", err)
	}
	if err := RecordMcpCallStat(today, "host.remove", McpCallOutcomeIntercept); err != nil {
		t.Fatalf("记录拦截计数失败：%v", err)
	}
	// 未知取值与空日期/空操作都应被忽略而不是写脏数据。
	if err := RecordMcpCallStat(today, "host.cmd", "unknown"); err != nil {
		t.Fatalf("未知取值不应报错：%v", err)
	}
	if err := RecordMcpCallStat("", "host.cmd", McpCallOutcomeSuccess); err != nil {
		t.Fatalf("空日期不应报错：%v", err)
	}
	if err := RecordMcpCallStat(today, "", McpCallOutcomeSuccess); err != nil {
		t.Fatalf("空操作 id 不应报错：%v", err)
	}

	var rows []McpCallStat
	if err := DB.Find(&rows).Error; err != nil {
		t.Fatalf("读取计数失败：%v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("应有 2 行计数（两个操作 id），实际 %d：%+v", len(rows), rows)
	}

	totals, err := McpCallStatTotals()
	if err != nil {
		t.Fatalf("汇总计数失败：%v", err)
	}
	if totals.Success != 3 || totals.Failure != 1 || totals.Intercept != 1 {
		t.Fatalf("累计计数不符：%+v", totals)
	}
	if totals.Total != 5 {
		t.Fatalf("总调用数应为成功+失败+拦截=5，实际 %d", totals.Total)
	}
}

func TestMcpCallStatByDatesAndOps(t *testing.T) {
	setupStatDB(t)
	today := "2026-11-11"
	yesterday := "2026-11-10"

	_ = RecordMcpCallStat(today, "host.cmd", McpCallOutcomeSuccess)
	_ = RecordMcpCallStat(today, "host.cmd", McpCallOutcomeSuccess)
	_ = RecordMcpCallStat(today, "host.cmd", McpCallOutcomeFailure)
	_ = RecordMcpCallStat(today, "host.list", McpCallOutcomeIntercept)
	_ = RecordMcpCallStat(yesterday, "host.cmd", McpCallOutcomeSuccess)

	byDate, err := McpCallStatByDates([]string{today, yesterday, "2026-11-09"})
	if err != nil {
		t.Fatalf("按日期读取失败：%v", err)
	}
	if byDate[today].Success != 2 || byDate[today].Failure != 1 || byDate[today].Intercept != 1 {
		t.Fatalf("当日计数不符：%+v", byDate[today])
	}
	if byDate[today].Total != 4 {
		t.Fatalf("当日总数应为 4，实际 %d", byDate[today].Total)
	}
	if byDate[yesterday].Success != 1 {
		t.Fatalf("昨日计数不符：%+v", byDate[yesterday])
	}
	if _, ok := byDate["2026-11-09"]; ok {
		t.Fatal("不存在的日期不应出现在结果中")
	}

	ops, err := McpCallStatByOps()
	if err != nil {
		t.Fatalf("按操作读取失败：%v", err)
	}
	if len(ops) != 2 {
		t.Fatalf("应有 2 个操作 id，实际 %d：%+v", len(ops), ops)
	}
	// 按总调用数降序：host.cmd=4（今日 2 成功 + 1 失败 + 昨日 1 成功）在前，host.list=1 在后。
	if ops[0].OpId != "host.cmd" || ops[0].Total != 4 {
		t.Fatalf("操作明细排序不符：%+v", ops)
	}
	if ops[0].Success != 3 || ops[0].Failure != 1 {
		t.Fatalf("host.cmd 计数不符：%+v", ops[0])
	}
	if ops[1].OpId != "host.list" || ops[1].Intercept != 1 {
		t.Fatalf("操作明细内容不符：%+v", ops)
	}
}

func TestMcpCallStatEmptyDatabase(t *testing.T) {
	setupStatDB(t)

	totals, err := McpCallStatTotals()
	if err != nil {
		t.Fatalf("空库汇总失败：%v", err)
	}
	if totals.Total != 0 || totals.Success != 0 || totals.Failure != 0 || totals.Intercept != 0 {
		t.Fatalf("空库计数应全为 0：%+v", totals)
	}

	byDate, err := McpCallStatByDates([]string{"2026-11-11"})
	if err != nil {
		t.Fatalf("空库按日期读取失败：%v", err)
	}
	if len(byDate) != 0 {
		t.Fatalf("空库按日期读取应为空：%+v", byDate)
	}

	ops, err := McpCallStatByOps()
	if err != nil {
		t.Fatalf("空库按操作读取失败：%v", err)
	}
	if len(ops) != 0 {
		t.Fatalf("空库按操作读取应为空：%+v", ops)
	}
}
