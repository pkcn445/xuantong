// Package rpcserver 实现 FileWorkerService（文件管理规范）：
// master 与 http_bind_worker 通过它读写对象、查询元数据、铸发一次性直传 token。
package rpcserver

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/fileworker/credential"
	"xuantong/internal/fileworker/meta"
	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/transfer"
	"xuantong/pkg/perm"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/sysinfo"
	"xuantong/sdk/util"
	"xuantong/sdk/workersdk"
)

// Spec 是文件节点自述的规范标识（随 GetStatus 上报）。
//
// 全平台只有这一个文件节点规范：七桶对象存储、元数据、三类直传凭据、
// 平台级凭据本都在同一套 FileWorkerService 里。新增方法一律是**可选方法**
// （旧实现回 UNIMPLEMENTED，master 按自述能力清单降级），所以标识不随
// 能力增长而升版——能力差异由 `meta_json.features` 与 `capability_json`
// 承载，规范标识恒为 v1。
const Spec = "file/v1"

// Server 是 FileWorkerService 的服务端。
type Server struct {
	pb.UnimplementedFileWorkerServiceServer
	Storage storage.Driver

	// 状态展示用
	Name      string
	Version   string
	Started   time.Time
	Transfers *transfer.Manager

	// APIAddr 是操作员面内网地址（master 探活/预留）。
	APIAddr string
	// PublicAddr 是数据面地址（GrantTransfer 返回给 master 写进任务内容）。
	PublicAddr string
	// PublicAddrAPI 是操作员面地址（GrantOperatorAccess 返回给浏览器直连）。
	PublicAddrAPI string
	// Routes 是数据面随机路由（7 条）。GetStatus 动态组装 meta_json，
	// 供 master 添加节点时发现公开端点。
	Routes []string

	// CurlRoute 是临时上传端点的路径随机段（独立于 Routes）。
	CurlRoute string
	// CurlKeyTTL 是临时上传凭证的有效期（秒）；<=0 时用授权表的缺省 TTL。
	CurlKeyTTL int64

	// Creds 是凭据本；nil 表示本节点未启用凭据本（四个方法回业务失败，
	// master 侧降级提示「文件节点未升级」）。
	Creds *credential.Store
}

// New 构造服务端。
func New(st storage.Driver) *Server {
	return &Server{Storage: st}
}

// PutObject 接收流式分片写入，最后一片后截断到实际长度。
func (s *Server) PutObject(stream pb.FileWorkerService_PutObjectServer) error {
	var (
		w        storage.Writer
		bucket   string
		key      string
		filename string
		maxEnd   int64
	)
	defer func() {
		if w != nil {
			_ = w.Close()
		}
	}()

	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			// 中途失败：删除半截对象。留着它会让 Stat 认为对象存在，
			// master 随后为它铸发 PULL 凭据，被控端取到的却是残缺文件。
			if w != nil {
				_ = w.Close()
				w = nil
				_ = s.Storage.Delete(bucket, key)
			}
			return err
		}
		if w == nil {
			bucket, key, filename = chunk.Bucket, chunk.Key, chunk.Filename
			if !storage.ValidBucket(bucket) || !storage.ValidKey(key) {
				return status.Error(codes.InvalidArgument, "非法的 bucket 或 key")
			}
			w, err = s.Storage.NewWriter(bucket, key)
			if err != nil {
				return status.Error(codes.Internal, err.Error())
			}
		}
		if len(chunk.Data) > 0 {
			if _, err := w.WriteAt(chunk.Data, chunk.Offset); err != nil {
				_ = w.Close()
				w = nil
				_ = s.Storage.Delete(bucket, key)
				return status.Error(codes.Internal, err.Error())
			}
			if end := chunk.Offset + int64(len(chunk.Data)); end > maxEnd {
				maxEnd = end
			}
		}
		// 收尾标志：按 proto 语义发完最后一片（last=true）即可收尾，
		// 不必等发送侧关闭流——否则客户端会一直等回包而挂死。
		if chunk.Last {
			break
		}
	}
	if w == nil {
		return status.Error(codes.InvalidArgument, "空请求")
	}
	if err := w.Close(); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	w = nil
	if err := s.Storage.Truncate(bucket, key, maxEnd); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	return stream.SendAndClose(&pb.ObjectInfoMsg{
		Ok: true, Bucket: bucket, Key: key, Filename: filename, Size: maxEnd,
	})
}

