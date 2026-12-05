package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// ncCredFakeNc 是支持铸发接入凭据的假 NC 节点。
type ncCredFakeNc struct {
	pb.UnimplementedNcWorkerServiceServer

	credential string
	expires    int64
	failMsg    string

	mu       sync.Mutex
	requests []*pb.CreateNcCredentialReq
}

func (f *ncCredFakeNc) CreateAccessCredential(_ context.Context, req *pb.CreateNcCredentialReq) (*pb.CreateNcCredentialRsp, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	if f.failMsg != "" {
		return &pb.CreateNcCredentialRsp{Ok: false, Message: f.failMsg}, nil
	}
	return &pb.CreateNcCredentialRsp{
		Ok:         true,
		Message:    "接入凭据已铸发",
		Credential: f.credential,
		Expires:    f.expires,
	}, nil
}

func (f *ncCredFakeNc) received() []*pb.CreateNcCredentialReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.CreateNcCredentialReq(nil), f.requests...)
}

// ncCredLegacyNc 是旧节点：不实现铸发凭据，RPC 回 UNIMPLEMENTED。
type ncCredLegacyNc struct {
	pb.UnimplementedNcWorkerServiceServer
}

// setupNcCredentialTest 装配带一个 NC 假节点的 master 环境。
func setupNcCredentialTest(t *testing.T, fake pb.NcWorkerServiceServer, metaJSON string) (*Handler, *ncCredFakeNc) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	addr := startRelayFakeServer(t, func(srv *grpc.Server) {
		pb.RegisterNcWorkerServiceServer(srv, fake)
	})
	if err := h.Registry.AddNode(registry.KindNc, "nc-a", addr, apiTestKey,
		metaJSON, "", "2.0.0", "nc/v1", "", ""); err != nil {
		t.Fatalf("添加 NC 节点失败：%v", err)
	}
	credFake, _ := fake.(*ncCredFakeNc)
	return h, credFake
}

// callNcCredential 直接调用 handler，返回业务码与响应体。
//
// username 决定权限判定结果：权限读的是账号当前角色的权限集。
func callNcCredential(t *testing.T, h *Handler, body map[string]any, username string) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("序列化请求体失败：%v", err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/c2/nc/credential", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", username)
	c.Set("role", "admin")
	h.NcCredential(c)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（原文 %s）", err, w.Body.String())
	}
	code, _ := resp["code"].(float64)
	return int(code), resp
}

// TestNcCredentialReturnsCredentialAndCommand 断言接口返回凭据与可用的反弹命令。
func TestNcCredentialReturnsCredentialAndCommand(t *testing.T) {
	fake := &ncCredFakeNc{credential: strings.Repeat("ab", 16), expires: time.Now().Add(10 * time.Minute).Unix()}
	h, _ := setupNcCredentialTest(t, fake, `{"public_addr":"1.2.3.4:27005","shell_ports":[4444]}`)

	code, resp := callNcCredential(t, h, map[string]any{
		"worker": "nc-a", "listen_port": 4444, "os": "linux",
	}, "admin")
	if code != 200 {
		t.Fatalf("业务码 = %d，期望 200（响应 %v）", code, resp)
	}
	data, _ := resp["data"].(map[string]any)
	credential, _ := data["credential"].(string)
	if credential != fake.credential {
		t.Fatalf("凭据 = %q，期望 %q", credential, fake.credential)
	}
	command, _ := data["command"].(string)
	if !strings.Contains(command, "XVB1 "+fake.credential) {
		t.Fatalf("命令里应含凭据首行，实际 %q", command)
	}
	if !strings.Contains(command, "1.2.3.4:4444") {
		t.Fatalf("命令里应含目标地址，实际 %q", command)
	}
	// master 不得把凭据写进执行日志。
	assertNoCredentialInLogs(t, credential)
}

