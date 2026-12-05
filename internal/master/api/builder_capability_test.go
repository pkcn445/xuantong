package api

import (
	"testing"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// setWorkerFeatures 覆盖台账里监听器节点的 meta_json.features。
func setWorkerFeatures(t *testing.T, h *Handler, name string, features []string) {
	t.Helper()
	w, err := h.Registry.Get(registry.KindListener, name)
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	meta := workersdk.ParseHttpMeta(w.MetaJSON)
	meta.Features = features
	w.MetaJSON = workersdk.MarshalHttpMeta(meta)
	if err := model.DB.Save(w).Error; err != nil {
		t.Fatalf("更新台账 meta_json 失败：%v", err)
	}
}

// TestBuilderMenuCapabilityHint 断言未声明编译能力时给出软提示，
// 且菜单照常返回（提示不是门控）。
func TestBuilderMenuCapabilityHint(t *testing.T) {
	fake := &builderFakeHTTP{menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()}}
	h := setupBuilderTest(t, fake)

	// 台账未声明 builder_v1（AddNode 的 meta_json 里没有 features）。
	resp, _ := callBuilderMenu(t, h, `{"os":"windows","arch":"amd64"}`)
	if resp.Code != 200 {
		t.Fatalf("菜单接口失败：%+v", resp)
	}
	hint, _ := resp.Data["capability_hint"].(string)
	if hint == "" {
		t.Fatalf("未声明编译能力时应给出提示：%+v", resp.Data)
	}
	menu, ok := resp.Data["menu"].(map[string]any)
	if !ok {
		t.Fatalf("菜单缺失：%+v", resp.Data)
	}
	if available, _ := menu["available"].(bool); !available {
		t.Fatalf("提示不得阻断菜单返回：%+v", resp.Data)
	}

	// 声明后不再提示。
	setWorkerFeatures(t, h, "node-a", []string{workersdk.FeatureBuilderV1})
	resp, _ = callBuilderMenu(t, h, `{"os":"windows","arch":"amd64"}`)
	if resp.Code != 200 {
		t.Fatalf("菜单接口失败：%+v", resp)
	}
	if hint, _ := resp.Data["capability_hint"].(string); hint != "" {
		t.Fatalf("已声明编译能力时不应有提示：%q", hint)
	}
}

// TestBuilderGenerateCapabilityHint 断言生成响应同样带软提示。
func TestBuilderGenerateCapabilityHint(t *testing.T) {
	fake := &builderFakeHTTP{
		menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()},
		genRsp: &pb.GeneratePayloadRsp{
			Ok: true, Payload: "trojan", Filename: "x.exe", ObjectKey: "key-1",
			Size: "1 KB", SizeBytes: 1024, Sha256: "sha-1",
		},
	}
	h := setupBuilderTest(t, fake)

	resp, _ := callBuilderGenerate(t, h, "admin",
		`{"payload":"trojan","os":"windows","arch":"amd64","compile_options":["nocgo"]}`)
	if resp.Code != 200 {
		t.Fatalf("生成失败：%+v", resp)
	}
	if hint, _ := resp.Data["capability_hint"].(string); hint == "" {
		t.Fatalf("未声明编译能力时生成响应应带提示：%+v", resp.Data)
	}

	setWorkerFeatures(t, h, "node-a", []string{workersdk.FeatureBuilderV1})
	resp, _ = callBuilderGenerate(t, h, "admin",
		`{"payload":"trojan","os":"windows","arch":"amd64","compile_options":["nocgo"]}`)
	if resp.Code != 200 {
		t.Fatalf("生成失败：%+v", resp)
	}
	if hint, _ := resp.Data["capability_hint"].(string); hint != "" {
		t.Fatalf("已声明编译能力时不应有提示：%q", hint)
	}
}
