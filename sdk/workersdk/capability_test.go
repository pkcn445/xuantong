package workersdk

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestBuiltinCapabilitiesValid 验证五类内置清单都能通过自身校验。
func TestBuiltinCapabilitiesValid(t *testing.T) {
	for _, kind := range []string{CapKindListener, CapKindFile, CapKindPty, CapKindNc, CapKindProxy} {
		raw := BuiltinCapabilityJSON(kind)
		if raw == "" {
			t.Fatalf("%s 的内置能力清单为空", kind)
		}
		m, err := ParseCapabilityManifest(raw)
		if err != nil {
			t.Fatalf("%s 的内置能力清单校验失败：%v", kind, err)
		}
		if m.Worker.Kind != kind {
			t.Fatalf("%s 的内置清单自述类型为 %s", kind, m.Worker.Kind)
		}
	}
}

// TestBuiltinCapabilityOperations 验证关键操作的风险档与声明存在。
func TestBuiltinCapabilityOperations(t *testing.T) {
	cases := []struct {
		kind, id, risk string
	}{
		{CapKindListener, "host.cmd", RiskNormal},
		{CapKindListener, "host.file.delete", RiskDangerous},
		{CapKindListener, "host.proc.kill", RiskDangerous},
		{CapKindListener, "host.inject", RiskDangerous},
		{CapKindListener, "host.remove", RiskDangerous},
		{CapKindListener, "host.list", RiskSafe},
		{CapKindFile, "file.meta.delete", RiskDangerous},
		{CapKindFile, "implant.artifact.delete", RiskDangerous},
		{CapKindFile, "file.sync.list", RiskSafe},
		// 依赖 file 节点能力的跨节点操作必须在 file 清单里声明，
		// 否则逐类型 ALL 判定会把工具整组隐藏。
		{CapKindFile, "host.file.upload", RiskNormal},
		{CapKindFile, "host.file.download", RiskNormal},
		// 节点生命周期与业务操作：NC / 代理 / 终端 / 插件。
		{CapKindListener, "host.exit", RiskDangerous},
		{CapKindListener, "host.terminal.open", RiskNormal},
		{CapKindListener, "plugin.load", RiskNormal},
		{CapKindListener, "proxy.forward.create", RiskNormal},
		{CapKindListener, "worker.server.get", RiskSafe},
		{CapKindListener, "worker.server.set", RiskNormal},
		{CapKindFile, "plugin.list", RiskSafe},
		{CapKindFile, "plugin.info", RiskNormal},
		{CapKindFile, "plugin.load", RiskNormal},
		{CapKindPty, "host.terminal.open", RiskNormal},
		{CapKindNc, "nc.host.list", RiskSafe},
		{CapKindNc, "nc.host.session", RiskNormal},
		{CapKindNc, "nc.host.remove", RiskDangerous},
		{CapKindProxy, "proxy.forward.list", RiskSafe},
		{CapKindProxy, "proxy.forward.create", RiskNormal},
		{CapKindProxy, "proxy.forward.remove", RiskDangerous},
	}
	for _, c := range cases {
		op := BuiltinOperation(c.kind, c.id)
		if op == nil {
			t.Fatalf("%s 的内置清单缺少操作 %s", c.kind, c.id)
		}
		if op.Risk != c.risk {
			t.Fatalf("操作 %s 的风险档为 %s，期望 %s", c.id, op.Risk, c.risk)
		}
	}
}

