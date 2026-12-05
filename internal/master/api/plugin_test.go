package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

type pluginFakeFile struct {
	pb.UnimplementedFileWorkerServiceServer

	mu      sync.Mutex
	items   []*pb.FileMetaMsg
	objects map[string][]byte // bucket/key -> bytes

	grants []*pb.GrantTransferReq
	stats  []*pb.StatObjectReq
}

func (f *pluginFakeFile) ListFileMeta(context.Context, *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	return &pb.ListFileMetaRsp{Items: f.items}, nil
}

// StatObject 模拟文件节点的对象存在性检查（插件对象在 objects 里登记）。
func (f *pluginFakeFile) StatObject(_ context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
	f.mu.Lock()
	f.stats = append(f.stats, req)
	data, ok := f.objects[req.Bucket+"/"+req.Key]
	f.mu.Unlock()
	if !ok {
		return &pb.ObjectInfoMsg{Ok: false, Message: "对象不存在"}, nil
	}
	return &pb.ObjectInfoMsg{Ok: true, Bucket: req.Bucket, Key: req.Key, Size: int64(len(data))}, nil
}

// GrantTransfer 铸发插件拉取凭据（插件加载任务必须持有效凭据）。
func (f *pluginFakeFile) GrantTransfer(_ context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	f.mu.Lock()
	f.grants = append(f.grants, req)
	_, exists := f.objects[req.Bucket+"/"+req.ObjectKey]
	f.mu.Unlock()
	if !exists {
		return &pb.GrantTransferRsp{Ok: false, Message: "目标文件不存在（请先上传）"}, nil
	}
	return &pb.GrantTransferRsp{Ok: true, Credential: "PLUGINCRED", BeaconAddr: "1.2.3.4:27003"}, nil
}

func (f *pluginFakeFile) grantReqs() []*pb.GrantTransferReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.GrantTransferReq(nil), f.grants...)
}

func (f *pluginFakeFile) statReqs() []*pb.StatObjectReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.StatObjectReq(nil), f.stats...)
}

func (f *pluginFakeFile) removeObject(bucket, key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, bucket+"/"+key)
}

func startPluginFileServer(t *testing.T, fake *pluginFakeFile) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterFileWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

func startPluginHTTPServer(t *testing.T, fake *addFakeHTTP) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// setupPluginTest 装配一个文件节点（默认具备凭据握手与数据面地址）与一个监听器节点。
func setupPluginTest(t *testing.T, items []*pb.FileMetaMsg, host *pb.HostInfoMsg) (*Handler, *addFakeHTTP, *pluginFakeFile) {
	t.Helper()
	return setupPluginTestMeta(t, items, host,
		`{"public_addr_beacon":"1.2.3.4:27003","public_addr_api":"1.2.3.4:27002","features":["cred_handshake_v1"]}`)
}

// setupPluginTestMeta 允许指定文件节点的 meta_json（用于验证能力门禁），
// 并回带文件节点的 fake，便于测试直接构造「元数据在、对象没了」。
func setupPluginTestMeta(t *testing.T, items []*pb.FileMetaMsg, host *pb.HostInfoMsg, fileMeta string) (*Handler, *addFakeHTTP, *pluginFakeFile) {
	t.Helper()
	h := setupAPITest(t)
	fakeFile := &pluginFakeFile{items: items, objects: map[string][]byte{}}
	for _, item := range items {
		if item.Key != "" {
			fakeFile.objects["plugin/"+item.Key] = []byte("fake-plugin-object")
		}
	}
	fileAddr := startPluginFileServer(t, fakeFile)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", fileAddr, apiTestKey,
		fileMeta, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	fake := &addFakeHTTP{
		st:       &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"},
		hostInfo: host,
	}
	httpAddr := startPluginHTTPServer(t, fake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", httpAddr, apiTestKey,
		`{"public_addr":"1.2.3.4:27001","routes":["a","b","c","d","e","f"]}`,
		"", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	return h, fake, fakeFile
}

func callPluginLoad(t *testing.T, h *Handler, body map[string]any) (int, string) {
	t.Helper()
	data, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/loadplugin", bytes.NewReader(data))
	c.Request.Header.Set("Content-Type", "application/json")
	h.PluginLoad(c)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message
}

func bofPluginMeta(manifest string) []*pb.FileMetaMsg {
	return []*pb.FileMetaMsg{{
		Id: "plugin-1", Key: "plugin-1", Filename: "main.o",
		Extra: "whoami|bof|bof|1|t|d", Manifest: manifest,
	}}
}

const testBOFManifest = `{"arch":"x64","entry":"go","args":[
	{"name":"who","type":"Z","required":true},
	{"name":"pid","type":"i"}
]}`

func onlineBOFHost() *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: "host-1", OsType: "Windows", Cpu: "amd64",
		Caps: "file_cred_v1", Online: true, SleepTime: "10",
	}
}

