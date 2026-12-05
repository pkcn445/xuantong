package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
)

// ---------- 执行日志：中央审计中间件 ----------
//
// 只对 auditRules 中登记的「变更类」路由生效：读取请求体（供白名单字段提取）、
// 记录发起时间、包装 ResponseWriter 捕获业务码与消息，在 c.Next() 返回后写日志。
// 读请求、列表与轮询不在规则表中，直接 c.Next()，零开销。

// auditRule 描述一条变更路由如何生成执行日志。
type auditRule struct {
	// Action 返回动作标识；允许按请求参数动态选择（如 filegrant 的上下行）。
	Action func(fields, rsp map[string]any) string
	// TargetType 是目标类别：host / worker / user / file / plugin / trojan / shellcode / system。
	TargetType string
	// Describe 返回目标标识、可读目标名与操作详情。
	Describe func(fields, rsp map[string]any) (targetID, targetName, content string)
}

// auditResponseWriter 在写回响应的同时留一份副本，供中间件解析业务码。
type auditResponseWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *auditResponseWriter) Write(b []byte) (int, error) {
	_, _ = w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

func (w *auditResponseWriter) WriteString(s string) (int, error) {
	_, _ = w.body.WriteString(s)
	return w.ResponseWriter.WriteString(s)
}

// AuditMiddleware 挂在 /api/v1 组上；仅规则表内路由会写执行日志。
func (h *Handler) AuditMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		rule, ok := auditRules[c.FullPath()]
		if !ok {
			c.Next()
			return
		}

		start := time.Now().Unix()
		var fields map[string]any
		if c.Request != nil && c.Request.Body != nil {
			body, err := io.ReadAll(c.Request.Body)
			if err != nil {
				log.Println("读取审计请求体失败：", err)
			} else {
				// 读后立即还原，handler 的 ShouldBindJSON 不受影响。
				c.Request.Body = io.NopCloser(bytes.NewReader(body))
				if len(body) > 0 {
					_ = json.Unmarshal(body, &fields)
				}
			}
		}

		rw := &auditResponseWriter{ResponseWriter: c.Writer}
		c.Writer = rw
		defer func() {
			username := contextString(c, "username")
			if username == "" {
				// 鉴权失败（401）没有操作人，不写执行日志。
				return
			}
			var rsp struct {
				Code    int             `json:"code"`
				Message string          `json:"message"`
				Data    json.RawMessage `json:"data"`
			}
			_ = json.Unmarshal(rw.body.Bytes(), &rsp)
			var rspData map[string]any
			if len(rsp.Data) > 0 {
				_ = json.Unmarshal(rsp.Data, &rspData)
			}
			action := rule.Action(fields, rspData)
			targetID, targetName, content := rule.Describe(fields, rspData)
			result := "false"
			if rsp.Code == 200 {
				result = "true"
			}
			model.AuditLog(model.AuditRecord{
				Username:   username,
				Ip:         c.ClientIP(),
				Action:     action,
				TargetType: rule.TargetType,
				TargetId:   targetID,
				TargetName: targetName,
				Content:    content,
				Result:     result,
				Message:    rsp.Message,
				Time:       start,
			})
		}()
		c.Next()
	}
}

// contextString 取 Gin context 中的字符串值。
func contextString(c *gin.Context, key string) string {
	if v, ok := c.Get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// auditStr 从请求体 map 中取字符串字段；JSON 数字转成不带小数的文本。
func auditStr(fields map[string]any, key string) string {
	if fields == nil {
		return ""
	}
	switch v := fields[key].(type) {
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return ""
	}
}

// auditStrList 从请求体 map 中取字符串数组字段。
func auditStrList(fields map[string]any, key string) []string {
	if fields == nil {
		return nil
	}
	raw, ok := fields[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// auditInjectTarget 拼接注入/克隆的审计内容：目标 PID 与操作员选定的文件管理节点。
//
// 文件管理节点名不是机密：它是本次产物在文件节点上的落点，写进执行日志才能
// 追溯「这台机器的这次注入用的是哪个节点上的载荷」。
func auditInjectTarget(fields map[string]any) string {
	pid := auditPair("PID", " ", auditStr(fields, "pid"))
	node := auditStr(fields, "fileworker")
	if node == "" {
		return pid
	}
	return auditPair(pid, " @ ", node)
}

// auditPair 拼接两段非空文本。
func auditPair(a, sep, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	default:
		return a + sep + b
	}
}

// 便捷构造函数。
func constantAction(action string) func(map[string]any, map[string]any) string {
	return func(map[string]any, map[string]any) string { return action }
}

func hostRule(action, content string) auditRule {
	return auditRule{
		Action:     constantAction(action),
		TargetType: "host",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "id"), "", content
		},
	}
}