// GetObject 以流式分片返回对象内容。
func (s *Server) GetObject(req *pb.GetObjectReq, stream pb.FileWorkerService_GetObjectServer) error {
	r, err := s.Storage.NewReader(req.Bucket, req.Key)
	if err != nil {
		return status.Error(codes.NotFound, err.Error())
	}
	defer r.Close()

	buf := make([]byte, 512*1024)
	var off int64
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			if err := stream.Send(&pb.GetChunk{Data: buf[:n], Offset: off, Last: false}); err != nil {
				return err
			}
			off += int64(n)
		}
		if rerr == io.EOF {
			return stream.Send(&pb.GetChunk{Offset: off, Last: true})
		}
		if rerr != nil {
			return status.Error(codes.Internal, rerr.Error())
		}
	}
}

// StatObject 查询对象信息。
func (s *Server) StatObject(ctx context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
	st, err := s.Storage.Stat(req.Bucket, req.Key)
	if err != nil {
		return &pb.ObjectInfoMsg{Ok: false, Message: err.Error()}, nil
	}
	return &pb.ObjectInfoMsg{Ok: true, Bucket: st.Bucket, Key: st.Key, Size: st.Size}, nil
}

// DeleteObject 删除对象。
func (s *Server) DeleteObject(ctx context.Context, req *pb.DeleteObjectReq) (*pb.Ack, error) {
	if err := s.Storage.Delete(req.Bucket, req.Key); err != nil {
		return &pb.Ack{Ok: false, Message: err.Error()}, nil
	}
	return &pb.Ack{Ok: true}, nil
}

// ListObjects 列出分区对象。
//
// 分区名非法是调用方输入问题，返回 InvalidArgument（业务结果）：`ObjectListRsp`
// 没有 `ok` 字段，只能用 gRPC 状态表达；落成 Internal 会被 master / workercheck
// 当成节点故障（workercheck 用空请求探测方法存在性，空分区正好命中这条路径）。
func (s *Server) ListObjects(ctx context.Context, req *pb.ListObjectsReq) (*pb.ObjectListRsp, error) {
	if !storage.ValidBucket(req.Bucket) {
		return nil, status.Error(codes.InvalidArgument, "未知分区："+req.Bucket)
	}
	objs, err := s.Storage.List(req.Bucket, req.Prefix)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	out := &pb.ObjectListRsp{}
	for _, o := range objs {
		out.Objects = append(out.Objects, &pb.ObjectInfoMsg{
			Ok: true, Bucket: o.Bucket, Key: o.Key, Filename: o.Filename, Size: o.Size,
		})
	}
	return out, nil
}

// GetPluginMeta 按插件名查询元数据（下发 0xA8 加载任务时使用）。
func (s *Server) GetPluginMeta(ctx context.Context, req *pb.GetPluginMetaReq) (*pb.PluginMetaMsg, error) {
	rec, err := meta.GetPluginByName(req.PluginName)
	if err != nil {
		return &pb.PluginMetaMsg{Ok: false, Message: "插件不存在"}, nil
	}
	return &pb.PluginMetaMsg{
		Ok: true, Filename: rec.Filename, Filetype: rec.Filetype,
		Executor: rec.Executor, ObjectKey: rec.Id,
	}, nil
}

