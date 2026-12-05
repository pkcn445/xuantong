package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
)

// lateralFakeListener 是横向投递链路的假监听器：记录 CreateLateralLink /
// GetLateralTask / GetTaskResults / 凭据本调用，SendCommand 回稳定 task_id。
type lateralFakeListener struct {
	*addFakeHTTP

	mu         sync.Mutex
	createReq  *pb.CreateLateralLinkReq
	lateralReq *pb.LateralLinkReq
	results    map[string]string
	// execResult 非空时用它替代 0xB8 的默认成功结果（供失败/超时用例）。
	execResult string
	// noExecResult 为真时 0xB8 不回报任何结果（供超时用例）。
	noExecResult bool
}

func (f *lateralFakeListener) CreateLateralLink(_ context.Context, req *pb.CreateLateralLinkReq) (*pb.CreateLateralLinkRsp, error) {
	f.mu.Lock()
	f.createReq = req
	f.mu.Unlock()
	return &pb.CreateLateralLinkRsp{
		Ok: true, LinkId: req.GetLinkId(), ObjectKey: "trojan-key",
		Filename: "leaf.bin", Sha256: "sha123", SizeBytes: 10,
		ParentAddr: "\\\\.\\pipe\\p", Transport: req.GetTransport(), Direction: req.GetDirection(),
		TempObjectKey: lateralTempKeyPrefix + req.GetLinkId(),
	}, nil
}

func (f *lateralFakeListener) GetLateralTask(_ context.Context, req *pb.LateralLinkReq) (*pb.LateralTaskRsp, error) {
	f.mu.Lock()
	f.lateralReq = req
	f.mu.Unlock()
	return &pb.LateralTaskRsp{Ok: true, LinkId: req.GetLinkId(), Content: "xtl1|ws|ws://x|KEY|" + req.GetLinkId() + "|tcp|bind|:1|600|5"}, nil
}

func (f *lateralFakeListener) GetTaskResults(_ context.Context, req *pb.TaskQueryReq) (*pb.TaskResultList, error) {
	f.mu.Lock()
	result := f.results[req.GetTaskId()]
	f.mu.Unlock()
	if result == "" {
		return &pb.TaskResultList{}, nil
	}
	return &pb.TaskResultList{Results: []*pb.TaskResult{{Id: req.GetTaskId(), Result: result}}}, nil
}

// SendCommand 覆写：记录任务并回稳定 task_id 与成功结果（0xB8 自动启动路径）。
func (f *lateralFakeListener) SendCommand(ctx context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	if req.GetType() == "0xB8" {
		id := "task-0xB8"
		f.mu.Lock()
		if !f.noExecResult {
			if f.execResult != "" {
				f.results[id] = f.execResult
			} else {
				f.results[id] = "横向投递(ssh)开始：目标 10.0.0.9\n叶子载荷已校验：10 字节\n链路 abc 待启动（0xB6）"
			}
		}
		f.mu.Unlock()
		ack, err := f.addFakeHTTP.SendCommand(ctx, req)
		if err != nil {
			return nil, err
		}
		return &pb.Ack{Ok: ack.GetOk(), TaskId: id}, nil
	}
	return f.addFakeHTTP.SendCommand(ctx, req)
}

func lateralLinuxParent() *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: "edge-linux", OsType: "linux", Cpu: "amd64", Online: true, SleepTime: "60",
		Caps: "lateral_parent_v1,lateral_tcp_v1,lateral_exec_ssh_v1,file_proto_v2",
	}
}

// lateralTestSeq 给每个测试的监听器节点起唯一名字。
//
// 一键投递的后台管线是 goroutine，会跨测试存活；节点名唯一后，残留 goroutine
// 在后续测试的库里查不到节点，不会把上一个测试的 link_id 写进下一个测试的
// 假节点（model.DB 是全局变量、每个测试各自替换）。
var lateralTestSeq atomic.Int64

