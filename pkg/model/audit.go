package model

import (
	"errors"
	"log"
	"time"

	"gorm.io/gorm"

	"xuantong/sdk/util"
)

// 执行日志动作标识。master 的审计中间件与显式审计调用共用这一组常量，
// 查询接口据此返回统一的动作标签。
const (
	AuditActionLogin       = "login"
	AuditActionLoginFailed = "login_failed"
	AuditActionLogout      = "logout"

	AuditActionCmd          = "cmd"
	AuditActionProcFake     = "proc_fake"
	AuditActionCloneProcess = "clone_process"
	AuditActionProcKill     = "proc_kill"
	// 插件治理：终止主机上运行中的插件（0xAB kill）。
	AuditActionPluginKill      = "plugin_kill"
	AuditActionInjectShellcode = "inject_shellcode"
	AuditActionExecFile        = "exec_file"
	AuditActionZipFile         = "zip_file"
	AuditActionMkdirHost       = "mkdir_host"
	AuditActionRenameHost      = "rename_host"
	AuditActionDelHostFile     = "del_host_file"
	AuditActionUploadHost      = "upload_host"
	AuditActionDownloadHost    = "download_host"
	AuditActionSetSleep        = "set_sleep"
	AuditActionHostExit        = "host_exit"
	AuditActionHostRemark      = "host_remark"
	AuditActionHostRemove      = "host_remove"
	AuditActionClearTaskLog    = "clear_tasklog"
	AuditActionModServerIP     = "mod_serverip"
	AuditActionModYunFunc      = "mod_yunfunc"

	AuditActionWorkerAdd    = "worker_add"
	AuditActionWorkerRemove = "worker_remove"
	// worker 自动部署器：发起部署与取消部署。部署器已下线，这两个动作值只为
	// 解读历史执行日志行而保留——新日志不再产生这两个动作。
	AuditActionWorkerDeploy       = "worker_deploy"
	AuditActionWorkerDeployCancel = "worker_deploy_cancel"
	// 监听器节点控制台：日志只记命令行与结果，绝不记命令输出正文——
	// 输出内容由节点开发者的命令决定，无法保证不含敏感材料。
	AuditActionWorkerConsoleExec = "worker_console_exec"

	// 横向链路。
	AuditActionLateralCreate = "lateral_create"
	AuditActionLateralStart  = "lateral_start"
	AuditActionLateralClose  = "lateral_close"
	AuditActionLateralRemove = "lateral_remove"
	AuditActionLateralExec   = "lateral_exec"

	// 凭据本（持有方为文件节点）。
	AuditActionCredPut = "cred_put"
	AuditActionCredDel = "cred_del"
	// 明文回显：只记凭据 id、用户名、节点名与操作人，绝不记明文正文。
	AuditActionCredGet = "cred_get"

	AuditActionTokenSteal  = "token_steal"
	AuditActionTokenMake   = "token_make"
	AuditActionTokenRevert = "token_revert"

	AuditActionUploadFile    = "upload_file"
	AuditActionDownloadFile  = "download_file"
	AuditActionSyncFileDel   = "sync_file_del"
	AuditActionFileRegister  = "file_register"
	AuditActionFileDelete    = "file_del"
	AuditActionCurlKeyCreate = "curl_key_create"
	AuditActionCurlKeyRevoke = "curl_key_revoke"
	AuditActionPluginProcess = "plugin_process"
	AuditActionPluginDelete  = "plugin_del"
	AuditActionPluginLoad    = "plugin_load"
	// AuditActionTrojanCreate 与 AuditActionShellcode 对应的旧生成接口已移除，
	// 保留常量是为了让存量日志行仍能渲染出中文动作名；新生成统一走
	// AuditActionPayloadGenerate。
	AuditActionTrojanCreate    = "trojan_create"
	AuditActionTrojanDelete    = "trojan_del"
	AuditActionShellcode       = "shellcode_create"
	AuditActionPayloadGenerate = "payload_generate"

	AuditActionPTYOpen = "pty_open"

	AuditActionNcOpen   = "nc_open"
	AuditActionNcRemark = "nc_remark"
	AuditActionNcClose  = "nc_close"
	AuditActionNcRemove = "nc_remove"
	// AuditActionNcCredential 是「申请反弹接入凭据」：凭据用于让受害端连回
	// 反弹端口。日志只记节点与端口，绝不记凭据本体。
	AuditActionNcCredential = "nc_credential"

	AuditActionProxyCreate     = "proxy_forward_create"
	AuditActionProxyClose      = "proxy_forward_close"
	AuditActionProxyRemove     = "proxy_forward_remove"
	AuditActionProxyRemark     = "proxy_forward_remark"
	AuditActionProxyRedispatch = "proxy_forward_redispatch"
	// AuditActionProxyClientKey 是「取回转发端口的外部客户端凭据」：
	// 日志只记节点与转发标识，绝不记凭据本体。
	AuditActionProxyClientKey = "proxy_client_key"

	// 代理节点互联通道（上游 SOCKS5 出口）：日志只记链路/节点/端口，
	// 绝不上游口令（client_key）。
	AuditActionProxyLinkCreate = "proxy_link_create"
	AuditActionProxyLinkRemove = "proxy_link_remove"

	// 代理 TOP 编排：保存草稿、执行、终止、恢复。
	// 日志只记节点/计划标识与步骤结论，不含任何凭据。
	AuditActionProxyTopSave    = "proxy_top_save"
	AuditActionProxyTopRun     = "proxy_top_run"
	AuditActionProxyTopAbort   = "proxy_top_abort"
	AuditActionProxyTopRestore = "proxy_top_restore"

	AuditActionUserAdd      = "user_add"
	AuditActionUserRename   = "user_rename"
	AuditActionUserPassword = "user_password"
	AuditActionUserReset    = "user_reset"
	AuditActionUserRole     = "user_role"
	AuditActionUserDelete   = "user_del"

	AuditActionRoleAdd = "role_add"
	AuditActionRoleMod = "role_mod"
	AuditActionRoleDel = "role_del"

	// MCP 接入面：AI 工具调用、危险操作拦截与审批、key 与服务开关管理。
	AuditActionMcpToolCall      = "mcp_tool_call"
	AuditActionMcpIntercept     = "mcp_intercept"
	AuditActionMcpApprove       = "mcp_approve"
	AuditActionMcpReject        = "mcp_reject"
	AuditActionMcpKeyAdd        = "mcp_key_add"
	AuditActionMcpKeyDel        = "mcp_key_del"
	AuditActionMcpServiceToggle = "mcp_service_toggle"

	// 危险命令追加模式的条目级变更：与「MCP 服务开关」分开记，否则改规则
	// 在执行日志里会被当成开关动作，事后无从追溯谁动了哪条规则。
	AuditActionMcpDangerAdd  = "mcp_danger_add"
	AuditActionMcpDangerDel  = "mcp_danger_del"
	AuditActionMcpDangerSave = "mcp_danger_save"

	AuditActionLogClear = "log_clear"
)

