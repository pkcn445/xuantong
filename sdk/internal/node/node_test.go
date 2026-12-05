package node

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/sdk/workersdk"
)

// testConfig 是脚手架单测用的最小配置。
type testConfig struct {
	Base
	RoutePath string `json:"route_path,omitempty"`
}

func (c *testConfig) applyDefaults() error {
	if c.Name == "" {
		c.Name = "test-node"
	}
	return nil
}

// TestLoadCreatesConfigAndKey 断言首启生成配置与 key.txt，
// 且二次加载不回退接入密钥。
func TestLoadCreatesConfigAndKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "test_sdk.json")

	cfg := &testConfig{}
	created, err := Load(path, cfg, cfg.applyDefaults)
	if err != nil {
		t.Fatalf("首次加载失败：%v", err)
	}
	if !created {
		t.Fatal("首次加载应报告配置为新建")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("配置文件未生成：%v", err)
	}

	accessKey, keyCreated, err := EnsureAccessKey(path, cfg.Keys.AccessKey)
	if err != nil {
		t.Fatalf("确保接入密钥失败：%v", err)
	}
	if !keyCreated {
		t.Fatal("首次应生成接入密钥")
	}
	if len(accessKey) != workersdk.AccessKeyLen {
		t.Fatalf("接入密钥长度不对：%d", len(accessKey))
	}
	// key.txt 与配置同目录。
	keyFile := filepath.Join(dir, "sub", workersdk.KeyFile)
	if _, err := os.Stat(keyFile); err != nil {
		t.Fatalf("key.txt 未生成在配置同目录：%v", err)
	}

	// 二次加载：配置已存在，密钥保持不变。
	cfg2 := &testConfig{}
	created2, err := Load(path, cfg2, cfg2.applyDefaults)
	if err != nil {
		t.Fatalf("二次加载失败：%v", err)
	}
	if created2 {
		t.Fatal("二次加载不应报告配置为新建")
	}
	key2, _, err := EnsureAccessKey(path, cfg2.Keys.AccessKey)
	if err != nil {
		t.Fatalf("二次确保密钥失败：%v", err)
	}
	if key2 != accessKey {
		t.Fatalf("接入密钥在重启后变了：%q → %q", accessKey, key2)
	}
}

// TestAccessKeyFileIsSourceOfTruth 断言配置与 key.txt 不一致时以文件为准。
func TestAccessKeyFileIsSourceOfTruth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test_sdk.json")

	cfg := &testConfig{}
	if _, err := Load(path, cfg, cfg.applyDefaults); err != nil {
		t.Fatalf("加载失败：%v", err)
	}
	keyFile := filepath.Join(dir, workersdk.KeyFile)
	if err := os.WriteFile(keyFile, []byte("filepriority1234\n"), 0600); err != nil {
		t.Fatalf("写入 key.txt 失败：%v", err)
	}

	got, _, err := EnsureAccessKey(path, "configvalu1234567")
	if err != nil {
		t.Fatalf("确保密钥失败：%v", err)
	}
	if got != "filepriority1234" {
		t.Fatalf("应以 key.txt 为准，实际：%q", got)
	}
}

// TestBannerContainsKeyAndHint 断言启动横幅含接入密钥与添加节点指引。
func TestBannerContainsKeyAndHint(t *testing.T) {
	out := captureLog(t, func() {
		Banner{
			Kind:      "pty",
			Name:      "test-node",
			RPCListen: ":7930",
			AccessKey: "0123456789abcdef",
			Extra:     []string{"操作员终端端点：ws://1.2.3.4:27004/pty/abc"},
		}.Print()
	})

	if !strings.Contains(out, "0123456789abcdef") {
		t.Fatalf("横幅缺接入密钥：%s", out)
	}
	if !strings.Contains(out, "7930") {
		t.Fatalf("横幅缺 gRPC 端口：%s", out)
	}
	if !strings.Contains(out, "节点管理") {
		t.Fatalf("横幅缺添加节点指引：%s", out)
	}
	if !strings.Contains(out, "操作员终端端点") {
		t.Fatalf("横幅缺类型专属信息：%s", out)
	}
}