func TestPluginLoadBOFSuccess(t *testing.T) {
	h, fake, fileFake := setupPluginTest(t, bofPluginMeta(testBOFManifest), onlineBOFHost())
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a",
		"params": map[string]any{"who": "cmd.exe", "pid": 1234},
	})
	if code != 200 {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	sent := fake.sentCommands()
	if len(sent) != 1 {
		t.Fatalf("sent=%v", sent)
	}
	parts := strings.SplitN(strings.TrimPrefix(sent[0], "0xA8|"), "|", 5)
	// 第 2 段是文件节点铸造的临时拉取凭据（不再是插件对象 key）。
	if len(parts) != 5 || parts[0] != "1.2.3.4:27003" || parts[1] != "PLUGINCRED" ||
		parts[2] != "bof" || parts[3] != "go" {
		t.Fatalf("content=%q", sent[0])
	}
	packed, err := base64.StdEncoding.DecodeString(parts[4])
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	want := append([]byte{7, 0, 0, 0}, []byte("cmd.exe")...)
	want = append(want, 0xd2, 0x04, 0x00, 0x00)
	if !bytes.Equal(packed, want) {
		t.Fatalf("packed=%x want=%x", packed, want)
	}
	grants := fileFake.grantReqs()
	if len(grants) != 1 || grants[0].Bucket != "plugin" || grants[0].ObjectKey != "plugin-1" {
		t.Fatalf("凭据绑定不符：%+v", grants)
	}
	stats := fileFake.statReqs()
	if len(stats) != 1 || stats[0].Bucket != "plugin" || stats[0].Key != "plugin-1" {
		t.Fatalf("未确认插件对象：%+v", stats)
	}
}

func TestPluginLoadRequiresFileworker(t *testing.T) {
	h, fake, fileFake := setupPluginTest(t, bofPluginMeta(testBOFManifest), onlineBOFHost())
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-1",
		"params": map[string]any{"who": "cmd.exe"},
	})
	if code != 400 || !strings.Contains(msg, "请先选择文件管理节点") {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	if len(fileFake.grantReqs()) != 0 || len(fake.sentCommands()) != 0 {
		t.Fatal("缺节点时不得铸凭据或下发任务")
	}
}

func TestPluginLoadRejectsIncapableFileNode(t *testing.T) {
	h, fake, fileFake := setupPluginTestMeta(t, bofPluginMeta(testBOFManifest), onlineBOFHost(),
		`{"public_addr_beacon":"1.2.3.4:27003"}`)
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a",
		"params": map[string]any{"who": "cmd.exe"},
	})
	if code != 400 || !strings.Contains(msg, "不支持凭据握手") {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	if len(fileFake.grantReqs()) != 0 || len(fake.sentCommands()) != 0 {
		t.Fatal("节点能力不足时不得铸凭据或下发任务")
	}
}

func TestPluginLoadRejectsOfflineHost(t *testing.T) {
	host := onlineBOFHost()
	host.Online = false
	h, fake, fileFake := setupPluginTest(t, bofPluginMeta(testBOFManifest), host)
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a",
		"params": map[string]any{"who": "cmd.exe"},
	})
	if code != 400 || !strings.Contains(msg, "主机不在线") {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	if len(fileFake.grantReqs()) != 0 || len(fake.sentCommands()) != 0 {
		t.Fatal("主机离线时不得铸凭据或下发任务")
	}
}

