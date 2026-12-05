package api

import (
	"encoding/json"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

// seedWorkerNode 在台账里插入一个节点（带自述能力清单）。
func seedWorkerNode(t *testing.T, kind, name, capabilityJSON string) {
	t.Helper()
	w := model.NewWorker(kind, name, "127.0.0.1:0", "", "", "test", kind+"/v1", capabilityJSON)
	if err := model.DB.Create(w).Error; err != nil {
		t.Fatalf("写入节点 %s/%s 失败：%v", kind, name, err)
	}
}

// capabilityJSONWith 生成只声明指定操作 id 的清单 JSON。
func capabilityJSONWith(t *testing.T, kind, spec string, opIDs ...string) string {
	t.Helper()
	m := &workersdk.CapabilityManifest{
		Schema: workersdk.CapabilitySchema,
		Worker: workersdk.CapabilityWorker{Kind: kind, Spec: spec},
	}
	for _, id := range opIDs {
		m.Operations = append(m.Operations, workersdk.CapabilityOperation{
			ID: id, Title: id, Description: id, Category: "测试", Risk: workersdk.RiskNormal,
			Params: workersdk.CapabilityParamSchema{Type: "object"},
		})
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("序列化清单失败：%v", err)
	}
	return string(raw)
}

// TestHasCapableMcpNodeAllSemantics 验证节点依赖判定为逐类型 ALL：
// 缺任一类型即整组隐藏；同类型节点的自述清单缺项时按有效清单（自述优先，
// 未自述时回落内置缺省）判定。
func TestHasCapableMcpNodeAllSemantics(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 同一个依赖 http+file 两类节点的操作，按台账里实际存在的节点组合判定。
	cases := []struct {
		name  string
		seed  []string
		kinds []string
		want  bool
	}{
		{"HTTP-only 缺 file 类型", []string{registry.KindListener}, []string{registry.KindListener, registry.KindFile}, false},
		{"file-only 缺 http 类型", []string{registry.KindFile}, []string{registry.KindListener, registry.KindFile}, false},
		{"双节点齐备", []string{registry.KindListener, registry.KindFile}, []string{registry.KindListener, registry.KindFile}, true},
		{"无节点依赖", nil, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sub := setupAPITest(t)
			for _, kind := range c.seed {
				seedWorkerNode(t, kind, kind+"-1", capabilityJSONWith(t, kind, kind+"/v1", "host.file.upload"))
			}
			op := &mcp.Op{ID: "host.file.upload", RequiredKinds: c.kinds}
			if got := sub.HasCapableMcpNode(op); got != c.want {
				t.Fatalf("可见性为 %v，期望 %v", got, c.want)
			}
		})
	}
}

// TestHasCapableMcpNodeStaleSelfReport 验证节点自述清单缺项时按自述为准：
// 自述缺 host.file.upload 的节点不提供该操作（不与内置缺省取并集）；
// 规范标识不同的自定义节点同样按自述为准，未声明即不支持。
func TestHasCapableMcpNodeStaleSelfReport(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("自述缺项即不支持", func(t *testing.T) {
		h := setupAPITest(t)
		// 监听器节点自述正常；file 节点自述合法但缺 host.file.upload。
		seedWorkerNode(t, registry.KindListener, "http-1", capabilityJSONWith(t, registry.KindListener, "http/v1", "host.file.upload"))
		seedWorkerNode(t, registry.KindFile, "file-1", capabilityJSONWith(t, registry.KindFile, "file/v1", "file.sync.list"))

		op := &mcp.Op{ID: "host.file.upload", RequiredKinds: []string{registry.KindListener, registry.KindFile}}
		if h.HasCapableMcpNode(op) {
			t.Fatal("自述缺项的节点不应提供该操作")
		}
	})

	t.Run("自定义节点按自述为准", func(t *testing.T) {
		h := setupAPITest(t)
		seedWorkerNode(t, registry.KindListener, "http-1", capabilityJSONWith(t, registry.KindListener, "http/v1", "host.file.upload"))
		seedWorkerNode(t, registry.KindFile, "file-1", capabilityJSONWith(t, registry.KindFile, "file/v9", "file.sync.list"))

		op := &mcp.Op{ID: "host.file.upload", RequiredKinds: []string{registry.KindListener, registry.KindFile}}
		if h.HasCapableMcpNode(op) {
			t.Fatal("规范标识不同的自定义节点未声明该操作时应隐藏工具")
		}
	})

	t.Run("自述非法回落内置缺省", func(t *testing.T) {
		h := setupAPITest(t)
		seedWorkerNode(t, registry.KindListener, "http-1", capabilityJSONWith(t, registry.KindListener, "http/v1", "host.file.upload"))
		seedWorkerNode(t, registry.KindFile, "file-1", "{不是合法清单")

		op := &mcp.Op{ID: "host.file.upload", RequiredKinds: []string{registry.KindListener, registry.KindFile}}
		if !h.HasCapableMcpNode(op) {
			t.Fatal("自述非法的节点应回落到内置缺省清单")
		}
	})
}

// TestEffectiveCapabilityRules 验证有效能力清单的合并规则。
func TestEffectiveCapabilityRules(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)

	// 自述为空 → 内置缺省。
	seedWorkerNode(t, registry.KindFile, "file-empty", "")
	man := h.Registry.EffectiveCapability(registry.KindFile, "file-empty")
	if man == nil || man.Worker.Kind != registry.KindFile {
		t.Fatalf("空自述应回落内置缺省：%+v", man)
	}
	if workersdk.BuiltinOperation(registry.KindFile, "host.file.upload") == nil {
		t.Fatal("file 内置缺省清单缺少 host.file.upload")
	}

	// 自述为准：自述独有的操作保留，自述未声明的内置操作不补入。
	//
	// 监听器节点可由第三方实现且协议各异，并集会把节点实际不支持的操作
	// （尤其是注入、进程克隆这类危险操作）补回声明里。
	seedWorkerNode(t, registry.KindFile, "file-own",
		capabilityJSONWith(t, registry.KindFile, "file/v1", "custom.op"))
	man = h.Registry.EffectiveCapability(registry.KindFile, "file-own")
	if man == nil {
		t.Fatal("有效清单为空")
	}
	ids := map[string]bool{}
	for i := range man.Operations {
		ids[man.Operations[i].ID] = true
	}
	if !ids["custom.op"] {
		t.Fatal("自述独有的操作应保留")
	}
	if ids["file.sync.list"] {
		t.Fatal("自述未声明的内置操作不应补入")
	}

	// 不同 spec → 同样以自述为准。
	seedWorkerNode(t, registry.KindFile, "file-custom",
		capabilityJSONWith(t, registry.KindFile, "file/v9", "custom.op"))
	man = h.Registry.EffectiveCapability(registry.KindFile, "file-custom")
	ids = map[string]bool{}
	for i := range man.Operations {
		ids[man.Operations[i].ID] = true
	}
	if !ids["custom.op"] || ids["file.sync.list"] {
		t.Fatalf("不同 spec 时应只取自述：%+v", ids)
	}
}
