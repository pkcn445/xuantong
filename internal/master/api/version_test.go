package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	xtversion "xuantong/pkg/version"
)

// TestVersionInfo 断言公开版本接口返回统一的平台版本与契约版本。
func TestVersionInfo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	h := &Handler{}
	h.VersionInfo(c)

	if w.Code != 200 {
		t.Fatalf("HTTP 状态 = %d", w.Code)
	}
	var body struct {
		Code int `json:"code"`
		Data struct {
			Version     string `json:"version"`
			RPCProtocol string `json:"rpc_protocol_version"`
			Contract    string `json:"contract_version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	if body.Code != 200 || body.Data.Version != xtversion.Version ||
		body.Data.RPCProtocol != xtversion.RPCProtocolVersion || body.Data.Contract != xtversion.Contract {
		t.Fatalf("版本响应不对：%+v", body)
	}
}