// AuditActionOption 是查询接口返回给前端的动作筛选项。
type AuditActionOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// AuditActions 按固定顺序列出全部动作，供前端筛选下拉使用。
var AuditActions = []AuditActionOption{
	{Value: AuditActionCmd, Label: "后门指令"},
	// 旧动作值：0xA3 语义改为进程克隆后不再写入，历史行仍按此值保留可筛。
	{Value: AuditActionProcFake, Label: "克隆进程（旧）"},
	{Value: AuditActionCloneProcess, Label: "克隆进程"},
	{Value: AuditActionProcKill, Label: "终止进程"},
	{Value: AuditActionPluginKill, Label: "终止运行中插件"},
	{Value: AuditActionInjectShellcode, Label: "注入 Shellcode"},
	{Value: AuditActionExecFile, Label: "执行程序"},
	{Value: AuditActionZipFile, Label: "压缩文件"},
	{Value: AuditActionMkdirHost, Label: "新建目录"},
	{Value: AuditActionRenameHost, Label: "重命名"},
	{Value: AuditActionDelHostFile, Label: "删除文件"},
	{Value: AuditActionUploadHost, Label: "投递文件到主机"},
	{Value: AuditActionDownloadHost, Label: "从主机回传"},
	{Value: AuditActionSetSleep, Label: "修改心跳间隔"},
	{Value: AuditActionHostExit, Label: "强制下线"},
	{Value: AuditActionHostRemark, Label: "修改备注"},
	{Value: AuditActionHostRemove, Label: "移除主机"},
	{Value: AuditActionClearTaskLog, Label: "清空主机任务日志"},
	{Value: AuditActionModServerIP, Label: "修改回连地址"},
	{Value: AuditActionModYunFunc, Label: "更新云函数配置"},
	{Value: AuditActionWorkerAdd, Label: "添加节点"},
	{Value: AuditActionWorkerRemove, Label: "移除节点"},
	{Value: AuditActionWorkerConsoleExec, Label: "节点控制台命令"},
	{Value: AuditActionWorkerDeploy, Label: "部署节点（旧）"},
	{Value: AuditActionWorkerDeployCancel, Label: "取消节点部署（旧）"},
	{Value: AuditActionUploadFile, Label: "上传文件"},
	{Value: AuditActionDownloadFile, Label: "下载文件"},
	{Value: AuditActionSyncFileDel, Label: "删除回传文件"},
	{Value: AuditActionFileRegister, Label: "登记存储文件"},
	{Value: AuditActionFileDelete, Label: "删除存储文件"},
	{Value: AuditActionCurlKeyCreate, Label: "申请临时上传凭证"},
	{Value: AuditActionCurlKeyRevoke, Label: "撤销临时上传凭证"},
	{Value: AuditActionPluginProcess, Label: "插件加工"},
	{Value: AuditActionPluginDelete, Label: "删除插件"},
	{Value: AuditActionPluginLoad, Label: "主机加载插件"},
	{Value: AuditActionTrojanCreate, Label: "生成后门"},
	{Value: AuditActionTrojanDelete, Label: "删除后门产物"},
	{Value: AuditActionShellcode, Label: "生成 shellcode"},
	{Value: AuditActionPayloadGenerate, Label: "生成载荷"},
	{Value: AuditActionPTYOpen, Label: "打开终端会话"},
	{Value: AuditActionNcOpen, Label: "打开 NC 终端"},
	{Value: AuditActionNcRemark, Label: "修改 NC 主机备注"},
	{Value: AuditActionNcClose, Label: "下线 NC 主机"},
	{Value: AuditActionNcRemove, Label: "删除 NC 主机记录"},
	{Value: AuditActionNcCredential, Label: "申请 NC 反弹接入凭据"},
	{Value: AuditActionProxyCreate, Label: "创建端口转发"},
	{Value: AuditActionProxyClose, Label: "关闭端口转发"},
	{Value: AuditActionProxyRemove, Label: "删除端口转发"},
	{Value: AuditActionProxyRemark, Label: "修改端口转发备注"},
	{Value: AuditActionProxyRedispatch, Label: "重新下发端口转发"},
	{Value: AuditActionProxyClientKey, Label: "取回端口转发客户端凭据"},
	{Value: AuditActionProxyLinkCreate, Label: "创建代理互联通道"},
	{Value: AuditActionProxyLinkRemove, Label: "删除代理互联通道"},
	{Value: AuditActionProxyTopSave, Label: "保存代理 TOP 编排"},
	{Value: AuditActionProxyTopRun, Label: "执行代理 TOP 编排"},
	{Value: AuditActionProxyTopAbort, Label: "终止代理 TOP 编排"},
	{Value: AuditActionProxyTopRestore, Label: "恢复代理 TOP 编排"},
	{Value: AuditActionUserAdd, Label: "添加用户"},
	{Value: AuditActionUserRename, Label: "修改用户名"},
	{Value: AuditActionUserPassword, Label: "修改密码"},
	{Value: AuditActionUserReset, Label: "重置密码"},
	{Value: AuditActionUserRole, Label: "修改角色"},
	{Value: AuditActionUserDelete, Label: "删除用户"},
	{Value: AuditActionRoleAdd, Label: "新建角色"},
	{Value: AuditActionRoleMod, Label: "修改角色权限"},
	{Value: AuditActionRoleDel, Label: "删除角色"},
	{Value: AuditActionMcpToolCall, Label: "MCP 工具调用"},
	{Value: AuditActionMcpIntercept, Label: "MCP 危险操作拦截"},
	{Value: AuditActionMcpApprove, Label: "批准 MCP 危险操作"},
	{Value: AuditActionMcpReject, Label: "拒绝 MCP 危险操作"},
	{Value: AuditActionMcpKeyAdd, Label: "创建 MCP key"},
	{Value: AuditActionMcpKeyDel, Label: "移除 MCP key"},
	{Value: AuditActionMcpServiceToggle, Label: "MCP 服务开关"},
	{Value: AuditActionMcpDangerAdd, Label: "追加危险命令模式"},
	{Value: AuditActionMcpDangerDel, Label: "删除危险命令模式"},
	{Value: AuditActionMcpDangerSave, Label: "批量保存危险命令模式"},
	{Value: AuditActionLogin, Label: "登录"},
	{Value: AuditActionLoginFailed, Label: "登录失败"},
	{Value: AuditActionLogout, Label: "退出登录"},
	{Value: AuditActionLogClear, Label: "清空执行日志"},
}

