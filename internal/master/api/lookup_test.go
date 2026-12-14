package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
)

// addTestListener 往台账里加一个监听器节点。
func addTestListener(t *testing.T, h *Handler, name, addr string) {
	t.Helper()
	if err := h.Registry.AddNode(registry.KindListener, name, addr, apiTestKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点 %s 失败：%v", name, err)
	}
}

// TestCallHostRetriesAfterNotFound 断言归属映射被节点证伪后 master 会重新解析。
//
// 节点以 NOT_FOUND 应答「这台主机不归我管」时，映射可能已经失效（主机换过归属
// 节点、或节点侧已把它移除）。不清掉映射的话，后续所有请求都会钉死在同一台
// 节点上，那台主机永远拿不到任务。
func TestCallHostRetriesAfterNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)

	// node-a 不持有这台主机（GetHostInfo 回 NOT_FOUND），node-b 持有。
	fakeA := &addFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	addrA, _ := startServerWithFake(t, fakeA)
	fakeB := &addFakeHTTP{
		st:       &pb.WorkerStatus{Name: "node-b", Kind: "listener", Spec: "http/v1"},
		hostInfo: &pb.HostInfoMsg{Id: "host-1", Online: true},
	}
	addrB, _ := startServerWithFake(t, fakeB)

	addTestListener(t, h, "node-a", addrA)
	addTestListener(t, h, "node-b", addrB)

	// 预置一条已被证伪的映射：主机指向并不持有它的 node-a。
	h.Registry.RememberHost("host-1", "node-a")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var info *pb.HostInfoMsg
	err := h.callHost(ctx, "host-1", func(c pb.ListenerWorkerServiceClient) error {
		var e error
		info, e = c.GetHostInfo(ctx, &pb.HostIdReq{HostId: "host-1"})
		return e
	})
	if err != nil {
		t.Fatalf("归属映射失效后应重新解析并成功：%v", err)
	}
	if info == nil || info.GetId() != "host-1" {
		t.Fatalf("未取到主机信息：%v", info)
	}
	// 重新解析后映射应指向真正持有该主机的节点。
	if name, err := h.Registry.Locate(ctx, "host-1"); err != nil || name != "node-b" {
		t.Fatalf("归属映射应刷新为 node-b，实际：%q err=%v", name, err)
	}
}

// callHostByIDAPI 调一次 gethostinfobyid，返回业务码、提示与 data 原文。
func callHostByIDAPI(t *testing.T, h *Handler, id string) (int, string, json.RawMessage) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"id": id})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/gethostinfobyid", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.HostByID(c)

	var resp struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, w.Body.String())
	}
	return resp.Code, resp.Message, resp.Data
}

// TestHostByIDRejectsEmptyHostInfo 断言主机详情不会把节点回的空主机渲染出来。
//
// SDK 约定 GetHostInfo 在主机不存在时返回空消息 + nil error。旧实现把 nil error
// 当成功，前端拿到一条空主机 + 任意归属节点；详情页看起来就像「空白/webshell 的」。
func TestHostByIDRejectsEmptyHostInfo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name   string
		cached bool
	}{
		{name: "归属扫描"},
		{name: "已有错误归属缓存", cached: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setupAPITest(t)
			fake := &addFakeHTTP{
				st:       &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"},
				hostInfo: &pb.HostInfoMsg{}, // 空消息 + nil error：未认领主机
			}
			addr, _ := startServerWithFake(t, fake)
			addTestListener(t, h, "node-a", addr)
			if tc.cached {
				h.Registry.RememberHost("ghost-1", "node-a")
			}

			code, msg, data := callHostByIDAPI(t, h, "ghost-1")
			if code != 400 {
				t.Fatalf("空主机应答应回业务错误 400，实际 code=%d message=%s data=%s", code, msg, data)
			}
			if !strings.Contains(msg, "主机不存在") {
				t.Fatalf("提示应说明主机不存在：%q", msg)
			}
			if len(data) != 0 {
				t.Fatalf("不应返回空主机记录：%s", data)
			}
			// 错误归属缓存必须被清掉，后续请求重新扫描而不是继续命中空节点。
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if owner, err := h.Registry.Locate(ctx, "ghost-1"); err == nil {
				t.Fatalf("空应答节点不应被记为属主：%q", owner)
			}
		})
	}
}
