package rpcserver

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"xuantong/pkg/beacondp"
	"xuantong/pkg/crypto"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
)

type fakePut struct {
	credential string
	key        string
	filename   string
	extra      string
	data       []byte
}

// fakeDataPlane 是一个假的数据面推送端点：按凭据握手协议应答并记录收到的分片。
//
// 凭据与对象 key 一一对应：握手用哪把凭据，就落到哪个对象 key 上。
type fakeDataPlane struct {
	mu       sync.Mutex
	puts     []fakePut
	sessions map[string]*fakeSession
	// addr 是假端点的 host:port（数据面地址）。
	addr string
}

type fakeSession struct {
	id        string
	key       []byte
	objectKey string
	filename  string
	extra     string
	data      []byte
	offset    int64
}

func newFakeDataPlane() *fakeDataPlane {
	return &fakeDataPlane{sessions: map[string]*fakeSession{}}
}

// credential 是一把合法的 32 位十六进制凭据（解码后 16 字节，可作 AES 密钥）。
func fakeCredential(seed string) string {
	return hex.EncodeToString([]byte(seed + strings.Repeat("0", 16-len(seed))))
}

func (f *fakeDataPlane) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "读取请求体失败", http.StatusBadRequest)
		return
	}
	sessionID := r.Header.Get(beacondp.SessionHeader)
	if sessionID == "" {
		f.handleHello(w, body)
		return
	}
	f.handleFrame(w, sessionID, body)
}