// TestBuiltinCapabilityParity 验证跨节点操作在各类清单中的参数声明一致。
//
// 工具目录按 RequiredKinds 逐类型检查「该类型的清单声明了操作 id」，
// 所以每个多类型工具都必须在涉及的所有类型清单里声明，且参数集合一致。
func TestBuiltinCapabilityParity(t *testing.T) {
	groups := map[string][]string{
		"host.file.upload":     {CapKindListener, CapKindFile},
		"host.file.download":   {CapKindListener, CapKindFile},
		"host.terminal.open":   {CapKindListener, CapKindPty},
		"plugin.load":          {CapKindListener, CapKindFile},
		"proxy.forward.create": {CapKindListener, CapKindProxy},
	}
	for id, kinds := range groups {
		base := BuiltinOperation(kinds[0], id)
		if base == nil {
			t.Fatalf("操作 %s 未在 %s 清单中声明", id, kinds[0])
		}
		for _, kind := range kinds[1:] {
			other := BuiltinOperation(kind, id)
			if other == nil {
				t.Fatalf("操作 %s 未在 %s 清单中声明", id, kind)
			}
			if len(base.Params.Properties) != len(other.Params.Properties) {
				t.Fatalf("操作 %s 在 %s 与 %s 清单中的参数数量不一致", id, kinds[0], kind)
			}
			for name := range base.Params.Properties {
				if _, ok := other.Params.Properties[name]; !ok {
					t.Fatalf("操作 %s 在 %s 清单中缺少参数 %s", id, kind, name)
				}
			}
			if len(base.Params.Required) != len(other.Params.Required) {
				t.Fatalf("操作 %s 在 %s 与 %s 清单中的必填参数数量不一致", id, kinds[0], kind)
			}
		}
	}
}

// TestCapabilityAllowsObjectParam 验证 object 类型的参数被接受（自由结构提示，
// 不递归校验），用于 BOF 参数这类由插件 manifest 决定形状的输入。
func TestCapabilityAllowsObjectParam(t *testing.T) {
	m := &CapabilityManifest{
		Schema: CapabilitySchema,
		Worker: CapabilityWorker{Kind: CapKindListener, Spec: "http/v1"},
		Operations: []CapabilityOperation{{
			ID: "plugin.load", Title: "加载插件", Category: "插件管理", Risk: RiskNormal,
			Params: CapabilityParamSchema{
				Type: "object",
				Properties: map[string]CapabilityParamProperty{
					"params": {Type: "object", Description: "BOF 参数对象"},
				},
			},
		}},
	}
	if err := ValidateCapabilityManifest(m); err != nil {
		t.Fatalf("object 类型参数应被接受：%v", err)
	}
}

// TestMergeCapability 验证并集合并：base 全部保留、extra 独有的追加、同 id 不覆盖。
func TestMergeCapability(t *testing.T) {
	base := &CapabilityManifest{
		Schema: CapabilitySchema,
		Worker: CapabilityWorker{Kind: CapKindFile, Spec: "file/v1"},
		Operations: []CapabilityOperation{
			{ID: "a", Title: "A"},
			{ID: "b", Title: "B"},
		},
	}
	extra := &CapabilityManifest{
		Schema: CapabilitySchema,
		Worker: CapabilityWorker{Kind: CapKindFile, Spec: "file/v1"},
		Operations: []CapabilityOperation{
			{ID: "b", Title: "B-new"},
			{ID: "c", Title: "C"},
		},
	}
	merged := MergeCapability(base, extra)
	if len(merged.Operations) != 3 {
		t.Fatalf("合并后操作数为 %d，期望 3", len(merged.Operations))
	}
	if merged.Operations[0].ID != "a" || merged.Operations[1].ID != "b" || merged.Operations[2].ID != "c" {
		t.Fatalf("合并顺序异常：%+v", merged.Operations)
	}
	if merged.Operations[1].Title != "B" {
		t.Fatalf("同 id 操作应保留 base 声明，实际 %q", merged.Operations[1].Title)
	}
	// base 不被修改。
	if len(base.Operations) != 2 {
		t.Fatalf("base 清单被就地修改：%+v", base.Operations)
	}
	if MergeCapability(nil, extra) != extra || MergeCapability(base, nil) != base {
		t.Fatal("空值合并未按原样返回")
	}
}