func TestPluginLoadRejectsMissingObject(t *testing.T) {
	h, fake, fakeFile := setupPluginTestMeta(t, bofPluginMeta(testBOFManifest), onlineBOFHost(),
		`{"public_addr_beacon":"1.2.3.4:27003","public_addr_api":"1.2.3.4:27002","features":["cred_handshake_v1"]}`)
	// 元数据还在、对象被清理：确认对象这一步必须拦住。
	fakeFile.removeObject("plugin", "plugin-1")
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a",
		"params": map[string]any{"who": "cmd.exe"},
	})
	if code != 400 || !strings.Contains(msg, "插件对象不存在") {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	if len(fakeFile.grantReqs()) != 0 || len(fake.sentCommands()) != 0 {
		t.Fatal("对象不存在时不得铸凭据或下发任务")
	}
}

func TestPluginLoadRejectsUnknownPlugin(t *testing.T) {
	h, fake, fileFake := setupPluginTest(t, bofPluginMeta(testBOFManifest), onlineBOFHost())
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "nope", "fileworker": "file-a",
		"params": map[string]any{"who": "cmd.exe"},
	})
	if code != 400 || !strings.Contains(msg, "插件不存在") {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	if len(fileFake.grantReqs()) != 0 || len(fake.sentCommands()) != 0 {
		t.Fatal("插件不存在时不得铸凭据或下发任务")
	}
}

func TestPluginLoadBOFRejectsPlatform(t *testing.T) {
	cases := []*pb.HostInfoMsg{
		{Id: "host-1", OsType: "Linux", Cpu: "amd64", Online: true, Caps: "file_cred_v1"},
		{Id: "host-1", OsType: "Windows", Cpu: "386", Online: true, Caps: "file_cred_v1"},
		{Id: "host-1", OsType: "Windows", Cpu: "arm64", Online: true, Caps: "file_cred_v1"},
		{Id: "host-1", OsType: "Windows", Cpu: "", Online: true, Caps: "file_cred_v1"},
	}
	for _, host := range cases {
		h, fake, fileFake := setupPluginTest(t, bofPluginMeta(testBOFManifest), host)
		code, _ := callPluginLoad(t, h, map[string]any{
			"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a",
			"params": map[string]any{"who": "x"},
		})
		if code != 400 {
			t.Fatalf("host=%+v code=%d", host, code)
		}
		if len(fake.sentCommands()) != 0 || len(fileFake.grantReqs()) != 0 {
			t.Fatalf("host=%+v should not send/grant", host)
		}
	}
}

func TestPluginLoadBOFValidation(t *testing.T) {
	cases := []struct {
		name     string
		manifest string
		params   any
	}{
		{"missing-manifest", "", map[string]any{"who": "x"}},
		{"missing-required", testBOFManifest, map[string]any{}},
		{"unknown-arg", testBOFManifest, map[string]any{"who": "x", "nope": 1}},
		{"string-params", testBOFManifest, "x"},
		{"int-range", testBOFManifest, map[string]any{"who": "x", "pid": 1 << 40}},
		{"bad-hex", `{"arch":"x64","args":[{"name":"b","type":"b"}]}`, map[string]any{"b": "zz"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, fake, fileFake := setupPluginTest(t, bofPluginMeta(tc.manifest), onlineBOFHost())
			code, _ := callPluginLoad(t, h, map[string]any{
				"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a", "params": tc.params,
			})
			if code != 400 {
				t.Fatalf("code=%d", code)
			}
			if len(fake.sentCommands()) != 0 {
				t.Fatal("should not send")
			}
			// 本次改造的关键断言：纯输入校验失败不得消耗文件节点凭据。
			if len(fileFake.grantReqs()) != 0 {
				t.Fatalf("非法参数不应铸发凭据：%+v", fileFake.grantReqs())
			}
		})
	}
}

func TestPluginLoadLegacyStringParams(t *testing.T) {
	items := []*pb.FileMetaMsg{{
		Id: "plugin-old", Key: "plugin-old", Extra: "old|exe|exec|1|t|d",
	}}
	h, fake, _ := setupPluginTest(t, items, onlineBOFHost())
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-old", "fileworker": "file-a", "params": "a b",
	})
	if code != 200 {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	sent := fake.sentCommands()
	// 第 2 段是临时拉取凭据，不再是插件对象 key。
	if len(sent) != 1 || sent[0] != "0xA8|1.2.3.4:27003|PLUGINCRED|exe|exec|a b" {
		t.Fatalf("sent=%v", sent)
	}
}

