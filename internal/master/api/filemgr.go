package api

// 文件资源管理（fileworker 侧）的控制面代理：元数据浏览/删除/登记走 FileWorkerService
// RPC（proto 化契约，无 HTTP 路径耦合）；文件字节流走 GrantOperatorAccess 临时凭证，
// 浏览器直连文件节点收发（见 docs/rpc-spec.md「操作员直传协议」）。

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/sdk/pluginsdk"
	pb "xuantong/sdk/proto"
)

// 文件桶名（与 fileworker 的 storage 常量一致，属 file/v1 规范约定）。
const (
	bucketSync      = "sync"
	bucketTemp      = "temp"
	bucketPlugin    = "plugin"
	bucketTrojan    = "trojan"
	bucketShellcode = "shellcode"
	bucketFile      = "file" // 存储文件分区：操作员上传的任意文件（持久存放，取件不删源）
)

// kindToBucket 把前端资源类型映射到存储桶。
func kindToBucket(kind string) string {
	switch kind {
	case "sync":
		return bucketSync
	case "temp":
		return bucketTemp
	case "plugin":
		return bucketPlugin
	case "trojan":
		return bucketTrojan
	case "shellcode":
		return bucketShellcode
	case "file":
		return bucketFile
	default:
		return ""
	}
}

// operatorCredentialTTL 是操作员直传凭据的有效期（秒）。
//
// 文件节点的缺省值是 5 分钟，那只够跑完一次小文件收发：慢链路上几十 MB 的
// 产物一次下载都未必跑完，续传更是无从谈起——实现了续传语义却每次都撞上
// 「凭据已过期」等于没做。凭据只绑定一个对象（下载）或一个上传槽位（上传），
// 爆炸半径不随时间增长，取 30 分钟是「大文件 + 弱网」与凭据暴露窗口之间的折中。
const operatorCredentialTTL = 1800

// operatorGrantAllowed 与 fileworker 的 operatorPolicy 同规则预过滤（worker 侧仍独立复核）。
//
// 判定依据是权限点而不是角色名：常规桶（回传/中转/存储文件）的收发需要文件管理
// 的操作权限，插件上传需要文件管理的危险操作权限，后门产物与 shellcode 的下载
// 需要后门生成器的危险操作权限。
func operatorGrantAllowed(bucket, direction string, perms map[string]bool) bool {
	has := func(key string) bool { return perms[key] }
	switch bucket {
	case bucketSync:
		return direction == "pull" && has(PermFileOp)
	case bucketTemp, bucketFile:
		return has(PermFileOp)
	case bucketPlugin:
		return (direction == "pull" && has(PermFileOp)) || (direction == "push" && has(PermFileDanger))
	case bucketTrojan, bucketShellcode:
		return direction == "pull" && has(PermImplantDanger)
	default:
		return false
	}
}

// callFile 在所选文件 worker 上执行一次 RPC 调用（按需拨号、用完即关）。
func (h *Handler) callFile(c *gin.Context, fn func(client pb.FileWorkerServiceClient) error) error {
	w, err := h.Registry.ResolveFile(fileWorkerQuery(c))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return h.Registry.CallFile(ctx, w.Name, fn)
}

// grantOperator 向所选文件 worker 申请操作员直连凭证。
func (h *Handler) grantOperator(c *gin.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	var rsp *pb.GrantOperatorAccessRsp
	err := h.callFile(c, func(client pb.FileWorkerServiceClient) error {
		var err error
		rsp, err = client.GrantOperatorAccess(c.Request.Context(), req)
		return err
	})
	if err != nil {
		return nil, err
	}
	if !rsp.Ok {
		return nil, &grantError{rsp.Message}
	}
	return rsp, nil
}

// grantError 把业务失败（Ack.ok=false）包装成 error。
type grantError struct{ msg string }

func (e *grantError) Error() string { return e.msg }

// ---------- 临时访问凭证（操作员直传的编排入口） ----------

