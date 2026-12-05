package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// 内置 http 监听器的敏感载荷键：即使节点菜单漏标 admin_only，master 也按管理员门禁处理。
var sensitivePayloads = map[string]bool{
	"windows_shellcode": true,
	"stager":            true,
	"linux_loader":      true,
}

// builderCapabilityHint 是「节点未声明编译能力」的统一文案。
//
// 这是软提示而不是门控：未声明的旧版本节点可能仍装着完好的编译工具链，
// 硬拒会把能用的节点误杀。生成菜单（GetBuilderMenu）才是编译可用性的
// 权威探测——缺工具链时它返回全禁用菜单并给出原因。
const builderCapabilityHint = "该监听器节点未声明编译能力（未配置编译工具链或版本过旧）"

// supportsBuilder 判断监听器节点是否自述具备编译能力。
//
// 只认台账里 meta_json 的 features：节点自述为准。台账的 features 在
// 添加/探活时刷新——节点升级或运行期补装工具链后要先探活一次才会出现。
func supportsBuilder(w *model.Worker) bool {
	meta := workersdk.ParseHttpMeta(w.MetaJSON)
	for _, f := range meta.Features {
		if f == workersdk.FeatureBuilderV1 {
			return true
		}
	}
	return false
}

// builderHintFor 返回该监听器节点的编译能力提示（已声明则为空串）。
func (h *Handler) builderHintFor(name string) string {
	w, err := h.Registry.Get(registry.KindListener, name)
	if err != nil {
		return ""
	}
	if supportsBuilder(w) {
		return ""
	}
	return builderCapabilityHint
}

// mintArtifactPushGrants 向文件节点申请产物推送所需的一次性凭据。
//
// 后门产物分区必发一把；带常驻副本的载荷（windows / stager）再发一把，
// 并把常驻对象 key 绑死在凭据上（进程注入与克隆链路按 key 直取）。
//
// 凭据 TTL 取 30 分钟：编译在凭据签发之后进行（慢编译可能耗时数分钟），
// 凭据是一次性的，过期只是让这次推送失败，不留任何长期风险。
func (h *Handler) mintArtifactPushGrants(fw *model.Worker, payload string) (*pb.ArtifactPushGrants, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	grant := func(req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
		var rsp *pb.GrantTransferRsp
		err := h.Registry.CallFile(ctx, fw.Name, func(client pb.FileWorkerServiceClient) error {
			var err error
			rsp, err = client.GrantTransfer(ctx, req)
			return err
		})
		if err != nil {
			return nil, err
		}
		if !rsp.Ok {
			return nil, errors.New(rsp.Message)
		}
		return rsp, nil
	}

	trojan, err := grant(&pb.GrantTransferReq{
		Direction:  pb.TransferDirection_TRANSFER_PUSH,
		Bucket:     storage.BucketTrojan,
		TtlSeconds: artifactPushTTLSeconds,
	})
	if err != nil {
		return nil, err
	}
	out := &pb.ArtifactPushGrants{
		BeaconAddr:       trojan.BeaconAddr,
		TrojanCredential: trojan.Credential,
	}
	// 常驻载荷：shellcode 分区按固定 key 存放，凭据绑定该 key。
	if resident := workersdk.ShellcodeResidentKey(payload); resident != "" {
		sc, err := grant(&pb.GrantTransferReq{
			Direction:  pb.TransferDirection_TRANSFER_PUSH,
			Bucket:     storage.BucketShellcode,
			ObjectKey:  resident,
			TtlSeconds: artifactPushTTLSeconds,
		})
		if err != nil {
			return nil, err
		}
		out.ShellcodeCredential = sc.Credential
	}
	return out, nil
}

// artifactPushTTLSeconds 是产物推送凭据的有效期（秒）。
const artifactPushTTLSeconds = 1800

