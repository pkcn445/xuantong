package rpcserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/internal/fileworker/transfer"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	"xuantong/pkg/perm"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// TestGetStatusReturnsFileMeta 断言 GetStatus 返回添加节点所需的公开端点信息。
func TestGetStatusReturnsFileMeta(t *testing.T) {
	st, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地存储失败：%v", err)
	}
	routes := []string{"/c2/a", "/c2/b", "/c2/c", "/c2/d", "/c2/e", "/c2/f", "/c2/g"}
	s := New(st)
	s.Name = "file-a"
	s.Version = "2.0.0"
	s.Started = time.Now()
	s.APIAddr = "10.0.0.5:27002"
	s.PublicAddr = "1.2.3.4:27003"
	s.PublicAddrAPI = "1.2.3.4:27002"
	s.Routes = routes

	status, err := s.GetStatus(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("GetStatus 返回错误：%v", err)
	}
	if status.Kind != "file" || status.Spec != Spec {
		t.Fatalf("身份信息不符：kind=%q spec=%q", status.Kind, status.Spec)
	}
	meta := workersdk.ParseFileMeta(status.MetaJson)
	if meta.APIAddr != "10.0.0.5:27002" ||
		meta.PublicAddrAPI != "1.2.3.4:27002" ||
		meta.PublicAddrBeacon != "1.2.3.4:27003" {
		t.Fatalf("公开地址不符：%+v", meta)
	}
	if len(meta.Routes) != len(routes) {
		t.Fatalf("routes 条数不符：%d != %d", len(meta.Routes), len(routes))
	}
	var detail struct {
		Buckets []map[string]any `json:"buckets"`
		System  map[string]any   `json:"system"`
	}
	if err := json.Unmarshal([]byte(status.DetailJson), &detail); err != nil {
		t.Fatalf("detail_json 解析失败：%v（%q）", err, status.DetailJson)
	}
	if detail.Buckets == nil {
		t.Fatalf("detail_json 缺少 buckets 数组：%q", status.DetailJson)
	}
	if detail.System == nil {
		t.Fatalf("detail_json 缺少 system：%q", status.DetailJson)
	}
	// 分区用量统计必须覆盖新增的存储文件分区
	var sawFile bool
	for _, b := range detail.Buckets {
		if b["bucket"] == "file" {
			sawFile = true
		}
	}
	if !sawFile {
		t.Fatalf("detail_json 的 buckets 缺少 file 分区：%q", status.DetailJson)
	}
}

// newTestServer 起一个带本地存储与授权表的文件节点服务端。
func newTestServer(t *testing.T) (*Server, storage.Driver) {
	t.Helper()
	st, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地存储失败：%v", err)
	}
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "fileworker.db"))
	if err := model.AutoMigrate(model.DB, model.ResourceModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	s := New(st)
	s.Transfers = transfer.NewManager(time.Minute)
	s.PublicAddr = "1.2.3.4:27003"
	s.PublicAddrAPI = "1.2.3.4:27002"
	return s, st
}

// TestGrantTransferPullBucketPolicy 断言拉取授权只能绑中转分区与存储文件分区，
// 且凭证绑定请求指定的分区。
func TestGrantTransferPullBucketPolicy(t *testing.T) {
	s, st := newTestServer(t)
	ctx := context.Background()

	// sync 分区不开放被控端拉取
	rsp, err := s.GrantTransfer(ctx, &pb.GrantTransferReq{
		Direction: pb.TransferDirection_TRANSFER_PULL,
		Bucket:    "sync", ObjectKey: "obj-1",
	})
	if err != nil {
		t.Fatalf("GrantTransfer 返回错误：%v", err)
	}
	if rsp.Ok {
		t.Fatal("sync 分区不应开放被控端拉取")
	}

	// 存储文件分区：对象必须存在
	rsp, _ = s.GrantTransfer(ctx, &pb.GrantTransferReq{
		Direction: pb.TransferDirection_TRANSFER_PULL,
		Bucket:    "file", ObjectKey: "missing",
	})
	if rsp.Ok {
		t.Fatal("目标对象不存在时不应签发凭证")
	}

	// 存储文件分区：对象存在时签发成功，凭证绑定该分区
	seedObject(t, st, "file", "obj-1")
	rsp, _ = s.GrantTransfer(ctx, &pb.GrantTransferReq{
		Direction: pb.TransferDirection_TRANSFER_PULL,
		Bucket:    "file", ObjectKey: "obj-1", Filename: "a.bin",
	})
	if !rsp.Ok || rsp.Credential == "" {
		t.Fatalf("存储文件分区应签发成功：%+v", rsp)
	}
	if len(rsp.Credential) != 32 {
		t.Fatalf("凭据长度 = %d，期望 32", len(rsp.Credential))
	}
	g, ok := s.Transfers.Peek(rsp.Credential, pb.TransferDirection_TRANSFER_PULL)
	if !ok {
		t.Fatal("签发的凭证应可用")
	}
	if g.Bucket != "file" || g.ObjectKey != "obj-1" {
		t.Fatalf("凭证绑定不符：bucket=%q key=%q", g.Bucket, g.ObjectKey)
	}
}