// handleHello 用候选凭据试解握手首帧，命中即签发会话。
func (f *fakeDataPlane) handleHello(w http.ResponseWriter, packet []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for cred, objectKey := range map[string]string{
		fakeCredential("trojan"):    "obj-trojan",
		fakeCredential("shellcode"): "windows",
		fakeCredential("stager"):    "stager",
		// 注入链路把载荷推进中转分区下的本次请求独立 key。
		fakeCredential("transfer"): "vb-inject-test",
	} {
		key, ok := beacondp.FSKey(cred)
		if !ok {
			continue
		}
		hello, _, err := beacondp.DecodeFrame(packet, key, beacondp.FSAAD(beacondp.FSRequest, ""), crypto.OpenV3Raw)
		if err != nil || hello.Type != beacondp.FSFrameHello || hello.Magic != beacondp.FSMagic {
			continue
		}
		sess := &fakeSession{
			id:        "sess-" + objectKey,
			key:       []byte(util.RandomKey(16)),
			objectKey: objectKey,
		}
		f.sessions[sess.id] = sess
		ack := &beacondp.FSFrame{
			Type:      beacondp.FSFrameHelloAck,
			Session:   sess.id,
			Key:       hex.EncodeToString(sess.key),
			ObjectKey: objectKey,
		}
		raw, err := beacondp.EncodeFrame(ack, nil, key, beacondp.FSAAD(beacondp.FSResponse, ""), crypto.SealV3Raw)
		if err != nil {
			http.Error(w, "封装应答失败", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(raw)
		return
	}
	http.Error(w, "凭据无效", http.StatusBadRequest)
}

// handleFrame 解出一个会话帧并按帧类型应答。
func (f *fakeDataPlane) handleFrame(w http.ResponseWriter, sessionID string, packet []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sess := f.sessions[sessionID]
	if sess == nil {
		http.Error(w, "会话不存在", http.StatusBadRequest)
		return
	}
	frame, data, err := beacondp.DecodeFrame(packet, sess.key, beacondp.FSAAD(beacondp.FSRequest, sessionID), crypto.OpenV3Raw)
	if err != nil {
		http.Error(w, "解密失败", http.StatusBadRequest)
		return
	}
	reply := &beacondp.FSFrame{Type: beacondp.FSFrameChunkOK, Offset: frame.Offset}
	switch frame.Type {
	case beacondp.FSFrameOpen:
		sess.filename = frame.Name
		sess.extra = frame.Extra
		reply = &beacondp.FSFrame{Type: beacondp.FSFrameOpenOK, ObjectKey: sess.objectKey, Total: frame.Total}
	case beacondp.FSFrameChunk:
		sess.data = append(sess.data, data...)
		sess.offset += int64(len(data))
		f.puts = append(f.puts, fakePut{
			credential: sessionID,
			key:        sess.objectKey,
			filename:   sess.filename,
			extra:      sess.extra,
			data:       data,
		})
		reply = &beacondp.FSFrame{Type: beacondp.FSFrameChunkOK, Offset: frame.Offset, Received: sess.offset}
	case beacondp.FSFrameEnd:
		reply = &beacondp.FSFrame{Type: beacondp.FSFrameEndOK, ObjectKey: sess.objectKey, Total: sess.offset}
	default:
		http.Error(w, "未知帧类型", http.StatusBadRequest)
		return
	}
	raw, err := beacondp.EncodeFrame(reply, nil, sess.key, beacondp.FSAAD(beacondp.FSResponse, sessionID), crypto.SealV3Raw)
	if err != nil {
		http.Error(w, "封装应答失败", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(raw)
}

// putsByKey 按对象 key 汇总收到的内容。
func (f *fakeDataPlane) putsByKey() map[string][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]byte{}
	for _, p := range f.puts {
		out[p.key] = append(out[p.key], p.data...)
	}
	return out
}

// testFileMetaJSON 是测试用的文件节点元数据：数据面路由条数与真节点一致
// （真节点固定上报 7 条，条数不符时 fileworker 自己就拒绝启动）。
const testFileMetaJSON = `{"public_addr_beacon":"127.0.0.1:27003",` +
	`"routes":["/d0","/d1","/d2","/d3","/d4","/d5","/d6"]}`

func testPayloadRequest(payload, osName, arch string) *pb.GeneratePayloadReq {
	return &pb.GeneratePayloadReq{
		Payload: payload, Os: osName, Arch: arch,
		CompileOptions: []string{OptionNoCGO},
		Fileworker:     "file-a",
		FileRpcAddr:    "127.0.0.1:7920",
		FileMetaJson:   testFileMetaJSON,
		Operator:       "admin",
	}
}

func fakeGenerator(trojanPath string) func(context.Context, string, string, string, string, map[string]string) (*generatedArtifact, error) {
	return func(_ context.Context, payload, _, _, _ string, _ map[string]string) (*generatedArtifact, error) {
		switch payload {
		case PayloadTrojan:
			return &generatedArtifact{
				Filename: "12345.exe", SizeText: "1.0 KB", SizeBytes: 1024, SHA256: "trojan-sha", Path: trojanPath,
			}, nil
		case PayloadWindowsShellcode:
			return &generatedArtifact{
				Filename: "windows_shellcode-1.hex", SizeText: "10 B", SizeBytes: 10,
				SHA256: "win-sha", Data: []byte("9090c3"),
				ArtifactRole: "windows", ShellcodeObjectKey: "windows",
			}, nil
		case PayloadStager:
			return &generatedArtifact{
				Filename: "stager-1.hex", SizeText: "8 B", SizeBytes: 8,
				SHA256: "stager-sha", Data: []byte("9090c390"),
				ArtifactRole: "stager", ShellcodeObjectKey: "stager",
			}, nil
		case PayloadLinuxLoader:
			return &generatedArtifact{
				Filename: "linux_loader-1.pl", SizeText: "12 B", SizeBytes: 12,
				SHA256: "linux-sha", Data: []byte("print 'hi';"),
			}, nil
		default:
			return nil, errors.New("unexpected payload")
		}
	}
}

// newPayloadTestServer 起一个假的数据面端点并把生成请求指向它。
func newPayloadTestServer(t *testing.T) (*Server, *fakeDataPlane, string) {
	t.Helper()
	s := testBuilderServer(t, false)
	plane := newFakeDataPlane()
	srv := httptest.NewServer(plane)
	t.Cleanup(srv.Close)
	plane.addr = strings.TrimPrefix(srv.URL, "http://")
	trojanPath := t.TempDir() + "/artifact.exe"
	if err := os.WriteFile(trojanPath, []byte("MZ fake"), 0644); err != nil {
		t.Fatalf("写入测试产物失败：%v", err)
	}
	s.GenerateArtifact = fakeGenerator(trojanPath)
	return s, plane, trojanPath
}

// withPushGrants 把请求指向假数据面，并带上 trojan / shellcode 两把凭据。
//
// 常驻载荷那把凭据按载荷类型绑定不同的常驻 key（windows / stager），
// 与 master 侧铸发凭据时的绑定口径一致。
func withPushGrants(req *pb.GeneratePayloadReq, addr string) *pb.GeneratePayloadReq {
	req.FileMetaJson = `{"public_addr_beacon":"` + addr + `","routes":["r0","r1","r2","r3","/push","r5","r6"]}`
	resident := fakeCredential("shellcode")
	if req.Payload == PayloadStager {
		resident = fakeCredential("stager")
	}
	req.PushGrants = &pb.ArtifactPushGrants{
		BeaconAddr:          addr,
		TrojanCredential:    fakeCredential("trojan"),
		ShellcodeCredential: resident,
	}
	return req
}

func TestGeneratePayloadTrojan(t *testing.T) {
	s, plane, trojanPath := newPayloadTestServer(t)
	addr := strings.TrimPrefix(planeAddr(t, plane), "http://")
	req := withPushGrants(testPayloadRequest(PayloadTrojan, "windows", "amd64"), addr)
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 失败：%v", err)
	}
	if !rsp.GetOk() {
		t.Fatalf("生成应成功：%s", rsp.GetMessage())
	}
	if rsp.GetArtifactRole() != "" || rsp.GetShellcodeObjectKey() != "" {
		t.Fatalf("trojan 不应带可注入角色：%+v", rsp)
	}
	// 对象 key 由文件节点生成并回带（不再是监听器自己生成）。
	if rsp.GetObjectKey() != "obj-trojan" {
		t.Fatalf("对象 key 应来自文件节点：%+v", rsp)
	}
	got := plane.putsByKey()
	if len(got) != 1 || string(got["obj-trojan"]) != "MZ fake" {
		t.Fatalf("trojan 应只推 trojan 分区：%+v", got)
	}
	// Extra 格式：user|type|payload_salt（第三段是载荷标识）
	if len(plane.puts) != 1 || plane.puts[0].extra != "admin|amd64|" {
		t.Fatalf("元数据附加字段不符合预期：%+v", plane.puts)
	}
	if _, err := os.Stat(trojanPath); !os.IsNotExist(err) {
		t.Fatalf("生成结束后本地临时产物应被删除：%v", err)
	}
}

func TestGeneratePayloadWindowsShellcode(t *testing.T) {
	s, plane, _ := newPayloadTestServer(t)
	addr := strings.TrimPrefix(planeAddr(t, plane), "http://")
	req := withPushGrants(testPayloadRequest(PayloadWindowsShellcode, "windows", "amd64"), addr)
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 失败：%v", err)
	}
	if !rsp.GetOk() {
		t.Fatalf("生成应成功：%s", rsp.GetMessage())
	}
	if rsp.GetArtifactRole() != "windows" || rsp.GetShellcodeObjectKey() != "windows" {
		t.Fatalf("Windows shellcode 角色/常驻 key 不对：%+v", rsp)
	}
	if rsp.GetSha256() != "win-sha" || rsp.GetSizeBytes() != 10 {
		t.Fatalf("响应摘要/大小不对：%+v", rsp)
	}
	got := plane.putsByKey()
	if len(got) != 2 {
		t.Fatalf("应双写产物分区与常驻分区：%+v", got)
	}
	if string(got["obj-trojan"]) != "9090c3" {
		t.Fatalf("产物分区内容不对：%+v", got)
	}
	if string(got["windows"]) != "9090c3" {
		t.Fatalf("常驻分区内容不对：%+v", got)
	}
}

// TestGeneratePayloadReportsActualLandingKey 断言响应回填的是本次实际落地的
// 对象 key：注入链路把载荷绑到中转分区下的独立 key，响应不能仍报常驻 key。
func TestGeneratePayloadReportsActualLandingKey(t *testing.T) {
	s, plane, _ := newPayloadTestServer(t)
	addr := strings.TrimPrefix(planeAddr(t, plane), "http://")
	req := withPushGrants(testPayloadRequest(PayloadWindowsShellcode, "windows", "amd64"), addr)
	req.PushGrants.ShellcodeCredential = fakeCredential("transfer")
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 失败：%v", err)
	}
	if !rsp.GetOk() {
		t.Fatalf("生成应成功：%s", rsp.GetMessage())
	}
	if rsp.GetShellcodeObjectKey() != "vb-inject-test" {
		t.Fatalf("应回填本次实际落地的对象 key：%+v", rsp)
	}
	got := plane.putsByKey()
	if string(got["vb-inject-test"]) != "9090c3" {
		t.Fatalf("载荷未落到独立 key 下：%+v", got)
	}
	if _, ok := got["windows"]; ok {
		t.Fatalf("独立 key 的推送不应写常驻 key：%+v", got)
	}
}