// ListFileMeta 按类型列出元数据。
func (s *Server) ListFileMeta(ctx context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	out := &pb.ListFileMetaRsp{}
	switch req.Kind {
	case pb.FileMetaKind_FILE_META_SYNC:
		items, err := meta.ListSyncFiles()
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		for _, it := range items {
			out.Items = append(out.Items, &pb.FileMetaMsg{
				Id: it.Id, Filename: it.Filename, Key: it.Path, SizeText: it.Size, Time: it.SyncFileTime,
			})
		}
	case pb.FileMetaKind_FILE_META_TROJAN:
		items, err := meta.ListTrojans()
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		for _, it := range items {
			// Extra 格式：user|type|payload_salt
			// （第三段是载荷标识；旧记录没有该段时补空串，master 侧按位取用。）
			out.Items = append(out.Items, &pb.FileMetaMsg{
				Id: it.Id, Filename: it.Filename, Key: it.Id,
				SizeText: it.Size, Time: it.TrojanTime,
				Extra: it.User + "|" + it.Type + "|" + it.PayloadSalt,
			})
		}
	case pb.FileMetaKind_FILE_META_PLUGIN:
		items, err := meta.ListPlugins()
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		for _, it := range items {
			// Extra 格式：pluginname|filetype|executor|version|author|descript|arch|category
			// （前 3 位与旧消费方兼容：master 的 0xA8 任务拼装按位取 filetype/executor；
			//   第 7 位是插件声明的架构；第 8 位是插件分类，追加在尾部，
			//   旧 master 按前 6/7 段取用不受影响。）
			out.Items = append(out.Items, &pb.FileMetaMsg{
				Id: it.Id, Filename: it.Filename, Key: it.Id,
				Time: it.PluginTime,
				Extra: strings.Join([]string{
					extraSegment(it.Pluginname), extraSegment(it.Filetype), extraSegment(it.Executor),
					extraSegment(it.Version), extraSegment(it.Author), extraSegment(it.Descript),
					extraSegment(it.Arch), extraSegment(it.Category),
				}, "|"),
				Manifest: it.Manifest,
			})
		}
	case pb.FileMetaKind_FILE_META_FILE:
		items, err := meta.ListFiles()
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		for _, it := range items {
			// 存储文件的主键即对象 key，Extra 放上传者（审计绑定）
			out.Items = append(out.Items, &pb.FileMetaMsg{
				Id: it.Id, Filename: it.Filename, Key: it.Id,
				SizeText: it.Size, Time: it.UploadTime, Extra: it.Username,
			})
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "未知的元数据类型")
	}
	return out, nil
}

// extraSegment 清掉段内的分隔符。
//
// extra 是按位取值的分段格式，描述文本里出现 "|" 会把后面的段位整体挤一位，
// 让消费方取到错位的字段。
func extraSegment(s string) string {
	return strings.ReplaceAll(s, "|", " ")
}

// DeleteFileMeta 删除元数据及其对象。
func (s *Server) DeleteFileMeta(ctx context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error) {
	var bucket string
	switch req.Kind {
	case pb.FileMetaKind_FILE_META_SYNC:
		rec, err := meta.GetSyncFile(req.Id)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "记录不存在"}, nil
		}
		bucket = storage.BucketSync
		_ = s.Storage.Delete(bucket, rec.Path)
		return ack(meta.DeleteSyncFile(req.Id))

	case pb.FileMetaKind_FILE_META_TROJAN:
		rec, err := meta.GetTrojan(req.Id)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "记录不存在"}, nil
		}
		if isProtectedTrojan(rec.Filename) {
			return &pb.Ack{Ok: false, Message: "不允许删除！"}, nil
		}
		bucket = storage.BucketTrojan
		_ = s.Storage.Delete(bucket, rec.Id)
		return ack(meta.DeleteTrojan(req.Id))

	case pb.FileMetaKind_FILE_META_PLUGIN:
		rec, err := meta.GetPluginByID(req.Id)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "记录不存在"}, nil
		}
		bucket = storage.BucketPlugin
		_ = s.Storage.Delete(bucket, rec.Id)
		return ack(meta.DeletePlugin(req.Id))

	case pb.FileMetaKind_FILE_META_FILE:
		rec, err := meta.GetFile(req.Id)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "记录不存在"}, nil
		}
		// 存储文件的主键即对象 key
		_ = s.Storage.Delete(storage.BucketFile, rec.Id)
		return ack(meta.DeleteFile(req.Id))

	default:
		return &pb.Ack{Ok: false, Message: "该类型暂不支持远程删除"}, nil
	}
}

