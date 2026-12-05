package api

import (
	"context"
	"encoding/json"
	"log"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/pkg/model"
	"xuantong/pkg/taskredact"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
	"xuantong/sdk/workersdk"
)

// echoJSON 原样返回端点侧的任务记录（前端字段与旧版一致）。
func echoTaskList(c *gin.Context, results []*pb.TaskResult) {
	type taskItem struct {
		Id          string `json:"id"`
		Username    string `json:"username"`
		Type        string `json:"type"`
		Action      string `json:"action"`
		Summary     string `json:"summary"`
		TaskContent string `json:"task_content"`
		Result      string `json:"result"`
		TaskTime    int64  `json:"task_time"`
	}
	out := make([]taskItem, 0, len(results))
	for _, r := range results {
		action, summary := taskSummary(r.Type, r.Content)
		out = append(out, taskItem{
			Id: r.Id, Username: r.Username, Type: r.Type,
			Action: action, Summary: summary,
			TaskContent: redactTaskContent(r.Type, r.Content), Result: r.Result, TaskTime: r.Time,
		})
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功", "data": out})
}

// redactTaskContent 在返回给前端前隐藏任务内容里的凭证类字段。
//
// 脱敏规则放在共享包 pkg/taskredact：监听器节点落库时用同一套规则摘掉凭据，
// 两侧共用一张表，避免各自维护后漂移。
func redactTaskContent(taskType, content string) string {
	return taskredact.ForDisplay(taskType, content)
}

// ExecCommand 下发主机后门指令（/c2/cmd）。
//
// 整行指令由主机所属监听器节点解析与翻译；master 只做校验、透传与结果渲染。
// 节点未实现 HostExec 时返回可读错误（不回落为 shell 任务、不写离线原因）。
func (h *Handler) ExecCommand(c *gin.Context) {
	var params struct {
		Id  string `json:"id"`
		CMD string `json:"cmd"`
	}
	c.ShouldBindJSON(&params)
	line := strings.TrimSpace(params.CMD)
	switch {
	case params.Id == "" || line == "":
		failJSON(c, 400, "参数错误！")
		return
	case len(line) > workersdk.HostCommandMaxBytes:
		failJSON(c, 400, "指令过长！")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), h.rpcTimeout())
	defer cancel()

	var rsp *pb.HostExecRsp
	err := h.callHostOptional(ctx, params.Id, func(client pb.ListenerWorkerServiceClient) error {
		var e error
		rsp, e = client.HostExec(ctx, &pb.HostExecReq{
			HostId: params.Id, Command: line, Operator: h.currentUser(c),
		})
		return e
	})
	switch {
	case grpcstatus.Code(err) == codes.Unimplemented:
		h.log(c.FullPath(), "主机指令未实现："+params.Id)
		failJSON(c, 400, "节点未实现主机指令")
		return
	case err != nil:
		h.log(c.FullPath(), "主机指令下发失败："+err.Error())
		failJSON(c, 400, "主机所在节点不可用")
		return
	case rsp == nil:
		failJSON(c, 400, "节点未实现主机指令")
		return
	}
	if !rsp.GetOk() {
		failJSON(c, 400, rsp.GetMessage())
		return
	}

	if rsp.GetQueued() {
		if err := model.RecordTaskStat(time.Now().Format("2006-01-02")); err != nil {
			log.Println("记录任务统计失败：", err)
		}
		resp := gin.H{
			"code": 200, "message": "下达任务成功！请耐心等待任务执行！",
			"queued": true, "type": rsp.GetTaskType(),
		}
		if rsp.GetTaskId() != "" {
			resp["task_id"] = rsp.GetTaskId()
		}
		c.JSON(200, resp)
		return
	}

	msg := "指令执行成功"
	if m := strings.TrimSpace(rsp.GetMessage()); m != "" {
		msg = m
	}
	c.JSON(200, gin.H{"code": 200, "message": msg, "queued": false, "output": rsp.GetOutput()})
}

