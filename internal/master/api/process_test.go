package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	pb "xuantong/sdk/proto"
)

func killHost() *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: "host-1", OsType: "windows", Cpu: "amd64", Online: true,
		SleepTime: "10", Caps: "proc_kill_v1", CurrentProcess: "100",
		Process: "100,beacon.exe 200,notepad.exe ",
	}
}

func setupProcessTest(t *testing.T, host *pb.HostInfoMsg) (*Handler, *addFakeHTTP) {
	t.Helper()
	h, fake, _ := setupInjectTest(t, host, "")
	return h, fake.addFakeHTTP
}

func callKillProcess(t *testing.T, h *Handler, role, id, pid string) (int, string) {
	t.Helper()
	data, _ := json.Marshal(map[string]string{"id": id, "pid": pid})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/killproc", bytes.NewReader(data))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", role)
	c.Set("username", testUserOfRole(role))
	h.KillProcess(c)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message
}

func callGetProc(t *testing.T, h *Handler, id, fresh string) map[string]any {
	t.Helper()
	data, _ := json.Marshal(map[string]string{"id": id, "fresh": fresh})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/getproc", bytes.NewReader(data))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.GetProcess(c)
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	return resp
}

func TestProcessCacheFormats(t *testing.T) {
	raw := `{"version":2,"entries":[{"pid":1,"name":"a"}]}`
	cases := []struct {
		name       string
		info       *pb.HostInfoMsg
		wantFormat string
		wantJSON   string
		wantLegacy string
	}{
		{"process_json", &pb.HostInfoMsg{ProcessJson: raw, Process: "1,a ", Caps: "proc_list_v2"}, "v2", raw, "1,a "},
		{"process_json without legacy", &pb.HostInfoMsg{ProcessJson: raw}, "v2", raw, "1,a "},
		{"raw in process", &pb.HostInfoMsg{Process: raw}, "v2", raw, "1,a "},
		{"cap without snapshot", &pb.HostInfoMsg{Caps: "proc_list_v2"}, "v2", "", ""},
		{"legacy", &pb.HostInfoMsg{Process: "1,a "}, "legacy", "", "1,a "},
		{"invalid json keeps legacy", &pb.HostInfoMsg{ProcessJson: "{bad", Process: "1,a ", Caps: "proc_list_v2"}, "legacy", "", "1,a "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			format, rawJSON, legacy := processCache(tc.info)
			if format != tc.wantFormat || rawJSON != tc.wantJSON || legacy != tc.wantLegacy {
				t.Fatalf("processCache = (%q,%q,%q)", format, rawJSON, legacy)
			}
		})
	}
}

func TestKillProcessSuccess(t *testing.T) {
	h, fakeHTTP := setupProcessTest(t, killHost())
	code, msg := callKillProcess(t, h, "admin", "host-1", "200")
	if code != 200 {
		t.Fatalf("code=%d message=%s", code, msg)
	}
	sent := fakeHTTP.sentCommands()
	if len(sent) != 1 || sent[0] != "0xAA|200" {
		t.Fatalf("下发内容 = %v，期望 0xAA|200", sent)
	}
}

func TestKillProcessRejections(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*pb.HostInfoMsg)
		role   string
		pid    string
		want   string
		code   int
	}{
		{"non-admin", func(*pb.HostInfoMsg) {}, "user", "200", "权限不足", 403},
		{"offline", func(h *pb.HostInfoMsg) { h.Online = false }, "admin", "200", "主机不在线", 0},
		{"old beacon", func(h *pb.HostInfoMsg) { h.Caps = "" }, "admin", "200", "后门版本过旧", 0},
		{"self", func(*pb.HostInfoMsg) {}, "admin", "100", "不能终止后门自身进程", 0},
		{"windows system idle", func(h *pb.HostInfoMsg) { h.Process = "4,System " }, "admin", "4", "不能终止系统进程", 0},
		{"linux init", func(h *pb.HostInfoMsg) {
			h.OsType = "linux"
			h.Process = "1,init 200,foo "
		}, "admin", "1", "不能终止系统进程", 0},
		{"not in snapshot", func(*pb.HostInfoMsg) {}, "admin", "300", "不在最近一次进程列表", 0},
		{"bad pid", func(*pb.HostInfoMsg) {}, "admin", "abc", "PID 必须为正整数", 0},
		{"zero pid", func(*pb.HostInfoMsg) {}, "admin", "0", "PID 必须为正整数", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := killHost()
			tc.mutate(host)
			h, fakeHTTP := setupProcessTest(t, host)
			code, msg := callKillProcess(t, h, tc.role, "host-1", tc.pid)
			want := tc.code
			if want == 0 {
				want = 400
			}
			if code != want || !strings.Contains(msg, tc.want) {
				t.Fatalf("code=%d message=%s，期望包含 %q", code, msg, tc.want)
			}
			if sent := fakeHTTP.sentCommands(); len(sent) != 0 {
				t.Fatalf("拒绝时不应下发任务：%v", sent)
			}
		})
	}
}

func TestGetProcessEmptyCacheReadOnly(t *testing.T) {
	host := killHost()
	host.Process = ""
	host.ProcessJson = ""
	host.Caps = "proc_list_v2"
	h, fakeHTTP := setupProcessTest(t, host)

	resp := callGetProc(t, h, "host-1", "false")
	if resp["data"] != "" {
		t.Fatalf("空缓存 data = %v", resp["data"])
	}
	if resp["format"] != "v2" {
		t.Fatalf("空缓存 format = %v", resp["format"])
	}
	if sent := fakeHTTP.sentCommands(); len(sent) != 0 {
		t.Fatalf("fresh=false 不应下发任务：%v", sent)
	}
}

func TestGetProcessResponseShape(t *testing.T) {
	host := killHost()
	host.Caps = "proc_list_v2,proc_kill_v1"
	host.ProcessJson = `{"version":2,"total":2,"entries":[{"pid":100,"name":"beacon.exe"},{"pid":200,"name":"notepad.exe"}]}`
	host.ProcessAt = 1760000000123
	h, fakeHTTP := setupProcessTest(t, host)

	resp := callGetProc(t, h, "host-1", "false")
	if resp["format"] != "v2" {
		t.Fatalf("format = %v", resp["format"])
	}
	if resp["process_json"] != host.ProcessJson {
		t.Fatalf("process_json = %v", resp["process_json"])
	}
	if resp["data"] != host.Process {
		t.Fatalf("data = %v", resp["data"])
	}
	if at, ok := resp["process_at"].(float64); !ok || int64(at) != host.ProcessAt {
		t.Fatalf("process_at = %v", resp["process_at"])
	}

	resp = callGetProc(t, h, "host-1", "true")
	if resp["data"] != "" {
		t.Fatalf("fresh 下发的 data 应为空，实际 %v", resp["data"])
	}
	if resp["format"] != "v2" {
		t.Fatalf("fresh format = %v", resp["format"])
	}
	sent := fakeHTTP.sentCommands()
	if len(sent) != 1 || sent[0] != "0xA2|" {
		t.Fatalf("下发内容 = %v，期望 0xA2|", sent)
	}
}
