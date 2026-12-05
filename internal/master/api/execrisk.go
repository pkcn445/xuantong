package api

import (
	"fmt"
	"regexp"
	"strings"

	"xuantong/pkg/model"
)

// 危险命令分类器：把命令串按 shell 分隔符切段，逐段与内置模式比对，
// 命中即视为该次调用需要人工审批。
//
// 分类器是「按次判定」的一层，不是沙箱：
//   - 面向 AI 操作员，判定对象是他即将执行的命令串；
//   - 内置模式锚定在段首（词边界），避免 `cat shutdown.txt` 这类误伤；
//   - 判定偏向误报：宁可多拦一次让人看，也不放过一次破坏性操作；
//   - 混淆写法（base64、变量拼接、脚本间接调用）能绕过正则——它只是审批链上
//     的一层，完整参数与审批人判断仍在。

// builtinDangerRule 是一条内置危险模式。
type builtinDangerRule struct {
	reason string
	re     *regexp.Regexp
}

// builtinDangerRules 是内置危险模式清单（Linux + Windows 双侧）。
//
// 只收录「不可逆或破坏系统状态」的动作：删数据、格式化磁盘、关机重启、
// 杀进程、删账户、清防火墙、清日志。读文件、看进程、列目录等侦察动作不在
// 清单里——把无害动作也拦下来只会让审批队列失去意义。
var builtinDangerRules = []builtinDangerRule{
	// —— Linux / Unix ——
	{reason: "递归删除（rm -r/-f）", re: regexp.MustCompile(`(?i)^rm\s+.*-[a-z]*[rf]`)},
	{reason: "删除目录或文件（rmdir/unlink）", re: regexp.MustCompile(`(?i)^(rmdir|unlink)\b`)},
	{reason: "不可恢复擦除（shred）", re: regexp.MustCompile(`(?i)^shred\b`)},
	{reason: "格式化文件系统（mkfs）", re: regexp.MustCompile(`(?i)^mkfs(\.[a-z0-9]+)?\b`)},
	{reason: "磁盘分区操作（fdisk/parted/wipefs）", re: regexp.MustCompile(`(?i)^(fdisk|parted|wipefs|sgdisk|blkdiscard)\b`)},
	{reason: "写块设备（dd of=/dev/…）", re: regexp.MustCompile(`(?i)^dd\b.*\bof=/dev/`)},
	{reason: "批量删除（find -delete）", re: regexp.MustCompile(`(?i)^find\b.*-delete\b`)},
	{reason: "批量删除（find -exec rm）", re: regexp.MustCompile(`(?i)^find\b.*-exec\b.*\brm\b`)},
	{reason: "关机或重启（shutdown/reboot/halt/poweroff）", re: regexp.MustCompile(`(?i)^(shutdown|reboot|halt|poweroff)\b`)},
	{reason: "切换运行级别（init 0/6）", re: regexp.MustCompile(`(?i)^init\s+[06]\b`)},
	{reason: "终止进程（kill/killall/pkill）", re: regexp.MustCompile(`(?i)^(kill|killall|pkill)\b`)},
	{reason: "删除账户或组（userdel/groupdel/usermod）", re: regexp.MustCompile(`(?i)^(userdel|groupdel|usermod|groupmod)\b`)},
	{reason: "递归放开权限（chmod -R 777）", re: regexp.MustCompile(`(?i)^chmod\b.*\s-R\b.*\b777\b`)},
	{reason: "递归改属主（chown -R）", re: regexp.MustCompile(`(?i)^chown\b.*\s-R\b`)},
	{reason: "清空防火墙规则（iptables -F）", re: regexp.MustCompile(`(?i)^iptables\b.*-F\b`)},
	{reason: "停用系统服务（systemctl stop/disable/mask）", re: regexp.MustCompile(`(?i)^systemctl\s+(stop|disable|mask)\b`)},
	{reason: "停止服务（service … stop）", re: regexp.MustCompile(`(?i)^service\s+\S+\s+stop\b`)},
	{reason: "覆盖磁盘设备（重定向到块设备）", re: regexp.MustCompile(`(?i)>\s*/dev/(sd|hd|vd|nvme|mmcblk)`)},
	{reason: "清空文件（truncate）", re: regexp.MustCompile(`(?i)^truncate\b`)},
	{reason: "清空定时任务（crontab -r）", re: regexp.MustCompile(`(?i)^crontab\s+-r\b`)},
	{reason: "fork 炸弹", re: regexp.MustCompile(`(?i)^:\(\)\s*\{`)},

	// —— Windows ——
	{reason: "删除文件（del/erase）", re: regexp.MustCompile(`(?i)^(del|erase)\b`)},
	{reason: "递归删除目录（rd/rmdir /s）", re: regexp.MustCompile(`(?i)^(rd|rmdir)\b.*\/s\b`)},
	{reason: "格式化磁盘（format）", re: regexp.MustCompile(`(?i)^format\s+[a-z]:`)},
	{reason: "磁盘分区管理（diskpart）", re: regexp.MustCompile(`(?i)^diskpart\b`)},
	{reason: "终止进程（taskkill）", re: regexp.MustCompile(`(?i)^taskkill\b`)},
	{reason: "删除账户（net user … /delete）", re: regexp.MustCompile(`(?i)^net\s+user\b.*\/delete\b`)},
	{reason: "夺取所有权或改 ACL（takeown/icacls）", re: regexp.MustCompile(`(?i)^(takeown|icacls)\b`)},
	{reason: "删除注册表项（reg delete）", re: regexp.MustCompile(`(?i)^reg\s+delete\b`)},
	{reason: "删除项目（Remove-Item）", re: regexp.MustCompile(`(?i)^remove-item\b`)},
	{reason: "关机重启（Stop-Computer/Restart-Computer）", re: regexp.MustCompile(`(?i)^(stop-computer|restart-computer)\b`)},
	{reason: "擦除空闲空间（cipher /w）", re: regexp.MustCompile(`(?i)^cipher\b.*\/w\b`)},
	{reason: "修改启动配置（bcdedit）", re: regexp.MustCompile(`(?i)^bcdedit\b`)},
	{reason: "清空事件日志（Clear-EventLog）", re: regexp.MustCompile(`(?i)^clear-eventlog\b`)},
	{reason: "删除卷影副本或备份（vssadmin/wbadmin delete）", re: regexp.MustCompile(`(?i)^(vssadmin|wbadmin)\b.*\bdelete\b`)},
	{reason: "清空回收站（Clear-RecycleBin）", re: regexp.MustCompile(`(?i)^clear-recyclebin\b`)},
}