// GetProcess 获取进程列表（旧 /c2/getproc）。
// fresh=true 下发 0xA2 并回传下发前基线；否则只读缓存，不下发任务。
func (h *Handler) GetProcess(c *gin.Context) {
	var params struct {
		Id    string `json:"id"`
		Fresh string `json:"fresh"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var info *pb.HostInfoMsg
	err := h.callHost(ctx, params.Id, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		info, err = client.GetHostInfo(ctx, &pb.HostIdReq{HostId: params.Id})
		return err
	})
	if err != nil {
		failJSON(c, 500, "查询主机信息错误")
		return
	}
	format, rawJSON, legacy := processCache(info)
	if params.Fresh != "true" {
		// 只读缓存：即使为空也不隐式下发，避免打开面板与显式刷新重复排队。
		c.JSON(200, gin.H{
			"code": 200, "message": "获取数据成功！", "data": legacy,
			"format": format, "process_json": rawJSON, "process_at": info.ProcessAt,
		})
		return
	}
	ok, msg, taskID := h.sendTaskEx(params.Id, "0xA2", "", h.currentUser(c))
	if !ok {
		failJSON(c, 400, msg)
		return
	}
	// fresh 下发时回传下发前基线，供前端判定刷新完成；data 保持旧行为为空串。
	resp := gin.H{
		"code": 200, "message": "下达获取进程列表任务成功！请耐心等待任务执行！", "data": "",
		"format": format, "process_json": rawJSON, "process_at": info.ProcessAt,
	}
	if taskID != "" {
		resp["task_id"] = taskID
	}
	c.JSON(200, resp)
}

// ExecFile 执行主机上的程序（旧 /c2/executefile）。
func (h *Handler) ExecFile(c *gin.Context) {
	var params struct {
		Id       string `json:"id"`
		FilePath string `json:"filepath"`
		Parm     string `json:"parm"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || params.FilePath == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.task(c, params.Id, "0xB2", params.FilePath+"|"+params.Parm)
}

// FileList 列出主机目录（旧 /c2/getfilelist）。
// isupdate=true 强制刷新；否则有缓存直接回缓存。
func (h *Handler) FileList(c *gin.Context) {
	var params struct {
		Id       string `json:"id"`
		Path     string `json:"path"`
		IsUpdate string `json:"isupdate"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	if params.IsUpdate == "true" {
		h.task(c, params.Id, "0xA4", params.Path)
		return
	}
	cached, found, err := h.cachedDir(params.Id, params.Path)
	if err != nil {
		failJSON(c, 500, "查询主机信息错误")
		return
	}
	if found {
		c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": gin.H{"path": params.Path, "content": cached}})
		return
	}
	// 无缓存：下发一次目录列举任务
	ok, msg, taskID := h.sendTaskEx(params.Id, "0xA4", params.Path, h.currentUser(c))
	if !ok {
		failJSON(c, 400, msg)
		return
	}
	resp := gin.H{"code": 200, "message": "下达获取文件目录任务成功！请耐心等待任务执行！", "data": ""}
	if taskID != "" {
		resp["task_id"] = taskID
	}
	c.JSON(200, resp)
}

// FileZip 压缩主机上的文件（旧 /c2/zipfile）。
func (h *Handler) FileZip(c *gin.Context) {
	var params struct {
		Id         string `json:"id"`
		TargetPath string `json:"target_path"`
		SaveName   string `json:"save_name"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || params.TargetPath == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.task(c, params.Id, "0xA9", params.TargetPath+","+filepath.Base(params.SaveName))
}

// FileRename 重命名主机上的文件（旧 /c2/renamefile）。
func (h *Handler) FileRename(c *gin.Context) {
	var params struct {
		Id         string `json:"id"`
		TargetPath string `json:"target_path"`
		NewName    string `json:"new_name"`
		OsType     string `json:"os_type"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || params.TargetPath == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	newPath := joinRemotePath(params.OsType, params.TargetPath, params.NewName)
	h.task(c, params.Id, "0xB0", params.TargetPath+","+newPath)
}

// CreateDir 在主机上创建目录（旧 /c2/createdir）。
func (h *Handler) CreateDir(c *gin.Context) {
	var params struct {
		Id         string `json:"id"`
		TargetPath string `json:"target_path"`
		DirName    string `json:"dir_name"`
		OsType     string `json:"os_type"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || params.TargetPath == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.task(c, params.Id, "0xB1", joinRemoteDir(params.OsType, params.TargetPath, params.DirName))
}

// DelFileOnHost 删除主机上的文件（旧 /c2/delfileonhost）。
func (h *Handler) DelFileOnHost(c *gin.Context) {
	var params struct {
		Id         string `json:"id"`
		TargetPath string `json:"target_path"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || params.TargetPath == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	h.task(c, params.Id, "0xA7", params.TargetPath)
}

// TaskLog 返回某主机的任务执行日志（旧 /c2/gettasklog）。
//
// 可选过滤：task_id（精确任务标识）、type（任务类型码）。过滤条件下推给 worker，
// master 侧再过滤一次，兼容忽略新字段的旧 worker。
func (h *Handler) TaskLog(c *gin.Context) {
	var params struct {
		Id     string `json:"id"`
		TaskId string `json:"task_id"`
		Type   string `json:"type"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	q := taskQuery{TaskID: strings.TrimSpace(params.TaskId), Type: strings.TrimSpace(params.Type)}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var list *pb.TaskResultList
	err := h.callHost(ctx, params.Id, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		list, err = client.GetTaskResults(ctx, &pb.TaskQueryReq{
			HostId: params.Id, TaskId: q.TaskID, Type: q.Type,
		})
		return err
	})
	if err != nil {
		h.log(c.FullPath(), "获取任务结果失败！"+err.Error())
		failJSON(c, 500, "获取数据失败")
		return
	}
	echoTaskList(c, filterTaskResults(list.Results, q))
}

// ClearTaskLog 清除某主机的全部执行日志（旧 /c2/cleartasklog，仅管理员）。
func (h *Handler) ClearTaskLog(c *gin.Context) {
	if !h.requirePerm(c, PermHostDanger) {
		return
	}
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.callHost(ctx, params.Id, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		ack, err = client.ClearTaskResults(ctx, &pb.HostIdReq{HostId: params.Id})
		return err
	})
	if err != nil || !ack.Ok {
		h.log(c.FullPath(), "清除日志失败！")
		failJSON(c, 500, "清除日志错误！")
		return
	}
	okJSON(c, "清除日志成功！")
}

// cachedDir 读端点侧的目录缓存，返回解析后的目录内容。
func (h *Handler) cachedDir(hostID, path string) ([][]string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rsp *pb.HostDirRsp
	err := h.callHost(ctx, hostID, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		rsp, err = client.GetFileDir(ctx, &pb.HostDirReq{HostId: hostID, Path: path})
		return err
	})
	if err != nil || !rsp.Ok {
		return nil, false, nil
	}
	var filedata [][]string
	if err := json.Unmarshal([]byte(rsp.Content), &filedata); err != nil {
		h.log("/master/filedir", "解析目录缓存失败！"+err.Error())
		return nil, false, nil
	}
	return filedata, true, nil
}

// joinRemotePath 按目标系统拼接远端路径（Windows 用反斜杠）。
//
// Linux 目标固定用 "/"（path 包），不随 master 所在平台变化：Windows 上跑的
// master 管理 Linux 主机时，filepath.Join 会产生反斜杠路径。
func joinRemotePath(osType, targetPath, name string) string {
	base := filepath.Base(name)
	if osType == "windows" {
		dir := util.FilePathDirForWin(targetPath)
		return dir + "\\" + base
	}
	return path.Join(path.Dir(targetPath), base)
}

// joinRemoteDir 把新目录名拼到父目录下（建目录语义；targetDir 本身就是目录）。
//
// 与 joinRemotePath 的区别：后者用于重命名/同目录新建，需要先取目标路径的父目录；
// 建目录的入参已经是当前目录，再取一次父目录会把目录建到上一级去。
func joinRemoteDir(osType, targetDir, name string) string {
	base := filepath.Base(name)
	targetDir = strings.TrimRight(targetDir, "\\/")
	if targetDir == "" {
		targetDir = "/"
		if osType == "windows" {
			targetDir = "\\"
		}
	}
	if osType == "windows" {
		return targetDir + "\\" + base
	}
	return path.Join(targetDir, base)
}
