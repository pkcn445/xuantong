package httpworker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/httpworker/httplisten"
	"xuantong/pkg/beaconprofile"
)

// dispatcher 的职责只有一个：换引擎时新请求立刻走新引擎。
func TestDispatcherSwapsEngine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	disp := &dispatcher{}

	first := gin.New()
	first.GET("/a", func(c *gin.Context) { c.String(http.StatusOK, "one") })
	disp.swap(first)

	srv := httptest.NewServer(disp)
	defer srv.Close()
	if got := getBody(t, srv.URL+"/a"); got != "one" {
		t.Fatalf("旧引擎应答 = %q", got)
	}

	second := gin.New()
	second.GET("/b", func(c *gin.Context) { c.String(http.StatusOK, "two") })
	disp.swap(second)

	if got := getBody(t, srv.URL+"/b"); got != "two" {
		t.Fatalf("新引擎应答 = %q", got)
	}
	if got := getBody(t, srv.URL+"/a"); got != "404 page not found" {
		t.Fatalf("旧引擎路由仍可达：%q", got)
	}
}

// 热重挂载后新挂载前缀立即可达，旧前缀不再命中控制面路由。
func TestRemountControlPlaneSwitchesMountPrefix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	api := []string{"/http/a", "/http/b", "/http/c", "/http/d", "/http/e", "/http/f"}
	p := beaconprofile.Default()
	h := &httplisten.Handler{Hosts: hostmgr.New()}
	h.SetProfile(p)

	disp := &dispatcher{}
	if err := remountControlPlane(h, api, disp); err != nil {
		t.Fatalf("首次挂载失败：%v", err)
	}
	srv := httptest.NewServer(disp)
	defer srv.Close()

	// 旧前缀命中控制面：应答是控制面的 JSON 信封。
	if !isEnvelope(t, srv.URL+p.MountPath()+api[0]) {
		t.Fatal("初始挂载前缀未命中控制面路由")
	}

	// 改挂载前缀后重挂载。
	next := p
	next.MountPrefix = "/assets/v2"
	h.SetProfile(next)
	if err := remountControlPlane(h, api, disp); err != nil {
		t.Fatalf("重挂载失败：%v", err)
	}

	if !isEnvelope(t, srv.URL+"/assets/v2"+api[0]) {
		t.Fatal("新挂载前缀未命中控制面路由")
	}
	if isEnvelope(t, srv.URL+p.MountPath()+api[0]) {
		t.Fatal("旧挂载前缀仍命中控制面路由")
	}
}

// isEnvelope 判断该 URL 的应答是否是控制面的 JSON 信封。
//
// 用 POST + 空体探针：信封解析失败也会回一份 JSON 信封，
// 因此「命中控制面」与「落到伪装页」可由信封字段区分。
func isEnvelope(t *testing.T, url string) bool {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return false
	}
	_, ok := raw["msg"]
	return ok
}

// getBody 取应答正文。
func getBody(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 4096)
	n, _ := resp.Body.Read(buf)
	return strings.TrimSpace(string(buf[:n]))
}
