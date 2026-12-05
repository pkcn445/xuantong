package api

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// implantFakeHTTP 是实现生成菜单与载荷生成的假监听器节点。
type implantFakeHTTP struct {
	pb.UnimplementedListenerWorkerServiceServer

	st *pb.WorkerStatus

	mu        sync.Mutex
	generated []*pb.GeneratePayloadReq
	// genErr 非空时生成失败。
	genErr string
}

func (f *implantFakeHTTP) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

func (f *implantFakeHTTP) GetBuilderMenu(context.Context, *pb.BuilderMenuReq) (*pb.BuilderMenuRsp, error) {
	return &pb.BuilderMenuRsp{Ok: true, Message: "ok", Menu: testBuilderMenu()}, nil
}

func (f *implantFakeHTTP) GeneratePayload(_ context.Context, req *pb.GeneratePayloadReq) (*pb.GeneratePayloadRsp, error) {
	f.mu.Lock()
	f.generated = append(f.generated, req)
	errMsg := f.genErr
	f.mu.Unlock()
	if errMsg != "" {
		return &pb.GeneratePayloadRsp{Ok: false, Message: errMsg}, nil
	}
	return &pb.GeneratePayloadRsp{
		Ok: true, Message: "生成成功", Payload: req.Payload,
		Filename: "beacon_windows_amd64.exe", ObjectKey: "trojan/obj-0001",
		Size: "1.2 MB", SizeBytes: 1258291, Sha256: "abc123",
	}, nil
}

// testBuilderMenu 造一份标准五段式菜单：含可用项、禁用项与敏感载荷标记。
func testBuilderMenu() *pb.BuilderMenu {
	return &pb.BuilderMenu{
		MenuVersion: "builder-menu/v1", Os: "windows", Arch: "amd64", Available: true,
		TargetOs: &pb.BuilderSection{
			Help: "目标系统", Enabled: true,
			Options: []*pb.BuilderOption{
				{Value: "windows", Label: "Windows", Help: "Windows 目标", Enabled: true, DefaultSelected: true},
				{Value: "linux", Label: "Linux", Help: "Linux 目标", Enabled: true},
			},
		},
		TargetArch: &pb.BuilderSection{
			Help: "系统架构", Enabled: true,
			Options: []*pb.BuilderOption{
				{Value: "amd64", Label: "AMD64", Help: "64 位", Enabled: true, DefaultSelected: true},
				{Value: "386", Label: "386", Help: "32 位", Enabled: true},
			},
		},
		CompileOptions: &pb.BuilderSection{
			Help: "编译选项", Enabled: true,
			Options: []*pb.BuilderOption{
				{Value: "go", Label: "Go", Help: "标准编译", Enabled: true, DefaultSelected: true},
				{Value: "garble", Label: "混淆", Help: "符号混淆", Enabled: false, DisabledReason: "未安装 garble"},
			},
		},
		PayloadGeneration: &pb.BuilderSection{
			Help: "载荷生成", Enabled: true,
			Options: []*pb.BuilderOption{
				{Value: "trojan", Label: "后门", Help: "常规后门", Enabled: true},
				{Value: "windows_shellcode", Label: "Windows Shellcode", Help: "敏感载荷", Enabled: true, AdminOnly: true},
				{Value: "stager", Label: "Stager", Help: "分阶段加载", Enabled: false, DisabledReason: "需要先生成 Windows Shellcode"},
			},
		},
		SpecialParams: &pb.BuilderSection{
			Help: "特殊参数", Enabled: true, Placeholder: "编译期特殊参数", MaxLength: 64,
		},
	}
}

// startImplantFakeServer 启动只注册 implantFakeHTTP 的明文 gRPC 服务。
func startImplantFakeServer(t *testing.T, fake *implantFakeHTTP) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// setupImplantEnv 装好 master handler，并放入一个监听器节点与一个文件节点。
func setupImplantEnv(t *testing.T, httpFake *implantFakeHTTP, fileFake *fileOpFake) *Handler {
	t.Helper()
	h := setupAPITest(t)
	addr := startImplantFakeServer(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		"{}", "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听节点失败：%v", err)
	}
	faddr := startFileOpServer(t, fileFake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", faddr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002"}`, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h
}

// menuSectionOf 从 implant.menu 的响应里取出指定段。
func menuSectionOf(t *testing.T, res map[string]interface{}, section string) map[string]interface{} {
	t.Helper()
	data, ok := res["data"].(json.RawMessage)
	if !ok {
		t.Fatalf("响应缺少 data：%+v", res)
	}
	var payload struct {
		Menu map[string]interface{} `json:"menu"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("解析菜单失败：%v", err)
	}
	sec, _ := payload.Menu[section].(map[string]interface{})
	if sec == nil {
		t.Fatalf("菜单缺少段 %s：%+v", section, payload.Menu)
	}
	return sec
}