// AuditActionLabel 返回动作的中文标签；未知动作返回空串。
func AuditActionLabel(action string) string {
	for _, a := range AuditActions {
		if a.Value == action {
			return a.Label
		}
	}
	return ""
}

// AuditRecord 是一次执行日志写入的字段集合。
type AuditRecord struct {
	Username   string
	Ip         string
	Action     string
	TargetType string
	TargetId   string
	TargetName string
	Content    string
	Result     string // "true" / "false"
	Message    string
	Time       int64 // Unix 秒；0 表示取当前时间
}

// auditContentMaxRunes 限制单条详情长度，避免超长命令撑大日志。
const auditContentMaxRunes = 4096

// AuditLog 写入一条执行日志。任何失败只打进程日志，不影响调用方业务响应。
func AuditLog(rec AuditRecord) {
	if DB == nil {
		log.Println("记录执行日志失败：数据库未初始化", rec.Action)
		return
	}
	if rec.Time <= 0 {
		rec.Time = time.Now().Unix()
	}
	entry := UserOptLog{
		Id:             util.CreateUUID(),
		Username:       rec.Username,
		Ip:             rec.Ip,
		Action:         rec.Action,
		TargetType:     rec.TargetType,
		TargetId:       rec.TargetId,
		TargetName:     rec.TargetName,
		Content:        clipAuditContent(rec.Content),
		Result:         rec.Result,
		Message:        clipAuditContent(rec.Message),
		UserOptLogTime: rec.Time,
	}
	if err := DB.Create(&entry).Error; err != nil {
		log.Println("记录执行日志错误！", err.Error())
	}
}