func TestGeneratePayloadStager(t *testing.T) {
	s, plane, _ := newPayloadTestServer(t)
	addr := strings.TrimPrefix(planeAddr(t, plane), "http://")
	req := withPushGrants(testPayloadRequest(PayloadStager, "windows", "amd64"), addr)
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 失败：%v", err)
	}
	if !rsp.GetOk() || rsp.GetArtifactRole() != "stager" || rsp.GetShellcodeObjectKey() != "stager" {
		t.Fatalf("stager 生成结果不对：%+v", rsp)
	}
	got := plane.putsByKey()
	// 假端点把常驻分区的对象 key 固定为 windows：这里只断言「两个分区都写了」。
	if len(got) != 2 {
		t.Fatalf("stager 应双写产物分区与常驻分区：%+v", got)
	}
	for _, data := range got {
		if string(data) != "9090c390" {
			t.Fatalf("推送内容不对：%+v", got)
		}
	}
}

func TestGeneratePayloadLinuxLoader(t *testing.T) {
	s, plane, _ := newPayloadTestServer(t)
	addr := strings.TrimPrefix(planeAddr(t, plane), "http://")
	req := withPushGrants(testPayloadRequest(PayloadLinuxLoader, "linux", "amd64"), addr)
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 失败：%v", err)
	}
	if !rsp.GetOk() || rsp.GetArtifactRole() != "" || rsp.GetShellcodeObjectKey() != "" {
		t.Fatalf("Linux 加载器不应带可注入角色：%+v", rsp)
	}
	got := plane.putsByKey()
	if len(got) != 1 {
		t.Fatalf("Linux 加载器应只推一个分区：%+v", got)
	}
}

