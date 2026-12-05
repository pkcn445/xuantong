package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestFileGrantPushIgnoresCallerObjectKey 上传方向的对象 key 必须由文件节点生成。
//
// 调用方若能指定对象 key，就能把上传凭据绑到他人文件的 key 上并就地覆盖它
// （配合直传面不截断，还会留下旧内容的尾巴）。规范（file-transfer 能力的
// 「上传方向由服务端生成对象 key」）与节点侧实现都要求服务端生成。
func TestFileGrantPushIgnoresCallerObjectKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	body, _ := json.Marshal(map[string]any{
		"kind": "file", "direction": "push", "id": "victim-object-key", "filename": "x.bin",
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/filegrant?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", testUserOfRole("admin"))
	c.Set("role", "admin")
	h.FileGrant(c)

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 200 {
		t.Fatalf("申请上传凭证应成功：code=%d msg=%s", resp.Code, resp.Message)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.operator) != 1 {
		t.Fatalf("授权请求数 = %d，期望 1", len(fake.operator))
	}
	if got := fake.operator[0].ObjectKey; got != "" {
		t.Fatalf("上传方向不应把调用方指定的对象 key 透传给节点，实际 %q", got)
	}
}

// TestFileGrantPullKeepsObjectKey 下载方向仍按请求里的对象 key 申请。
func TestFileGrantPullKeepsObjectKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	body, _ := json.Marshal(map[string]any{
		"kind": "file", "direction": "pull", "id": "obj-1", "filename": "report.pdf",
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/filegrant?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", testUserOfRole("admin"))
	c.Set("role", "admin")
	h.FileGrant(c)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.operator) != 1 {
		t.Fatalf("授权请求数 = %d，期望 1", len(fake.operator))
	}
	if got := fake.operator[0].ObjectKey; got != "obj-1" {
		t.Fatalf("下载方向的对象 key = %q，期望 obj-1", got)
	}
}
