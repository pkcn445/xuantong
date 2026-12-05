package fileworker

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/rpcclient"
	"xuantong/sdk/workersdk"
)

// fakeService 是测试用的业务实现：不实现 CurlUploadGranter（可选能力）。
type fakeService struct {
	stated int
}

func (f *fakeService) PutObject(stream grpc.ClientStreamingServer[pb.PutChunk, pb.ObjectInfoMsg]) error {
	var last *pb.PutChunk
	for {
		chunk, err := stream.Recv()
		if err != nil {
			break
		}
		last = chunk
	}
	_ = last
	return stream.SendAndClose(&pb.ObjectInfoMsg{Ok: true, Bucket: "temp", Key: "obj-1", Size: 3})
}

func (f *fakeService) GetObject(req *pb.GetObjectReq, stream grpc.ServerStreamingServer[pb.GetChunk]) error {
	return stream.Send(&pb.GetChunk{Data: []byte("abc"), Last: true})
}

func (f *fakeService) StatObject(ctx context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
	f.stated++
	return &pb.ObjectInfoMsg{Ok: true, Bucket: req.GetBucket(), Key: req.GetKey(), Size: 3}, nil
}

func (f *fakeService) DeleteObject(ctx context.Context, req *pb.DeleteObjectReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeService) ListObjects(ctx context.Context, req *pb.ListObjectsReq) (*pb.ObjectListRsp, error) {
	return &pb.ObjectListRsp{Objects: []*pb.ObjectInfoMsg{{Key: "obj-1"}}}, nil
}

func (f *fakeService) GetPluginMeta(ctx context.Context, req *pb.GetPluginMetaReq) (*pb.PluginMetaMsg, error) {
	return &pb.PluginMetaMsg{Ok: true, Filename: req.GetPluginName()}, nil
}

func (f *fakeService) ListFileMeta(ctx context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	return &pb.ListFileMetaRsp{}, nil
}

func (f *fakeService) DeleteFileMeta(ctx context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeService) RegisterFileMeta(ctx context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeService) GrantTransfer(ctx context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	return &pb.GrantTransferRsp{Ok: true, Credential: "transfer-credential", BeaconAddr: "1.2.3.4:27003"}, nil
}

func (f *fakeService) GrantOperatorAccess(ctx context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	return &pb.GrantOperatorAccessRsp{Ok: true, Credential: "operator-credential", ApiAddr: "http://1.2.3.4:27002/api/v1/object"}, nil
}