// RegisterFileMeta 登记元数据：FILE（操作员直传完成后由控制台登记存储文件）。
// 编译产物经数据面推送时元数据由数据面自动登记，不再经本方法。
func (s *Server) RegisterFileMeta(ctx context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error) {
	if !storage.ValidKey(req.Id) {
		return &pb.Ack{Ok: false, Message: "非法的对象 key"}, nil
	}
	switch req.Kind {
	case pb.FileMetaKind_FILE_META_TROJAN:
		// 登记前确认对象确实落在产物分区，避免登记出必然下载失败的「幽灵产物」
		//（产物推送中途失败、凭据已消费但对象没落全时也会走到这）。
		if _, err := s.Storage.Stat(storage.BucketTrojan, req.Id); err != nil {
			return &pb.Ack{Ok: false, Message: "文件不存在或已删除！"}, nil
		}
		user, typ, salt := meta.SplitTrojanExtra(req.Extra)
		if err := meta.AddTrojan(req.Id, req.Filename, req.SizeText, user, typ, salt); err != nil {
			return &pb.Ack{Ok: false, Message: err.Error()}, nil
		}
	case pb.FileMetaKind_FILE_META_FILE:
		// 登记前确认对象确实落在存储文件分区，避免登记出不可下载的空记录
		st, err := s.Storage.Stat(storage.BucketFile, req.Id)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "文件不存在或已删除！"}, nil
		}
		sizeText := req.SizeText
		if sizeText == "" {
			sizeText = util.FormatFileSize(st.Size)
		}
		if err := meta.AddFile(req.Id, req.Filename, sizeText, req.Extra); err != nil {
			return &pb.Ack{Ok: false, Message: err.Error()}, nil
		}
	default:
		return &pb.Ack{Ok: false, Message: "该类型暂不支持远程登记"}, nil
	}
	return &pb.Ack{Ok: true}, nil
}

func ack(err error) (*pb.Ack, error) {
	if err != nil {
		return &pb.Ack{Ok: false, Message: err.Error()}, nil
	}
	return &pb.Ack{Ok: true}, nil
}

// GrantTransfer 铸发一次性直传 token（master 编排被控端直传的入口）：
//   - PULL：校验目标分区的对象存在，token 绑定该分区与对象 key；
//   - PUSH：token 绑定回传展示文件名。
//
// 返回值里的 BeaconAddr 是本节点数据面地址，master 把它与 token 一起
// 写进 0xA5/0xA6 任务内容；被控端凭 token 直连数据面收发，token 用后即焚。
func (s *Server) GrantTransfer(ctx context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	if s.Transfers == nil {
		return &pb.GrantTransferRsp{Ok: false, Message: "直传授权未启用"}, nil
	}
	switch req.Direction {
	case pb.TransferDirection_TRANSFER_PULL:
		bucket := req.Bucket
		if bucket == "" {
			bucket = storage.BucketTemp // 兼容旧调用方：未指定分区按中转分区处理
		}
		if !pullableBucket(bucket) {
			return &pb.GrantTransferRsp{Ok: false, Message: "该分区不开放被控端拉取"}, nil
		}
		if !storage.ValidKey(req.ObjectKey) {
			return &pb.GrantTransferRsp{Ok: false, Message: "非法的对象 key"}, nil
		}
		if _, err := s.Storage.Stat(bucket, req.ObjectKey); err != nil {
			return &pb.GrantTransferRsp{Ok: false, Message: "目标文件不存在（请先上传）"}, nil
		}
		ttl := time.Duration(req.TtlSeconds) * time.Second
		credential, expires := s.Transfers.GrantWithTTL(req.Direction, bucket, req.ObjectKey, req.Filename, ttl)
		if credential == "" {
			return &pb.GrantTransferRsp{Ok: false, Message: "生成直传凭证失败"}, nil
		}
		return &pb.GrantTransferRsp{
			Ok: true, Message: "授权成功", Credential: credential,
			BeaconAddr: s.PublicAddr, Expires: expires,
		}, nil
	case pb.TransferDirection_TRANSFER_PUSH:
		// 推送方向不需要预先存在的对象；文件名可为空（用目标路径的 basename）。
		//
		// 目标分区由请求指定：被控端回传固定落回传分区（缺省即 sync），
		// 产物推送落后门产物分区或 shellcode 常驻分区。凭据绑定分区，
		// 持有者只能往这一个分区推一个对象。
		bucket := req.Bucket
		if bucket == "" {
			bucket = storage.BucketSync
		}
		if !pushableBucket(bucket) {
			return &pb.GrantTransferRsp{Ok: false, Message: "该分区不开放推送"}, nil
		}
		// 固定对象 key（常驻载荷按 key 直取）：给了就绑定，不给则服务端生成。
		objectKey := ""
		if req.ObjectKey != "" {
			if !storage.ValidKey(req.ObjectKey) {
				return &pb.GrantTransferRsp{Ok: false, Message: "非法的对象 key"}, nil
			}
			objectKey = req.ObjectKey
		}
		ttl := time.Duration(req.TtlSeconds) * time.Second
		credential, expires := s.Transfers.GrantPush(bucket, objectKey, req.Filename, ttl)
		if credential == "" {
			return &pb.GrantTransferRsp{Ok: false, Message: "生成直传凭证失败"}, nil
		}
		return &pb.GrantTransferRsp{
			Ok: true, Message: "授权成功", Credential: credential,
			BeaconAddr: s.PublicAddr, Expires: expires,
		}, nil
	default:
		return &pb.GrantTransferRsp{Ok: false, Message: "未知的直传方向"}, nil
	}
}