func TestPluginLoadLegacyObjectParamsRejected(t *testing.T) {
	items := []*pb.FileMetaMsg{{
		Id: "plugin-old", Key: "plugin-old", Extra: "old|exe|exec|1|t|d",
	}}
	h, _, fileFake := setupPluginTest(t, items, onlineBOFHost())
	code, _ := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-old", "fileworker": "file-a",
		"params": map[string]any{"a": 1},
	})
	if code != 400 {
		t.Fatalf("code=%d", code)
	}
	if len(fileFake.grantReqs()) != 0 {
		t.Fatal("非法参数不应铸发凭据")
	}
}

func TestPluginLoadAuditIncludesFileworker(t *testing.T) {
	rule, ok := auditRules["/api/v1/c2/loadplugin"]
	if !ok {
		t.Fatal("缺少 loadplugin 审计规则")
	}
	id, _, content := rule.Describe(map[string]any{
		"hostid": "host-1", "pluginid": "plugin-1", "fileworker": "file-a",
	}, nil)
	if id != "host-1" {
		t.Fatalf("target=%q", id)
	}
	if content != "加载插件 plugin-1 @ file-a" {
		t.Fatalf("content=%q", content)
	}
}

func TestPluginListIncludesManifest(t *testing.T) {
	items := []*pb.FileMetaMsg{
		{Id: "p1", Key: "p1", Extra: "bof|bof|bof|1|t|d", Manifest: testBOFManifest},
		{Id: "p2", Key: "p2", Extra: "old|exe|exec|1|t|d"},
	}
	h, _, _ := setupPluginTest(t, items, &pb.HostInfoMsg{})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/getallplugin", nil)
	h.PluginList(c)
	var resp struct {
		Data []struct {
			Id       string          `json:"id"`
			Manifest json.RawMessage `json:"manifest"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body=%s err=%v", w.Body.String(), err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("data=%+v", resp.Data)
	}
	if !bytes.Contains(resp.Data[0].Manifest, []byte(`"arch":"x64"`)) {
		t.Fatalf("manifest=%s", resp.Data[0].Manifest)
	}
	if string(resp.Data[1].Manifest) != "null" {
		t.Fatalf("legacy manifest=%s", resp.Data[1].Manifest)
	}
}

func pePluginMeta() []*pb.FileMetaMsg {
	return []*pb.FileMetaMsg{{
		Id: "plugin-pe", Key: "plugin-pe", Filename: "main.dll",
		Extra: "peDemo|pe|pe|1|t|d", Manifest: testBOFManifest,
	}}
}

func onlinePEHost(caps string) *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: "host-1", OsType: "Windows", Cpu: "amd64",
		Caps: caps, Online: true, SleepTime: "10",
	}
}

func TestPluginLoadPESuccess(t *testing.T) {
	h, fake, fileFake := setupPluginTest(t, pePluginMeta(), onlinePEHost("file_cred_v1,bof_pe_v1"))
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-pe", "fileworker": "file-a",
		"params": map[string]any{"who": "cmd.exe", "pid": 1234},
	})
	if code != 200 {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	sent := fake.sentCommands()
	if len(sent) != 1 {
		t.Fatalf("sent=%v", sent)
	}
	parts := strings.SplitN(strings.TrimPrefix(sent[0], "0xA8|"), "|", 5)
	if len(parts) != 5 || parts[2] != "pe" || parts[3] != "go" {
		t.Fatalf("content=%q", sent[0])
	}
	if _, err := base64.StdEncoding.DecodeString(parts[4]); err != nil {
		t.Fatalf("param 应为 base64: %v", err)
	}
	if stats := fileFake.statReqs(); len(stats) != 1 || stats[0].Key != "plugin-pe" {
		t.Fatalf("未确认 PE 插件对象：%+v", stats)
	}
}

func TestPluginLoadPERejectedWithoutCap(t *testing.T) {
	h, _, _ := setupPluginTest(t, pePluginMeta(), onlinePEHost("file_cred_v1"))
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-1", "pluginid": "plugin-pe", "fileworker": "file-a",
		"params": map[string]any{},
	})
	if code != 400 {
		t.Fatalf("code=%d msg=%s", code, msg)
	}
	if !strings.Contains(msg, "重新编译") {
		t.Fatalf("应提示重新编译部署后门: %s", msg)
	}
}
