package api

// 临时上传凭证（面向「只有 curl 的目标机」）的控制台编排入口。
//
// 操作员在文件管理页给某个文件节点申请一把 16 位一次性凭证，把它连同一条
// curl 命令交给目标机，目标机用 curl 把文件直接推到文件节点的数据面，
// 文件落回传分区，随后在「回传文件」列表里与被控端回传的文件完全同构。
//
// 凭证本体由文件节点铸造并只留在节点内存（受理即焚），master 只是转发：
//   - 创建响应里凭证本体只出现这一次，不进执行日志、MCP 审批记录与调用统计；
//   - 列举接口只回元数据（标识、申请人、时间、状态），永不回显凭证本体；
//   - 字节流只发生在目标机与文件节点之间，不经 master。

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// curlKeyOpID 是临时上传凭证相关操作在能力清单里的操作 id。
//
// master 用它判定目标文件节点是否已支持本能力（老节点的自述清单里没有这一项）。
const curlKeyOpID = "file.curlkey.create"

// curlTTLMin / curlTTLMax 是控制台侧对凭证有效期的钳制区间（秒）。
//
// 与文件节点侧的钳制一致：凭证一旦泄露就是一条可写入口。
const (
	curlTTLMin = 60
	curlTTLMax = 3600
)

// CurlKeyCreate 申请一把临时上传凭证（POST /c2/curlkey/create）。
//
// 返回的凭证本体只在这一次响应里出现——后续只能按标识列举与撤销。
func (h *Handler) CurlKeyCreate(c *gin.Context) {
	if !h.requirePerm(c, PermFileOp) {
		return
	}
	var params struct {
		Fileworker string `json:"fileworker"`  // 目标文件节点名（缺省取最早添加的可用节点）
		TTLSeconds int64  `json:"ttl_seconds"` // 有效期（秒，0 取节点配置）
	}
	c.ShouldBindJSON(&params)

	w, err := h.resolveCurlNode(c, params.Fileworker)
	if err != nil {
		failJSON(c, 400, err.Error())
		return
	}

	ttl := params.TTLSeconds
	if ttl <= 0 {
		ttl = 0 // 取节点配置的缺省有效期
	} else if ttl < curlTTLMin {
		ttl = curlTTLMin
	} else if ttl > curlTTLMax {
		ttl = curlTTLMax
	}

	var rsp *pb.GrantCurlUploadRsp
	err = h.Registry.CallFileOptional(c.Request.Context(), w.Name, func(client pb.FileWorkerServiceClient) error {
		var err error
		rsp, err = client.GrantCurlUpload(c.Request.Context(), &pb.GrantCurlUploadReq{
			Username:   h.currentUser(c),
			Role:       h.currentRole(c),
			TtlSeconds: ttl,
			// 随请求带上调用方的权限点清单：文件节点独立复核这一层，
			// master 被攻破也放不下越权的上传凭证。
			Capabilities: h.permKeysOfRequest(c), UseCapabilities: true,
		})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "申请临时上传凭证失败！"+err.Error())
		failJSON(c, 500, curlRPCErrorMessage(err))
		return
	}
	if !rsp.Ok {
		failJSON(c, 500, rsp.Message)
		return
	}

	c.JSON(200, gin.H{"code": 200, "message": "授权成功！", "data": gin.H{
		"credential": rsp.Credential,
		"key_id":     rsp.KeyId,
		"upload_url": rsp.UploadUrl,
		"expires":    rsp.Expires,
		"file_node":  w.Name,
		"evicted":    rsp.Evicted,
	}})
}