// pushableBucket 是推送方向允许绑定的分区白名单：
// 回传分区（被控端回传）、后门产物分区、shellcode 产物分区，
// 以及中转分区（注入载荷按本次请求独立 key 中转，被控端取走后即删）。
//
// 中转分区进白名单是 2026-11-22 的注入链路变更带来的：注入产物不再占用
// shellcode 分区的常驻 key，改为落到中转分区下的独立对象 key。
func pushableBucket(bucket string) bool {
	return bucket == storage.BucketSync || bucket == storage.BucketTrojan ||
		bucket == storage.BucketShellcode || bucket == storage.BucketTemp
}

// pullableBucket 是被控端拉取方向允许绑定的分区白名单：
// 中转分区（取走即删）、存储文件分区（持久，取件不删源）、插件分区
// （插件加载同样必须持有效拉取凭据）与 shellcode 产物分区
// （供 master 为进程注入铸发的单次 PULL 凭据）。
//
// 按对象 key 直取的免凭据路径已下线：shellcode 常驻 key 只在 stage 分段拉取
// 通道可用，WebSocket 与 HTTP 数据面一律要求有效凭据。
func pullableBucket(bucket string) bool {
	return bucket == storage.BucketTemp || bucket == storage.BucketFile ||
		bucket == storage.BucketPlugin || bucket == storage.BucketShellcode
}

