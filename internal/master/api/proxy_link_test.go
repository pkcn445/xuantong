package api

import (
	"strings"
	"testing"

	pb "xuantong/sdk/proto"
)

// setupProxyLinkTest 装配两个已升级代理节点：
//
//	proxy-a（下游，链路属主）→ proxy-b（上游，SOCKS5 出口）
//
// 上游节点会为每次 CreateForward 铸发一个 client_key；下游节点记录
// CreateUpstreamLink 的入参（不含回显）。两台节点都带监听器台账无关，
// 互联通道编排不涉及主机。
func setupProxyLinkTest(t *testing.T) (*Handler, *fakeProxyNode, *fakeProxyNode) {
	t.Helper()
	h := setupAPITest(t)
	downstream := &fakeProxyNode{createOK: true, taskOK: true, probePort: 32000}
	upstream := &fakeProxyNode{
		createOK: true, taskOK: true, probePort: 32100,
		clientKey: "clientkey0123456789abcdef0123456789abcd",
	}
	meta := `{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid","forward_bind":"0.0.0.0","forward_public_host":"10.0.0.9","port_min":20000,"port_max":60000,"features":["proxy_stream_key_v1","socks5_v1","upstream_v1","port_probe_v1"]}`
	addFakeProxyNode(t, h, "proxy-a", downstream, meta)
	addFakeProxyNode(t, h, "proxy-b", upstream, meta)
	return h, downstream, upstream
}

