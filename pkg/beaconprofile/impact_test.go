package beaconprofile

import (
	"encoding/json"
	"strings"
	"testing"
)

// 校验合法后缀池。
func TestValidateSuffixPoolAccepts(t *testing.T) {
	p := Default()
	p.Shapes.Alive.Suffixes = []string{"jquery.min.js", "app-css_v2", "a/b.png"}
	p.Normalize()
	if err := p.Validate(); err != nil {
		t.Fatalf("合法后缀池应通过：%v", err)
	}
}

// 非法后缀池必须被拒绝。
func TestValidateSuffixPoolRejects(t *testing.T) {
	cases := map[string][]string{
		"非法字符":  {"jquery.min.js?"},
		"路径穿越":  {"../secret"},
		"以斜杠开头": {"/abs"},
		"以斜杠结尾": {"dir/"},
		"空串":    {""},
		"过长":    {strings.Repeat("a", MaxSuffixLength+1)},
	}
	for name, pool := range cases {
		p := Default()
		p.Shapes.Alive.Suffixes = pool
		p.Normalize()
		if err := p.Validate(); err == nil {
			t.Fatalf("%s: 非法后缀池 %v 应被拒绝", name, pool)
		}
	}
}

// 后缀池条数超限必须被拒绝。
func TestValidateSuffixPoolCountLimit(t *testing.T) {
	p := Default()
	p.Shapes.Alive.Suffixes = []string{}
	for i := 0; i <= MaxSuffixCount; i++ {
		p.Shapes.Alive.Suffixes = append(p.Shapes.Alive.Suffixes, "s")
	}
	p.Normalize()
	if err := p.Validate(); err == nil {
		t.Fatalf("后缀池超过 %d 条应被拒绝", MaxSuffixCount)
	}
}

// 心跳 query 字段名非法必须被拒绝。
func TestValidateHeartbeatQueryField(t *testing.T) {
	p := Default()
	p.Shapes.Heartbeat.QueryField = "a b"
	p.Normalize()
	if err := p.Validate(); err == nil {
		t.Fatal("含空格的 query 字段名应被拒绝")
	}
}

// 伪装字段与信封字段名冲突必须被拒绝。
func TestValidateExtraFieldsConflict(t *testing.T) {
	p := Default()
	p.Envelope.RequestDataField = "image"
	p.Transport.ExtraFields = map[string]string{"image": "x"}
	p.Normalize()
	if err := p.Validate(); err == nil {
		t.Fatal("伪装字段与信封字段同名应被拒绝")
	}
}

// 伪装字段的值不得含 CR/LF。
func TestValidateExtraFieldsCRLF(t *testing.T) {
	p := Default()
	p.Response.ExtraFields = map[string]string{"x": "a\r\nb"}
	p.Normalize()
	if err := p.Validate(); err == nil {
		t.Fatal("含 CR/LF 的伪装字段值应被拒绝")
	}
}

// 伪装字段合法时通过校验。
func TestValidateExtraFieldsAccepts(t *testing.T) {
	p := Default()
	p.Transport.ExtraFields = map[string]string{"_": "static/app.js"}
	p.Response.ExtraFields = map[string]string{"_": "ok"}
	p.Normalize()
	if err := p.Validate(); err != nil {
		t.Fatalf("合法伪装字段应通过：%v", err)
	}
}

// 分类：监听器侧字段。
func TestDiffClassifyListener(t *testing.T) {
	old := Default()
	new := Default()
	new.Response.Headers = map[string]string{"Server": "nginx"}
	new.Response.ExtraFields = map[string]string{"_": "ok"}
	new.Response.StatusError = 500
	new.Crypto.PayloadProof = PayloadProofOptional

	impact := DiffClassify(old, new)
	for _, f := range []string{"response.headers", "response.extra_fields", "response.status_error", "crypto.payload_proof"} {
		if !contains(impact[ImpactListener], f) {
			t.Fatalf("字段 %s 应归 listener，实际 %v", f, impact)
		}
	}
	if impact.HasWireBreak() {
		t.Fatalf("不应出现 wire_break：%v", impact)
	}
}