// TestMcpImplantMenuDrivesGenerate 断言菜单键可直接用于生成：
// 从 implant.menu 取得的载荷键与编译选项键，原样喂给 implant.generate 即被接受。
func TestMcpImplantMenuDrivesGenerate(t *testing.T) {
	httpFake := &implantFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	fileFake := &fileOpFake{objectKey: "obj-x"}
	h := setupImplantEnv(t, httpFake, fileFake)
	srv := mcp.NewServer(mcp.Config{})
	if err := h.RegisterMcpTools(srv); err != nil {
		t.Fatalf("注册 MCP 工具失败：%v", err)
	}
	cat := srv.Catalog
	caller := mcpCallerPerms()

	// 取菜单。
	menuOp, ok := cat.Get("implant.menu")
	if !ok {
		t.Fatal("implant.menu 未注册")
	}
	menuRes, err := menuOp.Executor(context.Background(), caller, mcp.Args{})
	if err != nil {
		t.Fatalf("取菜单失败：%v", err)
	}

	// 五段齐全。
	for _, section := range []string{"target_os", "target_arch", "compile_options", "payload_generation", "special_params"} {
		menuSectionOf(t, menuRes, section)
	}

	// 取载荷段里第一个可用项的键。
	payloadSection := menuSectionOf(t, menuRes, "payload_generation")
	options, _ := payloadSection["options"].([]interface{})
	if len(options) == 0 {
		t.Fatalf("载荷段没有选项：%+v", payloadSection)
	}
	first, _ := options[0].(map[string]interface{})
	payloadKey, _ := first["value"].(string)
	if payloadKey != "trojan" {
		t.Fatalf("首个载荷键 = %q，期望 trojan", payloadKey)
	}
	// 禁用项带禁用原因。
	for _, item := range options {
		opt, _ := item.(map[string]interface{})
		if opt["value"] == "stager" {
			if enabled, _ := opt["enabled"].(bool); enabled {
				t.Fatal("stager 应为禁用")
			}
			if reason, _ := opt["disabled_reason"].(string); reason == "" {
				t.Fatal("禁用项缺少禁用原因")
			}
		}
	}

	// 编译选项段取一个可用键。
	compileSection := menuSectionOf(t, menuRes, "compile_options")
	compileOptions, _ := compileSection["options"].([]interface{})
	compileKey := ""
	for _, item := range compileOptions {
		opt, _ := item.(map[string]interface{})
		if enabled, _ := opt["enabled"].(bool); enabled {
			compileKey, _ = opt["value"].(string)
			break
		}
	}
	if compileKey == "" {
		t.Fatalf("编译选项段没有可用项：%+v", compileSection)
	}

	// 用菜单键生成。
	genOp, ok := cat.Get("implant.generate")
	if !ok {
		t.Fatal("implant.generate 未注册")
	}
	genRes, err := genOp.Executor(context.Background(), caller, mcp.Args{
		"listener": "node-a", "file_node": "file-a",
		"os": "windows", "arch": "amd64",
		"payload": payloadKey, "compile": compileKey,
	})
	if err != nil {
		t.Fatalf("按菜单键生成失败：%v", err)
	}

	httpFake.mu.Lock()
	generated := append([]*pb.GeneratePayloadReq(nil), httpFake.generated...)
	httpFake.mu.Unlock()
	if len(generated) != 1 {
		t.Fatalf("生成请求数 = %d，期望 1", len(generated))
	}
	if generated[0].Payload != payloadKey {
		t.Fatalf("下发的载荷键 = %q，期望 %q", generated[0].Payload, payloadKey)
	}
	if len(generated[0].CompileOptions) != 1 || generated[0].CompileOptions[0] != compileKey {
		t.Fatalf("下发的编译选项 = %v，期望 [%s]", generated[0].CompileOptions, compileKey)
	}
	if generated[0].Os != "windows" || generated[0].Arch != "amd64" {
		t.Fatalf("下发的目标 = %s/%s，期望 windows/amd64", generated[0].Os, generated[0].Arch)
	}
	// 生成响应带产物定位信息。
	data, _ := genRes["data"].(json.RawMessage)
	if len(data) == 0 {
		t.Fatalf("生成响应缺少 data：%+v", genRes)
	}
	if !strings.Contains(string(data), "trojan/obj-0001") {
		t.Fatalf("生成响应未回带产物对象 key：%s", string(data))
	}
}