// TestPort 断言端口提取对各种监听地址都成立。
func TestPort(t *testing.T) {
	cases := map[string]string{
		":7930":           "7930",
		"0.0.0.0:7910":    "7910",
		"127.0.0.1:27005": "27005",
		"not-an-address":  "not-an-address",
	}
	for in, want := range cases {
		if got := Port(in); got != want {
			t.Errorf("Port(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// TestCheckFeatures 断言特征声明与实现的一致性校验。
func TestCheckFeatures(t *testing.T) {
	bindings := []FeatureBinding{
		{Feature: "dp_key_v1", Capability: "数据面会话密钥", Implemented: true},
		{Feature: "builder_v1", Capability: "载荷生成", Implemented: false},
	}

	if err := CheckFeatures([]string{"dp_key_v1", "builder_v1"}, bindings); err == nil {
		t.Fatal("声明了未实现的能力应报错")
	}
	if err := CheckFeatures([]string{"dp_key_v1"}, bindings); err != nil {
		t.Fatalf("一致声明不应报错：%v", err)
	}
	if err := CheckFeatures(nil, bindings); err == nil {
		t.Fatal("实现了却没声明特征应报错")
	}
}

// TestCapabilityCollisionRejected 断言追加项与内置清单同 id 时报错。
func TestCapabilityCollisionRejected(t *testing.T) {
	base := workersdk.BuiltinCapability(workersdk.CapKindPty)
	if base == nil || len(base.Operations) == 0 {
		t.Fatal("内置能力清单为空")
	}
	clash := base.Operations[0].ID

	extra := &workersdk.CapabilityManifest{
		Schema: workersdk.CapabilitySchema,
		Worker: workersdk.CapabilityWorker{Kind: workersdk.CapKindPty, Spec: "pty/v1"},
		Operations: []workersdk.CapabilityOperation{{
			ID: clash, Title: "冲突项", Description: "与内置同 id", Category: "c", Risk: workersdk.RiskSafe,
		}},
	}
	if _, err := CapabilityJSON(base, extra, nil); err == nil {
		t.Fatal("与内置清单同 id 的追加项应报错")
	}

	// 换成不冲突的 id 应通过。
	extra.Operations[0].ID = "custom.operation"
	if _, err := CapabilityJSON(base, extra, nil); err != nil {
		t.Fatalf("不冲突的追加项应通过：%v", err)
	}
}

// TestCapabilityJSONFiltersUnimplementedGate 断言未实现的可选能力对应的
// 内置操作被裁掉——清单必须来自实际实现的方法集。
func TestCapabilityJSONFiltersUnimplementedGate(t *testing.T) {
	base := workersdk.BuiltinCapability(workersdk.CapKindFile)
	gates := []CapabilityGate{
		{
			Capability:  "临时上传凭证",
			Implemented: false,
			Ops:         []string{"file.curlkey.create", "file.curlkey.list", "file.curlkey.revoke"},
		},
	}
	raw, err := CapabilityJSON(base, nil, gates)
	if err != nil {
		t.Fatalf("组装能力清单失败：%v", err)
	}
	man, err := workersdk.ParseCapabilityManifest(raw)
	if err != nil {
		t.Fatalf("清单不合法：%v", err)
	}
	ids := make(map[string]bool, len(man.Operations))
	for _, op := range man.Operations {
		ids[op.ID] = true
	}
	for _, id := range gates[0].Ops {
		if ids[id] {
			t.Errorf("未实现的可选能力操作 %s 不应出现在自述清单里", id)
		}
	}
	if !ids["file.sync.list"] {
		t.Error("与可选能力无关的内置操作应保留")
	}
	// 内置清单本身不被就地修改。
	if workersdk.BuiltinOperation(workersdk.CapKindFile, "file.curlkey.create") == nil {
		t.Error("裁剪不应修改共享的内置清单")
	}

	// 实现之后同样的操作应保留。
	gates[0].Implemented = true
	raw, err = CapabilityJSON(base, nil, gates)
	if err != nil {
		t.Fatalf("组装能力清单失败：%v", err)
	}
	man, err = workersdk.ParseCapabilityManifest(raw)
	if err != nil {
		t.Fatalf("清单不合法：%v", err)
	}
	ids = make(map[string]bool, len(man.Operations))
	for _, op := range man.Operations {
		ids[op.ID] = true
	}
	if !ids["file.curlkey.create"] {
		t.Error("实现可选能力后对应操作应保留")
	}
}

// TestCapabilityJSONRejectsUnimplementedExtra 断言显式追加未实现能力的操作
// 会在启动期报错，而不是被静默上报。
func TestCapabilityJSONRejectsUnimplementedExtra(t *testing.T) {
	base := workersdk.BuiltinCapability(workersdk.CapKindFile)
	extra := &workersdk.CapabilityManifest{
		Schema: workersdk.CapabilitySchema,
		Worker: workersdk.CapabilityWorker{Kind: workersdk.CapKindFile, Spec: "file/v1"},
		Operations: []workersdk.CapabilityOperation{{
			ID: "file.curlkey.create", Title: "申请临时上传凭证", Category: "文件管理", Risk: workersdk.RiskNormal,
		}},
	}
	gates := []CapabilityGate{{
		Capability: "临时上传凭证", Implemented: false,
		Ops: []string{"file.curlkey.create"},
	}}
	if _, err := CapabilityJSON(base, extra, gates); err == nil {
		t.Fatal("追加未实现能力的操作应报错")
	}
}

// TestCapabilityJSONOwnFiltersBase 断言整体采用语义下，基础清单同样按实现裁剪；
// 使用者显式提供的清单声明了未实现能力时拒绝启动。
func TestCapabilityJSONOwnFiltersBase(t *testing.T) {
	base := workersdk.BuiltinCapability(workersdk.CapKindListener)
	gates := []CapabilityGate{{
		Capability: "载荷生成", Implemented: false,
		Ops: []string{"implant.menu", "implant.generate"},
	}}
	raw, err := CapabilityJSONOwn(base, nil, workersdk.CapKindListener, "tcp/v1", gates)
	if err != nil {
		t.Fatalf("组装能力清单失败：%v", err)
	}
	man, err := workersdk.ParseCapabilityManifest(raw)
	if err != nil {
		t.Fatalf("清单不合法：%v", err)
	}
	for _, op := range man.Operations {
		if op.ID == "implant.menu" || op.ID == "implant.generate" {
			t.Errorf("未实现 Builder 时不应声明 %s", op.ID)
		}
	}

	// 使用者自己给的完整清单里声明了未实现能力 → 启动失败。
	own := &workersdk.CapabilityManifest{
		Schema: workersdk.CapabilitySchema,
		Worker: workersdk.CapabilityWorker{Kind: workersdk.CapKindListener, Spec: "tcp/v1"},
		Operations: []workersdk.CapabilityOperation{{
			ID: "implant.generate", Title: "生成载荷", Category: "后门生成器", Risk: workersdk.RiskNormal,
		}},
	}
	if _, err := CapabilityJSONOwn(base, own, workersdk.CapKindListener, "tcp/v1", gates); err == nil {
		t.Fatal("整体清单声明未实现能力时应报错")
	}
}

// captureLog 捕获 fn 打印的日志。
//
// 标准 logger 在初始化时固定了输出目标，改 os.Stderr 不起作用——必须用
// log.SetOutput 换掉它的输出。
func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(orig)

	fn()
	return buf.String()
}
