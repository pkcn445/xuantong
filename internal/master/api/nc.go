package api

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// ncHostView 是 nc 反弹主机对前端的呈现形式。
// 字段与前端 normalize.js 的 ncHostView 对应。
type ncHostView struct {
	Id             string `json:"id"`
	RemoteIp       string `json:"remote_ip"`
	RemotePort     int32  `json:"remote_port"`
	ListenPort     int32  `json:"listen_port"`
	ConnectedAt    int64  `json:"connected_at"`
	DisconnectedAt int64  `json:"disconnected_at"`
	Alive          bool   `json:"alive"`
	Remark         string `json:"remark"`
	OccupiedBy     string `json:"occupied_by"`
	BytesIn        int64  `json:"bytes_in"`
}

func toNcHostView(m *pb.NcHostMsg) ncHostView {
	return ncHostView{
		Id: m.GetId(), RemoteIp: m.GetRemoteIp(), RemotePort: m.GetRemotePort(),
		ListenPort: m.GetListenPort(), ConnectedAt: m.GetConnectedAt(),
		DisconnectedAt: m.GetDisconnectedAt(), Alive: m.GetAlive(),
		Remark: m.GetRemark(), OccupiedBy: m.GetOccupiedBy(), BytesIn: m.GetBytesIn(),
	}
}

// ncWorker 解析请求要操作的 nc 节点：
//   - 显式 worker 名优先；
//   - 为空时取台账中最早添加的 nc 节点（前端未显式选择时的缺省目标）。
//
// 失败时已写响应并返回 false。
func (h *Handler) ncWorker(c *gin.Context, name string) (*model.Worker, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		w, err := h.Registry.Default(registry.KindNc)
		if err != nil {
			failJSON(c, 400, "尚无已添加的 NC 监听器节点")
			return nil, false
		}
		return w, true
	}
	w, err := h.Registry.Get(registry.KindNc, name)
	if err != nil {
		failJSON(c, 400, "未添加的 NC 监听器节点："+name)
		return nil, false
	}
	return w, true
}

// ncWorkerFromRequest 取 worker 名：查询参数优先，其次请求体。
func ncWorkerFromRequest(c *gin.Context, bodyWorker string) string {
	if name := c.Query("worker"); name != "" {
		return name
	}
	return bodyWorker
}

// NcHostList 返回所选 nc 节点接管的主机列表（在线优先、上线时间倒序）。
// 查询为只读操作，不写执行日志。
func (h *Handler) NcHostList(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
	}
	_ = c.ShouldBindJSON(&params)

	w, ok := h.ncWorker(c, ncWorkerFromRequest(c, params.Worker))
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rsp *pb.ListNcHostsRsp
	err := h.Registry.CallNc(ctx, w.Name, func(client pb.NcWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListHosts(ctx, &pb.ListNcHostsReq{AliveOnly: false})
		return callErr
	})
	if err != nil {
		h.log(c.FullPath(), "读取 NC 主机列表失败："+err.Error())
		failJSON(c, 500, "NC 监听器节点不可用："+err.Error())
		return
	}

	out := make([]ncHostView, 0, len(rsp.GetHosts()))
	for _, m := range rsp.GetHosts() {
		out = append(out, toNcHostView(m))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Alive != out[j].Alive {
			return out[i].Alive
		}
		return out[i].ConnectedAt > out[j].ConnectedAt
	})
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": out})
}

