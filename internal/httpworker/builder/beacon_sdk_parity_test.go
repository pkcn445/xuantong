package builder

import (
	"path/filepath"
	"strings"
	"testing"
)

// 本文件守护 sdk/beaconsdk 契约层与平台单一来源、四棵后门模板树之间的一致：
// SDK 副本、主仓单一来源与模板树副本三方任何一处漂移都会在这里红。
//
// 对照关系（均「仅包名不同」）：
//   - fsproto：pkg/beacondp/fsproto.go ↔ sdk/beaconsdk/fsproto.go ↔ 树 tools/fsproto.go
//   - 密文：  pkg/crypto/crypto.go    ↔ sdk/beaconsdk/aesv3.go   ↔ 树 tools/aestools.go
//   - 文案与常量：sdk/beaconsdk 的丢失回执 / caps 常量 ↔ 树内 core 源文件

// beaconSDKSourcePath 是 sdk/beaconsdk 契约层的源文件路径前缀（相对本包）。
const beaconSDKSourcePath = "../../../sdk/beaconsdk"

// TestBeaconSDKFsProtoCopyInSync 守护 SDK 的文件面帧协议副本与单一来源逐字节一致。
func TestBeaconSDKFsProtoCopyInSync(t *testing.T) {
	serverSrc := readTemplateFile(t, fsProtoSourcePath)
	serverTest := readTemplateFile(t, fsProtoTestSourcePath)
	sdkSrc := readTemplateFile(t, filepath.Join(beaconSDKSourcePath, "fsproto.go"))
	sdkTest := readTemplateFile(t, filepath.Join(beaconSDKSourcePath, "fsproto_test.go"))

	if got := strings.Replace(sdkSrc, "package beaconsdk", "package beacondp", 1); got != serverSrc {
		t.Fatal("sdk/beaconsdk/fsproto.go 与 pkg/beacondp/fsproto.go 不一致（仅包名可不同）")
	}
	if got := strings.Replace(sdkTest, "package beaconsdk", "package beacondp", 1); got != serverTest {
		t.Fatal("sdk/beaconsdk/fsproto_test.go 与 pkg/beacondp/fsproto_test.go 的用例不一致（仅包名可不同）")
	}
}

// TestBeaconSDKCipherCopyInSync 守护 SDK 的数据面密文副本与单一来源逐字节一致。
func TestBeaconSDKCipherCopyInSync(t *testing.T) {
	serverSrc := readTemplateFile(t, cryptoSourcePath)
	serverTest := readTemplateFile(t, cryptoTestSourcePath)
	sdkSrc := readTemplateFile(t, filepath.Join(beaconSDKSourcePath, "aesv3.go"))
	sdkTest := readTemplateFile(t, filepath.Join(beaconSDKSourcePath, "aesv3_test.go"))

	if stripPackageClause(sdkSrc) != stripPackageClause(serverSrc) {
		t.Fatal("sdk/beaconsdk/aesv3.go 与 pkg/crypto/crypto.go 不一致（仅包名可不同）")
	}
	if stripPackageClause(sdkTest) != stripPackageClause(serverTest) {
		t.Fatal("sdk/beaconsdk/aesv3_test.go 与 pkg/crypto/crypto_test.go 的用例不一致（仅包名可不同）")
	}
}

// TestBeaconSDKLostNoticeMatchesTree 守护 SDK 的丢失回执文案与内置后门逐字一致。
// 文案被 master 的任务日志展示消费，两边口径必须同源。
func TestBeaconSDKLostNoticeMatchesTree(t *testing.T) {
	const want = `LostResultNotice = "结果丢失：本地结果队列已满，该任务的结果未能上报"`
	sdk := readTemplateFile(t, filepath.Join(beaconSDKSourcePath, "result.go"))
	if !strings.Contains(sdk, want) {
		t.Fatalf("sdk/beaconsdk/result.go 缺少丢失回执常量 %q", want)
	}
	for _, tree := range cipherTemplateTrees {
		src := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "beaconproto.go"))
		if !strings.Contains(src, `lostResultNotice = "结果丢失：本地结果队列已满，该任务的结果未能上报"`) {
			t.Fatalf("%s/core/beaconproto.go 缺少同文案的丢失回执常量", tree)
		}
	}
}

// TestBeaconSDKCapsCoverTreeCaps 守护 SDK 的 caps 常量覆盖内置树上报的全部能力
// 标识：树里新加一个 caps 而 SDK 常量表没收录，这里必须红。
func TestBeaconSDKCapsCoverTreeCaps(t *testing.T) {
	capsSrc := readTemplateFile(t, filepath.Join(beaconSDKSourcePath, "caps.go"))
	for _, tree := range cipherTemplateTrees {
		send := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "send.go"))
		line := ""
		for _, l := range strings.Split(send, "\n") {
			if strings.Contains(l, `h.Caps = "`) {
				line = l
				break
			}
		}
		if line == "" {
			t.Fatalf("%s/core/send.go 未找到 caps 上报行", tree)
		}
		start := strings.Index(line, `"`)
		end := strings.LastIndex(line, `"`)
		if start < 0 || end <= start {
			t.Fatalf("%s/core/send.go 的 caps 上报行形状非法：%q", tree, line)
		}
		value := line[start+1 : end]
		for _, cap := range strings.Split(value, ",") {
			cap = strings.TrimSpace(cap)
			if cap == "" {
				continue
			}
			if !strings.Contains(capsSrc, `"`+cap+`"`) {
				t.Fatalf("%s 上报的 caps %q 未收录进 sdk/beaconsdk/caps.go 常量表", tree, cap)
			}
		}
	}
}