// GrantOperatorAccess 铸发操作员直连凭证（浏览器收发文件字节流的编排入口）：
//   - PULL：校验目标对象存在，token 绑定 bucket+key+操作员，TTL 内可多次 GET；
//   - PUSH：服务端生成对象 key 回带，浏览器分片上传期间复用同一 token。
//
// 身份由 master 背书（username/role 随请求携带）；worker 按 operatorPolicy
// 的权限天花板独立复核——即使 master 被攻破，越权申请仍在此被拒。
func (s *Server) GrantOperatorAccess(ctx context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	if s.Transfers == nil {
		return &pb.GrantOperatorAccessRsp{Ok: false, Message: "直传授权未启用"}, nil
	}
	if !operatorPolicy(req.Bucket, req.Direction, req.Role, req.Capabilities, req.UseCapabilities) {
		return &pb.GrantOperatorAccessRsp{Ok: false, Message: "无权访问该分区"}, nil
	}

	objectKey := req.ObjectKey
	switch req.Direction {
	case pb.TransferDirection_TRANSFER_PULL:
		if !storage.ValidKey(objectKey) {
			return &pb.GrantOperatorAccessRsp{Ok: false, Message: "非法的对象 key"}, nil
		}
		if _, err := s.Storage.Stat(req.Bucket, objectKey); err != nil {
			return &pb.GrantOperatorAccessRsp{Ok: false, Message: "文件不存在或已删除！"}, nil
		}
	case pb.TransferDirection_TRANSFER_PUSH:
		// 上传方向的对象 key 一律由服务端生成：调用方若能指定，就能把上传凭据
		// 绑到他人文件的 key 上并就地覆盖它（规范见 file-transfer 能力的
		// 「上传方向由服务端生成对象 key」）。请求里带的 object_key 一律忽略。
		objectKey = util.CreateUUID()
	default:
		return &pb.GrantOperatorAccessRsp{Ok: false, Message: "未知的直传方向"}, nil
	}

	ttl := time.Duration(req.TtlSeconds) * time.Second
	credential, expires := s.Transfers.GrantOperator(req.Bucket, req.Direction, objectKey, req.Filename, req.Username, ttl)
	if credential == "" {
		return &pb.GrantOperatorAccessRsp{Ok: false, Message: "生成访问凭证失败"}, nil
	}
	if s.PublicAddrAPI == "" {
		return &pb.GrantOperatorAccessRsp{Ok: false, Message: "本节点未配置操作员面地址（public_addr_api）"}, nil
	}
	return &pb.GrantOperatorAccessRsp{
		Ok: true, Message: "授权成功", Credential: credential,
		// 回带给浏览器的是绝对 URL：浏览器拿到 host:port 会当相对路径解析，
		// 请求会打到页面自己的 origin 上而不是本节点（见 workersdk.BrowserURL）。
		ApiAddr: workersdk.BrowserURL(s.PublicAddrAPI), ObjectKey: objectKey, Expires: expires,
	}, nil
}

// operatorPolicy 是操作员直连的权限天花板（见 docs/rpc-spec.md 的矩阵表）：
//
//	桶          PULL 下载              PUSH 上传
//	sync        file:op               拒绝（被控端回传专用）
//	temp        file:op               file:op
//	file        file:op               file:op
//	plugin      file:op               file:danger
//	trojan      implant:danger        拒绝（http_bind_worker 产物专用）
//	shellcode   implant:danger        拒绝（http_bind_worker 产物专用）
//
// 判定依据是 master 随请求下发的权限点清单（capabilities）：这层复核独立于
// master——master 被攻破并伪造越权申请时，worker 同样按清单拒绝。
//
// 旧版 master 不下发清单（use_capabilities=false），回落到按角色名的既有判定，
// 保证新旧组合都能工作；新 master 恒带清单，因此不会把"无权限"当成"有权限"。
func operatorPolicy(bucket string, dir pb.TransferDirection, role string,
	capabilities []string, useCapabilities bool) bool {
	if useCapabilities {
		return capabilityPolicy(bucket, dir, capabilities)
	}
	return rolePolicy(bucket, dir, role)
}

// capabilityPolicy 按权限点清单判定（权限点定义见 pkg/perm）。
func capabilityPolicy(bucket string, dir pb.TransferDirection, capabilities []string) bool {
	has := func(key string) bool {
		for _, c := range capabilities {
			if c == key {
				return true
			}
		}
		return false
	}
	pull := dir == pb.TransferDirection_TRANSFER_PULL
	push := dir == pb.TransferDirection_TRANSFER_PUSH
	switch bucket {
	case storage.BucketSync:
		return pull && has(perm.KeyFileOp)
	case storage.BucketTemp, storage.BucketFile:
		return has(perm.KeyFileOp)
	case storage.BucketPlugin:
		return (pull && has(perm.KeyFileOp)) || (push && has(perm.KeyFileDanger))
	case storage.BucketTrojan, storage.BucketShellcode:
		return pull && has(perm.KeyImplantDanger)
	case storage.BucketCred:
		// 凭据本分区对一切数据面凭证关闭：任何角色、任何方向都不开放。
		// 凭据只经控制面 RPC 读写——被控端与操作员数据面永远触不到凭据。
		return false
	default:
		return false
	}
}

