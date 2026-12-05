package beaconsdk

import "testing"

// 内置后门树上报的 caps 全集（Linux 树与 Windows 树 core/send.go 的拼装结果）。
// 常量表 MUST 覆盖其中每一项；反向不做强约束（lateral_leaf_v1 等由监听器在
// 叶子编译时写入，不出现在这两棵直连树的上报串里）。与树内源文件的比对由
// 主仓 builder 的 parity 测试守护。
var (
	linuxCaps = []string{
		"proc_list_v2", "proc_kill_v1", "http_profile_v2", "sched_v1",
		"linux_memfd_v1", "dp_key_v1", "file_cred_v1", "proxy_stream_key_v1",
		"proxy_socks_v1", "proxy_relay_v1",
		"data_cipher_v3", "file_proto_v2", "lateral_parent_v1", "lateral_tcp_v1",
		"lateral_exec_ssh_v1", "plugin_ctl_v1",
	}
	windowsCaps = []string{
		"proc_inject_v1", "proc_clone_v1", "proc_list_v2", "proc_kill_v1",
		"http_profile_v2", "sched_v1", "dp_key_v1", "file_cred_v1",
		"proxy_stream_key_v1", "proxy_socks_v1", "proxy_relay_v1",
		"data_cipher_v3", "file_proto_v2",
		"lateral_parent_v1", "lateral_tcp_v1", "lateral_smb_v1",
		"lateral_exec_psexec_v1", "token_ops_v1", "plugin_ctl_v1",
	}
)

func TestCapsConstantsCoverBuiltinTrees(t *testing.T) {
	for _, item := range append(append([]string{}, linuxCaps...), windowsCaps...) {
		if !allCaps[item] {
			t.Errorf("常量表缺少内置树上报的能力标识 %q", item)
		}
	}
}

func TestCapsConstantsComplete(t *testing.T) {
	// 常量表与导出常量集合一致：新增常量必须进 allCaps，否则 Caps 拒收。
	exported := []string{
		CapProcListV2, CapProcKillV1, CapProcInjectV1, CapProcCloneV1,
		CapLinuxMemfdV1, CapTokenOpsV1, CapDPKeyV1, CapFileCredV1,
		CapFileProtoV2, CapProxyStreamKeyV1, CapProxySocksV1, CapProxyRelayV1,
		CapDataCipherV3,
		CapHTTPProfileV2, CapSchedV1,
		CapLateralParentV1, CapLateralLeafV1, CapLateralTCPV1,
		CapLateralSMBV1, CapLateralMultiHopV1,
		CapLateralRelayV1, CapLateralSMBReverseV1,
		CapLateralExecSSHV1, CapLateralExecPsexecV1,
		CapBofPeV1, CapPluginCtlV1,
	}
	if len(exported) != len(allCaps) {
		t.Fatalf("导出常量 %d 个，allCaps 收录 %d 个", len(exported), len(allCaps))
	}
	for _, item := range exported {
		if !allCaps[item] {
			t.Errorf("allCaps 缺少导出常量 %q", item)
		}
	}
}

func TestCapsJoinDedupAndReject(t *testing.T) {
	got, err := Caps(CapProcListV2, "", CapProcKillV1, CapProcListV2)
	if err != nil {
		t.Fatal(err)
	}
	if got != "proc_list_v2,proc_kill_v1" {
		t.Fatalf("拼装结果不符：%q", got)
	}
	got, err = Caps(linuxCaps...)
	if err != nil {
		t.Fatalf("Linux 全集拼装失败：%v", err)
	}
	if countComma(got) != len(linuxCaps)-1 {
		t.Fatalf("Linux 全集拼装不符：%q", got)
	}
	if _, err := Caps("proc_inject_v2x"); err == nil {
		t.Fatal("未知能力标识应报错")
	}
}

func TestHasCaps(t *testing.T) {
	caps := "proc_list_v2, proc_kill_v1"
	if !HasCaps(caps, "proc_kill_v1") {
		t.Fatal("应命中")
	}
	if HasCaps(caps, "proc_kill_v1x") {
		t.Fatal("前缀不得误命中")
	}
	if HasCaps(caps, "") {
		t.Fatal("空能力不得命中")
	}
}

func countComma(s string) int {
	n := 0
	for _, c := range s {
		if c == ',' {
			n++
		}
	}
	return n
}