// FileGrant 申请文件节点的临时访问凭证（旧文件上传/下载接口的替代）。
// master 校验操作员会话与权限天花板后向文件 worker 铸发短 TTL token，
// 浏览器凭访问凭据直连文件节点收发字节流——文件数据不经 master。
func (h *Handler) FileGrant(c *gin.Context) {
	var params struct {
		Kind      string `json:"kind"`      // 资源类型：sync/temp/plugin/trojan/shellcode
		Direction string `json:"direction"` // pull=下载 / push=上传
		Id        string `json:"id"`        // pull 必填：对象 key（列表项的 id/key）
		Filename  string `json:"filename"`  // push 必填：上传文件名
	}
	c.ShouldBindJSON(&params)
	if params.Direction != "pull" && params.Direction != "push" {
		failJSON(c, 400, "参数错误！")
		return
	}
	bucket := kindToBucket(params.Kind)
	if bucket == "" || (params.Direction == "pull" && params.Id == "") ||
		(params.Direction == "push" && params.Filename == "") {
		failJSON(c, 400, "参数错误！")
		return
	}
	if !operatorGrantAllowed(bucket, params.Direction, h.permsOf(c)) {
		failJSON(c, 403, "无权访问该分区！")
		return
	}

	// 上传方向的对象 key 一律由文件节点生成（见 file-transfer 能力的
	// 「上传方向由服务端生成对象 key」）：这里 MUST NOT 把请求里的 id 透传下去，
	// 否则调用方可以指定他人文件的 key 并就地覆盖它。
	objectKey := params.Id
	if params.Direction == "push" {
		objectKey = ""
	}
	rsp, err := h.grantOperator(c, &pb.GrantOperatorAccessReq{
		Username: h.currentUser(c), Role: h.currentRole(c),
		Bucket: bucket, Direction: dirOf(params.Direction),
		ObjectKey: objectKey, Filename: params.Filename,
		// 显式约定有效期：操作员面支持断点续传，凭证必须活得比一次完整的
		// 大文件收发长（文件节点缺省 5 分钟只够小文件）。
		TtlSeconds: operatorCredentialTTL,
		// 随请求带上调用方的权限点清单：文件节点独立复核这一层，
		// master 被攻破也放不下越权的直传凭证。
		Capabilities: h.permKeysOfRequest(c), UseCapabilities: true,
	})
	if err != nil {
		h.log(c.FullPath(), "签发访问凭证失败！"+err.Error())
		failJSON(c, 500, "文件节点授权失败："+err.Error())
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "授权成功！", "data": gin.H{
		"credential": rsp.Credential,
		"api_addr":   rsp.ApiAddr,
		"object_key": rsp.ObjectKey,
		"expires":    rsp.Expires,
	}})
}

// dirOf 把前端方向参数转成 proto 枚举。
func dirOf(direction string) pb.TransferDirection {
	if direction == "push" {
		return pb.TransferDirection_TRANSFER_PUSH
	}
	return pb.TransferDirection_TRANSFER_PULL
}

// ---------- 元数据浏览（经 RPC，回显 JSON 与旧版逐字段一致） ----------

