package builder

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// payloadProofServerSource 是服务端载荷证明原语的源文件（事实来源）。
const payloadProofServerSource = "../../../sdk/beaconcrypto/payload.go"

// TestPayloadProofTemplatesStayInSync 守护载荷证明在「服务端 pkg/beaconcrypto」
// 与「四棵后门模板树 tools 包」之间不漂移。
//
// 三条硬约束：
//  1. 四棵树的 tools/beaconcrypto.go 必须逐字节一致；
//  2. 服务端与模板树的 PayloadProofMaterial / PayloadProof 必须逐函数一致
//     （后端算出的证明与监听器重算的证明必须逐字节相同）；
//  3. 每棵树的握手材料布局必须一致：载荷标识与证明追加在主机标识之后。
//
// 第 2 条一旦被打破，后端与监听器会算出两份不同的证明——所有新编译的载荷
// 会被监听器判成"不是我发出去的"，表现为"编译成功但后门永远上不了线"。
func TestPayloadProofTemplatesStayInSync(t *testing.T) {
	var wantSrc string
	for i, tree := range cipherTemplateTrees {
		src := readTemplateFile(t, filepath.Join("beacons", "http", tree, "tools", "beaconcrypto.go"))
		if i == 0 {
			wantSrc = src
		} else if src != wantSrc {
			t.Fatalf("%s/tools/beaconcrypto.go 与 Linux 树不一致", tree)
		}

		treePath := filepath.Join("beacons", "http", tree, "tools", "beaconcrypto.go")
		for _, fn := range []string{"PayloadProofMaterial", "PayloadProof"} {
			want := printFunc(t, payloadProofServerSource, fn)
			got := printFunc(t, treePath, fn)
			if got != want {
				t.Fatalf("%s/tools/beaconcrypto.go 的 %s 与 pkg/beaconcrypto 不一致：\n服务端：\n%s\n模板：\n%s",
					tree, fn, want, got)
			}
		}

		// 域分隔前缀必须与控制面握手证明（vb2-getlive）分开。
		if got := constStringValue(t, treePath, "PayloadProofDomain"); got != "vb2-payload" {
			t.Fatalf("%s/tools/beaconcrypto.go 的载荷证明域前缀 = %q，期望 vb2-payload", tree, got)
		}
		if got := constStringValue(t, payloadProofServerSource, "PayloadProofDomain"); got != "vb2-payload" {
			t.Fatalf("pkg/beaconcrypto 的载荷证明域前缀 = %q，期望 vb2-payload", got)
		}
	}
}

// TestPayloadProofHandshakeLayoutStayInSync 守护四棵树的握手材料布局一致：
// [magic][ts][nonce][key][beacon_id][payload_salt][proof]。
func TestPayloadProofHandshakeLayoutStayInSync(t *testing.T) {
	for _, tree := range cipherTemplateTrees {
		core := filepath.Join("beacons", "http", tree, "core")
		proto := readTemplateFile(t, filepath.Join(core, "beaconproto.go"))
		for _, want := range []string{
			"payloadSaltLen = 16",
			"payloadKeyLen = 32",
			"config.PAYLOAD_SALT",
			"config.PAYLOAD_KEY",
			"material = append(material, saltRaw...)",
			"tools.PayloadProof(payloadKey,",
			"tools.PayloadProofMaterial(ts, nonce, idRaw, key)",
		} {
			if !strings.Contains(proto, want) {
				t.Fatalf("%s/core/beaconproto.go 缺少 %q", tree, want)
			}
		}
		// 载荷标识必须排在主机标识之后、证明之前。
		idIdx := strings.Index(proto, "material = append(material, idRaw...)")
		saltIdx := strings.Index(proto, "material = append(material, saltRaw...)")
		proofIdx := strings.Index(proto, "tools.PayloadProof(payloadKey,")
		if idIdx < 0 || saltIdx < 0 || proofIdx < 0 || !(idIdx < saltIdx && saltIdx < proofIdx) {
			t.Fatalf("%s/core/beaconproto.go 的握手材料顺序不对", tree)
		}

		// 配置常量占位：编译期由 http_bind_worker 覆盖。
		conf := readTemplateFile(t, filepath.Join("beacons", "http", tree, "config", "conf.go"))
		for _, want := range []string{"var PAYLOAD_SALT", "var PAYLOAD_KEY"} {
			if !strings.Contains(conf, want) {
				t.Fatalf("%s/config/conf.go 缺少 %q", tree, want)
			}
		}
	}
}

// constStringValue 解析 Go 源文件，返回指定字符串常量的字面量值。
func constStringValue(t *testing.T, path, name string) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, n := range vs.Names {
				if n.Name != name || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return ""
				}
				return strings.Trim(lit.Value, `"`)
			}
		}
	}
	return ""
}

// printFunc 解析 Go 源文件并返回指定函数的规范化文本（不含注释）。
// 用 AST 而不是字符串比对：格式差异（缩进、空格）不该让守护测试误报，
// 而函数体的任何改动都必须被看出来。
func printFunc(t *testing.T, path, name string) string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name {
			continue
		}
		var buf bytes.Buffer
		cfg := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}
		if err := cfg.Fprint(&buf, fset, fn); err != nil {
			t.Fatalf("打印 %s 的 %s 失败: %v", path, name, err)
		}
		return buf.String()
	}
	t.Fatalf("%s 里找不到函数 %s", path, name)
	return ""
}
