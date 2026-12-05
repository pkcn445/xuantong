package api

import (
	"testing"

	pb "xuantong/sdk/proto"
)

// elfPluginMeta 造一条 ELF 插件元数据。arch 非空时写进 extra 第 7 段，
// 空串则模拟未声明架构（extra 只有 6 段）。
func elfPluginMeta(arch string) []*pb.FileMetaMsg {
	extra := "recon|elf||1|t|d"
	if arch != "" {
		extra += "|" + arch
	}
	return []*pb.FileMetaMsg{{
		Id: "plugin-elf", Key: "plugin-elf", Filename: "main",
		Extra: extra,
	}}
}

func linuxHost(cpu string) *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: "host-linux", OsType: "linux", Cpu: cpu,
		Caps: "file_cred_v1", Online: true, SleepTime: "10",
	}
}

// 插件声明的架构与目标主机不一致时，master MUST 在铸凭据前拒绝。
func TestPluginLoadELFRejectsArchMismatch(t *testing.T) {
	h, _, fakeFile := setupPluginTest(t, elfPluginMeta("amd64"), linuxHost("arm64"))
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-linux", "pluginid": "plugin-elf", "fileworker": "file-a", "params": "",
	})
	if code != 400 {
		t.Fatalf("架构不符未被拒绝：code=%d msg=%s", code, msg)
	}
	if !contains(msg, "架构") || !contains(msg, "arm64") {
		t.Fatalf("错误未说明架构不符：%s", msg)
	}
	if grants := fakeFile.grantReqs(); len(grants) != 0 {
		t.Fatalf("架构不符仍铸发了凭据：%d 次", len(grants))
	}
}

// 声明写法不同但架构一致时，master MUST 视为一致并正常下发。
func TestPluginLoadELFArchAliasAccepted(t *testing.T) {
	for _, arch := range []string{"amd64", "x64", "x86_64"} {
		h, _, fakeFile := setupPluginTest(t, elfPluginMeta(arch), linuxHost("amd64"))
		code, msg := callPluginLoad(t, h, map[string]any{
			"hostid": "host-linux", "pluginid": "plugin-elf", "fileworker": "file-a", "params": "",
		})
		if code != 200 {
			t.Fatalf("架构 %s 被误拒：code=%d msg=%s", arch, code, msg)
		}
		if grants := fakeFile.grantReqs(); len(grants) != 1 {
			t.Fatalf("架构 %s 未铸发凭据：%d 次", arch, len(grants))
		}
	}
}

// 插件未声明架构时，master MUST 跳过前置校验（由后端按真实字节校验）。
func TestPluginLoadELFSkipsArchWhenUndeclared(t *testing.T) {
	h, _, fakeFile := setupPluginTest(t, elfPluginMeta(""), linuxHost("arm64"))
	code, msg := callPluginLoad(t, h, map[string]any{
		"hostid": "host-linux", "pluginid": "plugin-elf", "fileworker": "file-a", "params": "",
	})
	if code != 200 {
		t.Fatalf("未声明架构被拒：code=%d msg=%s", code, msg)
	}
	if grants := fakeFile.grantReqs(); len(grants) != 1 {
		t.Fatalf("未声明架构未下发：%d 次凭据", len(grants))
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