// listFileMeta 按类型拉取元数据并回显。
func (h *Handler) listFileMeta(c *gin.Context, kind pb.FileMetaKind, echo func([]*pb.FileMetaMsg) any, okMsg string) {
	var rsp *pb.ListFileMetaRsp
	err := h.callFile(c, func(client pb.FileWorkerServiceClient) error {
		var err error
		rsp, err = client.ListFileMeta(c.Request.Context(), &pb.ListFileMetaReq{Kind: kind})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "查询元数据失败！"+err.Error())
		failJSON(c, 500, "文件节点不可用")
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": okMsg, "data": echo(rsp.Items)})
}

// SyncList 列出后门回传的文件（旧 /c2/syncfilelist，改经 RPC）。
func (h *Handler) SyncList(c *gin.Context) {
	h.listFileMeta(c, pb.FileMetaKind_FILE_META_SYNC, func(items []*pb.FileMetaMsg) any {
		out := make([]gin.H, 0, len(items))
		for _, it := range items {
			out = append(out, gin.H{"id": it.Id, "filename": it.Filename,
				"path": it.Key, "size": it.SizeText, "sync_file_time": it.Time})
		}
		return out
	}, "获取数据成功！")
}

// PluginList 列出插件（旧 /c2/getallplugin，改经 RPC）。
func (h *Handler) PluginList(c *gin.Context) {
	h.listFileMeta(c, pb.FileMetaKind_FILE_META_PLUGIN, func(items []*pb.FileMetaMsg) any {
		out := make([]gin.H, 0, len(items))
		for _, it := range items {
			// Extra 格式：pluginname|filetype|executor|version|author|descript|arch|category
			// （前 6 段是既有字段；第 7 段架构、第 8 段分类。旧记录段数不足时补空。）
			p := strings.Split(it.Extra, "|")
			for len(p) < 8 {
				p = append(p, "")
			}
			var manifest any
			if strings.TrimSpace(it.Manifest) != "" && json.Valid([]byte(it.Manifest)) {
				manifest = json.RawMessage(it.Manifest)
			}
			category := pluginsdk.CategoryID(p[7])
			out = append(out, gin.H{"id": it.Id, "pluginname": p[0], "filename": it.Filename,
				"filetype": p[1], "executor": p[2], "version": p[3], "author": p[4],
				"descript": p[5], "arch": p[6], "category": category,
				"category_label": pluginsdk.CategoryLabel(category),
				"manifest":       manifest, "plugin_time": it.Time})
		}
		return out
	}, "查询成功！")
}

// PluginCategories 返回插件分类目录（控制台只读视图，不依赖 worker、不写审计）。
//
// 分类目录的唯一事实来源是插件 SDK；master 只做透传，避免前端与后端各维护一份。
func (h *Handler) PluginCategories(c *gin.Context) {
	c.JSON(200, gin.H{"code": 200, "message": "查询成功！", "data": pluginsdk.Categories()})
}

// TrojanList 列出后门产物（旧 /c2/getalltrojan，改经 RPC）。
func (h *Handler) TrojanList(c *gin.Context) {
	h.listFileMeta(c, pb.FileMetaKind_FILE_META_TROJAN, func(items []*pb.FileMetaMsg) any {
		out := make([]gin.H, 0, len(items))
		for _, it := range items {
			user, typ, salt := "", "", ""
			// Extra 格式：user|type|payload_salt（第三段是载荷标识）
			if p := strings.SplitN(it.Extra, "|", 3); len(p) == 3 {
				user, typ, salt = p[0], p[1], p[2]
			} else if p := strings.SplitN(it.Extra, "|", 2); len(p) == 2 {
				user, typ = p[0], p[1]
			}
			out = append(out, gin.H{"id": it.Id, "object_key": it.Key, "filename": it.Filename, "size": it.SizeText,
				"user": user, "type": typ, "payload_salt": salt, "trojan_time": it.Time})
		}
		return out
	}, "获取数据成功！")
}

// ---------- 元数据删除（经 RPC） ----------

// deleteFileMeta 删除元数据及其对象（统一走 worker 侧 DeleteFileMeta）。
func (h *Handler) deleteFileMeta(c *gin.Context, kind pb.FileMetaKind, id, okMsg string) {
	if !h.requirePerm(c, PermFileDanger) {
		return
	}
	var ack *pb.Ack
	err := h.callFile(c, func(client pb.FileWorkerServiceClient) error {
		var err error
		ack, err = client.DeleteFileMeta(c.Request.Context(), &pb.DeleteFileMetaReq{Kind: kind, Id: id})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "删除元数据失败！"+err.Error())
		failJSON(c, 500, "文件节点不可用")
		return
	}
	if !ack.Ok {
		failJSON(c, 500, ack.Message)
		return
	}
	okJSON(c, okMsg)
}

// SyncFileDel 删除回传文件（旧 /c2/syncfiledel）。
func (h *Handler) SyncFileDel(c *gin.Context) {
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.deleteFileMeta(c, pb.FileMetaKind_FILE_META_SYNC, params.Id, "删除成功！")
}

// PluginDelete 删除插件（旧 /c2/delplugin）。
func (h *Handler) PluginDelete(c *gin.Context) {
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.deleteFileMeta(c, pb.FileMetaKind_FILE_META_PLUGIN, params.Id, "删除插件成功！")
}

// TrojanDel 删除后门产物（旧 /c2/deltrojan）。
func (h *Handler) TrojanDel(c *gin.Context) {
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.deleteFileMeta(c, pb.FileMetaKind_FILE_META_TROJAN, params.Id, "删除成功！")
}

// ---------- 存储文件分区（操作员上传的任意文件） ----------

// FileStoreList 列出所选文件节点的存储文件（POST /c2/filelist）。
// 对所有已登录操作员开放：文件管理页与主机详情页的选文件弹窗都用它。
//
// 存储文件的主键即对象 key（与回传文件不同——回传文件主键与对象 key 是两个标识）。
func (h *Handler) FileStoreList(c *gin.Context) {
	h.listFileMeta(c, pb.FileMetaKind_FILE_META_FILE, func(items []*pb.FileMetaMsg) any {
		out := make([]gin.H, 0, len(items))
		for _, it := range items {
			out = append(out, gin.H{"id": it.Id, "filename": it.Filename, "path": it.Key,
				"size": it.SizeText, "user": it.Extra, "upload_time": it.Time})
		}
		return out
	}, "获取数据成功！")
}

// FileRegister 登记存储文件元数据（POST /c2/fileinfo）。
// 浏览器直传完成后调用：master 补上操作员身份后转给文件节点登记。
func (h *Handler) FileRegister(c *gin.Context) {
	var params struct {
		Filetime string `json:"filetime"` // 对象 key（服务端生成）
		Filename string `json:"filename"`
	}
	c.ShouldBindJSON(&params)
	if params.Filetime == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	var ack *pb.Ack
	err := h.callFile(c, func(client pb.FileWorkerServiceClient) error {
		var err error
		ack, err = client.RegisterFileMeta(c.Request.Context(), &pb.RegisterFileMetaReq{
			Kind: pb.FileMetaKind_FILE_META_FILE, Id: params.Filetime,
			Filename: params.Filename, Extra: h.currentUser(c),
		})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "登记存储文件失败！"+err.Error())
		failJSON(c, 500, "文件节点不可用")
		return
	}
	if !ack.Ok {
		failJSON(c, 500, ack.Message)
		return
	}
	okJSON(c, "登记成功！")
}

// FileDelete 删除存储文件及其对象（POST /c2/filedel，限 admin）。
func (h *Handler) FileDelete(c *gin.Context) {
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.deleteFileMeta(c, pb.FileMetaKind_FILE_META_FILE, params.Id, "删除成功！")
}

// ---------- 上传收尾（直传完成后经 RPC 登记/加工） ----------

// PluginInfo 插件包加工收尾（旧 /c2/plugininfo）：解包 temp 对象并登记插件。
func (h *Handler) PluginInfo(c *gin.Context) {
	if !h.requirePerm(c, PermFileDanger) {
		return
	}
	var params struct {
		Filetime string `json:"filetime"`
	}
	c.ShouldBindJSON(&params)
	if params.Filetime == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	var ack *pb.Ack
	err := h.callFile(c, func(client pb.FileWorkerServiceClient) error {
		var err error
		ack, err = client.ProcessPlugin(c.Request.Context(), &pb.ProcessPluginReq{ObjectKey: params.Filetime})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "加工插件包失败！"+err.Error())
		failJSON(c, 500, "文件节点不可用")
		return
	}
	if !ack.Ok {
		failJSON(c, 500, ack.Message)
		return
	}
	okJSON(c, ack.Message)
}