// cmdWrapperWords 是命令前缀里的包装器：出现在真正的命令之前，判定时剥掉。
//
// 例：`sudo rm -rf /` 与 `rm -rf /` 是同一件事。带目录前缀的包装器按文件名
// 识别（/usr/bin/env 与 env 同义）。
var cmdWrapperWords = map[string]bool{
	"sudo": true, "doas": true, "su": true, "env": true, "nohup": true,
	"nice": true, "ionice": true, "stdbuf": true, "time": true, "command": true,
	"exec": true, "eval": true, "setsid": true, "xargs": true, "builtin": true,
	"watch": true, "then": true, "else": true, "do": true, "{": true,
	"busybox": true,
}

// wrapperValueOptions 是带取值的包装器选项：跳过它还要再跳过一个词。
var wrapperValueOptions = map[string]bool{
	"-u": true, "-g": true, "-p": true, "-U": true, "-G": true,
	"--user": true, "--group": true, "--preserve-env": true,
}

// xargsValueOptions 是 xargs 专有的带取值选项。
//
// 这些选项后面跟着一个参数（-n 的条数上限、--arg-file 的文件名……）。不把取值
// 一起跳过，真正的命令会被当成选项值丢掉：`xargs -I {} rm -rf {}` 就漏判了。
var xargsValueOptions = map[string]bool{
	"-l": true, "-n": true, "-p": true, "-s": true,
	"--max-args": true, "--max-lines": true, "--max-procs": true, "--max-chars": true,
	"--arg-file": true, "--replace": true, "--delimiter": true,
}

// builtinDangerPatternCount 返回内置危险模式条数。
func builtinDangerPatternCount() int { return len(builtinDangerRules) }

// builtinDangerRuleView 是内置危险模式的只读视图（命中原因 + 正则源码）。
type builtinDangerRuleView struct {
	Reason  string `json:"reason"`
	Pattern string `json:"pattern"`
}

// builtinDangerRuleViews 导出内置清单供控制台只读展示。
//
// 正则源码取自 regexp.Regexp.String()，正是操作员要看到的「这条规则长什么
// 样」。内置清单是代码常量、常开，控制台不提供任何修改入口。
func builtinDangerRuleViews() []builtinDangerRuleView {
	out := make([]builtinDangerRuleView, 0, len(builtinDangerRules))
	for _, rule := range builtinDangerRules {
		out = append(out, builtinDangerRuleView{Reason: rule.reason, Pattern: rule.re.String()})
	}
	return out
}