// BuilderMenu 拉取所选监听器节点的标准五段式生成参数菜单。
// 只读接口，不写执行日志。
func (h *Handler) BuilderMenu(c *gin.Context) {
	var req struct {
		OS   string `json:"os"`
		Arch string `json:"arch"`
	}
	_ = c.ShouldBindJSON(&req)
	name := h.listenerWorkerName(c)
	if name == "" {
		failJSON(c, 500, "尚无已添加的监听器节点")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	menu, legacy, menuMsg, err := h.fetchBuilderMenu(ctx, name, req.OS, req.Arch)
	if err != nil {
		h.log(c.FullPath(), "获取生成参数菜单失败！"+err.Error())
		failJSON(c, 500, "获取生成参数菜单失败："+err.Error())
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": gin.H{
		"worker":        name,
		"legacy_worker": legacy,
		"message":       menuMsg,
		// 编译能力软提示：未声明时给出可读原因，不阻断菜单拉取。
		"capability_hint": h.builderHintFor(name),
		"menu":            menu,
	}})
}

// BuilderGenerate 按菜单键生成载荷。
//
// 生成前重新拉取菜单做服务端校验：payload 必须存在且可用、os/arch 必须在菜单中、
// 编译选项必须存在且可用、特殊参数不得越权；前端提交的 enabled 状态不可信。
func (h *Handler) BuilderGenerate(c *gin.Context) {
	var req struct {
		Payload        string   `json:"payload"`
		OS             string   `json:"os"`
		Arch           string   `json:"arch"`
		CompileOptions []string `json:"compile_options"`
		SpecialParams  string   `json:"special_params"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		failJSON(c, 400, "参数错误！")
		return
	}
	req.Payload = strings.TrimSpace(req.Payload)
	req.OS = strings.TrimSpace(req.OS)
	req.Arch = strings.TrimSpace(req.Arch)
	if req.Payload == "" || req.OS == "" || req.Arch == "" {
		failJSON(c, 400, "载荷、目标系统与架构不能为空")
		return
	}

	httpName := h.listenerWorkerName(c)
	if httpName == "" {
		failJSON(c, 500, "尚无已添加的监听器节点")
		return
	}
	fw, err := h.Registry.ResolveFile(fileWorkerQuery(c))
	if err != nil {
		failJSON(c, 500, err.Error())
		return
	}

	menuCtx, menuCancel := context.WithTimeout(context.Background(), 8*time.Second)
	menu, legacy, menuMsg, err := h.fetchBuilderMenu(menuCtx, httpName, req.OS, req.Arch)
	menuCancel()
	if err != nil {
		h.log(c.FullPath(), "获取生成参数菜单失败！"+err.Error())
		failJSON(c, 500, "获取生成参数菜单失败："+err.Error())
		return
	}
	if legacy {
		failJSON(c, 400, menuMsg)
		return
	}
	if !menu.GetAvailable() {
		if menuMsg == "" {
			menuMsg = "当前监听器没有可用载荷"
		}
		failJSON(c, 400, menuMsg)
		return
	}

	osOpt := findMenuOption(menu.GetTargetOs(), req.OS)
	if osOpt == nil || !osOpt.GetEnabled() {
		failJSON(c, 400, "目标系统不在当前菜单中或不可用，请刷新后重试")
		return
	}
	archOpt := findMenuOption(menu.GetTargetArch(), req.Arch)
	if archOpt == nil || !archOpt.GetEnabled() {
		failJSON(c, 400, "目标架构不在当前菜单中或不可用，请刷新后重试")
		return
	}

	payloadOpt := workersdk.FindPayloadOption(menu, req.Payload)
	if payloadOpt == nil {
		failJSON(c, 400, "不支持的载荷类型："+req.Payload)
		return
	}
	if !payloadOpt.GetEnabled() {
		msg := "载荷不可用：" + req.Payload
		if payloadOpt.GetDisabledReason() != "" {
			msg += "（" + payloadOpt.GetDisabledReason() + "）"
		}
		failJSON(c, 400, msg)
		return
	}
	// 敏感载荷（shellcode / stager / linux loader）需要后门生成器的危险操作权限；
	// 菜单项自带 AdminOnly 标记的同样按此判定。
	if (payloadOpt.GetAdminOnly() || sensitivePayloads[req.Payload]) && !h.hasPerm(c, PermImplantDanger) {
		failJSON(c, 403, "权限不足")
		return
	}

	// 互斥单选组：同组至多选一项（如「文件传输·HTTP / 文件传输·WebSocket」）。
	if err := workersdk.ValidateExclusiveSelection(menu, req.CompileOptions); err != nil {
		failJSON(c, 400, err.Error())
		return
	}
	for _, key := range req.CompileOptions {
		opt := workersdk.FindCompileOption(menu, key)
		if opt == nil {
			failJSON(c, 400, "未知的编译选项："+key)
			return
		}
		if !opt.GetEnabled() {
			msg := "编译选项不可用：" + key
			if opt.GetDisabledReason() != "" {
				msg += "（" + opt.GetDisabledReason() + "）"
			}
			failJSON(c, 400, msg)
			return
		}
	}
	if req.SpecialParams != "" {
		if !menu.GetSpecialParams().GetEnabled() {
			failJSON(c, 400, "当前监听器不支持特殊参数")
			return
		}
		if maxLen := int(menu.GetSpecialParams().GetMaxLength()); maxLen > 0 &&
			utf8.RuneCountInString(req.SpecialParams) > maxLen {
			failJSON(c, 400, fmt.Sprintf("特殊参数超过长度上限（%d 字符）", maxLen))
			return
		}
	}

	yun := ""
	if h.Cfg != nil {
		yun = h.Cfg.Master.BaiduYun
	}
	// 产物推送凭据：master 向文件节点申请，监听器节点凭它把产物经数据面推上去。
	// 凭据由文件节点铸造、只存节点内存、握手即消费——监听器节点拿不到文件节点的
	// 接入密钥，只能做「把这一个产物推进指定分区」这一件事。
	pushGrants, err := h.mintArtifactPushGrants(fw, req.Payload)
	if err != nil {
		h.log(c.FullPath(), "申请产物推送凭据失败！"+err.Error())
		failJSON(c, 500, "申请产物推送凭据失败："+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var rsp *pb.GeneratePayloadRsp
	err = h.Registry.CallListenerOptional(ctx, httpName, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		rsp, err = client.GeneratePayload(ctx, &pb.GeneratePayloadReq{
			Payload:        req.Payload,
			Os:             req.OS,
			Arch:           req.Arch,
			CompileOptions: req.CompileOptions,
			SpecialParams:  req.SpecialParams,
			Fileworker:     fw.Name,
			FileRpcAddr:    fw.Addr,
			FileMetaJson:   fw.MetaJSON,
			Operator:       h.currentUser(c),
			Yun:            yun,
			PushGrants:     pushGrants,
		})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "生成载荷失败！"+err.Error())
		failJSON(c, 500, "生成失败：节点通讯错误")
		return
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "生成失败"
		if rsp != nil && rsp.GetMessage() != "" {
			msg = rsp.GetMessage()
		}
		h.log(c.FullPath(), "生成载荷失败！"+msg)
		failJSON(c, 500, msg)
		return
	}

	recorded := false
	payloadSalt := h.fetchPayloadSalt(fw.Name, rsp.GetObjectKey())
	if rsp.GetArtifactRole() != "" {
		if rsp.GetShellcodeObjectKey() == "" || rsp.GetSha256() == "" {
			h.log(c.FullPath(), "产物缺少常驻 key 或摘要，跳过可注入台账登记")
		} else {
			filename := rsp.GetFilename()
			if filename == "" {
				filename = "payload"
			}
			artifact := model.NewPayloadArtifact(httpName, fw.Name, rsp.GetArtifactRole(),
				rsp.GetShellcodeObjectKey(), filename, rsp.GetSizeBytes(), rsp.GetSha256(),
				h.currentUser(c), time.Now().Unix())
			artifact.PayloadSalt = payloadSalt
			if err := model.DB.Create(artifact).Error; err != nil {
				h.log(c.FullPath(), "写入产物台账失败！"+err.Error())
			} else {
				recorded = true
			}
		}
	}

	c.JSON(200, gin.H{"code": 200, "message": "生成成功！", "data": gin.H{
		"payload":           rsp.GetPayload(),
		"filename":          rsp.GetFilename(),
		"object_key":        rsp.GetObjectKey(),
		"size":              rsp.GetSize(),
		"size_bytes":        rsp.GetSizeBytes(),
		"sha256":            rsp.GetSha256(),
		"artifact_role":     rsp.GetArtifactRole(),
		"artifact_recorded": recorded,
		// 编译能力软提示：未声明时给出可读原因，不阻断生成。
		"capability_hint": h.builderHintFor(httpName),
		// 载荷标识：操作员据此回答"这台主机跑的是哪份产物"。
		"payload_salt": payloadSalt,
	}})
}

// fetchPayloadSalt 从文件节点取回刚生成产物的载荷标识。
//
// 载荷标识由监听器在编译期生成，随产物元数据（Extra 第三段）登记在文件节点：
// gRPC 消息结构不动，master 走一次元数据列表取回。
// 取不到不算失败——产物已经生成好了，缺标识只是少了溯源信息。
func (h *Handler) fetchPayloadSalt(fileworker, objectKey string) string {
	if fileworker == "" || objectKey == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rsp *pb.ListFileMetaRsp
	err := h.Registry.CallFile(ctx, fileworker, func(client pb.FileWorkerServiceClient) error {
		var err error
		rsp, err = client.ListFileMeta(ctx, &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_TROJAN})
		return err
	})
	if err != nil || rsp == nil {
		return ""
	}
	for _, it := range rsp.Items {
		if it == nil || it.Id != objectKey {
			continue
		}
		if p := strings.SplitN(it.Extra, "|", 3); len(p) == 3 {
			return p[2]
		}
	}
	return ""
}

// fetchBuilderMenu 拉取并校验菜单。旧 worker 返回五段全禁用菜单并标记 legacy。
func (h *Handler) fetchBuilderMenu(ctx context.Context, name, osName, arch string) (*pb.BuilderMenu, bool, string, error) {
	var rsp *pb.BuilderMenuRsp
	err := h.Registry.CallListenerOptional(ctx, name, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		rsp, err = client.GetBuilderMenu(ctx, &pb.BuilderMenuReq{Os: osName, Arch: arch})
		return err
	})
	if status.Code(err) == codes.Unimplemented {
		reason := "监听器节点版本过旧，未提供标准生成参数菜单；请升级后使用本页"
		return workersdk.DisabledBuilderMenu(osName, arch, reason), true, reason, nil
	}
	if err != nil {
		return nil, false, "", err
	}
	if rsp == nil || !rsp.GetOk() || rsp.GetMenu() == nil {
		msg := "监听器节点未返回生成参数菜单"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		return nil, false, "", fmt.Errorf("%s", msg)
	}
	if err := workersdk.ValidateBuilderMenu(rsp.GetMenu()); err != nil {
		return nil, false, "", fmt.Errorf("监听器节点返回的生成参数菜单不合法：%w", err)
	}
	return rsp.GetMenu(), false, rsp.GetMessage(), nil
}

func findMenuOption(section *pb.BuilderSection, value string) *pb.BuilderOption {
	if section == nil {
		return nil
	}
	for _, opt := range section.Options {
		if opt != nil && opt.Value == value {
			return opt
		}
	}
	return nil
}