func setupLateralExecTest(t *testing.T, host *pb.HostInfoMsg) (*Handler, *lateralFakeListener, *injectFakeFile) {
	t.Helper()
	h := setupAPITest(t)
	fakeFile := &injectFakeFile{
		statOK: true, statSize: 10,
		credStore: map[string]string{"cred-1": "s3cret"},
		credKinds: map[string]string{},
	}
	fileAddr := startInjectFileServer(t, fakeFile)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", fileAddr, apiTestKey,
		injectFileMeta, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	nodeName := fmt.Sprintf("node-a-%d", lateralTestSeq.Add(1))
	fake := &lateralFakeListener{
		addFakeHTTP: &addFakeHTTP{
			st:       &pb.WorkerStatus{Name: nodeName, Kind: "listener", Spec: "http/v1"},
			hostInfo: host,
		},
		results: map[string]string{},
	}
	listenerAddr := startInjectListenerServer(t, fake)
	if err := h.Registry.AddNode(registry.KindListener, nodeName, listenerAddr, apiTestKey,
		`{"public_addr":"9.9.9.9:27001","routes":["a","b","c","d","e","f"]}`,
		"", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	return h, fake, fakeFile
}

func callLateralExec(t *testing.T, h *Handler, body map[string]any) (int, string, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/lateral/exec", strings.NewReader(string(data)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.LateralExec(c)
	var resp struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message, resp.Data
}

// TestLateralExecSucceededIgnoresCleanupWording 守护成功判定：
// psexec 成功结果里会带「载荷文件清理：尽力删除失败（映像锁…）」，
// 不能因为出现「失败」二字就把成功投递判成失败（实机验证发现）。
func TestLateralExecSucceededIgnoresCleanupWording(t *testing.T) {
	ok := "横向投递(psexec)开始：目标 127.0.0.1\n" +
		"已建立 ADMIN$ 会话\n已写入载荷：\\\\127.0.0.1\\ADMIN$\\x.exe\n" +
		"已创建服务：xuantong\n服务已启动\n服务已标记删除\n" +
		"载荷文件清理：尽力删除失败（映像锁，运行期常态）\n" +
		"链路 abc 待启动（0xB6）"
	if !lateralExecSucceeded(ok) {
		t.Fatal("带清理失败说明的成功结果被误判为失败")
	}
	bad := "横向投递(psexec)开始：目标 127.0.0.1\n投递失败：启动服务失败：1053"
	if lateralExecSucceeded(bad) {
		t.Fatal("失败结果被误判为成功")
	}
}

// TestLateralExecMatrix 断言 master 预检矩阵：平台、传输配对、caps、凭据形态。
func TestLateralExecMatrix(t *testing.T) {
	h, _, _ := setupLateralExecTest(t, lateralLinuxParent())
	base := map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "username": "u", "password": "p"},
	}
	cases := []struct {
		name string
		mut  func(m map[string]any)
	}{
		{"ssh 配 smb", func(m map[string]any) { m["technique"] = "ssh"; m["transport"] = "smb" }},
		{"psexec 打 Linux 父级", func(m map[string]any) { m["technique"] = "psexec"; m["transport"] = "smb" }},
		{"未知技术", func(m map[string]any) { m["technique"] = "wmi" }},
		{"缺凭据", func(m map[string]any) { m["credential"] = map[string]any{"kind": "pw"} }},
		{"token 无 caps", func(m map[string]any) { m["credential"] = map[string]any{"kind": "token"} }},
		{"目标含分隔符", func(m map[string]any) { m["target_host"] = "a|b" }},
	}
	for _, tc := range cases {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		tc.mut(m)
		if code, msg, _ := callLateralExec(t, h, m); code == 200 {
			t.Fatalf("%s 应被拒绝：%s", tc.name, msg)
		}
	}
}

