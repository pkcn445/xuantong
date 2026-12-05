package rpcserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"xuantong/sdk/workersdk"
)

// featuresOf 取 GetStatus 上报的 features。
func featuresOf(t *testing.T, s *Server) []string {
	t.Helper()
	rsp, err := s.GetStatus(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetStatus 失败：%v", err)
	}
	meta := workersdk.ParseHttpMeta(rsp.GetMetaJson())
	return meta.Features
}

// hasFeature 判断 features 是否含指定项。
func hasFeature(features []string, want string) bool {
	for _, f := range features {
		if f == want {
			return true
		}
	}
	return false
}

// TestBuilderFeatureQuadrants 覆盖编译能力声明的四个象限。
//
// 判定口径是节点级：Go 工具链可用 + 本协议模板树存在。
// 可选工具（garble/UPX/Mangle/mingw）的缺失只影响菜单里的选项置灰，
// 不影响节点的编译能力结论。
func TestBuilderFeatureQuadrants(t *testing.T) {
	// 工具链齐全 + 模板树齐全 → 声明
	s := testBuilderServer(t, false)
	if !hasFeature(featuresOf(t, s), workersdk.FeatureBuilderV1) {
		t.Fatal("工具链与模板树齐全时必须声明 builder_v1")
	}

	// 工具链缺失 → 不声明
	s = testBuilderServer(t, true)
	if hasFeature(featuresOf(t, s), workersdk.FeatureBuilderV1) {
		t.Fatal("工具链缺失时不得声明 builder_v1")
	}

	// 模板树缺失 → 不声明
	s = testBuilderServer(t, false)
	s.Builder.BeaconsDir = filepath.Join(t.TempDir(), "no-templates")
	if hasFeature(featuresOf(t, s), workersdk.FeatureBuilderV1) {
		t.Fatal("模板树缺失时不得声明 builder_v1")
	}

	// 无 Builder → 不声明
	s = testBuilderServer(t, false)
	s.Builder = nil
	if hasFeature(featuresOf(t, s), workersdk.FeatureBuilderV1) {
		t.Fatal("未配置 Builder 时不得声明 builder_v1")
	}
}

// TestBuilderFeatureIgnoresOptionalTools 断言可选工具缺失不影响声明。
func TestBuilderFeatureIgnoresOptionalTools(t *testing.T) {
	s := testBuilderServer(t, false)
	// 只让 go 可用，其余工具全部缺失。
	s.ToolLookup = func(name string) (string, error) {
		if name == "go" {
			return name, nil
		}
		return "", os.ErrNotExist
	}
	if !hasFeature(featuresOf(t, s), workersdk.FeatureBuilderV1) {
		t.Fatal("可选工具缺失不应影响 builder_v1 声明")
	}
	// 菜单层面这些工具仍应表现为不可用（选项置灰）：依赖 Mangle 的植入端载荷禁用。
	menu, _ := getTestMenu(t, s, "windows", "amd64")
	if opt := workersdk.FindPayloadOption(menu, PayloadTrojan); opt == nil || opt.GetEnabled() {
		t.Fatalf("Mangle 缺失时植入端载荷应禁用：%+v", opt)
	}
}
