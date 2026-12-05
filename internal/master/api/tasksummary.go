package api

import (
	"encoding/base64"
	"strconv"
	"strings"

	"xuantong/pkg/taskredact"
)

// taskSummary 把 worker 任务日志的 (类型, 内容) 翻译成给操作员看的中文动作名与脱敏摘要。
//
// 任务内容格式由 master 拼装、后门解析（见 CLAUDE.md「任务类型与内容格式」）。
// 其中 0xA5/0xA6/0xA8 带临时拉取凭据、0xB3 带 16 位会话密钥与 ws 地址、
// 0xB5 带 16 位转发 key 与控制 ws 地址、0xA3/0xB4 带数据面路由、
// 凭据与载荷摘要——这些字段
// 绝不能进入给前端展示的摘要；格式异常时也不回显原文。
func taskSummary(taskType, content string) (action, summary string) {
	switch taskType {
	case "0xA1":
		return "执行命令", content
	case "0xA2":
		return "获取进程", "获取进程列表"
	case "0xA3":
		return "进程克隆", cloneSummary(content)
	case "0xA4":
		return "列目录", content
	case "0xA5":
		return "投递文件", filePullSummary(content)
	case "0xA6":
		return "回传文件", filePushSummary(content)
	case "0xA7":
		return "删除文件", content
	case "0xA8":
		return "加载插件", pluginSummary(content)
	case "0xA9":
		return "压缩文件", pairSummary(content)
	case "0xAA":
		if content == "" {
			return "终止进程", "终止进程"
		}
		return "终止进程", "PID " + content
	case "0xB0":
		return "重命名", pairSummary(content)
	case "0xB1":
		return "新建目录", content
	case "0xB2":
		return "执行程序", argsSummary(content)
	case "0xB3":
		return "终端会话", ptySummary(content)
	case "0xB4":
		return "注入 Shellcode", injectSummary(content)
	case "0xB5":
		return "端口转发", proxySummary(content)
	case "0xB6":
		return "横向链路", lateralSummary(content)
	case "0xB7":
		return "断开横向链路", content
	case "0xB8":
		return "横向投递", lateralExecSummary(content)
	case "0xB9":
		return "令牌操纵", tokenSummary(content)
	case "0xAB":
		// 插件治理：内容只有 list / kill|<编号>，无凭据，原样回显。
		return "插件治理", content
	case "0x001":
		return "强制下线", "强制主机下线"
	case "0x002":
		if content == "" {
			return "修改心跳", "修改心跳间隔"
		}
		return "修改心跳", "心跳间隔 " + content + " 秒"
	default:
		// 未知类型的内容格式不可控，只显示类型，不回显原文。
		return "其他任务", ""
	}
}

// filePullSummary 解析 0xA5：beacon_addr|credential|filename|target_dir。
func filePullSummary(content string) string {
	parts := strings.SplitN(content, "|", 4)
	if len(parts) != 4 {
		return "投递文件（内容格式异常）"
	}
	return parts[2] + " → " + parts[3]
}

// filePushSummary 解析 0xA6：beacon_addr|credential|target_path。
func filePushSummary(content string) string {
	parts := strings.SplitN(content, "|", 3)
	if len(parts) != 3 {
		return "回传文件（内容格式异常）"
	}
	return parts[2]
}

// pluginSummary 解析 0xA8：beacon_addr|credential|filetype|executor|param。
//
// 第 2 段是文件节点铸造的临时拉取凭据（同时是数据面会话的加密密钥），
// 摘要绝不能回显。BOF 的 param 是 base64 参数，摘要只展示字节数。
func pluginSummary(content string) string {
	parts := strings.SplitN(content, "|", 5)
	if len(parts) < 4 {
		return "加载插件（内容格式异常）"
	}
	if ft := strings.ToLower(strings.TrimSpace(parts[2])); ft == "bof" || ft == "pe" {
		summary := "插件（" + ft + "/" + parts[3] + "）"
		if len(parts) == 5 && parts[4] != "" {
			summary += " 参数 " + strconv.Itoa(bofParamBytes(parts[4])) + " 字节"
		}
		return summary
	}
	summary := "插件"
	meta := auditPair(parts[2], "/", parts[3])
	if meta != "" {
		summary += "（" + meta + "）"
	}
	if len(parts) == 5 && parts[4] != "" {
		summary += " " + parts[4]
	}
	return summary
}