// TestLateralExecDispatchAndAutoStart 断言受理链路：
// CreateLateralLink 带 technique/exec_options、temp 推送凭据申请、
// 0xB8 内容含 base64 凭据且不含明文口令、结果成功后自动下发 0xB6。
func TestLateralExecDispatchAndAutoStart(t *testing.T) {
	h, fake, file := setupLateralExecTest(t, lateralLinuxParent())
	code, msg, data := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux", "arch": "amd64",
		"fileworker": "file-a", "remark": "jump-test",
		"credential": map[string]any{"kind": "pw", "username": "ops", "password": "P@ss|wd"},
	})
	if code != 200 {
		t.Fatalf("受理失败：%d %s", code, msg)
	}
	linkID, _ := data["link_id"].(string)
	if linkID == "" || data["temp_object_key"] != lateralTempKeyPrefix+linkID {
		t.Fatalf("响应数据不符：%v", data)
	}
	create := fake.createReq
	if create == nil || create.GetTechnique() != "ssh" {
		t.Fatalf("CreateLateralLink 未收到 technique=ssh：%v", create)
	}
	if create.GetExecOptions() == nil || !create.GetExecOptions().GetSelfDelete() {
		t.Fatalf("ssh 投递应带 SelfDelete：%v", create.GetExecOptions())
	}
	if create.GetPushGrants().GetShellcodeCredential() == "" {
		t.Fatal("应收到 temp 推送凭据")
	}
	if g := file.findGrant(pb.TransferDirection_TRANSFER_PUSH, "temp"); g == nil || g.GetObjectKey() != lateralTempKeyPrefix+linkID {
		t.Fatalf("temp 推送凭据未绑定投递对象：%v", g)
	}
	if g := file.findGrant(pb.TransferDirection_TRANSFER_PULL, "temp"); g == nil {
		t.Fatal("应申请 temp PULL 凭据")
	}
	// 0xB8 已下发：内容含 base64 口令、不含明文。
	sent := fake.sentCommands()
	if len(sent) == 0 || !strings.HasPrefix(sent[0], "0xB8|") {
		t.Fatalf("未下发 0xB8：%v", sent)
	}
	content := strings.TrimPrefix(sent[0], "0xB8|")
	if strings.Contains(content, "P@ss|wd") {
		t.Fatal("0xB8 内容泄露明文口令")
	}
	want := "pw:" + base64.StdEncoding.EncodeToString([]byte("ops")) + ":" + base64.StdEncoding.EncodeToString([]byte("P@ss|wd"))
	if !strings.Contains(content, want) {
		t.Fatalf("0xB8 凭据段不符：%s", content)
	}
	// 后台管线：等待自动下发 0xB6。
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sent = fake.sentCommands()
		if len(sent) >= 2 && strings.HasPrefix(sent[1], "0xB6|") {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(sent) < 2 || !strings.HasPrefix(sent[1], "0xB6|") {
		t.Fatalf("未自动下发 0xB6：%v", sent)
	}
	if fake.lateralReq == nil || fake.lateralReq.GetLinkId() != linkID {
		t.Fatalf("未取链路任务：%v", fake.lateralReq)
	}
}

// TestLateralExecCredRef 断言凭据本引用被解析进 0xB8（内存态）。
//
// 凭据本是平台级资产：解析对象是**所选文件节点**，不是父级所属监听器。
func TestLateralExecCredRef(t *testing.T) {
	h, fake, fakeFile := setupLateralExecTest(t, lateralLinuxParent())
	code, msg, _ := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "cred_ref": "cred-1"},
	})
	if code != 200 {
		t.Fatalf("受理失败：%d %s", code, msg)
	}
	if fakeFile.credGet == nil || fakeFile.credGet.GetId() != "cred-1" {
		t.Fatalf("未向文件节点解析凭据本：%v", fakeFile.credGet)
	}
	sent := fake.sentCommands()
	if len(sent) == 0 {
		t.Fatal("未下发 0xB8")
	}
	want := "pw:" + base64.StdEncoding.EncodeToString([]byte(`dom\ops`)) + ":" + base64.StdEncoding.EncodeToString([]byte("s3cret"))
	if !strings.Contains(sent[0], want) {
		t.Fatalf("引用凭据未嵌入 0xB8：%s", sent[0])
	}
}

// TestLateralExecCredRefKindGate 断言非口令凭据被拒：v1 的投递消费只吃 pw。
func TestLateralExecCredRefKindGate(t *testing.T) {
	h, _, fakeFile := setupLateralExecTest(t, lateralLinuxParent())
	fakeFile.credKinds["cred-1"] = "hash"
	code, msg, _ := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "cred_ref": "cred-1"},
	})
	if code == 200 {
		t.Fatalf("非口令凭据应被拒绝：%s", msg)
	}
	if !strings.Contains(msg, "暂不支持投递消费") {
		t.Fatalf("拒绝原因不可读：%s", msg)
	}
}
