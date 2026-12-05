package builder

import (
	"path/filepath"
	"strings"
	"testing"
)

// cipherTemplateTrees 是四棵后门模板树（各带独立 module 与 vendor）。
var cipherTemplateTrees = []string{"Linux", "ShellCode/Linux", "Windows", "ShellCode/Windows"}

// cryptoSourcePath 是服务端密文实现的源文件（事实来源）。
const cryptoSourcePath = "../../../pkg/crypto/crypto.go"

// cryptoTestSourcePath 是服务端密文实现的用例文件。
const cryptoTestSourcePath = "../../../pkg/crypto/crypto_test.go"

// fsProtoSourcePath 是文件面帧协议实现的事实来源（服务端与四棵后门树共用）。
const fsProtoSourcePath = "../../../pkg/beacondp/fsproto.go"

// fsProtoTestSourcePath 是文件面帧协议的用例文件事实来源。
const fsProtoTestSourcePath = "../../../pkg/beacondp/fsproto_test.go"

// TestCipherTemplatesStayInSync 守护数据面密文实现在「服务端 pkg/crypto」与
// 「四棵后门模板树 tools 包」之间不漂移。
//
// 三条硬约束：
//  1. 四棵树的 tools/aestools.go 必须逐字节一致；
//  2. 四棵树的 tools/aestools_test.go 必须逐字节一致（同一组用例在各树里都跑）；
//  3. 每棵树的 tools/aestools.go 与 pkg/crypto/crypto.go 必须在「仅包名不同」
//     的前提下逐字节一致，用例文件同理。
//
// 第 3 条一旦被打破，服务端与后门就会用不同的密文格式互解——存量后门会在
// 升级后突然失去文件与终端能力，且现场极难定位。
func TestCipherTemplatesStayInSync(t *testing.T) {
	serverSrc := readTemplateFile(t, cryptoSourcePath)
	serverTest := readTemplateFile(t, cryptoTestSourcePath)

	var wantSrc, wantTest string
	for i, tree := range cipherTemplateTrees {
		src := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "aestools.go"))
		tst := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "aestools_test.go"))

		// 包名之外的源码必须与服务端实现完全一致。
		if got := stripPackageClause(src); got != stripPackageClause(serverSrc) {
			t.Fatalf("%s/tools/aestools.go 与 pkg/crypto/crypto.go 的实现不一致（仅包名可不同）", tree)
		}
		if got := stripPackageClause(tst); got != stripPackageClause(serverTest) {
			t.Fatalf("%s/tools/aestools_test.go 与 pkg/crypto/crypto_test.go 的用例不一致（仅包名可不同）", tree)
		}

		// 四棵树之间逐字节一致。
		if i == 0 {
			wantSrc, wantTest = src, tst
			continue
		}
		if src != wantSrc {
			t.Fatalf("%s/tools/aestools.go 与 Linux 树不一致", tree)
		}
		if tst != wantTest {
			t.Fatalf("%s/tools/aestools_test.go 与 Linux 树不一致", tree)
		}
	}
}