// TestGrantOperatorAccessFileBucket 断言存储文件分区的操作员直传对所有角色开放。
func TestGrantOperatorAccessFileBucket(t *testing.T) {
	s, st := newTestServer(t)
	ctx := context.Background()

	// 非 admin 申请存储文件分区的上传凭证应通过
	rsp, err := s.GrantOperatorAccess(ctx, &pb.GrantOperatorAccessReq{
		Bucket: "file", Direction: pb.TransferDirection_TRANSFER_PUSH,
		Role: "operator", Username: "bob",
	})
	if err != nil {
		t.Fatalf("GrantOperatorAccess 返回错误：%v", err)
	}
	if !rsp.Ok || rsp.Credential == "" {
		t.Fatalf("存储文件分区上传应放行：%+v", rsp)
	}
	if rsp.ObjectKey == "" {
		t.Fatal("服务端应生成对象 key")
	}

	// 下载方向同样开放
	seedObject(t, st, "file", "obj-2")
	rsp, _ = s.GrantOperatorAccess(ctx, &pb.GrantOperatorAccessReq{
		Bucket: "file", Direction: pb.TransferDirection_TRANSFER_PULL,
		ObjectKey: "obj-2", Role: "operator", Username: "bob",
	})
	if !rsp.Ok {
		t.Fatalf("存储文件分区下载应放行：%+v", rsp)
	}

	// trojan 分区仍限 admin
	rsp, _ = s.GrantOperatorAccess(ctx, &pb.GrantOperatorAccessReq{
		Bucket: "trojan", Direction: pb.TransferDirection_TRANSFER_PULL,
		ObjectKey: "obj-3", Role: "operator", Username: "bob",
	})
	if rsp.Ok {
		t.Fatal("trojan 分区非 admin 不应放行")
	}
}

// TestOperatorPolicyByCapabilities 断言能力清单判定：三种能力组合下的放行/拒绝，
// 以及旧版 master 不带清单时的角色名回落。
func TestOperatorPolicyByCapabilities(t *testing.T) {
	pull := pb.TransferDirection_TRANSFER_PULL
	push := pb.TransferDirection_TRANSFER_PUSH

	// 1) 只有文件操作权限：常规桶可传，插件上传与产物下载被拒。
	onlyFileOp := []string{perm.KeyFileOp}
	if !operatorPolicy("file", pull, "", onlyFileOp, true) {
		t.Fatal("持有文件操作权限应放行存储文件分区下载")
	}
	if !operatorPolicy("temp", push, "", onlyFileOp, true) {
		t.Fatal("持有文件操作权限应放行中转分区上传")
	}
	if operatorPolicy("plugin", push, "", onlyFileOp, true) {
		t.Fatal("插件上传要文件管理的危险操作权限")
	}
	if operatorPolicy("trojan", pull, "", onlyFileOp, true) {
		t.Fatal("后门产物下载要后门生成器的危险操作权限")
	}

	// 2) 加上危险操作权限：插件上传放行。
	withDanger := []string{perm.KeyFileOp, perm.KeyFileDanger}
	if !operatorPolicy("plugin", push, "", withDanger, true) {
		t.Fatal("持有文件危险操作权限应放行插件上传")
	}

	// 3) 只有危险操作权限：产物下载放行，但常规桶仍需文件操作权限。
	onlyDanger := []string{perm.KeyImplantDanger}
	if !operatorPolicy("shellcode", pull, "", onlyDanger, true) {
		t.Fatal("持有后门危险操作权限应放行 shellcode 下载")
	}
	if operatorPolicy("file", pull, "", onlyDanger, true) {
		t.Fatal("仅危险操作权限不应放行常规桶")
	}

	// 4) 空清单（无任何权限点）：一律拒绝——不回落成高权限。
	for _, bucket := range []string{"file", "temp", "sync", "plugin", "trojan", "shellcode"} {
		if operatorPolicy(bucket, pull, "admin", nil, true) {
			t.Fatalf("空能力清单不应放行 %s 分区", bucket)
		}
	}

	// 5) 旧版 master 不带清单：回落到角色名判定。
	if !operatorPolicy("trojan", pull, "admin", nil, false) {
		t.Fatal("旧口径下 admin 应放行后门产物下载")
	}
	if operatorPolicy("trojan", pull, "operator", nil, false) {
		t.Fatal("旧口径下非 admin 不应放行后门产物下载")
	}
}