// 分类：编译期字段。
func TestDiffClassifyCompile(t *testing.T) {
	old := Default()
	new := Default()
	new.Transport.UserAgent = "curl/8"
	new.Transport.ExtraFields = map[string]string{"_": "x"}
	new.Scheduler.SleepSeconds = 30

	impact := DiffClassify(old, new)
	for _, f := range []string{"transport.user_agent", "transport.extra_fields", "scheduler"} {
		if !contains(impact[ImpactCompile], f) {
			t.Fatalf("字段 %s 应归 compile，实际 %v", f, impact)
		}
	}
}

// 分类：形状字段归 remount。
func TestDiffClassifyRemount(t *testing.T) {
	old := Default()
	new := Default()
	new.Shapes.Alive.Suffixes = []string{"a.js"}
	new.Shapes.Heartbeat.MethodGET = true

	impact := DiffClassify(old, new)
	if !contains(impact[ImpactRemount], "shapes.alive.suffixes") {
		t.Fatalf("后缀池应归 remount：%v", impact)
	}
	if !contains(impact[ImpactRemount], "shapes.heartbeat.method_get") {
		t.Fatalf("心跳 GET 开关应归 remount：%v", impact)
	}
	if impact.HasWireBreak() {
		t.Fatalf("形状变更不应出现 wire_break：%v", impact)
	}
}

// 分类：对称字段归 wire_break。
func TestDiffClassifyWireBreak(t *testing.T) {
	old := Default()
	new := Default()
	new.MountPrefix = "/assets"
	new.Transport.Method = "PUT"
	new.Encoding = "hex"
	new.Response.StatusOK = 202
	new.Envelope.MsgField = "m"
	new.Crypto.IDHeader = "X-Id"
	new.Padding.MaxBytes = 16

	impact := DiffClassify(old, new)
	want := []string{
		"mount_prefix", "transport.method", "encoding", "response.status_ok",
		"envelope.msg_field", "crypto.id_header", "padding.max_bytes",
	}
	for _, f := range want {
		if !contains(impact[ImpactWireBreak], f) {
			t.Fatalf("字段 %s 应归 wire_break，实际 %v", f, impact)
		}
	}
	if !impact.HasWireBreak() {
		t.Fatal("HasWireBreak 应为真")
	}
}

// 不可下发字段的变更不计入任何分类。
func TestDiffClassifyIgnoresLocalMaterial(t *testing.T) {
	old := Default()
	new := Default()
	new.TLS.CertFile = "/tmp/a.pem"
	new.Crypto.BeaconSalt = strings.Repeat("d", 32)

	impact := DiffClassify(old, new)
	if len(impact.Fields()) != 0 {
		t.Fatalf("本地材料变更不应产生分类：%v", impact)
	}
}

// 无变更时分类为空。
func TestDiffClassifyNoChange(t *testing.T) {
	p := Default()
	p.Normalize()
	impact := DiffClassify(p, p)
	if len(impact.Fields()) != 0 {
		t.Fatalf("无变更时分类应为空：%v", impact)
	}
}

// Impact.Fields 按稳定顺序展开。
func TestImpactFieldsOrder(t *testing.T) {
	impact := Impact{
		ImpactWireBreak: {"mount_prefix"},
		ImpactListener:  {"response.headers"},
	}
	fields := impact.Fields()
	if len(fields) != 2 || fields[0] != "response.headers" || fields[1] != "mount_prefix" {
		t.Fatalf("字段顺序不稳定：%v", fields)
	}
}

// 默认 profile 的新字段齐备。
func TestDefaultShapes(t *testing.T) {
	p := Default()
	if p.Shapes.Heartbeat.QueryField != DefaultQueryField {
		t.Fatalf("心跳 query 字段缺省值 = %q", p.Shapes.Heartbeat.QueryField)
	}
	if p.Shapes.Heartbeat.MethodGET {
		t.Fatal("心跳 GET 缺省应为关闭")
	}
	if p.Transport.ExtraFields == nil || p.Response.ExtraFields == nil {
		t.Fatal("伪装字段缺省应为非 nil 空映射")
	}
	// 默认 profile 必须自洽可编解码
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var back Profile
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Shapes.Heartbeat.QueryField != DefaultQueryField {
		t.Fatalf("往返后心跳 query 字段 = %q", back.Shapes.Heartbeat.QueryField)
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
