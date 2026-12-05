package api

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"xuantong/internal/master/registry"
	"xuantong/sdk/workersdk"

	pb "xuantong/sdk/proto"
)

// capDataPlaneKey 是后门「能接收并使用终端面会话密钥」的能力标识。
//
// 该标识只覆盖终端面（0xB3 的 32 位会话密钥）；文件面的会话密钥由数据面
// 握手现场签发，文件类任务改用 capFileCredHandshake 判定。
const capDataPlaneKey = workersdk.FeatureDPKeyV1 // dp_key_v1

// capProxyStreamKey 是后门「能接收并使用代理面 per-stream 密钥」的能力标识。
//
// 该标识只覆盖代理面（0xB5）；数据帧密钥由代理节点按 stream 铸发并经控制帧
// 下发，后端缺这项能力时与新代理节点不再互通。
const capProxyStreamKey = workersdk.FeatureProxyStreamKeyV1 // proxy_stream_key_v1

// credHeader 是操作员直连面承载访问凭据的请求头（与文件节点同名）。
//
// 凭据只经请求头传递：查询串会被浏览器历史、代理日志与 Referer 留存。
const credHeader = "X-VB-Cred"

// capFileCredHandshake 是后门「支持文件节点凭据握手」的能力标识。
//
// 文件数据面的会话密钥由握手现场签发，后门必须先能完成握手才能用文件通道；
// 缺这项能力的后门与新文件节点不再互通，master 据此提前拦截。
const capFileCredHandshake = "file_cred_v1"

// capFileProtoV2 是后门「支持文件面协议 v2」的能力标识。
//
// 文件面协议（统一帧 + 认证加密）是破坏性切换：协议 v2 之前的后门与新文件
// 节点不再互通，master 据此提前拦截，不让操作员白等一次失败的任务。
const capFileProtoV2 = "file_proto_v2"

// capBofPeV1 是后门「支持 bof-pe（整 PE 映像内存加载）」的能力标识。
//
// PE 加载器只存在于新版后门；旧后门收到 filetype=pe 会按普通插件落盘执行，
// 结果必然失败，master 据此提前拦截并提示重新编译部署。
const capBofPeV1 = "bof_pe_v1"

// checkFileProtoV2 校验主机与文件节点都支持文件面协议 v2。
//
// 返回业务码与可读原因（码为 0 表示通过）。
func checkFileProtoV2(info *pb.HostInfoMsg, features []string) (int, string) {
	if !hasHostCap(info, capFileProtoV2) {
		return 400, "目标后门不支持文件面协议 v2，请重新编译并部署载荷后重试"
	}
	if !hasFeature(features, workersdk.FeatureFsProtoV2) {
		return 400, "所选文件节点不支持文件面协议 v2，请升级节点并在节点管理执行一次探活"
	}
	return 0, ""
}

// hasHostCap 判断主机 caps（逗号分隔）是否含某项能力。
// 精确匹配逗号分隔项，避免 "dp_key_v1x" 这类前缀误命中。
func hasHostCap(info *pb.HostInfoMsg, cap string) bool {
	if info == nil || cap == "" {
		return false
	}
	for _, item := range strings.Split(info.GetCaps(), ",") {
		if strings.TrimSpace(item) == cap {
			return true
		}
	}
	return false
}

// hasFeature 判断节点自述的 features 是否含某项特征。
func hasFeature(features []string, feature string) bool {
	for _, item := range features {
		if item == feature {
			return true
		}
	}
	return false
}

// hostInfo 取主机信息。master 不落主机数据，平台/caps 都要向归属的
// http_bind_worker 现查。
func (h *Handler) hostInfo(ctx context.Context, hostID string) (*pb.HostInfoMsg, error) {
	var info *pb.HostInfoMsg
	err := h.callHost(ctx, hostID, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		info, err = client.GetHostInfo(ctx, &pb.HostIdReq{HostId: hostID})
		return err
	})
	return info, err
}

// fileNodeFeatures 返回文件节点自述的 features（节点不存在时为空）。
func (h *Handler) fileNodeFeatures(name string) []string {
	fw, err := h.Registry.ResolveFile(name)
	if err != nil {
		return nil
	}
	return workersdk.ParseFileMeta(fw.MetaJSON).Features
}