// TestFileMetaLifecycle 断言存储文件的登记、列举与删除三条元数据路径。
func TestFileMetaLifecycle(t *testing.T) {
	s, st := newTestServer(t)
	ctx := context.Background()

	// 未落地对象不能登记
	ack, err := s.RegisterFileMeta(ctx, &pb.RegisterFileMetaReq{
		Kind: pb.FileMetaKind_FILE_META_FILE, Id: "obj-1", Filename: "a.bin",
	})
	if err != nil {
		t.Fatalf("RegisterFileMeta 返回错误：%v", err)
	}
	if ack.Ok {
		t.Fatal("对象不存在时不应登记成功")
	}

	seedObject(t, st, "file", "obj-1")
	ack, _ = s.RegisterFileMeta(ctx, &pb.RegisterFileMetaReq{
		Kind: pb.FileMetaKind_FILE_META_FILE, Id: "obj-1", Filename: "a.bin",
		Extra: "admin",
	})
	if !ack.Ok {
		t.Fatalf("登记应成功：%+v", ack)
	}

	list, err := s.ListFileMeta(ctx, &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_FILE})
	if err != nil {
		t.Fatalf("ListFileMeta 返回错误：%v", err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("记录数 = %d，期望 1", len(list.Items))
	}
	if list.Items[0].Key != "obj-1" {
		t.Fatalf("对象 key = %q，期望 obj-1", list.Items[0].Key)
	}
	if list.Items[0].Extra != "admin" {
		t.Fatalf("上传者 = %q，期望 admin", list.Items[0].Extra)
	}

	ack, _ = s.DeleteFileMeta(ctx, &pb.DeleteFileMetaReq{
		Kind: pb.FileMetaKind_FILE_META_FILE, Id: "obj-1",
	})
	if !ack.Ok {
		t.Fatalf("删除应成功：%+v", ack)
	}
	if _, err := st.Stat("file", "obj-1"); err == nil {
		t.Fatal("删除后磁盘对象应消失")
	}
}

// seedObject 落一个指定分区的测试对象。
func seedObject(t *testing.T, drv storage.Driver, bucket, key string) {
	t.Helper()
	w, err := drv.NewWriter(bucket, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteAt([]byte("hello"), 0); err != nil {
		t.Fatal(err)
	}
	w.Close()
}

// TestPullableBucket 验证 shellcode 分区可用于进程注入的 PULL 凭证、
// plugin 分区可用于插件加载的 PULL 凭证，同时 sync/trojan 仍不在被控端拉取白名单内。
func TestPullableBucket(t *testing.T) {
	for _, bucket := range []string{storage.BucketTemp, storage.BucketFile, storage.BucketShellcode, storage.BucketPlugin} {
		if !pullableBucket(bucket) {
			t.Fatalf("%s 应允许被控端拉取", bucket)
		}
	}
	for _, bucket := range []string{storage.BucketSync, storage.BucketTrojan} {
		if pullableBucket(bucket) {
			t.Fatalf("%s 不应允许被控端拉取", bucket)
		}
	}
}

// TestPushableBucket 验证推送方向的白名单：注入载荷要落中转分区，
// 其余分区仍是回传与产物推送的落点，存储文件分区不在其中。
func TestPushableBucket(t *testing.T) {
	for _, bucket := range []string{storage.BucketTemp, storage.BucketSync, storage.BucketTrojan, storage.BucketShellcode} {
		if !pushableBucket(bucket) {
			t.Fatalf("%s 应允许推送", bucket)
		}
	}
	for _, bucket := range []string{storage.BucketFile, storage.BucketPlugin} {
		if pushableBucket(bucket) {
			t.Fatalf("%s 不应允许推送", bucket)
		}
	}
}

// TestListObjectsUnknownBucketIsBusinessError 断言未知分区返回 InvalidArgument
// 而不是 Internal：`ObjectListRsp` 没有 ok 字段，只能走 gRPC 业务状态；Internal
// 会被 master / workercheck 当成节点故障（workercheck 用空请求探测方法存在性，
// 空分区正好命中这条路径，实测会把内置 fileworker 误判为不合规）。
func TestListObjectsUnknownBucketIsBusinessError(t *testing.T) {
	st, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地存储失败：%v", err)
	}
	s := New(st)
	for _, bucket := range []string{"", "no-such-bucket"} {
		if _, err := s.ListObjects(context.Background(), &pb.ListObjectsReq{Bucket: bucket}); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("未知分区 %q 应返回 InvalidArgument，实际 err=%v", bucket, err)
		}
	}
	rsp, err := s.ListObjects(context.Background(), &pb.ListObjectsReq{Bucket: storage.BucketSync})
	if err != nil || rsp == nil || len(rsp.Objects) != 0 {
		t.Fatalf("合法空分区应返回空列表：rsp=%v err=%v", rsp, err)
	}
}