// TestProxyLinkCreateSuccess 验证互联通道编排：上游建 SOCKS5 出口转发 →
// 下游落通道（凭据经 RPC 传递一次）→ 响应不含 client_key。
func TestProxyLinkCreateSuccess(t *testing.T) {
	h, downstream, upstream := setupProxyLinkTest(t)
	res := callProxyTestHandler(t, h, h.ProxyLinkCreate, "/api/v1/c2/proxy/link/create", map[string]interface{}{
		"worker": "proxy-a", "upstream_worker": "proxy-b", "name": "A→B", "remark": "接力",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("创建互联通道失败：%s", res.Raw)
	}

	// 上游：mode=socks5 / exit_mode=worker / 无主机 / 目标 "-"。
	if len(upstream.created) != 1 {
		t.Fatalf("上游 CreateForward 次数 = %d", len(upstream.created))
	}
	upReq := upstream.created[0]
	if upReq.GetMode() != proxyModeSocks5 || upReq.GetExitMode() != proxyExitWorker {
		t.Fatalf("上游转发模式异常：%+v", upReq)
	}
	if upReq.GetHostId() != "" || upReq.GetTarget() != "-" {
		t.Fatalf("上游转发不应关联主机/固定目标：%+v", upReq)
	}
	if upReq.GetListenPort() != 32100 {
		t.Fatalf("上游未使用推荐端口：%d", upReq.GetListenPort())
	}

	// 下游：通道携带上游 address 与转发 ID + 凭据。
	if len(downstream.linkCreated) != 1 {
		t.Fatalf("下游 CreateUpstreamLink 次数 = %d", len(downstream.linkCreated))
	}
	linkReq := downstream.linkCreated[0]
	if linkReq.GetPeerForwardId() != upReq.GetForwardId() {
		t.Fatalf("通道 peer_forward_id = %q，期望 %q", linkReq.GetPeerForwardId(), upReq.GetForwardId())
	}
	if linkReq.GetUsername() != upReq.GetForwardId() {
		t.Fatalf("SOCKS5 用户名应为上游转发 ID：%q", linkReq.GetUsername())
	}
	if linkReq.GetPassword() != upstream.clientKey {
		t.Fatalf("SOCKS5 口令未携带上游 client_key")
	}
	if linkReq.GetPeerAddr() == "" || !strings.HasPrefix(linkReq.GetPeerAddr(), "10.0.0.9:") {
		t.Fatalf("通道 peer_addr 异常：%q", linkReq.GetPeerAddr())
	}
	if linkReq.GetLinkId() == "" {
		t.Fatal("通道缺少 link_id")
	}

	// 响应：data.link 与顶层平铺字段都在，且绝不含凭据。
	link, _ := res.Data["link"].(map[string]interface{})
	if link == nil {
		t.Fatalf("响应缺少 data.link：%s", res.Raw)
	}
	if link["id"] != downLinkID(downstream) || res.Data["id"] != downLinkID(downstream) {
		t.Fatalf("响应链路 id 不一致：%s", res.Raw)
	}
	for _, secret := range []string{upstream.clientKey, "password", "client_key"} {
		if strings.Contains(res.Raw, secret) {
			t.Fatalf("响应泄露凭据字段 %q：%s", secret, res.Raw)
		}
	}
}

// downLinkID 取下游已创建通道的 id。
func downLinkID(f *fakeProxyNode) string {
	if len(f.links) == 0 {
		return ""
	}
	return f.links[0].GetId()
}

// TestProxyLinkCreateRollback 验证下游创建失败时回滚上游转发。
func TestProxyLinkCreateRollback(t *testing.T) {
	h, downstream, upstream := setupProxyLinkTest(t)
	downstream.linkCreateFail = true
	res := callProxyTestHandler(t, h, h.ProxyLinkCreate, "/api/v1/c2/proxy/link/create", map[string]interface{}{
		"worker": "proxy-a", "peer_worker": "proxy-b",
	}, "admin")
	if res.Code == 200 {
		t.Fatalf("下游失败时不应成功：%s", res.Raw)
	}
	if len(upstream.created) != 1 {
		t.Fatalf("上游 CreateForward 次数 = %d", len(upstream.created))
	}
	forwardID := upstream.created[0].GetForwardId()
	if len(upstream.removed) != 1 || upstream.removed[0] != forwardID {
		t.Fatalf("未按 forward_id 回滚上游转发：removed=%v id=%s", upstream.removed, forwardID)
	}
}

// TestProxyLinkCreateRequiresDifferentNodes 验证下游/上游不能相同、旧节点被拒。
func TestProxyLinkCreateRequiresDifferentNodes(t *testing.T) {
	h, _, _ := setupProxyLinkTest(t)
	res := callProxyTestHandler(t, h, h.ProxyLinkCreate, "/api/v1/c2/proxy/link/create", map[string]interface{}{
		"worker": "proxy-a", "upstream_worker": "proxy-a",
	}, "admin")
	if res.Code != 400 {
		t.Fatalf("同节点未被拒绝：%s", res.Raw)
	}
	// 没有上游字段
	res = callProxyTestHandler(t, h, h.ProxyLinkCreate, "/api/v1/c2/proxy/link/create", map[string]interface{}{
		"worker": "proxy-a",
	}, "admin")
	if res.Code != 400 {
		t.Fatalf("缺少上游节点未被拒绝：%s", res.Raw)
	}
}

// TestProxyLinkList 验证列表返回元数据数组且不含口令字段。
func TestProxyLinkList(t *testing.T) {
	h, downstream, _ := setupProxyLinkTest(t)
	downstream.links = []*pb.UpstreamLinkMsg{{
		Id: "link-1", Name: "A→B", PeerAddr: "10.0.0.9:32100", PeerForwardId: "f-up",
		Status: "active", CreatedAt: 1700000000, CreatedBy: "admin", Remark: "接力",
		BytesIn: 1024, BytesOut: 2048, ActiveConns: 1, LastOkAt: 1700000100,
	}}
	res := callProxyTestHandler(t, h, h.ProxyLinkList, "/api/v1/c2/proxy/link/list",
		map[string]interface{}{"worker": "proxy-a"}, "operator")
	if res.Code != 200 {
		t.Fatalf("列表失败：%s", res.Raw)
	}
	for _, want := range []string{`"id":"link-1"`, `"peer_forward_id":"f-up"`, `"status":"active"`, `"bytes_in":1024`, `"last_ok_at":1700000100`} {
		if !strings.Contains(res.Raw, want) {
			t.Fatalf("列表缺少字段 %s：%s", want, res.Raw)
		}
	}
	for _, secret := range []string{"password", "client_key", "PasswordCipher"} {
		if strings.Contains(res.Raw, secret) {
			t.Fatalf("列表泄露字段 %q：%s", secret, res.Raw)
		}
	}
}

// TestProxyLinkRemove 验证先删下游通道、再按 peer_forward_id 反查清理上游转发。
func TestProxyLinkRemove(t *testing.T) {
	h, downstream, upstream := setupProxyLinkTest(t)
	downstream.links = []*pb.UpstreamLinkMsg{{
		Id: "link-1", PeerAddr: "10.0.0.9:32100", PeerForwardId: "f-up", Status: "active",
	}}
	upstream.forwards = []*pb.ForwardMsg{{Id: "f-up", Status: "active"}}

	res := callProxyTestHandler(t, h, h.ProxyLinkRemove, "/api/v1/c2/proxy/link/remove", map[string]interface{}{
		"worker": "proxy-a", "link_id": "link-1",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("删除互联通道失败：%s", res.Raw)
	}
	if len(downstream.linkRemoved) != 1 || downstream.linkRemoved[0] != "link-1" {
		t.Fatalf("未删除下游通道：%v", downstream.linkRemoved)
	}
	if len(upstream.removed) != 1 || upstream.removed[0] != "f-up" {
		t.Fatalf("未清理上游转发：%v", upstream.removed)
	}
}

// TestProxyLinkRemoveMissingUpstream 验证上游转发已不存在时删除仍然成功。
func TestProxyLinkRemoveMissingUpstream(t *testing.T) {
	h, downstream, _ := setupProxyLinkTest(t)
	downstream.links = []*pb.UpstreamLinkMsg{{
		Id: "link-1", PeerAddr: "10.0.0.9:32100", PeerForwardId: "f-gone", Status: "active",
	}}
	res := callProxyTestHandler(t, h, h.ProxyLinkRemove, "/api/v1/c2/proxy/link/remove", map[string]interface{}{
		"worker": "proxy-a", "link_id": "link-1",
	}, "admin")
	if res.Code != 200 {
		t.Fatalf("上游转发已删除时应幂等成功：%s", res.Raw)
	}
}

// TestProxyLinkListLegacyNode 验证旧节点明确提示未升级。
func TestProxyLinkListLegacyNode(t *testing.T) {
	h, _, _ := setupProxyLinkTest(t)
	addLegacyProxyNode(t, h, "proxy-old")
	res := callProxyTestHandler(t, h, h.ProxyLinkList, "/api/v1/c2/proxy/link/list",
		map[string]interface{}{"worker": "proxy-old"}, "operator")
	if res.Code != 400 || !strings.Contains(res.Message, "未升级") {
		t.Fatalf("旧节点应提示未升级：%s", res.Raw)
	}
}