// checkFileTaskHost 校验文件类任务（投递 / 回传）的目标主机与所选文件节点：
// 主机在线、主机与文件节点都支持凭据握手。返回主机信息供凭据有效期计算。
//
// 校验 MUST 在铸发凭据之前完成：文件节点的内存授权表容量有限（缺省 100 把、
// 四类凭据共享），铸出去收不回的凭据会挤掉正在等待被控端取件的有效凭据。
//
// 主机信息取不到时返回 500 而不是版本不匹配：探测失败不该把原因换成
// 「版本过旧」，那会让操作员去查错方向。
func (h *Handler) checkFileTaskHost(ctx context.Context, hostID, fileWorkerName string) (*pb.HostInfoMsg, int, string) {
	if hostID == "" {
		return nil, 400, "目标主机无效"
	}
	info, err := h.hostInfo(ctx, hostID)
	if err != nil || info == nil {
		if errors.Is(err, registry.ErrHostNotFound) {
			return nil, 400, "主机不存在或未归属任何监听器节点"
		}
		return nil, 500, "查询主机信息错误"
	}
	if !info.GetOnline() {
		return nil, 400, "主机不在线"
	}
	if !hasHostCap(info, capFileCredHandshake) {
		return nil, 400, "目标后门不支持凭据握手，请重新编译并部署载荷后重试"
	}
	if !hasFeature(h.fileNodeFeatures(fileWorkerName), workersdk.FeatureCredHandshakeV1) {
		return nil, 400, "所选文件节点不支持凭据握手，请升级文件节点并在节点管理执行一次探活"
	}
	// 文件面协议 v2 是破坏性切换：双方能力必须同时具备。
	if code, msg := checkFileProtoV2(info, h.fileNodeFeatures(fileWorkerName)); code != 0 {
		return nil, code, msg
	}
	return info, 0, ""
}

// credentialTTL 按主机心跳间隔放大一次性凭据有效期，限制在 900–3600 秒。
//
// 凭据要被被控端在下一次心跳取走，休眠越长需要的窗口越长；下限 15 分钟、
// 上限 1 小时，避免凭据长期留在节点内存。投递、回传、插件加载与注入/克隆
// 共用同一口径——凭据早于取件窗口失效，那次投递就白做了。
func credentialTTL(sleep string) int64 {
	sec, err := strconv.Atoi(strings.TrimSpace(sleep))
	if err != nil || sec <= 0 {
		sec = 300
	}
	ttl := sec * 3
	if ttl < 900 {
		ttl = 900
	}
	if ttl > 3600 {
		ttl = 3600
	}
	return int64(ttl)
}

// nodeFeatures 返回台账里某个节点自述的 features（节点不存在时为空）。
func (h *Handler) nodeFeatures(name string) []string {
	w, err := h.Registry.FindByName(name)
	if err != nil {
		return nil
	}
	switch w.Kind {
	case registry.KindPty:
		return workersdk.ParsePtyMeta(w.MetaJSON).Features
	case registry.KindProxy:
		return workersdk.ParseProxyMeta(w.MetaJSON).Features
	}
	return nil
}

// ensurePtySessionKey 校验目标主机与终端节点都支持终端面会话密钥。
//
// 终端面是破坏性切换：旧后门只会用部署级共享密钥，与新终端节点不再互通。
// master 在编排超级终端会话之前校验双方能力，不匹配即给出可读错误——既不
// 建立会话，也不做静默回落。
//
// 主机信息查不到时不拦截：主机离线时请求本身会给出「主机不在线」之类的错误，
// 探测失败不该把原因换成版本不匹配。
func (h *Handler) ensurePtySessionKey(hostID, ptyWorkerName string) error {
	if hostID == "" {
		return errors.New("目标主机无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	info, err := h.hostInfo(ctx, hostID)
	if err != nil || info == nil {
		return nil
	}
	if !hasHostCap(info, capDataPlaneKey) {
		return errors.New("目标后门不支持终端面会话密钥，请重新编译并部署载荷后重试")
	}
	if !hasFeature(h.nodeFeatures(ptyWorkerName), workersdk.FeatureDPKeyV1) {
		return errors.New("所选终端节点不支持会话密钥模式，请升级终端节点并在节点管理执行一次探活")
	}
	return nil
}

// ensureProxyStreamKey 校验目标主机与代理节点都支持代理面 per-stream 密钥。
//
// 代理面是破坏性切换：旧后门不会从控制帧接收 per-stream 密钥，与新代理节点
// 不再互通。master 在编排端口转发之前校验双方能力，不匹配即给出可读错误。
//
// 主机信息查不到时不拦截，理由同 ensurePtySessionKey。
func (h *Handler) ensureProxyStreamKey(hostID, proxyWorkerName string) error {
	if hostID == "" {
		return errors.New("目标主机无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	info, err := h.hostInfo(ctx, hostID)
	if err != nil || info == nil {
		return nil
	}
	if !hasHostCap(info, capProxyStreamKey) {
		return errors.New("目标后门不支持代理面流密钥，请重新编译并部署载荷后重试")
	}
	if !hasFeature(h.nodeFeatures(proxyWorkerName), workersdk.FeatureProxyStreamKeyV1) {
		return errors.New("所选代理节点不支持流密钥模式，请升级代理节点并在节点管理执行一次探活")
	}
	return nil
}