// CurlKeyList 列出目标文件节点上存活的临时上传凭证（POST /c2/curlkey/list）。
//
// 只回元数据：凭证本体不会出现在列举结果里。
func (h *Handler) CurlKeyList(c *gin.Context) {
	if !h.requirePerm(c, PermFileView) {
		return
	}
	var params struct {
		Fileworker string `json:"fileworker"`
	}
	c.ShouldBindJSON(&params)

	w, err := h.resolveCurlNode(c, params.Fileworker)
	if err != nil {
		failJSON(c, 400, err.Error())
		return
	}

	var rsp *pb.ListCurlUploadsRsp
	err = h.Registry.CallFileOptional(c.Request.Context(), w.Name, func(client pb.FileWorkerServiceClient) error {
		var err error
		rsp, err = client.ListCurlUploads(c.Request.Context(), &pb.ListCurlUploadsReq{})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "查询临时上传凭证失败！"+err.Error())
		failJSON(c, 500, curlRPCErrorMessage(err))
		return
	}

	items := make([]gin.H, 0, len(rsp.Items))
	for _, it := range rsp.Items {
		items = append(items, gin.H{
			"key_id": it.Id, "username": it.Username, "state": it.State,
			"created_at": it.CreatedAt, "expires": it.Expires,
			"file_node": w.Name,
		})
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": items})
}

// CurlKeyRevoke 撤销一把临时上传凭证（POST /c2/curlkey/revoke）。
//
// 撤销后该凭证立即不可用；已被用掉的凭证撤销失败（提示已使用）。
func (h *Handler) CurlKeyRevoke(c *gin.Context) {
	if !h.requirePerm(c, PermFileOp) {
		return
	}
	var params struct {
		Fileworker string `json:"fileworker"`
		KeyID      string `json:"key_id"`
	}
	c.ShouldBindJSON(&params)
	if params.KeyID == "" {
		failJSON(c, 400, "参数错误！")
		return
	}

	w, err := h.resolveCurlNode(c, params.Fileworker)
	if err != nil {
		failJSON(c, 400, err.Error())
		return
	}

	var ack *pb.Ack
	err = h.Registry.CallFileOptional(c.Request.Context(), w.Name, func(client pb.FileWorkerServiceClient) error {
		var err error
		ack, err = client.RevokeCurlUpload(c.Request.Context(), &pb.RevokeCurlUploadReq{Id: params.KeyID})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "撤销临时上传凭证失败！"+err.Error())
		failJSON(c, 500, curlRPCErrorMessage(err))
		return
	}
	if !ack.Ok {
		failJSON(c, 500, ack.Message)
		return
	}
	okJSON(c, "撤销成功！")
}

// resolveCurlNode 解析目标文件节点，并确认它支持临时上传凭证。
//
// 未显式指定节点时，优先选「有效能力清单声明了本能力」的那一个——
// 未实现 CurlUploadGranter 的节点实现即使在台账里排在前面也不该被选中。
func (h *Handler) resolveCurlNode(c *gin.Context, name string) (*model.Worker, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fileWorkerQuery(c)
	}
	if name != "" {
		w, err := h.Registry.Get(registry.KindFile, name)
		if err != nil {
			return nil, errors.New("未添加的文件管理节点：" + name)
		}
		if !h.nodeSupportsCurlKey(registry.KindFile, w.Name) {
			return nil, errors.New(curlUnsupportedMessage(w.Spec))
		}
		return w, nil
	}

	// 缺省：在已添加的文件节点里挑一个支持本能力的。
	for _, w := range h.Registry.List(registry.KindFile) {
		if h.nodeSupportsCurlKey(registry.KindFile, w.Name) {
			return &w, nil
		}
	}
	list := h.Registry.List(registry.KindFile)
	if len(list) == 0 {
		return nil, errors.New("尚无已添加的文件管理节点")
	}
	return nil, errors.New(curlUnsupportedMessage(list[0].Spec))
}

// nodeSupportsCurlKey 判断节点的有效能力清单是否声明了临时上传凭证能力。
func (h *Handler) nodeSupportsCurlKey(kind, name string) bool {
	man := h.Registry.EffectiveCapability(kind, name)
	if man == nil {
		return false
	}
	for i := range man.Operations {
		if man.Operations[i].ID == curlKeyOpID {
			return true
		}
	}
	return false
}

// curlUnsupportedMessage 给出节点不支持该可选能力时的可操作提示。
//
// 不写「版本过低」也不暗示规范标识有高低之分：文件节点的规范标识恒为
// file/v1，凭据是否可用取决于节点实现有没有声明这三个可选操作。
func curlUnsupportedMessage(spec string) string {
	if spec == "" {
		spec = "未知"
	}
	return "该文件节点未提供临时上传凭证能力（规范标识 " + spec +
		" 的能力清单未声明该操作），请升级节点实现后在「节点管理」点一次『探活』刷新，或改选其它文件节点"
}

// curlRPCErrorMessage 把 gRPC 错误翻译成可读提示。
//
// 老节点不实现这三个 RPC，返回 UNIMPLEMENTED——直接透出原始错误对操作员没有意义。
func curlRPCErrorMessage(err error) string {
	if st, ok := status.FromError(err); ok && st.Code() == codes.Unimplemented {
		return "文件节点版本过低，不支持临时上传凭证（请升级节点后在「节点管理」点一次『探活」刷新）"
	}
	return "文件节点不可用：" + err.Error()
}