// TestNcCredentialCommandForWindows 断言 Windows 受害端得到 Windows 形态的命令。
func TestNcCredentialCommandForWindows(t *testing.T) {
	fake := &ncCredFakeNc{credential: strings.Repeat("cd", 16), expires: time.Now().Add(600).Unix()}
	h, _ := setupNcCredentialTest(t, fake, `{"public_addr":"1.2.3.4:27005"}`)

	_, resp := callNcCredential(t, h, map[string]any{
		"worker": "nc-a", "listen_port": 4444, "os": "windows",
	}, "admin")
	data, _ := resp["data"].(map[string]any)
	command, _ := data["command"].(string)
	if !strings.Contains(command, "ncat") {
		t.Fatalf("Windows 命令应使用 ncat，实际 %q", command)
	}
	if !strings.Contains(command, "XVB1 "+fake.credential) {
		t.Fatalf("命令里应含凭据首行，实际 %q", command)
	}
}

// TestNcCredentialLegacyNodeExplicitMessage 断言旧节点得到明确提示。
//
// 旧节点回 UNIMPLEMENTED：master 必须明确说「未升级、不支持接入鉴权」，
// 不能静默失败；且节点状态不受影响。
func TestNcCredentialLegacyNodeExplicitMessage(t *testing.T) {
	h, _ := setupNcCredentialTest(t, &ncCredLegacyNc{}, `{"public_addr":"1.2.3.4:27005"}`)

	code, resp := callNcCredential(t, h, map[string]any{
		"worker": "nc-a", "listen_port": 4444,
	}, "admin")
	if code != 400 {
		t.Fatalf("业务码 = %d，期望 400（响应 %v）", code, resp)
	}
	message, _ := resp["message"].(string)
	if !strings.Contains(message, "未升级") || !strings.Contains(message, "接入鉴权") {
		t.Fatalf("提示应说明节点未升级、不支持接入鉴权，实际 %q", message)
	}

	// 可选能力探测不得污染节点离线原因。
	w, err := h.Registry.Get(registry.KindNc, "nc-a")
	if err != nil {
		t.Fatalf("查询节点失败：%v", err)
	}
	if w.LastError != "" {
		t.Fatalf("可选能力探测不应写台账离线原因，实际 %q", w.LastError)
	}
}

// TestNcCredentialRejectedWithoutPermission 断言无权限账号被拒且不向节点发起调用。
func TestNcCredentialRejectedWithoutPermission(t *testing.T) {
	fake := &ncCredFakeNc{credential: strings.Repeat("ef", 16)}
	h, _ := setupNcCredentialTest(t, fake, `{"public_addr":"1.2.3.4:27005"}`)

	// observer 角色只有 view 权限，不含 host:op。
	code, resp := callNcCredential(t, h, map[string]any{
		"worker": "nc-a", "listen_port": 4444,
	}, "observer1")
	if code == 200 {
		t.Fatalf("无权限账号不应成功（响应 %v）", resp)
	}
	if len(fake.received()) != 0 {
		t.Fatal("无权限账号不应向节点发起调用")
	}
}

// TestNcCredentialRejectsMissingPort 断言缺少反弹端口被拒。
func TestNcCredentialRejectsMissingPort(t *testing.T) {
	fake := &ncCredFakeNc{credential: strings.Repeat("ab", 16)}
	h, _ := setupNcCredentialTest(t, fake, `{"public_addr":"1.2.3.4:27005"}`)

	code, _ := callNcCredential(t, h, map[string]any{"worker": "nc-a"}, "admin")
	if code == 200 {
		t.Fatal("缺少反弹端口应被拒")
	}
	if len(fake.received()) != 0 {
		t.Fatal("参数非法时不应向节点发起调用")
	}
}

// assertNoCredentialInLogs 断言凭据不出现在执行日志里。
func assertNoCredentialInLogs(t *testing.T, credential string) {
	t.Helper()
	var logs []model.UserOptLog
	if err := model.DB.Where("content LIKE ? OR message LIKE ?", "%"+credential+"%", "%"+credential+"%").
		Find(&logs).Error; err != nil {
		t.Fatalf("查询执行日志失败：%v", err)
	}
	if len(logs) > 0 {
		t.Fatalf("执行日志里出现了凭据（%d 条）", len(logs))
	}
}
