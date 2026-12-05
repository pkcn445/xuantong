package api

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// 凭据本（平台级凭据资产层）的控制台编排入口。
//
// 凭据密文只存持有它的文件节点（cred 分区对象 + file_cred 元数据行），
// master 只做资源协调：按需拨号文件节点解析，明文在编排内存经手一次，
// 不落库、不进日志。审计只记 id、username、节点名与操作人。
//
// 列表接口只给元数据；明文回显走独立的 /cred/get 接口——操作员主动请求
// 才解封一条，响应里出现一次即止（master 不缓存，页面刷新即失效）。

// credNodeTimeout 是凭据本各操作的单次拨号时限（秒）。
const credNodeTimeout = 8

// CredList 列举文件节点凭据本的元数据（不含明文与密文）。
func (h *Handler) CredList(c *gin.Context) {
	var params struct {
		Fileworker string `json:"fileworker"`
	}
	_ = c.ShouldBindJSON(&params)
	worker := strings.TrimSpace(params.Fileworker)
	if worker == "" {
		failJSON(c, 400, "请指定文件管理节点")
		return
	}
	fw, code, msg := h.resolveCredNode(worker)
	if code != 0 {
		failJSON(c, code, msg)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), credNodeTimeout*time.Second)
	defer cancel()
	var list *pb.CredentialList
	err := h.Registry.CallFileOptional(ctx, fw.Name, func(client pb.FileWorkerServiceClient) error {
		var callErr error
		list, callErr = client.ListCredentials(ctx, &pb.ListCredentialsReq{})
		return callErr
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		failJSON(c, 400, "文件节点未升级，不支持凭据本")
		return
	}
	if err != nil || list == nil {
		failJSON(c, 500, "读取凭据本失败")
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": list.GetCreds()})
}

// CredGet 按需回显一条凭据的明文（操作员主动请求才解封）。
//
// 明文只在这次响应里出现一次：master 不落库、不缓存、不进日志，浏览器侧
// 也不留存（页面刷新即失效）。节点侧仍按既有口径审计这次读取并累计使用
// 次数——回显与横向投递消费共用同一条 GetCredential 通道。
func (h *Handler) CredGet(c *gin.Context) {
	if !h.requirePerm(c, PermHostDanger) {
		return
	}
	var params struct {
		Fileworker string `json:"fileworker"`
		ID         string `json:"id"`
	}
	_ = c.ShouldBindJSON(&params)
	worker, id := strings.TrimSpace(params.Fileworker), strings.TrimSpace(params.ID)
	if worker == "" || id == "" {
		failJSON(c, 400, "请指定文件管理节点与凭据 id")
		return
	}
	fw, code, msg := h.resolveCredNode(worker)
	if code != 0 {
		failJSON(c, code, msg)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), credNodeTimeout*time.Second)
	defer cancel()
	var rsp *pb.CredentialSecretRsp
	err := h.Registry.CallFileOptional(ctx, fw.Name, func(client pb.FileWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.GetCredential(ctx, &pb.GetCredentialReq{Id: id, Operator: h.currentUser(c)})
		return callErr
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		failJSON(c, 400, "文件节点未升级，不支持凭据本")
		return
	}
	if err != nil || rsp == nil || !rsp.GetOk() {
		msg := "读取凭据失败"
		if rsp != nil && rsp.GetMessage() != "" {
			msg = rsp.GetMessage()
		}
		failJSON(c, 400, msg)
		return
	}
	// 审计只记 id、用户名与节点名——明文正文不进任何持久化记录。
	h.audit(c, model.AuditActionCredGet, "worker", fw.Name, id,
		"查看凭据明文 "+id+"（"+rsp.GetUsername()+"）", true, "")
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": gin.H{
		"id":       id,
		"username": rsp.GetUsername(),
		"kind":     rsp.GetKind(),
		"secret":   rsp.GetSecret(),
	}})
}