// clipAuditContent 按 rune 截断详情，保留可读性。
func clipAuditContent(s string) string {
	r := []rune(s)
	if len(r) <= auditContentMaxRunes {
		return s
	}
	return string(r[:auditContentMaxRunes]) + "…"
}

// AuditQuery 是执行日志查询条件。
type AuditQuery struct {
	Page     int
	PageSize int
	Username string
	Action   string
	Keyword  string
	Start    int64
	End      int64
}

// AuditPage 是执行日志分页结果。
type AuditPage struct {
	Total int64
	Items []UserOptLog
}

// QueryAuditLogs 按条件分页查询执行日志，按时间倒序返回。
func QueryAuditLogs(q AuditQuery) (AuditPage, error) {
	if DB == nil {
		return AuditPage{}, errors.New("数据库未初始化")
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 50
	}
	if q.PageSize > 200 {
		q.PageSize = 200
	}

	build := func() *gorm.DB {
		tx := DB.Model(&UserOptLog{})
		if q.Username != "" {
			tx = tx.Where("username = ?", q.Username)
		}
		if q.Action != "" {
			tx = tx.Where("action = ?", q.Action)
		}
		if q.Keyword != "" {
			like := "%" + q.Keyword + "%"
			tx = tx.Where("(content LIKE ? OR target_id LIKE ? OR target_name LIKE ? OR message LIKE ?)",
				like, like, like, like)
		}
		if q.Start > 0 {
			tx = tx.Where("user_opt_log_time >= ?", q.Start)
		}
		if q.End > 0 {
			tx = tx.Where("user_opt_log_time <= ?", q.End)
		}
		return tx
	}

	var total int64
	if err := build().Count(&total).Error; err != nil {
		return AuditPage{}, err
	}
	var rows []UserOptLog
	if err := build().
		Order("user_opt_log_time DESC").
		Offset((q.Page - 1) * q.PageSize).
		Limit(q.PageSize).
		Find(&rows).Error; err != nil {
		return AuditPage{}, err
	}
	return AuditPage{Total: total, Items: rows}, nil
}

// ClearAuditLogs 删除全部执行日志并写入一条清空墓碑，保证清空动作本身可审计。
func ClearAuditLogs(operator, ip string) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	now := time.Now().Unix()
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM user_opt_log").Error; err != nil {
			return err
		}
		tombstone := UserOptLog{
			Id:             util.CreateUUID(),
			Username:       operator,
			Ip:             ip,
			Action:         AuditActionLogClear,
			TargetType:     "system",
			Content:        "清空执行日志",
			Result:         "true",
			Message:        "清空成功",
			UserOptLogTime: now,
		}
		return tx.Create(&tombstone).Error
	})
}