// TestValidateCapabilityManifestRejects 覆盖各种非法清单。
func TestValidateCapabilityManifestRejects(t *testing.T) {
	base := func() *CapabilityManifest {
		return &CapabilityManifest{
			Schema: CapabilitySchema,
			Worker: CapabilityWorker{Kind: CapKindListener, Spec: "http/v1"},
			Operations: []CapabilityOperation{{
				ID: "host.list", Title: "列出主机", Description: "只读", Category: "主机管理",
				Risk:   RiskSafe,
				Params: CapabilityParamSchema{Type: "object"},
			}},
		}
	}

	cases := []struct {
		name string
		mut  func(*CapabilityManifest)
	}{
		{"版本错误", func(m *CapabilityManifest) { m.Schema = "xt-caps/v2" }},
		{"类型未知", func(m *CapabilityManifest) { m.Worker.Kind = "unknown" }},
		{"规范标识为空", func(m *CapabilityManifest) { m.Worker.Spec = " " }},
		{"操作 id 非法", func(m *CapabilityManifest) { m.Operations[0].ID = "Host List" }},
		{"操作 id 重复", func(m *CapabilityManifest) { m.Operations = append(m.Operations, m.Operations[0]) }},
		{"标题为空", func(m *CapabilityManifest) { m.Operations[0].Title = "" }},
		{"风险档非法", func(m *CapabilityManifest) { m.Operations[0].Risk = "critical" }},
		{"参数类型非法", func(m *CapabilityManifest) {
			m.Operations[0].Params.Properties = map[string]CapabilityParamProperty{"x": {Type: "null"}}
		}},
		{"必填参数未声明", func(m *CapabilityManifest) {
			m.Operations[0].Params.Required = []string{"x"}
		}},
		{"参数 schema 非 object", func(m *CapabilityManifest) {
			m.Operations[0].Params = CapabilityParamSchema{Type: "array"}
		}},
	}
	for _, c := range cases {
		m := base()
		c.mut(m)
		if err := ValidateCapabilityManifest(m); err == nil {
			t.Fatalf("%s：期望校验失败但通过了", c.name)
		}
	}
}

// TestValidateCapabilityManifestBounds 验证操作数量与体积上限。
func TestValidateCapabilityManifestBounds(t *testing.T) {
	m := &CapabilityManifest{
		Schema: CapabilitySchema,
		Worker: CapabilityWorker{Kind: CapKindListener, Spec: "http/v1"},
	}
	for i := 0; i < maxCapabilityOperations+1; i++ {
		m.Operations = append(m.Operations, CapabilityOperation{
			ID:    "op." + strings.Repeat("a", 4) + string(rune('a'+i%26)) + string(rune('a'+i/26)),
			Title: "t", Description: "d", Category: "c", Risk: RiskSafe,
			Params: CapabilityParamSchema{Type: "object"},
		})
	}
	if err := ValidateCapabilityManifest(m); err == nil {
		t.Fatal("操作数量超限未被拒绝")
	}

	big := &CapabilityManifest{
		Schema: CapabilitySchema,
		Worker: CapabilityWorker{Kind: CapKindListener, Spec: "http/v1"},
		Operations: []CapabilityOperation{{
			ID: "host.list", Title: "t", Category: "c", Risk: RiskSafe,
			Description: strings.Repeat("描", maxCapabilityBytes/3/2),
			Params:      CapabilityParamSchema{Type: "object"},
		}},
	}
	if err := ValidateCapabilityManifest(big); err == nil {
		t.Fatal("清单体积超限未被拒绝")
	}
}

// TestParseCapabilityManifest 验证 JSON 解析与空值处理。
func TestParseCapabilityManifest(t *testing.T) {
	raw := BuiltinCapabilityJSON(CapKindListener)
	m, err := ParseCapabilityManifest(raw)
	if err != nil {
		t.Fatalf("解析内置清单失败：%v", err)
	}
	if len(m.Operations) == 0 {
		t.Fatal("解析后的操作列表为空")
	}
	if _, err := ParseCapabilityManifest(""); err == nil {
		t.Fatal("空清单未被拒绝")
	}
	if _, err := ParseCapabilityManifest("{bad json"); err == nil {
		t.Fatal("非法 JSON 未被拒绝")
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("内置清单不是合法 JSON：%v", err)
	}
}
