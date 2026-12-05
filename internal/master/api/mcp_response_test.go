package api

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"xuantong/internal/master/mcp"
	pb "xuantong/sdk/proto"
)

// sortedKeys 返回 map 的键集合（用于断言响应顶层字段集合）。
func sortedKeys(res map[string]interface{}) []string {
	keys := make([]string, 0, len(res))
	for k := range res {
		keys = append(keys, k)
	}
	return keys
}

// mcpDataList 取出响应里的 data 数组（分页后是切片，未分页时是原始 JSON）。
func mcpDataList(res map[string]interface{}) []json.RawMessage {
	switch v := res["data"].(type) {
	case json.RawMessage:
		var list []json.RawMessage
		_ = json.Unmarshal(v, &list)
		return list
	case []json.RawMessage:
		return v
	}
	return nil
}

// TestMcpProcListWhitelistsV2Fields 断言进程结果的顶层字段只含白名单里的那几个：
// format/process_json/process_at/task_id 与既有的 message/data，
// 不会把控制台响应的其它顶层字段带进 MCP。
func TestMcpProcListWhitelistsV2Fields(t *testing.T) {
	_, cat, fake := setupTaskMcpTest(t, false)
	raw := `{"version":2,"entries":[{"pid":4,"name":"System"}]}`
	fake.hostInfo = &pb.HostInfoMsg{
		Id: "host-1", Process: "4,System ", ProcessJson: raw, ProcessAt: 1760000000123,
	}

	res, err := runMcpOp(t, cat, "host.proc.list", mcp.Args{"host_id": "host-1"})
	if err != nil {
		t.Fatalf("host.proc.list 执行失败：%v", err)
	}
	if got := res["format"]; got != "v2" {
		t.Fatalf("format = %v，期望 v2", got)
	}
	if got := res["process_json"]; got != raw {
		t.Fatalf("process_json = %v，期望原文", got)
	}
	if got := res["process_at"]; got != json.Number("1760000000123") {
		t.Fatalf("process_at = %v（%T），期望 1760000000123", got, got)
	}
	// 未刷新时不带任务标识，也不该出现 note
	if _, ok := res["task_id"]; ok {
		t.Fatalf("只读快照不应带 task_id：%+v", res)
	}
	if _, ok := res["note"]; ok {
		t.Fatalf("只读快照不应带降级说明：%+v", res)
	}
	allowed := map[string]bool{"message": true, "data": true, "format": true,
		"process_json": true, "process_at": true, "task_id": true, "note": true}
	for _, k := range sortedKeys(res) {
		if !allowed[k] {
			t.Fatalf("响应含白名单外的顶层字段 %q：%v", k, sortedKeys(res))
		}
	}
}

// TestMcpProcListFreshReturnsBaselineAndTaskID 断言 fresh=true 时返回旧基线并带上任务标识。
func TestMcpProcListFreshReturnsBaselineAndTaskID(t *testing.T) {
	_, cat, fake := setupTaskMcpTest(t, false)
	raw := `{"version":2,"entries":[{"pid":4,"name":"System"}]}`
	fake.hostInfo = &pb.HostInfoMsg{
		Id: "host-1", Process: "4,System ", ProcessJson: raw, ProcessAt: 1760000000123,
	}

	res, err := runMcpOp(t, cat, "host.proc.list", mcp.Args{"host_id": "host-1", "fresh": true})
	if err != nil {
		t.Fatalf("host.proc.list 执行失败：%v", err)
	}
	if got := res["task_id"]; got == "" || got == nil {
		t.Fatalf("fresh 下发应回带任务标识：%+v", res)
	}
	if got := res["process_json"]; got != raw {
		t.Fatalf("fresh 时应同时返回旧基线：%v", got)
	}
	if got := res["format"]; got != "v2" {
		t.Fatalf("format = %v，期望 v2", got)
	}
}

// TestMcpDirListFreshMapsToIsupdate 断言 fresh 参数映射到控制台的 isupdate：
// 不带 fresh 时读缓存（不下发任务），带 fresh 时下发列举任务并回带任务标识。
func TestMcpDirListFreshMapsToIsupdate(t *testing.T) {
	_, cat, fake := setupTaskMcpTest(t, false)
	fake.dirs = map[string]string{"host-1|/tmp": `[["a.txt","1"]]`}

	res, err := runMcpOp(t, cat, "host.dir.list", mcp.Args{"host_id": "host-1", "path": "/tmp"})
	if err != nil {
		t.Fatalf("host.dir.list 执行失败：%v", err)
	}
	if _, ok := res["task_id"]; ok {
		t.Fatalf("读缓存时不应带任务标识：%+v", res)
	}
	data, _ := res["data"].(json.RawMessage)
	if !strings.Contains(string(data), "a.txt") {
		t.Fatalf("未透出缓存内容：%v", res)
	}

	res, err = runMcpOp(t, cat, "host.dir.list", mcp.Args{"host_id": "host-1", "path": "/tmp", "fresh": true})
	if err != nil {
		t.Fatalf("host.dir.list 执行失败：%v", err)
	}
	if got, _ := res["task_id"].(string); got == "" {
		t.Fatalf("fresh 下发应回带任务标识：%+v", res)
	}
}