// CredPut 新增/替换文件节点凭据（不回显明文，只回 id）。
func (h *Handler) CredPut(c *gin.Context) {
	if !h.requirePerm(c, PermHostDanger) {
		return
	}
	var params struct {
		Fileworker string `json:"fileworker"`
		ID         string `json:"id"`
		Username   string `json:"username"`
		Kind       string `json:"kind"`
		Secret     string `json:"secret"`
		Remark     string `json:"remark"`
	}
	_ = c.ShouldBindJSON(&params)
	worker := strings.TrimSpace(params.Fileworker)
	if worker == "" || strings.TrimSpace(params.Username) == "" || params.Secret == "" {
		failJSON(c, 400, "请指定文件管理节点并填写用户名与凭据材料")
		return
	}
	fw, code, msg := h.resolveCredNode(worker)
	if code != 0 {
		failJSON(c, code, msg)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), credNodeTimeout*time.Second)
	defer cancel()
	var ack *pb.CredentialAck
	err := h.Registry.CallFileOptional(ctx, fw.Name, func(client pb.FileWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.PutCredential(ctx, &pb.PutCredentialReq{
			Id: params.ID, Username: params.Username, Kind: params.Kind,
			Secret: params.Secret, Remark: params.Remark, Operator: h.currentUser(c),
		})
		return callErr
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		failJSON(c, 400, "文件节点未升级，不支持凭据本")
		return
	}
	if err != nil || ack == nil || !ack.GetOk() {
		msg := "保存凭据失败"
		if ack != nil && ack.GetMessage() != "" {
			msg = ack.GetMessage()
		}
		failJSON(c, 400, msg)
		return
	}
	h.audit(c, model.AuditActionCredPut, "worker", fw.Name, ack.GetId(),
		"保存凭据 "+ack.GetId()+"（"+params.Username+"）", true, "")
	c.JSON(200, gin.H{"code": 200, "message": "凭据已保存", "data": gin.H{"id": ack.GetId()}})
}

// CredDel 删除文件节点凭据（幂等）。
func (h *Handler) CredDel(c *gin.Context) {
	if !h.requirePerm(c, PermHostDanger) {
		return
	}
	var params struct {
		Fileworker string `json:"fileworker"`
		ID         string `json:"id"`
	}
	_ = c.ShouldBindJSON(&params)
	worker, id := strings.TrimSpace(params.Fileworker), strings.TrimSpace(params.ID)
	if worker == "" || id == "" {
		failJSON(c, 400, "请指定文件管理节点与凭据 id")
		return
	}
	fw, code, msg := h.resolveCredNode(worker)
	if code != 0 {
		failJSON(c, code, msg)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), credNodeTimeout*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallFileOptional(ctx, fw.Name, func(client pb.FileWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.DelCredential(ctx, &pb.DelCredentialReq{Id: id, Operator: h.currentUser(c)})
		return callErr
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		failJSON(c, 400, "文件节点未升级，不支持凭据本")
		return
	}
	if err != nil || ack == nil || !ack.GetOk() {
		msg := "删除凭据失败"
		if ack != nil && ack.GetMessage() != "" {
			msg = ack.GetMessage()
		}
		failJSON(c, 400, msg)
		return
	}
	h.audit(c, model.AuditActionCredDel, "worker", fw.Name, id, "删除凭据 "+id, true, "")
	okJSON(c, "凭据已删除")
}

// resolveCredNode 解析目标文件管理节点，并校验它自述支持凭据本。
//
// 能力探测 fail-closed：节点未声明 cred_store_v1 即提示「未升级」，
// 不写台账离线原因、不改节点在线状态（可选能力探测不污染离线原因的既有口径）。
func (h *Handler) resolveCredNode(name string) (*model.Worker, int, string) {
	fw, err := h.Registry.ResolveFile(name)
	if err != nil {
		return nil, 400, "所选文件管理节点不可用：" + err.Error()
	}
	meta := workersdk.ParseFileMeta(fw.MetaJSON)
	if !hasFeature(meta.Features, workersdk.FeatureCredStoreV1) {
		return nil, 400, "文件节点未升级，不支持凭据本（请升级节点并在节点管理执行一次探活）"
	}
	return fw, 0, ""
}
