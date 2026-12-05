package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
)

// grantedReqs 返回文件节点收到的凭据申请副本。
func grantedReqs(f *fakeFile) []*pb.GrantTransferReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.GrantTransferReq(nil), f.granted...)
}

// setupFileTransferTest 装好 master handler：台账里放一个支持凭据握手的文件
// 节点与一个承载目标主机的监听器节点。host 为 nil 时该主机不在节点台账里。
func setupFileTransferTest(t *testing.T, host *pb.HostInfoMsg) (*Handler, *fakeFile, *addFakeHTTP) {
	t.Helper()
	h := setupAPITest(t)

	fileWorker := &fakeFile{}
	fileAddr := startFakeFileServer(t, fileWorker)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", fileAddr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002","public_addr_beacon":"1.2.3.4:27003",`+
			`"features":["cred_handshake_v1","fs_proto_v2"]}`, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}

	fakeListener := &addFakeHTTP{
		st:       &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"},
		hostInfo: host,
	}
	listenerAddr, _ := startServerWithFake(t, fakeListener)
	addTestListener(t, h, "node-a", listenerAddr)
	return h, fileWorker, fakeListener
}

// postFileTransfer 调一次文件类接口并返回业务码。
func postFileTransfer(t *testing.T, h *Handler, path string, body map[string]any) int {
	t.Helper()
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", path+"?fileworker=file-a", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "admin")

	switch path {
	case "/api/v1/c2/uploadtohost":
		h.UpFileToHost(c)
	case "/api/v1/c2/downfileonhost":
		h.DownFileOnHost(c)
	default:
		t.Fatalf("未知路径：%s", path)
	}
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	return resp.Code
}

// TestUpFileToHostGrantsTTLByHeartbeat 断言投递凭据的有效期按目标主机心跳
// 间隔约定。
//
// 凭据必须活到被控端下一次心跳取件：固定用文件节点的缺省 600 秒，慢心跳主机
// 上凭据会先过期，投递静默失败。
func TestUpFileToHostGrantsTTLByHeartbeat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fileWorker, fakeListener := setupFileTransferTest(t, &pb.HostInfoMsg{
		Id: "host-1", Online: true, OsType: "linux", SleepTime: "600", Caps: "file_cred_v1,file_proto_v2",
	})

	code := postFileTransfer(t, h, "/api/v1/c2/uploadtohost", map[string]any{
		"id": "host-1", "target_path": "/tmp", "filename": "a.txt", "filetime": "obj-1",
	})
	if code != 200 {
		t.Fatalf("投递编排失败，code=%d", code)
	}

	reqs := grantedReqs(fileWorker)
	if len(reqs) != 1 {
		t.Fatalf("应恰好申请一次凭据，实际 %d 次", len(reqs))
	}
	// 心跳 600 秒 → 600×3 = 1800 秒。
	if reqs[0].GetTtlSeconds() != 1800 {
		t.Fatalf("凭据有效期应为 1800 秒，实际 %d", reqs[0].GetTtlSeconds())
	}
	// 任务必须真的下发了。
	sent := fakeListener.sentCommands()
	if len(sent) != 1 || len(sent[0]) < 4 || sent[0][:4] != "0xA5" {
		t.Fatalf("应下发一条 0xA5 任务，实际：%v", sent)
	}
}

// TestHostFileName 断言文件名归一：取末段、两种分隔符都认、拒绝目录穿越。
//
// 不能用 filepath.Base：master 跑在 Linux，Linux 上 '\' 不是路径分隔符，
// Windows 路径会被原样返回。
func TestHostFileName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"a.txt", "a.txt", true},
		{"/tmp/a.txt", "a.txt", true},
		{`C:\Users\pkcn\a.txt`, "a.txt", true},
		{`C:\dir\..\evil.txt`, "evil.txt", true},
		{"../evil.txt", "evil.txt", true},
		{"  a.txt  ", "a.txt", true},
		{"", "", false},
		{"   ", "", false},
		{".", "", false},
		{"..", "", false},
		{`C:\dir\`, "dir", true},
	}
	for _, c := range cases {
		got, err := hostFileName(c.in)
		if c.ok != (err == nil) {
			t.Errorf("hostFileName(%q) 错误：%v", c.in, err)
			continue
		}
		if c.ok && got != c.want {
			t.Errorf("hostFileName(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

// TestUpFileToHostNormalizesWindowsFilename 断言投递内容里的文件名是单段名。
//
// 后门侧按「目标目录 + 文件名」字符串拼接落地路径，文件名带路径分隔符就可能
// 落到目标目录之外；Windows 路径的 ';' 之类分隔符更要在编排侧就截掉。
func TestUpFileToHostNormalizesWindowsFilename(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fileWorker, fakeListener := setupFileTransferTest(t, &pb.HostInfoMsg{
		Id: "host-1", Online: true, OsType: "windows", SleepTime: "600", Caps: "file_cred_v1,file_proto_v2",
	})

	code := postFileTransfer(t, h, "/api/v1/c2/uploadtohost", map[string]any{
		"id": "host-1", "target_path": `C:\temp`, "filename": `C:\Users\pkcn\a.txt`, "filetime": "obj-1",
	})
	if code != 200 {
		t.Fatalf("投递编排失败，code=%d", code)
	}

	reqs := grantedReqs(fileWorker)
	if len(reqs) != 1 {
		t.Fatalf("应恰好申请一次凭据，实际 %d 次", len(reqs))
	}
	if reqs[0].GetFilename() != "a.txt" {
		t.Fatalf("凭据绑定的文件名应为 a.txt，实际 %q", reqs[0].GetFilename())
	}
	sent := fakeListener.sentCommands()
	if len(sent) != 1 {
		t.Fatalf("应下发一条任务，实际 %d 条", len(sent))
	}
	parts := strings.SplitN(sent[0], "|", 5)
	if len(parts) != 5 {
		t.Fatalf("任务内容格式异常：%q", sent[0])
	}
	if parts[3] != "a.txt" {
		t.Fatalf("任务内容第 4 段应为 a.txt，实际 %q", parts[3])
	}
}

// TestUpFileToHostRejectsInvalidFilename 断言非法文件名被拒：既不铸凭据也不下发。
func TestUpFileToHostRejectsInvalidFilename(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, name := range []string{"", "..", "."} {
		h, fileWorker, fakeListener := setupFileTransferTest(t, &pb.HostInfoMsg{
			Id: "host-1", Online: true, OsType: "linux", SleepTime: "600", Caps: "file_cred_v1,file_proto_v2",
		})
		code := postFileTransfer(t, h, "/api/v1/c2/uploadtohost", map[string]any{
			"id": "host-1", "target_path": "/tmp", "filename": name, "filetime": "obj-1",
		})
		if code != 400 {
			t.Fatalf("文件名 %q 应被拒绝，code=%d", name, code)
		}
		if reqs := grantedReqs(fileWorker); len(reqs) != 0 {
			t.Fatalf("文件名 %q 被拒时不应铸发凭据，实际 %d 次", name, len(reqs))
		}
		if sent := fakeListener.sentCommands(); len(sent) != 0 {
			t.Fatalf("文件名 %q 被拒时不应下发任务，实际 %v", name, sent)
		}
	}
}

// TestDownFileOnHostNormalizesWindowsFilename 断言回传的展示名按 Windows 路径取末段。
//
// 目标路径来自主机目录列表，Windows 主机给的是 C:\... 形式。
func TestDownFileOnHostNormalizesWindowsFilename(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fileWorker, _ := setupFileTransferTest(t, &pb.HostInfoMsg{
		Id: "host-1", Online: true, OsType: "windows", SleepTime: "600", Caps: "file_cred_v1,file_proto_v2",
	})

	code := postFileTransfer(t, h, "/api/v1/c2/downfileonhost", map[string]any{
		"id": "host-1", "target_path": `C:\Users\pkcn\a.txt`,
	})
	if code != 200 {
		t.Fatalf("回传编排失败，code=%d", code)
	}
	reqs := grantedReqs(fileWorker)
	if len(reqs) != 1 {
		t.Fatalf("应恰好申请一次凭据，实际 %d 次", len(reqs))
	}
	if reqs[0].GetFilename() != "a.txt" {
		t.Fatalf("回传展示名应为 a.txt，实际 %q", reqs[0].GetFilename())
	}
}

// TestUpFileToHostDoesNotGrantWhenHostOffline 断言主机离线时不再铸发凭据：
// 文件节点的授权表容量有限，铸出去收不回的凭据会挤掉正在等被控端取件的有效凭据。
func TestUpFileToHostDoesNotGrantWhenHostOffline(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fileWorker, _ := setupFileTransferTest(t, &pb.HostInfoMsg{
		Id: "host-1", Online: false, OsType: "linux", SleepTime: "600", Caps: "file_cred_v1,file_proto_v2",
	})

	code := postFileTransfer(t, h, "/api/v1/c2/uploadtohost", map[string]any{
		"id": "host-1", "target_path": "/tmp", "filename": "a.txt", "filetime": "obj-1",
	})
	if code != 400 {
		t.Fatalf("主机离线时应拒绝，code=%d", code)
	}
	if reqs := grantedReqs(fileWorker); len(reqs) != 0 {
		t.Fatalf("主机离线时不应铸发凭据，实际 %d 次", len(reqs))
	}
}

// TestDownFileOnHostDoesNotGrantWhenHostOffline 断言回传链路同一顺序与口径。
func TestDownFileOnHostDoesNotGrantWhenHostOffline(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fileWorker, _ := setupFileTransferTest(t, &pb.HostInfoMsg{
		Id: "host-1", Online: false, OsType: "linux", SleepTime: "600", Caps: "file_cred_v1,file_proto_v2",
	})

	code := postFileTransfer(t, h, "/api/v1/c2/downfileonhost", map[string]any{
		"id": "host-1", "target_path": "/tmp/a.txt",
	})
	if code != 400 {
		t.Fatalf("主机离线时应拒绝，code=%d", code)
	}
	if reqs := grantedReqs(fileWorker); len(reqs) != 0 {
		t.Fatalf("主机离线时不应铸发凭据，实际 %d 次", len(reqs))
	}
}

// TestDownFileOnHostGrantsTTLByHeartbeat 断言回传凭据的有效期同样按心跳间隔约定。
func TestDownFileOnHostGrantsTTLByHeartbeat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h, fileWorker, fakeListener := setupFileTransferTest(t, &pb.HostInfoMsg{
		Id: "host-1", Online: true, OsType: "linux", SleepTime: "1200", Caps: "file_cred_v1,file_proto_v2",
	})

	code := postFileTransfer(t, h, "/api/v1/c2/downfileonhost", map[string]any{
		"id": "host-1", "target_path": "/tmp/a.txt",
	})
	if code != 200 {
		t.Fatalf("回传编排失败，code=%d", code)
	}
	reqs := grantedReqs(fileWorker)
	if len(reqs) != 1 {
		t.Fatalf("应恰好申请一次凭据，实际 %d 次", len(reqs))
	}
	// 心跳 1200 秒 → 3600 秒（上限）。
	if reqs[0].GetTtlSeconds() != 3600 {
		t.Fatalf("凭据有效期应为 3600 秒，实际 %d", reqs[0].GetTtlSeconds())
	}
	sent := fakeListener.sentCommands()
	if len(sent) != 1 || len(sent[0]) < 4 || sent[0][:4] != "0xA6" {
		t.Fatalf("应下发一条 0xA6 任务，实际：%v", sent)
	}
}