func hostContentRule(action string, content func(map[string]any) string) auditRule {
	return auditRule{
		Action:     constantAction(action),
		TargetType: "host",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "id"), "", content(fields)
		},
	}
}

// auditRules 是「变更类路由 -> 执行日志」的规则表。
// key 必须是 c.FullPath() 的完整路径。
var auditRules = map[string]auditRule{
	// 主机命令与文件操作
	"/api/v1/c2/cmd": hostContentRule(model.AuditActionCmd, func(f map[string]any) string {
		return auditStr(f, "cmd")
	}),
	// 进程克隆：/c2/clone 是正式入口，/c2/fakeproc 是旧路径名的兼容别名。
	// 注入与克隆都带上操作员选定的文件管理节点（产物落点），便于追溯。
	"/api/v1/c2/clone": hostContentRule(model.AuditActionCloneProcess, func(f map[string]any) string {
		return auditInjectTarget(f)
	}),
	"/api/v1/c2/fakeproc": hostContentRule(model.AuditActionCloneProcess, func(f map[string]any) string {
		return auditPair("PID", " ", auditStr(f, "pid"))
	}),
	"/api/v1/c2/killproc": hostContentRule(model.AuditActionProcKill, func(f map[string]any) string {
		return auditPair("PID", " ", auditStr(f, "pid"))
	}),
	// 插件治理：终止运行中插件（list 是只读语义，不写执行日志）。
	"/api/v1/c2/plugin/kill": hostContentRule(model.AuditActionPluginKill, func(f map[string]any) string {
		return auditPair("插件 #", "", auditStr(f, "plugin"))
	}),
	"/api/v1/c2/inject": hostContentRule(model.AuditActionInjectShellcode, func(f map[string]any) string {
		return auditInjectTarget(f)
	}),
	"/api/v1/c2/executefile": hostContentRule(model.AuditActionExecFile, func(f map[string]any) string {
		return auditPair(auditStr(f, "filepath"), " ", auditStr(f, "parm"))
	}),
	"/api/v1/c2/zipfile": hostContentRule(model.AuditActionZipFile, func(f map[string]any) string {
		return auditPair(auditStr(f, "target_path"), " → ", auditStr(f, "save_name"))
	}),
	"/api/v1/c2/createdir": hostContentRule(model.AuditActionMkdirHost, func(f map[string]any) string {
		return auditPair(auditStr(f, "target_path"), " / ", auditStr(f, "dir_name"))
	}),
	"/api/v1/c2/renamefile": hostContentRule(model.AuditActionRenameHost, func(f map[string]any) string {
		return auditPair(auditStr(f, "target_path"), " → ", auditStr(f, "new_name"))
	}),
	"/api/v1/c2/delfileonhost": hostContentRule(model.AuditActionDelHostFile, func(f map[string]any) string {
		return auditStr(f, "target_path")
	}),
	"/api/v1/c2/uploadtohost": hostContentRule(model.AuditActionUploadHost, func(f map[string]any) string {
		return auditPair(auditStr(f, "filename"), " → ", auditStr(f, "target_path"))
	}),
	"/api/v1/c2/downfileonhost": hostContentRule(model.AuditActionDownloadHost, func(f map[string]any) string {
		return auditStr(f, "target_path")
	}),
	"/api/v1/c2/settime": hostContentRule(model.AuditActionSetSleep, func(f map[string]any) string {
		return auditPair("心跳间隔", " ", auditPair(auditStr(f, "time"), "", " 秒"))
	}),
	"/api/v1/c2/hostexit":     hostRule(model.AuditActionHostExit, "强制下线"),
	"/api/v1/c2/setremark":    hostContentRule(model.AuditActionHostRemark, func(f map[string]any) string { return "备注：" + auditStr(f, "remark") }),
	"/api/v1/c2/hostremove":   hostRule(model.AuditActionHostRemove, "移除主机"),
	"/api/v1/c2/cleartasklog": hostRule(model.AuditActionClearTaskLog, "清空主机任务日志"),

	// 监听器节点回连地址（目标属于 worker，不是具体主机）
	"/api/v1/c2/modserverip": {
		Action:     constantAction(model.AuditActionModServerIP),
		TargetType: "worker",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			addr := auditStr(fields, "ip") + ":" + auditStr(fields, "port")
			content := "修改回连地址 " + addr
			if route := auditStr(fields, "route"); route != "" {
				content += "（route=" + route + "）"
			}
			return addr, "", content
		},
	},
	"/api/v1/c2/updateyunfunc": {
		Action:     constantAction(model.AuditActionModYunFunc),
		TargetType: "system",
		Describe: func(_, _ map[string]any) (string, string, string) {
			return "", "", "更新云函数配置"
		},
	},

	// 节点台账
	"/api/v1/c2/worker/add": {
		Action:     constantAction(model.AuditActionWorkerAdd),
		TargetType: "worker",
		Describe: func(fields, rsp map[string]any) (string, string, string) {
			addr := auditStr(fields, "ip") + ":" + auditStr(fields, "port")
			name := auditStr(rsp, "name")
			remark := auditStr(fields, "remark")
			content := "添加节点 " + addr
			if remark != "" {
				content += "（备注：" + remark + "）"
			}
			return addr, name, content
		},
	},
	"/api/v1/c2/worker/remove": {
		Action:     constantAction(model.AuditActionWorkerRemove),
		TargetType: "worker",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			name := auditStr(fields, "name")
			kind := auditStr(fields, "kind")
			return name, name, auditPair(kind, " ", name)
		},
	},
	// 监听器节点控制台：content 只记命令行与结果。
	//
	// **绝不读 output 字段**：Describe 拿到的 rsp 是完整 data（含输出正文），
	// 输出内容由节点开发者的命令决定，无法保证不含敏感材料——白名单读取
	//（只读 name/command/ok/message），单测锁住该约定。
	"/api/v1/c2/worker/console": {
		Action:     constantAction(model.AuditActionWorkerConsoleExec),
		TargetType: "worker",
		Describe: func(fields, rsp map[string]any) (string, string, string) {
			name := auditStr(fields, "name")
			content := "节点 " + name + " 控制台执行：" + auditStr(fields, "command")
			if rsp != nil {
				if ok, _ := rsp["ok"].(bool); !ok {
					if m := auditStr(rsp, "message"); m != "" {
						content += "（失败：" + m + "）"
					}
				}
			}
			return name, name, content
		},
	},
	// 文件库与产物
	"/api/v1/c2/filegrant": {
		Action: func(fields, _ map[string]any) string {
			if auditStr(fields, "direction") == "pull" {
				return model.AuditActionDownloadFile
			}
			return model.AuditActionUploadFile
		},
		TargetType: "file",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			kind := auditStr(fields, "kind")
			direction := auditStr(fields, "direction")
			if direction == "pull" {
				key := auditStr(fields, "id")
				name := auditStr(fields, "filename")
				content := "下载文件 " + kind
				if name != "" {
					content += "：" + name
				} else if key != "" {
					content += "：" + key
				}
				return key, name, content
			}
			name := auditStr(fields, "filename")
			return name, name, "上传文件 " + kind + "：" + name
		},
	},
	"/api/v1/c2/syncfiledel": {
		Action:     constantAction(model.AuditActionSyncFileDel),
		TargetType: "file",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "id"), "", "删除回传文件"
		},
	},
	"/api/v1/c2/fileinfo": {
		Action:     constantAction(model.AuditActionFileRegister),
		TargetType: "file",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			name := auditStr(fields, "filename")
			return auditStr(fields, "filetime"), name, "登记存储文件 " + name
		},
	},
	"/api/v1/c2/filedel": {
		Action:     constantAction(model.AuditActionFileDelete),
		TargetType: "file",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "id"), "", "删除存储文件"
		},
	},
	// 临时上传凭证：只记标识与节点，**绝不记凭证本体**。
	//
	// Describe 只读 data.key_id / data.file_node / data.expires；顶层 message 由
	// 审计中间件原样抄进 user_opt_log.message，所以响应里的 message 也不能带凭证。
	"/api/v1/c2/curlkey/create": {
		Action:     constantAction(model.AuditActionCurlKeyCreate),
		TargetType: "file",
		Describe: func(fields, rsp map[string]any) (string, string, string) {
			keyID := auditStr(rsp, "key_id")
			node := auditStr(rsp, "file_node")
			content := "申请临时上传凭证"
			if node != "" {
				content += "（节点 " + node + "）"
			}
			return keyID, keyID, content
		},
	},
	"/api/v1/c2/curlkey/revoke": {
		Action:     constantAction(model.AuditActionCurlKeyRevoke),
		TargetType: "file",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "key_id"), "", "撤销临时上传凭证"
		},
	},
	"/api/v1/c2/plugininfo": {
		Action:     constantAction(model.AuditActionPluginProcess),
		TargetType: "plugin",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "filetime"), "", "插件包加工"
		},
	},
	"/api/v1/c2/delplugin": {
		Action:     constantAction(model.AuditActionPluginDelete),
		TargetType: "plugin",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "id"), "", "删除插件"
		},
	},
	// 插件加载：内容带插件标识与所选文件节点（本次对象的取件来源）。
	// 节点名不是机密；凭据、对象 key 与参数正文不进日志。
	"/api/v1/c2/loadplugin": {
		Action:     constantAction(model.AuditActionPluginLoad),
		TargetType: "host",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			content := "加载插件 " + auditStr(fields, "pluginid")
			if node := auditStr(fields, "fileworker"); node != "" {
				content += " @ " + node
			}
			return auditStr(fields, "hostid"), "", content
		},
	},
	"/api/v1/c2/deltrojan": {
		Action:     constantAction(model.AuditActionTrojanDelete),
		TargetType: "trojan",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			return auditStr(fields, "id"), "", "删除后门产物"
		},
	},
	"/api/v1/c2/builder/generate": {
		Action:     constantAction(model.AuditActionPayloadGenerate),
		TargetType: "payload",
		Describe: func(fields, _ map[string]any) (string, string, string) {
			payload := auditStr(fields, "payload")
			name := auditPair(payload, " ", auditPair(auditStr(fields, "os"), "/", auditStr(fields, "arch")))
			content := "生成载荷 " + name
			if opts := auditStrList(fields, "compile_options"); len(opts) > 0 {
				content += "（选项=" + strings.Join(opts, ",") + "）"
			}
			return name, name, content
		},
	},
}

// audit 是显式审计入口：用户管理、登录/登出、PTY 等能拿到更完整上下文的 handler 使用。
func (h *Handler) audit(c *gin.Context, action, targetType, targetID, targetName, content string, ok bool, message string) {
	h.auditAs(h.currentUser(c), c.ClientIP(), action, targetType, targetID, targetName, content, ok, message)
}

// auditAs 允许登录等无鉴权上下文的场景显式指定操作人。
func (h *Handler) auditAs(username, ip, action, targetType, targetID, targetName, content string, ok bool, message string) {
	result := "false"
	if ok {
		result = "true"
	}
	model.AuditLog(model.AuditRecord{
		Username:   username,
		Ip:         ip,
		Action:     action,
		TargetType: targetType,
		TargetId:   targetID,
		TargetName: targetName,
		Content:    content,
		Result:     result,
		Message:    message,
	})
}
