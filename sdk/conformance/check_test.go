package conformance

import "testing"

// TestValidateMetaFileRequiresDataPlaneFeatures 断言文件节点必须同时声明
// 凭据握手与文件面协议 v2 两项特征：master 在文件投递 / 回传 / 注入链路上
// 对两者都做 fail-closed 校验，缺任何一项都会拒绝编排。
func TestValidateMetaFileRequiresDataPlaneFeatures(t *testing.T) {
	const base = `"api_addr":"10.0.0.2:7920",` +
		`"public_addr_api":"1.2.3.4:27002",` +
		`"public_addr_beacon":"1.2.3.4:27003",` +
		`"routes":["/a","/b","/c","/d","/e","/f","/g"]`
	cases := []struct {
		name     string
		features string
		wantErr  bool
	}{
		{name: "两项齐全", features: `"features":["cred_handshake_v1","fs_proto_v2"]`},
		{name: "缺 fs_proto_v2", features: `"features":["cred_handshake_v1"]`, wantErr: true},
		{name: "缺 cred_handshake_v1", features: `"features":["fs_proto_v2"]`, wantErr: true},
		{name: "features 为空", features: `"features":[]`, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateMeta(KindFile, "file/v1", "{"+base+","+c.features+"}")
			if c.wantErr && err == nil {
				t.Fatal("期望校验失败，实际通过")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("期望校验通过，实际失败：%v", err)
			}
		})
	}
}