func (f *fakeService) ProcessPlugin(ctx context.Context, req *pb.ProcessPluginReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

// curlService 额外实现 CurlUploadGranter（可选能力）。
type curlService struct {
	fakeService
	granted int
}

func (c *curlService) GrantCurlUpload(ctx context.Context, req *pb.GrantCurlUploadReq) (*pb.GrantCurlUploadRsp, error) {
	c.granted++
	return &pb.GrantCurlUploadRsp{Ok: true, Credential: "curlkey1234567890", KeyId: "id-1"}, nil
}

func (c *curlService) ListCurlUploads(ctx context.Context, req *pb.ListCurlUploadsReq) (*pb.ListCurlUploadsRsp, error) {
	return &pb.ListCurlUploadsRsp{}, nil
}

func (c *curlService) RevokeCurlUpload(ctx context.Context, req *pb.RevokeCurlUploadReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

// startTestNode 起一个真实 TCP 上的节点（明文 gRPC，测试用）。
func startTestNode(t *testing.T, svc Service, opts Options) (addr, accessKey string) {
	t.Helper()
	dir := t.TempDir()
	if opts.ConfigPath == "" {
		opts.ConfigPath = filepath.Join(dir, "file_sdk.json")
	}

	srv, cfg, err := New(svc, opts)
	if err != nil {
		t.Fatalf("装配节点失败：%v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String(), cfg.Keys.AccessKey
}

// call 以指定令牌调用节点。
func call(t *testing.T, addr, token string, fn func(pb.FileWorkerServiceClient) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rpcclient.Call(ctx, addr, token, func(conn *grpc.ClientConn) error {
		return fn(pb.NewFileWorkerServiceClient(conn))
	})
}

// TestGetStatus 断言节点身份、公开端点与能力清单由 SDK 正确组装。
func TestGetStatus(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{
		Name:             "my-file",
		APIAddr:          "10.0.0.2:7920",
		PublicAddrAPI:    "1.2.3.4:27002",
		PublicAddrBeacon: "1.2.3.4:27003",
		Routes:           []string{"/aaa/1", "/aaa/2", "/aaa/3", "/aaa/4", "/aaa/5", "/aaa/6", "/aaa/7"},
		// 文件节点必须同时声明凭据握手与文件面协议 v2：master 在文件投递 / 回传 /
		// 注入链路上对两者都做 fail-closed 校验（缺 fs_proto_v2 会拒绝编排）。
		Features: []string{workersdk.FeatureCredHandshakeV1, workersdk.FeatureFsProtoV2},
	})

	err := call(t, addr, key, func(c pb.FileWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		if rsp.GetKind() != Kind || rsp.GetSpec() != Spec {
			t.Errorf("节点标识错误：kind=%q spec=%q", rsp.GetKind(), rsp.GetSpec())
		}
		meta := workersdk.ParseFileMeta(rsp.GetMetaJson())
		if meta.APIAddr != "10.0.0.2:7920" || meta.PublicAddrAPI != "1.2.3.4:27002" || meta.PublicAddrBeacon != "1.2.3.4:27003" {
			t.Errorf("meta_json 的公开端点不对：%+v", meta)
		}
		if len(meta.Routes) != 7 {
			t.Errorf("meta_json 的路由数不对：%d", len(meta.Routes))
		}
		if len(meta.Features) != 2 ||
			meta.Features[0] != workersdk.FeatureCredHandshakeV1 ||
			meta.Features[1] != workersdk.FeatureFsProtoV2 {
			t.Errorf("meta_json 的能力特征不对：%v", meta.Features)
		}
		manifest, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else if manifest.Worker.Kind != workersdk.CapKindFile || manifest.Worker.Spec != Spec {
			t.Errorf("能力清单的节点类型不对：%+v", manifest.Worker)
		} else if hasCapabilityOp(manifest, "file.curlkey.create") {
			t.Error("未实现 CurlUploadGranter 时不应自述 file.curlkey.*（工具会可见但调用必回 UNIMPLEMENTED）")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("GetStatus 调用失败：%v", err)
	}
}

// hasCapabilityOp 判断清单里是否声明了某个操作。
func hasCapabilityOp(m *workersdk.CapabilityManifest, id string) bool {
	for i := range m.Operations {
		if m.Operations[i].ID == id {
			return true
		}
	}
	return false
}

// TestNewAcceptsInstallerSets 断言 xt-package/1 安装脚本会传的文件节点字段
// （listen_api / listen_beacon / public_addr_*）都能被 --set 写回配置。
func TestNewAcceptsInstallerSets(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	_, cfg, err := New(&fakeService{}, Options{
		ConfigPath: cfgPath,
		Sets: []string{
			"name=file-set",
			"rpc_listen=127.0.0.1:7921",
			"listen_api=:27012",
			"listen_beacon=:27013",
			"public_addr_api=1.2.3.4:27012",
			"public_addr_beacon=1.2.3.4:27013",
		},
	})
	if err != nil {
		t.Fatalf("装配失败：%v", err)
	}
	if cfg.Name != "file-set" || cfg.RPCListen != "127.0.0.1:7921" {
		t.Fatalf("--set 未生效：name=%q rpc_listen=%q", cfg.Name, cfg.RPCListen)
	}
	if cfg.ListenAPI != ":27012" || cfg.ListenBeacon != ":27013" {
		t.Fatalf("listen 字段未生效：api=%q beacon=%q", cfg.ListenAPI, cfg.ListenBeacon)
	}
	if cfg.PublicAddrAPI != "1.2.3.4:27012" || cfg.PublicAddrBeacon != "1.2.3.4:27013" {
		t.Fatalf("public_addr 字段未生效：api=%q beacon=%q", cfg.PublicAddrAPI, cfg.PublicAddrBeacon)
	}
}

// TestBusinessMethodsForward 断言业务方法正确转发到使用者的实现。
func TestBusinessMethodsForward(t *testing.T) {
	svc := &fakeService{}
	addr, key := startTestNode(t, svc, Options{})

	err := call(t, addr, key, func(c pb.FileWorkerServiceClient) error {
		info, err := c.StatObject(context.Background(), &pb.StatObjectReq{Bucket: "temp", Key: "obj-1"})
		if err != nil {
			return err
		}
		if !info.GetOk() || info.GetKey() != "obj-1" {
			t.Errorf("StatObject 应答不对：%+v", info)
		}
		if _, err := c.ListObjects(context.Background(), &pb.ListObjectsReq{Bucket: "temp"}); err != nil {
			return err
		}
		if _, err := c.DeleteObject(context.Background(), &pb.DeleteObjectReq{Bucket: "temp", Key: "obj-1"}); err != nil {
			return err
		}
		if _, err := c.GetPluginMeta(context.Background(), &pb.GetPluginMetaReq{PluginName: "demo"}); err != nil {
			return err
		}
		if _, err := c.ListFileMeta(context.Background(), &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_SYNC}); err != nil {
			return err
		}
		if _, err := c.DeleteFileMeta(context.Background(), &pb.DeleteFileMetaReq{Kind: pb.FileMetaKind_FILE_META_SYNC, Id: "1"}); err != nil {
			return err
		}
		if _, err := c.RegisterFileMeta(context.Background(), &pb.RegisterFileMetaReq{Kind: pb.FileMetaKind_FILE_META_SYNC, Id: "1"}); err != nil {
			return err
		}
		if _, err := c.ProcessPlugin(context.Background(), &pb.ProcessPluginReq{ObjectKey: "obj-1"}); err != nil {
			return err
		}
		tr, err := c.GrantTransfer(context.Background(), &pb.GrantTransferReq{Direction: pb.TransferDirection_TRANSFER_PULL})
		if err != nil {
			return err
		}
		if !tr.GetOk() || tr.GetCredential() != "transfer-credential" {
			t.Errorf("GrantTransfer 应答不对：%+v", tr)
		}
		oa, err := c.GrantOperatorAccess(context.Background(), &pb.GrantOperatorAccessReq{
			Username: "alice", Bucket: "file", Direction: pb.TransferDirection_TRANSFER_PULL,
		})
		if err != nil {
			return err
		}
		if !oa.GetOk() || oa.GetCredential() != "operator-credential" {
			t.Errorf("GrantOperatorAccess 应答不对：%+v", oa)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.stated != 1 {
		t.Errorf("StatObject 未被调用：%d", svc.stated)
	}
}

// TestStreamingRoundTrip 断言两个流式方法能正常往返。
func TestStreamingRoundTrip(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})

	err := call(t, addr, key, func(c pb.FileWorkerServiceClient) error {
		stream, err := c.PutObject(context.Background())
		if err != nil {
			return err
		}
		if err := stream.Send(&pb.PutChunk{Bucket: "temp", Key: "obj-1", Data: []byte("abc"), Last: true}); err != nil {
			return err
		}
		info, err := stream.CloseAndRecv()
		if err != nil {
			return err
		}
		if !info.GetOk() || info.GetKey() != "obj-1" {
			t.Errorf("PutObject 应答不对：%+v", info)
		}

		get, err := c.GetObject(context.Background(), &pb.GetObjectReq{Bucket: "temp", Key: "obj-1"})
		if err != nil {
			return err
		}
		chunk, err := get.Recv()
		if err != nil {
			return err
		}
		if string(chunk.GetData()) != "abc" {
			t.Errorf("GetObject 数据不对：%q", chunk.GetData())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("流式调用失败：%v", err)
	}
}

// TestOptionalCurlDegrades 断言未实现可选能力时回 UNIMPLEMENTED。
func TestOptionalCurlDegrades(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})

	err := call(t, addr, key, func(c pb.FileWorkerServiceClient) error {
		if _, err := c.GrantCurlUpload(context.Background(), &pb.GrantCurlUploadReq{Username: "alice"}); status.Code(err) != codes.Unimplemented {
			t.Errorf("GrantCurlUpload 应回 UNIMPLEMENTED，实际：%v", err)
		}
		if _, err := c.ListCurlUploads(context.Background(), &pb.ListCurlUploadsReq{}); status.Code(err) != codes.Unimplemented {
			t.Errorf("ListCurlUploads 应回 UNIMPLEMENTED，实际：%v", err)
		}
		if _, err := c.RevokeCurlUpload(context.Background(), &pb.RevokeCurlUploadReq{Id: "id-1"}); status.Code(err) != codes.Unimplemented {
			t.Errorf("RevokeCurlUpload 应回 UNIMPLEMENTED，实际：%v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
}

// TestOptionalCurlImplemented 断言实现了可选能力时正常转发。
func TestOptionalCurlImplemented(t *testing.T) {
	svc := &curlService{}
	addr, key := startTestNode(t, svc, Options{})

	err := call(t, addr, key, func(c pb.FileWorkerServiceClient) error {
		// 实现了 CurlUploadGranter，能力清单必须声明对应的三个操作；
		// 否则 master 会按「老节点」隐藏工具（fail-closed 反向误判）。
		st, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		manifest, err := workersdk.ParseCapabilityManifest(st.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else {
			for _, id := range []string{"file.curlkey.create", "file.curlkey.list", "file.curlkey.revoke"} {
				if !hasCapabilityOp(manifest, id) {
					t.Errorf("实现 CurlUploadGranter 后清单应包含 %s", id)
				}
			}
		}

		rsp, err := c.GrantCurlUpload(context.Background(), &pb.GrantCurlUploadReq{Username: "alice"})
		if err != nil {
			return err
		}
		if !rsp.GetOk() || rsp.GetCredential() != "curlkey1234567890" {
			t.Errorf("GrantCurlUpload 应答不对：%+v", rsp)
		}
		if _, err := c.ListCurlUploads(context.Background(), &pb.ListCurlUploadsReq{}); err != nil {
			return err
		}
		if _, err := c.RevokeCurlUpload(context.Background(), &pb.RevokeCurlUploadReq{Id: "id-1"}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.granted != 1 {
		t.Errorf("GrantCurlUpload 未被调用：%d", svc.granted)
	}
}