// NcHostRemark 修改 nc 主机备注（空字符串表示清空）。
func (h *Handler) NcHostRemark(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
		Id     string `json:"id"`
		Remark string `json:"remark"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.ncWorker(c, params.Worker)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallNc(ctx, w.Name, func(client pb.NcWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.SetHostRemark(ctx, &pb.NcHostRemarkReq{
			HostId: params.Id, Remark: params.Remark,
		})
		return callErr
	})
	if err != nil {
		h.auditNc(c, model.AuditActionNcRemark, params.Id,
			"修改 NC 主机备注失败（节点 "+w.Name+"）："+err.Error(), false, err.Error())
		failJSON(c, 500, "NC 监听器节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "保存备注失败")
		h.auditNc(c, model.AuditActionNcRemark, params.Id,
			"修改 NC 主机备注失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditNc(c, model.AuditActionNcRemark, params.Id,
		"修改 NC 主机备注（节点 "+w.Name+"）："+params.Remark, true, "")
	okJSON(c, "备注已保存！")
}

// NcHostClose 下线一条在线 nc 主机（关闭裸 TCP 并置离线）。
func (h *Handler) NcHostClose(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
		Id     string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.ncWorker(c, params.Worker)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallNc(ctx, w.Name, func(client pb.NcWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.CloseHost(ctx, &pb.NcHostIdReq{HostId: params.Id})
		return callErr
	})
	if err != nil {
		h.auditNc(c, model.AuditActionNcClose, params.Id,
			"下线 NC 主机失败（节点 "+w.Name+"）："+err.Error(), false, err.Error())
		failJSON(c, 500, "NC 监听器节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "下线失败")
		h.auditNc(c, model.AuditActionNcClose, params.Id,
			"下线 NC 主机失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditNc(c, model.AuditActionNcClose, params.Id,
		"下线 NC 主机（节点 "+w.Name+"）", true, "")
	okJSON(c, "主机已下线！")
}

// NcHostRemove 删除一条离线 nc 主机记录。
func (h *Handler) NcHostRemove(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
		Id     string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.ncWorker(c, params.Worker)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallNc(ctx, w.Name, func(client pb.NcWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.RemoveHost(ctx, &pb.NcHostIdReq{HostId: params.Id})
		return callErr
	})
	if err != nil {
		h.auditNc(c, model.AuditActionNcRemove, params.Id,
			"删除 NC 主机记录失败（节点 "+w.Name+"）："+err.Error(), false, err.Error())
		failJSON(c, 500, "NC 监听器节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "删除失败")
		h.auditNc(c, model.AuditActionNcRemove, params.Id,
			"删除 NC 主机记录失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditNc(c, model.AuditActionNcRemove, params.Id,
		"删除 NC 主机记录（节点 "+w.Name+"）", true, "")
	okJSON(c, "主机记录已删除！")
}

// NcSession 为一条在线 nc 主机申请操作员终端凭证。
//
// master 只做控制面编排：校验节点类型 → 调用 CreateOperatorSession 铸发一次性凭证 →
// 把终端地址与凭证回给浏览器。字节流之后由浏览器直连 nc 节点，不经过 master。
func (h *Handler) NcSession(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
		Id     string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.ncWorker(c, params.Worker)
	if !ok {
		return
	}

	operator := h.currentUser(c)
	role := h.currentRole(c)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var rsp *pb.CreateNcSessionRsp
	err := h.Registry.CallNc(ctx, w.Name, func(client pb.NcWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{
			HostId: params.Id, Username: operator, Role: role,
		})
		return callErr
	})
	if err != nil {
		h.auditNc(c, model.AuditActionNcOpen, params.Id,
			"申请 NC 终端失败（节点 "+w.Name+"）："+err.Error(), false, err.Error())
		failJSON(c, 500, "NC 监听器节点不可用："+err.Error())
		return
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "NC 节点拒绝建立终端会话"
		if rsp != nil && rsp.GetMessage() != "" {
			msg = rsp.GetMessage()
		}
		h.auditNc(c, model.AuditActionNcOpen, params.Id,
			"申请 NC 终端失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	if rsp.GetWsAddr() == "" || rsp.GetOperatorToken() == "" {
		msg := "NC 节点返回的会话信息不完整"
		h.auditNc(c, model.AuditActionNcOpen, params.Id,
			"申请 NC 终端失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 500, msg)
		return
	}

	h.auditNc(c, model.AuditActionNcOpen, params.Id,
		"为 NC 主机 "+params.Id+" 建立终端会话（节点 "+w.Name+"）", true, "")
	c.JSON(200, gin.H{
		"code":    200,
		"message": "会话已建立",
		"data": gin.H{
			"host_id":        rsp.GetHostId(),
			"ws_addr":        rsp.GetWsAddr(),
			"operator_token": rsp.GetOperatorToken(),
			"expires":        rsp.GetExpires(),
		},
	})
}

// auditNc 记录 NC 操作审计：执行日志（谁、哪个节点、哪条主机）+ 系统日志。
// content 与 message 不得包含操作员凭证或终端 ws 地址。
func (h *Handler) auditNc(c *gin.Context, action, hostID, content string, ok bool, message string) {
	if !ok && message == "" {
		message = content
	}
	h.audit(c, action, "nc_host", hostID, hostID, content, ok, message)
	h.log(c.FullPath(), content)
}

// ncAckMessage 提取 Ack 的可读失败消息。
func ncAckMessage(ack *pb.Ack, fallback string) string {
	if ack != nil && ack.GetMessage() != "" {
		return ack.GetMessage()
	}
	return fallback
}