// rolePolicy 是旧版 master 的判定口径：按角色名（admin 全权，其余按桶与方向）。
func rolePolicy(bucket string, dir pb.TransferDirection, role string) bool {
	admin := role == "admin"
	switch bucket {
	case storage.BucketSync:
		return dir == pb.TransferDirection_TRANSFER_PULL
	case storage.BucketTemp, storage.BucketFile:
		return true
	case storage.BucketPlugin:
		return dir == pb.TransferDirection_TRANSFER_PULL || admin
	case storage.BucketTrojan, storage.BucketShellcode:
		return dir == pb.TransferDirection_TRANSFER_PULL && admin
	case storage.BucketCred:
		// 凭据本分区对一切数据面凭证关闭：管理员也不例外。
		return false
	default:
		return false
	}
}

// GrantCurlUpload 铸发一把临时上传凭证（面向「只有 curl 的目标机」）。
//
// 身份由 master 背书（username/role 随请求携带）；worker 按 curlUploadPolicy
// 独立复核——即使 master 被攻破，越权申请仍在此被拒。
//
// 目标分区固定为 sync 桶，签发方不可指定；凭证本体是 16 位随机串，
// 只留在 worker 内存（一次上传即焚）。
func (s *Server) GrantCurlUpload(ctx context.Context, req *pb.GrantCurlUploadReq) (*pb.GrantCurlUploadRsp, error) {
	if s.Transfers == nil {
		return &pb.GrantCurlUploadRsp{Ok: false, Message: "直传授权未启用"}, nil
	}
	if !curlUploadPolicy(req.Role, req.Capabilities, req.UseCapabilities) {
		return &pb.GrantCurlUploadRsp{Ok: false, Message: "无权申请临时上传凭证"}, nil
	}
	if s.PublicAddr == "" {
		return &pb.GrantCurlUploadRsp{Ok: false, Message: "本节点未配置数据面地址（public_addr_beacon）"}, nil
	}
	if s.CurlRoute == "" {
		return &pb.GrantCurlUploadRsp{Ok: false, Message: "本节点未配置临时上传端点（curl_route）"}, nil
	}

	ttl := time.Duration(req.TtlSeconds) * time.Second
	if ttl <= 0 {
		ttl = time.Duration(s.CurlKeyTTL) * time.Second
	}
	ttl = clampCurlTTL(ttl)
	credential, id, expires, evicted := s.Transfers.GrantCurl(req.Username, ttl)
	if credential == "" {
		return &pb.GrantCurlUploadRsp{Ok: false, Message: "生成临时上传凭证失败"}, nil
	}
	return &pb.GrantCurlUploadRsp{
		Ok: true, Message: "授权成功", Credential: credential, KeyId: id,
		UploadUrl: s.curlUploadURL(credential), Expires: expires, Evicted: evicted,
	}, nil
}

// curlUploadURL 拼出目标机可直接使用的上传地址（数据面 + 独立路径段）。
//
// 注意：这个地址里带着凭证本体，**绝不能进日志**。
func (s *Server) curlUploadURL(token string) string {
	base := strings.TrimRight(workersdk.BrowserURL(s.PublicAddr), "/")
	return base + "/api/v1/curl/" + s.CurlRoute + "?key=" + url.QueryEscape(token)
}

// ListCurlUploads 列出存活的临时上传凭证（**不含凭证本体**）。
func (s *Server) ListCurlUploads(ctx context.Context, req *pb.ListCurlUploadsReq) (*pb.ListCurlUploadsRsp, error) {
	out := &pb.ListCurlUploadsRsp{}
	if s.Transfers == nil {
		return out, nil
	}
	now := time.Now()
	for _, g := range s.Transfers.ListCurl() {
		state := "active"
		if now.After(g.ExpiresAt) {
			state = "expired"
		}
		out.Items = append(out.Items, &pb.CurlUploadMsg{
			Id: g.ID, Username: g.Username,
			CreatedAt: g.CreatedAt.Unix(), Expires: g.ExpiresAt.Unix(), State: state,
		})
	}
	return out, nil
}