// TestFilePlaneUsesAuthenticatedCipherOnly 守护文件面（被控端与文件节点之间的
// 文件收发）只用认证加密格式：没有能力通告、没有降级协商。
//
// 文件面协议是破坏性切换：帧协议（tools/fsproto.go）每次都用 AES-128-GCM
// 密封，AAD 绑方向与会话标识。四棵模板树与服务端 pkg/crypto 必须同源，
// 否则两侧解不开——症状是文件通道整体失效且极难定位。
func TestFilePlaneUsesAuthenticatedCipherOnly(t *testing.T) {
	for _, tree := range cipherTemplateTrees {
		core := filepath.Join("beacons", "http", tree, "core")

		// 密文实现与 pkg/crypto 同源（逐字节一致由上面的测试守护），
		// 文件面用到的原语必须在其中齐备。
		aes := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "aestools.go"))
		for _, want := range []string{
			"func SealV3Raw(",
			"func OpenV3Raw(",
			"func AESEncryptV3(",
			"func AESDecryptV3Safe(",
		} {
			if !strings.Contains(aes, want) {
				t.Fatalf("%s/tools/aestools.go 缺少 %q", tree, want)
			}
		}

		// 文件面客户端：密封与解封都走原始字节版认证加密。
		client := readTemplateFile(t, filepath.Join(core, "fsclient.go"))
		for _, want := range []string{
			"tools.SealV3Raw",
			"tools.OpenV3Raw",
			"tools.FSAAD(tools.FSRequest, c.sessionID)",
			"tools.FSAAD(tools.FSResponse, c.sessionID)",
		} {
			if !strings.Contains(client, want) {
				t.Fatalf("%s/core/fsclient.go 缺少 %q", tree, want)
			}
		}
		// 能力通告与降级协商在文件面一律不用。
		for _, unwanted := range []string{"tools.NewCipherState", "tools.CipherHeader", "tools.CipherVersion2"} {
			if strings.Contains(client, unwanted) {
				t.Fatalf("%s/core/fsclient.go 不应再有 %q（文件面只用认证加密）", tree, unwanted)
			}
		}
	}
}

// TestFilePlaneHandshakeUsesUnifiedFrames 守护四棵模板树的凭据握手走统一帧协议：
// 握手首帧以一次性凭据加密，会话标识与能力都不再靠协商。
//
// 终端面与代理面不在本变更范围内：它们仍按各自的能力声明帧协商密文格式。
func TestFilePlaneHandshakeUsesUnifiedFrames(t *testing.T) {
	for _, tree := range cipherTemplateTrees {
		core := filepath.Join("beacons", "http", tree, "core")

		// 文件面：握手首帧用统一帧（tools.NewHelloFrame），无能力声明字段。
		client := readTemplateFile(t, filepath.Join(core, "fsclient.go"))
		for _, want := range []string{
			"tools.NewHelloFrame(",
			"tools.EncodeFrame(",
			"tools.DecodeFrame(",
			"tools.FSAAD(tools.FSRequest, \"\")",
			"tools.FSAAD(tools.FSResponse, \"\")",
		} {
			if !strings.Contains(client, want) {
				t.Fatalf("%s/core/fsclient.go 缺少 %q", tree, want)
			}
		}
		if strings.Contains(client, "CipherVer") {
			t.Fatalf("%s/core/fsclient.go 不应再有密文格式能力声明（文件面只用认证加密）", tree)
		}

		// 终端面：连上后发加密的能力声明帧。
		pty := readTemplateFile(t, filepath.Join(core, "pty.go"))
		for _, want := range []string{
			"tools.CipherCapabilityFrame(",
			"tools.CipherSubjectFromKey(",
		} {
			if !strings.Contains(pty, want) {
				t.Fatalf("%s/core/pty.go 缺少 %q", tree, want)
			}
		}

		// 代理面：hello 帧里声明能力；AAD 的内容标识是 stream token
		// （节点生成、经 open 帧下发），不是密钥指纹。
		proxy := readTemplateFile(t, filepath.Join(core, "proxy.go"))
		for _, want := range []string{
			"tools.CipherVersion3Int",
			"tools.CipherAAD(",
		} {
			if !strings.Contains(proxy, want) {
				t.Fatalf("%s/core/proxy.go 缺少 %q", tree, want)
			}
		}
	}
}

// TestBofTemplateUsesUnifiedFrameProtocol 守护 Windows 两棵树的 BOF 插件取字节
// 通道与文件取件通道用同一套帧协议（同一个客户端）。
func TestBofTemplateUsesUnifiedFrameProtocol(t *testing.T) {
	for _, tree := range []string{"Windows", "ShellCode/Windows"} {
		bof := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "plugin_bof.go"))
		for _, want := range []string{"newFSClient(", "client.handshake(", "client.pullStream("} {
			if !strings.Contains(bof, want) {
				t.Fatalf("%s/core/plugin_bof.go 缺少 %q", tree, want)
			}
		}
		if strings.Contains(bof, "tools.NewCipherState") {
			t.Fatalf("%s/core/plugin_bof.go 不应再有密文格式降级协商", tree)
		}
	}
}

