package beaconsdk

import (
	"encoding/json"
	"testing"
)

// TestLostResultNoticeLiteral 逐字锁定丢失回执文案。与内置后门树内常量的
// 逐字一致由主仓 builder 的 parity 测试守护（SDK 独立分发时无法读树内文件）。
func TestLostResultNoticeLiteral(t *testing.T) {
	if LostResultNotice != "结果丢失：本地结果队列已满，该任务的结果未能上报" {
		t.Fatalf("丢失回执文案被改动：%q", LostResultNotice)
	}
	if MaxPendingResults != 64 || MaxLostResults != 64 {
		t.Fatal("结果队列护栏口径与内置后门不一致")
	}
}

func TestResultJSONShape(t *testing.T) {
	raw, err := json.Marshal(Result{ID: "t-1", Time: 1730000000123456789, Result: "上传成功！", Sleep: 30})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"t-1","time":1730000000123456789,"result":"上传成功！","sleep":30}`
	if string(raw) != want {
		t.Fatalf("Result JSON 形状不符：%s", raw)
	}
	// sleep 为 0 时省略（additive 字段，旧监听器可忽略）。
	raw, _ = json.Marshal(Result{Time: 1, Result: "ok"})
	if string(raw) != `{"id":"","time":1,"result":"ok"}` {
		t.Fatalf("sleep 省略形态不符：%s", raw)
	}
}

func TestHostInfoJSONShape(t *testing.T) {
	h := HostInfo{
		Id: bid(), BeaconId: bid(), Hostname: "demo", Username: "root",
		OsVersion: "Linux 6.x", OsType: "linux", Cpu: "amd64",
		LocalIp: "10.0.0.5", RemoteIp: "none", CodeType: "Golang",
		SleepTime: "5", Remark: "暂无备注", Current_Process: "4242",
		Caps: "proc_list_v2,proc_kill_v1", JitterPercent: 20,
	}
	raw, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "hostname", "username", "os_version", "os_type",
		"cpu", "local_ip", "remote_ip", "code_type", "sleep_time", "alive_time",
		"remark", "current_process", "caps", "beacon_id", "jitter_percent"} {
		if _, ok := m[key]; !ok {
			t.Errorf("HostInfo JSON 缺少字段 %q", key)
		}
	}
}

func TestProcListV2JSONShape(t *testing.T) {
	snap := ProcListV2{
		Version: ProcSnapshotVersion, GeneratedAt: 1730000000, Total: 1,
		Entries: []ProcEntry{{Pid: 1, Ppid: 0, Name: "init", User: "root", Arch: "amd64", Session: 1, Path: "/sbin/init"}},
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"version", "generated_at", "total", "entries"} {
		if _, ok := m[key]; !ok {
			t.Errorf("ProcListV2 JSON 缺少字段 %q", key)
		}
	}
	entries, ok := m["entries"].([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("entries 形状不符：%v", m["entries"])
	}
	entry, _ := entries[0].(map[string]any)
	for _, key := range []string{"pid", "ppid", "name", "user", "arch", "session", "path"} {
		if _, ok := entry[key]; !ok {
			t.Errorf("ProcEntry JSON 缺少字段 %q", key)
		}
	}
	if ProcMaxEntries != 2048 || ProcMaxBytes != 512*1024 || ProcSnapshotVersion != 2 {
		t.Fatal("进程快照常量与内置后门口径不一致")
	}
}

func TestTaskJSONShapeMatchesTree(t *testing.T) {
	raw := `{"id":"t-1","type":"0xA1","time":1730000000123456789,"task_content":"id"}`
	var task Task
	if err := json.Unmarshal([]byte(raw), &task); err != nil {
		t.Fatal(err)
	}
	if task.Type != TaskCommand || task.Content != "id" || task.Time != 1730000000123456789 {
		t.Fatalf("Task 解析不符：%+v", task)
	}
}

func bid() string { return "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899" }