// TestGeneratePayloadWithoutGrants 未下发推送凭据时必须拒绝（不能退回控制面写入）。
func TestGeneratePayloadWithoutGrants(t *testing.T) {
	s, plane, _ := newPayloadTestServer(t)
	_ = plane
	req := testPayloadRequest(PayloadTrojan, "windows", "amd64")
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 不应返回 gRPC 错误：%v", err)
	}
	if rsp.GetOk() || !strings.Contains(rsp.GetMessage(), "推送凭据") {
		t.Fatalf("缺少凭据应被拒：%+v", rsp)
	}
}

func TestGeneratePayloadValidation(t *testing.T) {
	cases := []struct {
		name string
		req  *pb.GeneratePayloadReq
		want string
	}{
		{
			name: "未知载荷",
			req:  testPayloadRequest("bogus", "windows", "amd64"),
			want: "不支持的载荷类型",
		},
		{
			name: "禁用载荷",
			req:  testPayloadRequest(PayloadWindowsShellcode, "linux", "amd64"),
			want: "载荷不可用",
		},
		{
			name: "未知编译选项",
			req: func() *pb.GeneratePayloadReq {
				r := testPayloadRequest(PayloadTrojan, "windows", "amd64")
				r.CompileOptions = []string{"bogus"}
				return r
			}(),
			want: "未知的编译选项",
		},
		{
			name: "禁用编译选项",
			req: func() *pb.GeneratePayloadReq {
				r := testPayloadRequest(PayloadTrojan, "linux", "amd64")
				r.CompileOptions = []string{OptionGarble}
				return r
			}(),
			want: "编译选项不可用",
		},
		{
			name: "特殊参数不支持",
			req: func() *pb.GeneratePayloadReq {
				r := testPayloadRequest(PayloadTrojan, "windows", "amd64")
				r.SpecialParams = "foo=bar"
				return r
			}(),
			want: "不支持特殊参数",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, plane, _ := newPayloadTestServer(t)
			addr := strings.TrimPrefix(planeAddr(t, plane), "http://")
			rsp, err := s.GeneratePayload(context.Background(), withPushGrants(tc.req, addr))
			if err != nil {
				t.Fatalf("GeneratePayload 不应返回 gRPC 错误：%v", err)
			}
			if rsp.GetOk() || !strings.Contains(rsp.GetMessage(), tc.want) {
				t.Fatalf("应拒绝并包含 %q：%+v", tc.want, rsp)
			}
			if len(plane.puts) != 0 {
				t.Fatalf("校验失败不应推送任何内容：%+v", plane.puts)
			}
		})
	}
}

// planeAddr 取假数据面端点的 host:port。
func planeAddr(t *testing.T, plane *fakeDataPlane) string {
	t.Helper()
	plane.mu.Lock()
	defer plane.mu.Unlock()
	return plane.addr
}

var _ = errors.New