// TestProxyTunnelSupportsV3AndKeepsLegacy 守护 0xB5 代理转发隧道接入认证
// 加密格式，同时保留与未声明能力的后端的互通能力。
//
// 隧道按流派生密钥、与两端独立协商：接入 v3 的同时必须继续支持旧格式，
// 否则存量转发（后端未声明 v3 能力）会被中断。
func TestProxyTunnelSupportsV3AndKeepsLegacy(t *testing.T) {
	for _, tree := range cipherTemplateTrees {
		proxy := readTemplateFile(t, filepath.Join("beacons", "http", tree, "core", "proxy.go"))
		if !strings.Contains(proxy, "tools.AESEncryptV3(") {
			t.Fatalf("%s/core/proxy.go 应接入认证加密格式", tree)
		}
		if !strings.Contains(proxy, "tools.AESEncrypt(") {
			t.Fatalf("%s/core/proxy.go 应保留旧格式加密（兼容未声明能力的后端）", tree)
		}
		if !strings.Contains(proxy, "tools.AESDecryptSafe(") {
			t.Fatalf("%s/core/proxy.go 应使用安全解密", tree)
		}
	}
}

// TestPluginTemplateUsesUnifiedFrameProtocol 守护四棵模板树的插件取件通道与
// 文件取件通道用同一套帧协议与同一个客户端实现。
//
// 插件通道曾停留在旧的帧结构上（FileSend + 密文协商），而节点侧按统一帧
// 回包——两侧对不上，插件加载会静默失败（取件应答解析不出来）。
func TestPluginTemplateUsesUnifiedFrameProtocol(t *testing.T) {
	trees := append(append([]string{}, cipherTemplateTrees...), "Windows", "ShellCode/Windows")
	seen := map[string]bool{}
	for _, tree := range trees {
		if seen[tree] {
			continue
		}
		seen[tree] = true
		core := filepath.Join("beacons", "http", tree, "core")
		files := []string{"plugin.go"}
		if tree == "Windows" || tree == "ShellCode/Windows" {
			files = append(files, "plugin_bof.go")
		}
		for _, name := range files {
			src := readTemplateFile(t, filepath.Join(core, name))
			for _, want := range []string{
				"newFSClient(",
				"client.handshake(credential, tools.FSOpPull)",
			} {
				if !strings.Contains(src, want) {
					t.Fatalf("%s/core/%s 缺少 %q", tree, name, want)
				}
			}
			if !strings.Contains(src, "client.pullStream(") && !strings.Contains(src, "client.pullObject(") {
				t.Fatalf("%s/core/%s 缺少统一帧的取件调用", tree, name)
			}
			// 旧口径不得再出现：旧帧结构与不带 AAD 的加密。
			if strings.Contains(src, "FileSend") {
				t.Fatalf("%s/core/%s 仍在用旧帧结构 FileSend", tree, name)
			}
			if strings.Contains(src, "tools.AESDecrypt(") {
				t.Fatalf("%s/core/%s 仍在用只认 v1/v2 的 tools.AESDecrypt", tree, name)
			}
			if strings.Contains(src, "cs.Encrypt(") {
				t.Fatalf("%s/core/%s 仍在用不带 AAD 的 cs.Encrypt", tree, name)
			}
		}
	}
}

// stripPackageClause 去掉首行包名声明，返回其余源码。
// 服务端（package crypto）与后门模板（package tools）除包名外必须完全一致。
func stripPackageClause(src string) string {
	idx := strings.Index(src, "\n")
	if idx < 0 {
		return ""
	}
	return src[idx+1:]
}