// TestMcpImplantGenerateRejectsMenuMiss 断言菜单里没有的载荷键被拒绝
// （生成前服务端重新拉菜单校验，前端提交的 enabled 状态不可信）。
func TestMcpImplantGenerateRejectsMenuMiss(t *testing.T) {
	httpFake := &implantFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	fileFake := &fileOpFake{objectKey: "obj-x"}
	h := setupImplantEnv(t, httpFake, fileFake)
	srv := mcp.NewServer(mcp.Config{})
	if err := h.RegisterMcpTools(srv); err != nil {
		t.Fatalf("注册 MCP 工具失败：%v", err)
	}
	op, ok := srv.Catalog.Get("implant.generate")
	if !ok {
		t.Fatal("implant.generate 未注册")
	}

	// 菜单里没有的载荷键。
	_, err := op.Executor(context.Background(), mcpCallerPerms(), mcp.Args{
		"listener": "node-a", "file_node": "file-a",
		"os": "windows", "arch": "amd64", "payload": "not-in-menu",
	})
	if err == nil || !strings.Contains(err.Error(), "不支持的载荷类型") {
		t.Fatalf("未知载荷键应被拒绝，实际 err=%v", err)
	}

	// 菜单里存在但被禁用的载荷键。
	_, err = op.Executor(context.Background(), mcpCallerPerms(), mcp.Args{
		"listener": "node-a", "file_node": "file-a",
		"os": "windows", "arch": "amd64", "payload": "stager",
	})
	if err == nil || !strings.Contains(err.Error(), "载荷不可用") {
		t.Fatalf("禁用载荷键应被拒绝，实际 err=%v", err)
	}

	httpFake.mu.Lock()
	generated := len(httpFake.generated)
	httpFake.mu.Unlock()
	if generated != 0 {
		t.Fatalf("被拒的生成不应下发到节点，实际 %d 次", generated)
	}
}