// bofParamBytes 返回 base64 参数解码后的字节数（非法 base64 用近似值）。
func bofParamBytes(encoded string) int {
	return taskredact.BOFParamBytes(encoded)
}

// ptySummary 解析 0xB3：pty_ws_addr|session_key|exec_path。
func ptySummary(content string) string {
	parts := strings.SplitN(content, "|", 3)
	if len(parts) != 3 {
		return "终端会话（内容格式异常）"
	}
	return parts[2]
}

// proxySummary 解析 0xB5：control_ws|access_key|target|forward_id。
// 摘要只展示目标地址，绝不回显 ws 地址、key 或转发 ID。
func proxySummary(content string) string {
	parts := strings.SplitN(content, "|", 4)
	if len(parts) != 4 || parts[2] == "" {
		return "端口转发（内容格式异常）"
	}
	return "→ " + parts[2]
}

// lateralSummary 解析 0xB6：ws 形式第 6/7/8 段、stream 形式第 4/5/6 段为
// transport/direction/address；不展示 relay_key 与中继 URL。
func lateralSummary(content string) string {
	parts := strings.SplitN(content, "|", 10)
	if len(parts) < 6 {
		return "横向链路（内容格式异常）"
	}
	switch parts[1] {
	case "ws":
		if len(parts) >= 9 {
			return parts[5] + "/" + parts[6] + " → " + parts[7]
		}
	case "stream":
		if len(parts) >= 7 {
			return parts[3] + "/" + parts[4] + " → " + parts[5]
		}
	}
	return "横向链路（内容格式异常）"
}

// injectSummary 解析 0xB4：addr|route|credential|pid|sha256，只展示 PID。
func injectSummary(content string) string {
	parts := strings.SplitN(content, "|", 5)
	if len(parts) != 5 {
		return "注入 Shellcode（内容格式异常）"
	}
	return "PID " + parts[3]
}

// lateralExecSummary 解析 0xB8：只展示技术、目标、落点与链路 id，
// 绝不回显凭据与 PULL 凭据段。
func lateralExecSummary(content string) string {
	parts := strings.Split(content, "|")
	if len(parts) < 13 {
		return "横向投递（内容格式异常）"
	}
	summary := parts[1] + " → " + parts[2]
	if parts[9] != "" {
		summary += "（落点 " + parts[9] + "）"
	}
	if parts[11] != "" {
		summary += " 链路 " + parts[11]
	}
	return summary
}

// tokenSummary 解析 0xB9：make 展示用户名（base64 解码后）、steal 展示 PID，
// 其余子动作原样；绝不回显口令。
func tokenSummary(content string) string {
	parts := strings.SplitN(content, "|", 4)
	switch parts[0] {
	case "make":
		if len(parts) >= 3 {
			if user, err := base64.StdEncoding.DecodeString(parts[1]); err == nil && len(user) > 0 {
				return "make " + string(user)
			}
		}
		return "make 令牌（内容格式异常）"
	case "steal":
		if len(parts) >= 2 && parts[1] != "" {
			return "steal PID " + parts[1]
		}
		return "steal 令牌（内容格式异常）"
	case "revert", "status":
		return parts[0]
	}
	return "令牌操纵（内容格式异常）"
}

// cloneSummary 解析 0xA3：addr|route|credential|pid|sha256，只展示 PID。
func cloneSummary(content string) string {
	parts := strings.SplitN(content, "|", 5)
	if len(parts) != 5 {
		return "进程克隆（内容格式异常）"
	}
	return "PID " + parts[3]
}

// pairSummary 解析 "旧路径,新路径"（0xA9 压缩 / 0xB0 重命名）。
func pairSummary(content string) string {
	parts := strings.SplitN(content, ",", 2)
	if len(parts) != 2 {
		return content
	}
	return parts[0] + " → " + parts[1]
}

// argsSummary 解析 0xB2：path|args。
func argsSummary(content string) string {
	parts := strings.SplitN(content, "|", 2)
	if len(parts) != 2 {
		return parts[0]
	}
	return auditPair(parts[0], " ", parts[1])
}