// TestMcpTaskLogPaginationReassembles 断言分页翻回来的条目与全量一致（不重不漏）。
func TestMcpTaskLogPaginationReassembles(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	const total = 7
	for i := 0; i < total; i++ {
		if _, err := runMcpOp(t, cat, "host.cmd", mcp.Args{
			"host_id": "host-1", "command": strings.Repeat("x", i+1),
		}); err != nil {
			t.Fatalf("host.cmd 执行失败：%v", err)
		}
	}

	full, err := runMcpOp(t, cat, "host.tasklog", mcp.Args{"host_id": "host-1"})
	if err != nil {
		t.Fatalf("host.tasklog 执行失败：%v", err)
	}
	fullList := mcpDataList(full)
	if len(fullList) != total {
		t.Fatalf("全量返回 %d 条，期望 %d 条", len(fullList), total)
	}

	var paged []json.RawMessage
	for offset := 0; offset < total; offset += 3 {
		res, err := runMcpOp(t, cat, "host.tasklog", mcp.Args{
			"host_id": "host-1", "offset": offset, "limit": 3,
		})
		if err != nil {
			t.Fatalf("host.tasklog 执行失败：%v", err)
		}
		if _, ok := res["next_offset"]; !ok {
			t.Fatalf("分页时应回带 next_offset：%+v", res)
		}
		paged = append(paged, mcpDataList(res)...)
	}
	if len(paged) != len(fullList) {
		t.Fatalf("翻页取回 %d 条，期望 %d 条", len(paged), len(fullList))
	}
	for i := range fullList {
		if string(paged[i]) != string(fullList[i]) {
			t.Fatalf("第 %d 条不一致：%s != %s", i, paged[i], fullList[i])
		}
	}
}

// TestMcpTaskLogWithoutPagingKeepsShape 断言未传分页参数时响应形状不变
// （不出现 next_offset/truncated）。
func TestMcpTaskLogWithoutPagingKeepsShape(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	if _, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "whoami"}); err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	res, err := runMcpOp(t, cat, "host.tasklog", mcp.Args{"host_id": "host-1"})
	if err != nil {
		t.Fatalf("host.tasklog 执行失败：%v", err)
	}
	for _, k := range []string{"next_offset", "truncated", "total"} {
		if _, ok := res[k]; ok {
			t.Fatalf("未传分页参数时不应出现字段 %q：%v", k, sortedKeys(res))
		}
	}
}

// TestPaginateTextKeepsRuneBoundary 断言文本分片按字符切，中文不被截半，
// 且翻页拼回与原文一致。
func TestPaginateTextKeepsRuneBoundary(t *testing.T) {
	original := "中文任务结果：命令执行完毕 ✅"
	runes := []rune(original)
	var got string
	offset := 0
	for {
		chunk, next, truncated := paginateText(original, offset, 3)
		if !utf8.ValidString(chunk) {
			t.Fatalf("分片不是合法 UTF-8：%q", chunk)
		}
		got += chunk
		offset = next
		if !truncated {
			break
		}
	}
	if got != original {
		t.Fatalf("拼回结果不一致：%q != %q", got, original)
	}
	if len(runes) == 0 {
		t.Fatal("用例文本为空")
	}
}

// TestPaginateTextClampsOffset 断言越界的偏移被夹到文本末尾而不是报错。
func TestPaginateTextClampsOffset(t *testing.T) {
	text, next, truncated := paginateText("abc", 99, 10)
	if text != "" || next != 3 || truncated {
		t.Fatalf("越界偏移处理不符：text=%q next=%d truncated=%v", text, next, truncated)
	}
	text, next, truncated = paginateText("abc", -5, 10)
	if text != "abc" || next != 3 || truncated {
		t.Fatalf("负偏移处理不符：text=%q next=%d truncated=%v", text, next, truncated)
	}
}

// TestMcpTaskGetResultPagination 断言任务结果文本可分片，且拼回后与原文一致。
func TestMcpTaskGetResultPagination(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	res, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "中文命令"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	id := res["task_id"].(string)

	full, err := runMcpOp(t, cat, "host.task.get", mcp.Args{"host_id": "host-1", "task_id": id})
	if err != nil {
		t.Fatalf("host.task.get 失败：%v", err)
	}
	original, _ := full["result"].(string)
	if original == "" {
		t.Fatalf("未取到结果文本：%+v", full)
	}
	if _, ok := full["next_offset"]; ok {
		t.Fatalf("未传分片参数时不应出现 next_offset：%+v", full)
	}

	var got string
	offset := 0
	for {
		part, err := runMcpOp(t, cat, "host.task.get", mcp.Args{
			"host_id": "host-1", "task_id": id, "offset": offset, "limit": 2,
		})
		if err != nil {
			t.Fatalf("host.task.get 失败：%v", err)
		}
		text, _ := part["result"].(string)
		got += text
		truncated, _ := part["truncated"].(bool)
		if !truncated {
			break
		}
		next, _ := part["next_offset"].(int)
		if next <= offset {
			t.Fatalf("next_offset 未前进：offset=%d next=%v", offset, part["next_offset"])
		}
		offset = next
	}
	if got != original {
		t.Fatalf("拼回结果不一致：%q != %q", got, original)
	}
}