// TestMcpImplantArtifactListGivesBothIdentifiers 断言产物列表同时给出
// 删除用的记录 id 与下载用的对象 key，两个标识不混用。
func TestMcpImplantArtifactListGivesBothIdentifiers(t *testing.T) {
	httpFake := &implantFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	fileFake := &fileOpFake{
		objectKey: "obj-x",
		trojans: []*pb.FileMetaMsg{
			{Id: "rec-1", Key: "trojan/obj-0001", Filename: "beacon_windows_amd64.exe",
				SizeText: "1.2 MB", Extra: "admin|windows|salt123", Time: 1700000000},
			{Id: "rec-2", Key: "trojan/obj-0002", Filename: "windows后门源码.tar",
				SizeText: "3.0 MB", Extra: "admin|windows|salt456", Time: 1700000001},
		},
	}
	h := setupImplantEnv(t, httpFake, fileFake)
	srv := mcp.NewServer(mcp.Config{})
	if err := h.RegisterMcpTools(srv); err != nil {
		t.Fatalf("注册 MCP 工具失败：%v", err)
	}
	op, ok := srv.Catalog.Get("implant.artifact.list")
	if !ok {
		t.Fatal("implant.artifact.list 未注册")
	}

	res, err := op.Executor(context.Background(), mcpCallerPerms(), mcp.Args{})
	if err != nil {
		t.Fatalf("产物列表失败：%v", err)
	}
	data, _ := res["data"].(json.RawMessage)
	var list []struct {
		ID        string `json:"id"`
		ObjectKey string `json:"object_key"`
		Filename  string `json:"filename"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("解析产物列表失败：%v（%s）", err, string(data))
	}
	if len(list) != 2 {
		t.Fatalf("产物条数 = %d，期望 2", len(list))
	}
	if list[0].ID != "rec-1" || list[0].ObjectKey != "trojan/obj-0001" {
		t.Fatalf("标识不正确：%+v", list[0])
	}
	if list[0].ID == list[0].ObjectKey {
		t.Fatal("记录 id 与对象 key 不得相同")
	}
}

// TestMcpImplantArtifactDeleteUsesRecordID 断言删除按记录 id 走，
// 受保护的源码包被文件节点拒绝。
func TestMcpImplantArtifactDeleteUsesRecordID(t *testing.T) {
	httpFake := &implantFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	fileFake := &fileOpFake{
		objectKey: "obj-x",
		trojans: []*pb.FileMetaMsg{
			{Id: "rec-1", Key: "trojan/obj-0001", Filename: "beacon_windows_amd64.exe"},
			{Id: "rec-2", Key: "trojan/obj-0002", Filename: "windows后门源码.tar"},
		},
	}
	h := setupImplantEnv(t, httpFake, fileFake)
	srv := mcp.NewServer(mcp.Config{})
	if err := h.RegisterMcpTools(srv); err != nil {
		t.Fatalf("注册 MCP 工具失败：%v", err)
	}
	op, ok := srv.Catalog.Get("implant.artifact.delete")
	if !ok {
		t.Fatal("implant.artifact.delete 未注册")
	}

	// 普通产物可删。
	if _, err := op.Executor(context.Background(), mcpCallerPerms(), mcp.Args{
		"file_node": "file-a", "id": "rec-1",
	}); err != nil {
		t.Fatalf("删除普通产物应成功：%v", err)
	}

	// 受保护的源码包拒绝删除。
	_, err := op.Executor(context.Background(), mcpCallerPerms(), mcp.Args{
		"file_node": "file-a", "id": "rec-2",
	})
	if err == nil || !strings.Contains(err.Error(), "不允许删除") {
		t.Fatalf("受保护源码包应拒绝删除，实际 err=%v", err)
	}

	fileFake.mu.Lock()
	deleted := append([]*pb.DeleteFileMetaReq(nil), fileFake.metaDeleted...)
	fileFake.mu.Unlock()
	if len(deleted) != 2 {
		t.Fatalf("删除请求数 = %d，期望 2", len(deleted))
	}
	for _, req := range deleted {
		if req.Kind != pb.FileMetaKind_FILE_META_TROJAN {
			t.Fatalf("删除的元数据类型 = %v，期望 TROJAN", req.Kind)
		}
		if req.Id != "rec-1" && req.Id != "rec-2" {
			t.Fatalf("删除按记录 id 寻址，收到 %q", req.Id)
		}
	}
}

// TestMcpImplantArtifactGrantUsesObjectKey 断言下载凭证按对象 key 申请，
// 与删除用的记录 id 不混用。
func TestMcpImplantArtifactGrantUsesObjectKey(t *testing.T) {
	httpFake := &implantFakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	fileFake := &fileOpFake{objectKey: "obj-x"}
	h := setupImplantEnv(t, httpFake, fileFake)
	srv := mcp.NewServer(mcp.Config{})
	if err := h.RegisterMcpTools(srv); err != nil {
		t.Fatalf("注册 MCP 工具失败：%v", err)
	}
	op, ok := srv.Catalog.Get("file.object.grant")
	if !ok {
		t.Fatal("file.object.grant 未注册")
	}

	if _, err := op.Executor(context.Background(), mcpCallerPerms(), mcp.Args{
		"bucket": "trojan", "direction": "pull", "object_key": "trojan/obj-0001",
	}); err != nil {
		t.Fatalf("产物下载凭证应签发成功：%v", err)
	}

	fileFake.mu.Lock()
	defer fileFake.mu.Unlock()
	if len(fileFake.grants) != 1 {
		t.Fatalf("授权请求数 = %d，期望 1", len(fileFake.grants))
	}
	req := fileFake.grants[0]
	if req.Bucket != bucketTrojan {
		t.Fatalf("授权分区 = %q，期望 %q", req.Bucket, bucketTrojan)
	}
	if req.ObjectKey != "trojan/obj-0001" {
		t.Fatalf("授权对象 = %q，期望 trojan/obj-0001", req.ObjectKey)
	}
	if req.Direction != pb.TransferDirection_TRANSFER_PULL {
		t.Fatalf("授权方向 = %v，期望 PULL", req.Direction)
	}
}