// effectiveDangerPatternCount 返回生效的危险模式总数（内置 + 控制台追加）。
//
// extraCount 是追加模式的条数（不是清单本身）：状态接口只报条数、不回清单正文。
func effectiveDangerPatternCount(extraCount int) int {
	return len(builtinDangerRules) + extraCount
}

// matchDangerousCommand 判定命令串是否命中危险规则。
//
// extra 是控制台配置的追加模式（原始正则文本）：追加模式按**整条命令串**
// 匹配，便于操作员写跨段的条件；extra 里若有非法正则，返回错误由调用方
// 拒绝该次调用（fail-closed），不按「没有追加规则」放行。
//
// 返回的 hit 是可读的命中原因（不含任何凭证），空串表示未命中。
func matchDangerousCommand(command string, extra []string) (string, error) {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return "", nil
	}

	for _, item := range extra {
		pattern := strings.TrimSpace(item)
		if pattern == "" {
			continue
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return "", fmt.Errorf("追加危险模式不是合法正则：%v", err)
		}
		if re.MatchString(cmd) {
			return "追加规则：" + pattern, nil
		}
	}

	if hit := builtinDangerHit(cmd, 0); hit != "" {
		return hit, nil
	}
	return "", nil
}

// builtinDangerHit 逐段比对内置模式，返回第一条命中的可读原因（空串表示未命中）。
//
// 判定在三个层面展开，避免最常见的绕过：
//   - 段：命令串按 shell 分隔符切段，每段单独判；
//   - 路径：首个词带目录前缀时（/bin/rm、/usr/bin/find）另取一份剥掉目录的
//     写法再判一次，绝对路径与裸命令等价；
//   - 解释器参数：`sh -c '<命令>'` 的内层命令再展开一层判定。
func builtinDangerHit(cmd string, depth int) string {
	for _, seg := range splitCommandSegments(cmd) {
		prepared := prepareCommandSegment(seg)
		if prepared == "" {
			continue
		}
		if hit := matchBuiltinRule(prepared); hit != "" {
			return hit
		}
		if depth < maxShellExpandDepth {
			if inner, ok := shellCommandPayload(prepared); ok {
				if hit := builtinDangerHit(inner, depth+1); hit != "" {
					return hit
				}
			}
		}
	}
	return ""
}

// matchBuiltinRule 比对一段命令与内置模式。
//
// 同时比对剥掉目录前缀的写法：/bin/rm -rf / 与 rm -rf / 是同一件事。
func matchBuiltinRule(prepared string) string {
	variants := []string{prepared}
	if alt := stripCommandPath(prepared); alt != prepared {
		variants = append(variants, alt)
	}
	for _, rule := range builtinDangerRules {
		for _, v := range variants {
			if rule.re.MatchString(v) {
				return "内置规则：" + rule.reason
			}
		}
	}
	return ""
}

// commandRiskCheck 是命令类工具（host.cmd 与中转 exec）的按次危险判定。
//
// 追加模式从 mcp_setting 读取；读取或解析失败按 fail-closed 处理——
// 判定不了就不放行，而不是悄悄按「无追加规则」执行。
func commandRiskCheck(command string) (bool, string, error) {
	extra, err := model.DangerPatternList()
	if err != nil {
		return false, "", fmt.Errorf("危险命令规则配置异常，本次调用已拒绝执行：%v", err)
	}
	hit, err := matchDangerousCommand(command, extra)
	if err != nil {
		return false, "", err
	}
	return hit != "", hit, nil
}