// RevokeCurlUpload 按凭证标识撤销一把尚未使用的临时上传凭证。
func (s *Server) RevokeCurlUpload(ctx context.Context, req *pb.RevokeCurlUploadReq) (*pb.Ack, error) {
	if s.Transfers == nil {
		return &pb.Ack{Ok: false, Message: "直传授权未启用"}, nil
	}
	if !s.Transfers.RevokeCurl(req.Id) {
		return &pb.Ack{Ok: false, Message: "凭证不存在或已被使用"}, nil
	}
	return &pb.Ack{Ok: true}, nil
}

// curlKeyTTLMin / curlKeyTTLMax 是临时上传凭证有效期的钳制区间（秒）。
//
// 这类凭证一旦泄露就是一条可写入口，存活时间越短越好；同时也不该短到
// 操作员还没把命令贴到目标机上就过期。
const (
	curlKeyTTLMin = 60
	curlKeyTTLMax = 3600
)

// clampCurlTTL 把有效期钳制到 [1 分钟, 1 小时]。
func clampCurlTTL(ttl time.Duration) time.Duration {
	if ttl < curlKeyTTLMin*time.Second {
		return curlKeyTTLMin * time.Second
	}
	if ttl > curlKeyTTLMax*time.Second {
		return curlKeyTTLMax * time.Second
	}
	return ttl
}

// curlUploadPolicy 是临时上传凭证的权限天花板：调用方须持有文件管理的操作权限点。
//
// 这一层复核独立于 master——master 被攻破并伪造越权申请时，worker 同样按清单拒绝。
// 它**不复用** operatorPolicy：后者是「分区 × 方向」矩阵，且明确禁止向 sync 桶
// PUSH（那是被控端回传专用）；临时上传凭证是第三类凭证，固定只写 sync 桶。
//
// 旧版 master 不下发清单（use_capabilities=false）时，回落到按角色名的既有判定。
func curlUploadPolicy(role string, capabilities []string, useCapabilities bool) bool {
	if useCapabilities {
		for _, c := range capabilities {
			if c == perm.KeyFileOp {
				return true
			}
		}
		return false
	}
	return role == "admin" || role == "operator"
}

// GetStatus 返回节点状态（master 探活与添加节点时的身份/公开端点发现）。
func (s *Server) GetStatus(ctx context.Context, _ *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{
		Name:          s.Name,
		Kind:          "file",
		Spec:          Spec,
		Version:       s.Version,
		UptimeSeconds: int64(time.Since(s.Started).Seconds()),
		DetailJson:    s.statusJSON(),
		MetaJson: workersdk.MarshalFileMeta(workersdk.FileMeta{
			APIAddr:          s.APIAddr,
			PublicAddrAPI:    s.PublicAddrAPI,
			PublicAddrBeacon: s.PublicAddr,
			Routes:           s.Routes,
			Features:         s.features(),
		}),
		CapabilityJson: workersdk.BuiltinCapabilityJSON(workersdk.CapKindFile),
	}, nil
}

// features 返回节点自述的行为特征。
//
// cred_store_v1 只在凭据本已装配时声明——master 据此 fail-closed 地判定能否
// 编排凭据消费（未声明即提示「文件节点未升级」，不写台账离线原因）。
func (s *Server) features() []string {
	out := []string{workersdk.FeatureCredHandshakeV1, workersdk.FeatureFsProtoV2}
	if s.Creds != nil {
		out = append(out, workersdk.FeatureCredStoreV1)
	}
	return out
}

// statusJSON 汇总各分区用量与系统摘要（透传给前端）。
func (s *Server) statusJSON() string {
	type usage struct {
		Bucket string `json:"bucket"`
		Count  int    `json:"count"`
		Bytes  int64  `json:"bytes"`
	}
	out := make([]usage, 0, len(storage.Buckets))
	for _, b := range storage.Buckets {
		objs, err := s.Storage.List(b, "")
		if err != nil {
			continue
		}
		u := usage{Bucket: b, Count: len(objs)}
		for _, o := range objs {
			u.Bytes += o.Size
		}
		out = append(out, u)
	}
	detail := struct {
		Buckets []usage             `json:"buckets"`
		System  sysinfo.SummaryData `json:"system"`
	}{Buckets: out, System: sysinfo.Summary()}
	raw, _ := json.Marshal(detail)
	return string(raw)
}
