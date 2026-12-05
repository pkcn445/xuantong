package api

import (
	"testing"

	pb "xuantong/sdk/proto"
)

// TestCheckFileProtoV2 断言文件面协议 v2 的能力位校验：
// 主机 caps 与文件节点 features 必须同时具备，缺一即拦截。
func TestCheckFileProtoV2(t *testing.T) {
	newHost := func(caps string) *pb.HostInfoMsg {
		return &pb.HostInfoMsg{Caps: caps}
	}
	newFeatures := func(items ...string) []string { return items }

	cases := []struct {
		name     string
		caps     string
		features []string
		wantCode int
	}{
		{
			name:     "双方都支持",
			caps:     "file_cred_v1,file_proto_v2",
			features: newFeatures("cred_handshake_v1", "fs_proto_v2"),
			wantCode: 0,
		},
		{
			name:     "后端缺能力位",
			caps:     "file_cred_v1",
			features: newFeatures("cred_handshake_v1", "fs_proto_v2"),
			wantCode: 400,
		},
		{
			name:     "文件节点缺特征",
			caps:     "file_cred_v1,file_proto_v2",
			features: newFeatures("cred_handshake_v1"),
			wantCode: 400,
		},
		{
			name:     "能力位前缀不误命中",
			caps:     "file_proto_v2x",
			features: newFeatures("fs_proto_v2"),
			wantCode: 400,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, msg := checkFileProtoV2(newHost(c.caps), c.features)
			if code != c.wantCode {
				t.Fatalf("业务码 = %d，期望 %d（原因：%s）", code, c.wantCode, msg)
			}
			if code != 0 && msg == "" {
				t.Fatal("拦截时必须给出可读原因")
			}
		})
	}
}