// splitCommandSegments 把命令串按 shell 分隔符切段。
//
// 分隔符：换行、;、&&、||、&、|、$( ) 与反引号。`find … -exec … \;` 里的
// 转义分号会被切开——切开后 find 段仍命中 find 规则，代价是漏判 exec 里的
// rm（find -exec rm 由专门的一条模式覆盖）。
func splitCommandSegments(cmd string) []string {
	s := strings.ReplaceAll(cmd, "\r\n", "\n")
	s = strings.ReplaceAll(s, "&&", "\n")
	s = strings.ReplaceAll(s, "||", "\n")
	s = strings.ReplaceAll(s, ";", "\n")
	s = strings.ReplaceAll(s, "&", "\n")
	s = strings.ReplaceAll(s, "|", "\n")
	s = strings.ReplaceAll(s, "$(", "\n")
	s = strings.ReplaceAll(s, "`", "\n")
	parts := strings.Split(s, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// prepareCommandSegment 归一化一段命令：剥掉包装器与前置赋值，去掉引号。
func prepareCommandSegment(seg string) string {
	seg = strings.TrimSpace(seg)
	if seg == "" {
		return ""
	}
	seg = strings.NewReplacer("\"", "", "'", "").Replace(seg)

	inWrapper := false
	wrapper := ""
	for {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return ""
		}
		token, rest := firstCommandToken(seg)
		lower := strings.ToLower(pathBase(token))
		if cmdWrapperWords[lower] {
			seg = rest
			inWrapper = true
			wrapper = lower
			continue
		}
		if isEnvAssignment(token) {
			seg = rest
			continue
		}
		if !inWrapper {
			return seg
		}
		// 包装器之后：跳过选项（及其取值）与前置赋值，直到遇到真正的命令。
		if strings.HasPrefix(token, "-") {
			seg = rest
			if wrapperOptionTakesValue(wrapper, token, lower) {
				if _, after := firstCommandToken(seg); after != "" {
					seg = after
				}
			}
			continue
		}
		return seg
	}
}

// wrapperOptionTakesValue 判断包装器后的选项是否带取值。
//
// rawToken 是选项原文，lower 是它的小写形式：xargs 的 -I（大写，带占位符参数）
// 与 -i（GNU 下默认值 "{}"，不接参数）行为不同，只能靠原文区分。
func wrapperOptionTakesValue(wrapper, rawToken, lower string) bool {
	if wrapperValueOptions[lower] {
		return true
	}
	if wrapper != "xargs" {
		return false
	}
	if rawToken == "-I" {
		return true
	}
	return xargsValueOptions[lower]
}

// maxShellExpandDepth 限制 `sh -c` 内层命令的展开层数（防嵌套套娃）。
const maxShellExpandDepth = 2

// shellExecPattern 匹配把命令藏在解释器参数里的写法：
// `sh -c 'rm -rf /'`、`bash -lc "rm -rf /"`、`/bin/sh -c ...`。
var shellExecPattern = regexp.MustCompile(`(?i)^(?:[^\s]*[\\/])?(?:sh|bash|zsh|dash|ksh|powershell|pwsh)\b\s+-[a-z]*c[a-z]*\s+(.*)$`)

// cmdExecPattern 匹配 Windows 的 `cmd /c <命令>` 与 `cmd.exe /c <命令>`。
var cmdExecPattern = regexp.MustCompile(`(?i)^(?:[^\s]*[\\/])?(?:cmd|cmd\.exe)\b\s+\/[a-z]+\s+(.*)$`)

// pathBase 取路径词的文件名部分：/bin/rm → rm，
// C:\Windows\System32\cmd.exe → cmd.exe。词里没有路径分隔符时原样返回。
func pathBase(token string) string {
	if i := strings.LastIndexAny(token, `/\`); i >= 0 && i+1 < len(token) {
		return token[i+1:]
	}
	return token
}

// stripCommandPath 剥掉首个词里的目录前缀：/bin/rm -rf / → rm -rf /。
//
// 只动首个词（真正的命令名）：参数里的路径保持原样，重定向与管道写法
// （>/dev/sda）也不能动——那些靠原样匹配。
func stripCommandPath(seg string) string {
	token, rest := firstCommandToken(seg)
	if token == "" {
		return seg
	}
	if strings.ContainsAny(token, "><|&$`()") {
		return seg
	}
	base := pathBase(token)
	if base == token {
		return seg
	}
	if rest == "" {
		return base
	}
	return base + " " + rest
}

// shellCommandPayload 取出 `sh -c '<命令>'` / `cmd /c <命令>` 里的内层命令。
func shellCommandPayload(prepared string) (string, bool) {
	for _, re := range []*regexp.Regexp{shellExecPattern, cmdExecPattern} {
		m := re.FindStringSubmatch(prepared)
		if m == nil {
			continue
		}
		if inner := strings.TrimSpace(m[1]); inner != "" {
			return inner, true
		}
	}
	return "", false
}

// firstCommandToken 取出首个词与其余部分。
func firstCommandToken(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return s, ""
	}
	return s[:idx], strings.TrimSpace(s[idx:])
}

// isEnvAssignment 判断一个词是否是环境变量赋值（FOO=bar）。
func isEnvAssignment(token string) bool {
	idx := strings.Index(token, "=")
	if idx <= 0 {
		return false
	}
	name := token[:idx]
	for i, r := range name {
		switch {
		case r == '_':
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}
