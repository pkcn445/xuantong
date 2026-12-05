// Package workersdk 的 AI 可读能力清单（capability manifest）。
//
// 每个 worker 在 GetStatus 中通过 WorkerStatus.capability_json 上报一份
// xt-caps/v1 格式的能力清单，master 添加节点/探活时拉取并落台账，用于组装
// MCP 工具目录。清单只描述「节点声称支持哪些操作」以及给 AI 看的说明与参数
// schema，不参与调度决策，也不含任何密钥材料。
//
// 五类内置清单以编译期常量形式定义在本文件：worker 的 GetStatus 与 master 对
// 旧 worker 的兜底共用同一份内容，避免双写漂移。
package workersdk

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// CapabilitySchema 是能力清单的版本标识。
const CapabilitySchema = "xt-caps/v1"

// 操作风险档。
const (
	RiskSafe      = "safe"      // 只读
	RiskNormal    = "normal"    // 常规操作
	RiskDangerous = "dangerous" // 删除/破坏类，MCP 调用需人工审批
)

// 清单与单个操作的尺寸上限，防止自定义节点返回超大文档。
const (
	maxCapabilityOperations = 64
	maxCapabilityBytes      = 64 << 10
	maxCapabilityIDRunes    = 64
	maxCapabilityTitleRunes = 128
	maxCapabilityDescRunes  = 2048
	maxCapabilityParamRunes = 512
)

// 节点类别标识（与台账 kind 一致）。
//
// 监听器节点是一类可容纳多种协议实现的节点：内置实现走 HTTP 控制面，
// 第三方可自声明 tcp / dns 等协议，协议身份由各自的规范标识区分。
const (
	CapKindListener = "listener"
	CapKindFile     = "file"
	CapKindPty      = "pty"
	CapKindNc       = "nc"
	CapKindProxy    = "proxy"
)

// capabilityOpIDPattern 约束操作 id：小写字母/数字开头，允许小写字母、数字、
// 下划线与点，最长 64 字符（如 host.file.delete）。
var capabilityOpIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.]{0,63}$`)

// CapabilityManifest 是 xt-caps/v1 能力清单。
type CapabilityManifest struct {
	Schema     string                `json:"schema"`
	Worker     CapabilityWorker      `json:"worker"`
	Operations []CapabilityOperation `json:"operations"`
}

// CapabilityWorker 标识清单所属节点。
type CapabilityWorker struct {
	Kind string `json:"kind"`
	Spec string `json:"spec"`
}

// CapabilityOperation 是清单中的单个操作声明。
type CapabilityOperation struct {
	ID          string                `json:"id"`
	Title       string                `json:"title"`
	Description string                `json:"description"`
	Category    string                `json:"category"`
	Risk        string                `json:"risk"`
	Params      CapabilityParamSchema `json:"params"`
}

// CapabilityParamSchema 是参数 schema 的受限子集（JSON Schema object）。
type CapabilityParamSchema struct {
	Type       string                             `json:"type"`
	Properties map[string]CapabilityParamProperty `json:"properties,omitempty"`
	Required   []string                           `json:"required,omitempty"`
}

// CapabilityParamProperty 是单个参数的类型声明。
type CapabilityParamProperty struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

// ValidateCapabilityManifest 校验节点上报的能力清单。
//
// 约束：schema 版本正确、节点类型可识别、spec 非空、操作数量与文本长度有上限、
// 操作 id 格式合法且唯一、风险档属于 safe/normal/dangerous、参数 schema 只使用
// 受限子集（顶层 object + string/integer/number/boolean/array/object 参数 +
// enum/required/description）。object 参数只作自由结构提示，不做递归校验。
func ValidateCapabilityManifest(m *CapabilityManifest) error {
	if m == nil {
		return fmt.Errorf("能力清单为空")
	}
	if m.Schema != CapabilitySchema {
		return fmt.Errorf("能力清单版本不受支持：%q（期望 %q）", m.Schema, CapabilitySchema)
	}
	if !KnownCapabilityKind(m.Worker.Kind) {
		return fmt.Errorf("能力清单的节点类型无法识别：%q", m.Worker.Kind)
	}
	if strings.TrimSpace(m.Worker.Spec) == "" {
		return fmt.Errorf("能力清单缺少规范标识")
	}
	if len(m.Operations) > maxCapabilityOperations {
		return fmt.Errorf("能力清单操作数量超限：%d（上限 %d）", len(m.Operations), maxCapabilityOperations)
	}
	seen := make(map[string]struct{}, len(m.Operations))
	for i := range m.Operations {
		op := &m.Operations[i]
		if !capabilityOpIDPattern.MatchString(op.ID) {
			return fmt.Errorf("操作 id 非法：%q", op.ID)
		}
		if _, dup := seen[op.ID]; dup {
			return fmt.Errorf("操作 id 重复：%q", op.ID)
		}
		seen[op.ID] = struct{}{}
		if !utf8.ValidString(op.Title) || strings.TrimSpace(op.Title) == "" || utf8.RuneCountInString(op.Title) > maxCapabilityTitleRunes {
			return fmt.Errorf("操作 %s 的标题为空或超长", op.ID)
		}
		if utf8.RuneCountInString(op.Description) > maxCapabilityDescRunes {
			return fmt.Errorf("操作 %s 的描述超长", op.ID)
		}
		if op.Risk != RiskSafe && op.Risk != RiskNormal && op.Risk != RiskDangerous {
			return fmt.Errorf("操作 %s 的风险档非法：%q", op.ID, op.Risk)
		}
		if err := validateCapabilityParams(op.ID, &op.Params); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("能力清单无法序列化：%w", err)
	}
	if len(raw) > maxCapabilityBytes {
		return fmt.Errorf("能力清单体积超限：%d 字节（上限 %d）", len(raw), maxCapabilityBytes)
	}
	return nil
}

func validateCapabilityParams(opID string, p *CapabilityParamSchema) error {
	if p == nil || p.Type == "" {
		return nil
	}
	if p.Type != "object" {
		return fmt.Errorf("操作 %s 的参数 schema 必须是 object", opID)
	}
	for name, prop := range p.Properties {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("操作 %s 存在空的参数名", opID)
		}
		switch prop.Type {
		case "string", "integer", "number", "boolean", "array", "object":
		default:
			return fmt.Errorf("操作 %s 的参数 %s 类型不受支持：%q", opID, name, prop.Type)
		}
		if utf8.RuneCountInString(prop.Description) > maxCapabilityParamRunes {
			return fmt.Errorf("操作 %s 的参数 %s 描述超长", opID, name)
		}
	}
	for _, name := range p.Required {
		if _, ok := p.Properties[name]; !ok {
			return fmt.Errorf("操作 %s 的必填参数 %s 未在 properties 中声明", opID, name)
		}
	}
	return nil
}

// ParseCapabilityManifest 解析并校验能力清单 JSON 文本。
func ParseCapabilityManifest(raw string) (*CapabilityManifest, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("能力清单为空")
	}
	var m CapabilityManifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("能力清单不是合法 JSON：%w", err)
	}
	if err := ValidateCapabilityManifest(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// KnownCapabilityKind 判断节点类别是否属于内置五类。
func KnownCapabilityKind(kind string) bool {
	switch kind {
	case CapKindListener, CapKindFile, CapKindPty, CapKindNc, CapKindProxy:
		return true
	}
	return false
}

// BuiltinCapability 返回某类节点的内置缺省能力清单（未知类别返回 nil）。
func BuiltinCapability(kind string) *CapabilityManifest {
	switch kind {
	case CapKindListener:
		return builtinListenerCapability()
	case CapKindFile:
		return builtinFileCapability()
	case CapKindPty:
		return builtinPtyCapability()
	case CapKindNc:
		return builtinNcCapability()
	case CapKindProxy:
		return builtinProxyCapability()
	}
	return nil
}

// BuiltinCapabilityJSON 返回某类节点的内置缺省能力清单 JSON 文本。
// 内置清单是编译期常量，序列化失败只可能是代码错误，此时返回空串让调用方回落。
func BuiltinCapabilityJSON(kind string) string {
	m := BuiltinCapability(kind)
	if m == nil {
		return ""
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(raw)
}

// MergeCapability 合并两份能力清单：base 的操作全部保留，extra 里独有的操作按
// 顺序追加到末尾（同 id 以 base 为准，不覆盖 base 的声明）。
//
// 用于「节点自述清单 + 该类型内置缺省清单」的并集场景：同规范版本的节点若由
// 旧二进制编译，其自述清单会落后于 master 的内置清单，并集保证 master 已支持
// 的操作不会因节点未升级而消失。
func MergeCapability(base, extra *CapabilityManifest) *CapabilityManifest {
	if base == nil {
		return extra
	}
	if extra == nil {
		return base
	}
	merged := *base
	merged.Operations = make([]CapabilityOperation, 0, len(base.Operations)+len(extra.Operations))
	merged.Operations = append(merged.Operations, base.Operations...)
	seen := make(map[string]struct{}, len(base.Operations)+len(extra.Operations))
	for i := range base.Operations {
		seen[base.Operations[i].ID] = struct{}{}
	}
	for i := range extra.Operations {
		id := extra.Operations[i].ID
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		merged.Operations = append(merged.Operations, extra.Operations[i])
	}
	return &merged
}

// BuiltinOperation 在内置清单中按 id 查找操作声明。
func BuiltinOperation(kind, opID string) *CapabilityOperation {
	m := BuiltinCapability(kind)
	if m == nil {
		return nil
	}
	for i := range m.Operations {
		if m.Operations[i].ID == opID {
			return &m.Operations[i]
		}
	}
	return nil
}

func emptyCapability(kind, spec string) *CapabilityManifest {
	return &CapabilityManifest{
		Schema:     CapabilitySchema,
		Worker:     CapabilityWorker{Kind: kind, Spec: spec},
		Operations: []CapabilityOperation{},
	}
}

func capabilityOp(id, title, desc, category, risk string, props map[string]CapabilityParamProperty, required ...string) CapabilityOperation {
	return CapabilityOperation{
		ID: id, Title: title, Description: desc, Category: category, Risk: risk,
		Params: CapabilityParamSchema{Type: "object", Properties: props, Required: required},
	}
}

func capParam(typ, desc string, enum ...string) CapabilityParamProperty {
	return CapabilityParamProperty{Type: typ, Description: desc, Enum: enum}
}

// builtinListenerCapability 返回监听器节点的内置缺省能力清单。
//
// 清单描述的是监听器契约的标准业务操作，与后门交互的协议无关。
// 第三方监听器若不支持某些操作（如注入、进程克隆、终端会话），
// MUST 整体上报自己的能力清单而非在此基础上追加。
func builtinListenerCapability() *CapabilityManifest {
	m := emptyCapability(CapKindListener, "http/v1")
	m.Operations = []CapabilityOperation{
		capabilityOp("host.list", "列出受控主机",
			"列出监听器节点上全部受控主机的本地 IP、出口 IP、主机名、账户、操作系统、PID、最后心跳、睡眠倒计时、备注与在线状态。只读操作。",
			"主机管理", RiskSafe, nil),
		capabilityOp("host.detail", "查询单台主机详情",
			"按主机标识返回单台受控主机的详细信息（含能力 caps 与最近一次进程快照）。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{"host_id": capParam("string", "主机标识（beacon id）")},
			"host_id"),
		capabilityOp("host.cmd", "在受控主机执行 shell 命令",
			"向指定在线主机下发 shell 命令（0xA1，等价于后门指令 shell <command>）并立即返回任务标识；命令结果不随调用返回，用 host.task.get 按任务标识取回。命令内容由 AI 提供，执行以当前登录账户权限为准。命令若命中危险命令模式（内置清单 + 控制台追加模式），本次调用不会立即执行，会落待审批记录等待操作员人工审批。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"command": capParam("string", "要执行的 shell 命令串（不要带 shell 前缀）"),
			},
			"host_id", "command"),
		capabilityOp("host.command", "执行主机后门指令",
			"把整行后门指令交给监听器解析并执行：shell <命令>、execute <路径> [参数...]、help 或监听器扩展指令。任务类指令返回 task_id 与 task_type；help 或本地输出直接返回 output 且不产生任务。首词为 shell/execute 时按危险命令模式逐次判定；自定义指令不套 shell 正则。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"command": capParam("string", "整行后门指令（首词必须是 shell / execute / help 或监听器扩展指令）"),
			},
			"host_id", "command"),
		capabilityOp("host.command.help", "列出主机后门指令",
			"返回当前监听器支持的主机后门指令列表（shell / execute / help / 扩展指令）；只读，不产生任务。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
			},
			"host_id"),
		capabilityOp("host.dir.list", "列出主机目录",
			"列出指定在线主机的目录；fresh=true 时强制下发一次目录列举任务并返回任务标识，否则优先返回节点缓存。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"path":    capParam("string", "要列举的目录路径"),
				"fresh":   capParam("boolean", "是否强制刷新（有缓存也下发列举任务）"),
			},
			"host_id", "path"),
		capabilityOp("host.file.upload", "投递文件到主机",
			"先把操作员提供的文件上传到文件节点，再向主机下发投递任务（0xA5）。文件内容以 Base64 传入，适合中小文件；大文件建议走控制台。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":        capParam("string", "主机标识"),
				"file_node":      capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"filename":       capParam("string", "落地文件名"),
				"target_dir":     capParam("string", "目标目录"),
				"content_base64": capParam("string", "文件内容的 Base64 编码"),
			},
			"host_id", "filename", "target_dir", "content_base64"),
		capabilityOp("host.file.download", "从主机回传文件",
			"向指定在线主机下发文件回传任务（0xA6）；回传完成后文件出现在文件节点回传分区，可用 file.sync.list 查询并取得临时访问凭证。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":   capParam("string", "主机标识"),
				"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"path":      capParam("string", "主机上的文件绝对路径"),
			},
			"host_id", "path"),
		capabilityOp("host.file.dispatch", "把文件库对象投递到主机",
			"把文件节点 file 桶（文件存储区）里已登记的对象投递到指定主机（0xA5）；文件字节流由后门直连文件节点取，不经过 master。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":  capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"object_key": capParam("string", "文件存储区对象 key"),
				"host_id":    capParam("string", "主机标识"),
				"target_dir": capParam("string", "目标目录"),
				"filename":   capParam("string", "落地文件名（缺省取元数据里的文件名）"),
			},
			"object_key", "host_id", "target_dir"),
		capabilityOp("host.file.delete", "删除主机文件",
			"向指定在线主机下发删除文件任务（0xA7）。不可恢复，MCP 调用会被拦截并等待操作员在控制台人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"path":    capParam("string", "要删除的文件绝对路径"),
			},
			"host_id", "path"),
		capabilityOp("host.proc.list", "查看主机进程列表",
			"读取主机最近一次进程快照（PID、PPID、名称、用户、架构、会话、路径）。fresh=true 时会下发一次 0xA2 刷新任务。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"fresh":   capParam("boolean", "是否强制刷新进程快照"),
			},
			"host_id"),
		capabilityOp("host.proc.kill", "终止主机进程",
			"终止指定主机上的进程（0xAA）。后门自身 PID、Windows 0/4 与 Linux 1 被禁止。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"pid":     capParam("integer", "要终止的进程 PID"),
			},
			"host_id", "pid"),
		capabilityOp("host.plugin.list", "列出主机运行中的插件",
			"列出指定主机上运行中的插件（0xAB list）：编号、类型、入口或执行方式、启动时间、阶段与已收输出字节数。结果经任务日志查询工具读取。要求后门具备 plugin_ctl_v1。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
			},
			"host_id"),
		capabilityOp("host.plugin.kill", "终止主机运行中的插件",
			"终止指定主机上指定编号的运行中插件（0xAB kill）。插件不设固定执行时限，长跑插件由操作员治理；终止可能使插件遗留在途线程。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"plugin":  capParam("integer", "要终止的插件编号（0xAB list 的 id）"),
			},
			"host_id", "plugin"),
		capabilityOp("host.inject", "向主机进程注入 Shellcode",
			"向在线 Windows x64 主机注入最近生成的 Shellcode（0xB4），要求后门具备 proc_inject_v1 能力。高风险，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"pid":     capParam("integer", "目标进程 PID"),
			},
			"host_id", "pid"),
		capabilityOp("host.tasklog", "查询主机任务日志",
			"返回指定主机最近的命令、文件、目录、进程等任务记录（含时间、操作人、动作、脱敏摘要与结果）。可按任务标识或任务类型过滤，结果多时用 offset/limit 翻页。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"task_id": capParam("string", "任务标识（精确过滤，可空）"),
				"type":    capParam("string", "任务类型码（如 0xA1，可空）"),
				"offset":  capParam("integer", "分页偏移（按条计，缺省 0）"),
				"limit":   capParam("integer", "每页条数（缺省 50）"),
			},
			"host_id"),
		capabilityOp("host.task.get", "按任务标识查询任务",
			"按任务标识精确返回该任务的状态、类型、摘要与结果；跨主机或未知标识返回未找到。结果文本可用 offset/limit 分片。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"task_id": capParam("string", "任务标识（任务类工具返回的 task_id）"),
				"offset":  capParam("integer", "结果文本分片偏移（按字符计）"),
				"limit":   capParam("integer", "结果文本分片长度（按字符计，缺省返回全文）"),
			},
			"host_id", "task_id"),
		capabilityOp("host.remove", "移除受控主机",
			"从监听器节点删除该主机的台账记录与会话。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{"host_id": capParam("string", "主机标识")},
			"host_id"),
		capabilityOp("host.exit", "强制主机下线",
			"向指定在线主机下发退出任务（0x001），后门进程退出、主机离线；重新上线需重新投放载荷。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{"host_id": capParam("string", "主机标识")},
			"host_id"),
		capabilityOp("host.remark", "设置主机备注",
			"设置指定主机的备注（写入监听器节点主机库并记入任务日志）。备注不能为空；只改备注，不影响会话。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"remark":  capParam("string", "备注内容"),
			},
			"host_id", "remark"),
		capabilityOp("host.settime", "修改主机心跳间隔",
			"修改指定在线主机的后门心跳间隔（0x002），单位秒；小于 1 秒按 1 秒处理。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"seconds": capParam("integer", "新的心跳间隔（秒）"),
			},
			"host_id", "seconds"),
		capabilityOp("host.clone", "克隆主机进程",
			"以指定在线主机上某个 PID 的映像克隆出新进程，并向新进程注入最近生成的 Shellcode（0xA3）。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"pid":     capParam("integer", "克隆模板的来源进程 PID"),
			},
			"host_id", "pid"),
		capabilityOp("host.lateral.list", "列出横向链路",
			"列出本节点横向链路台账：父级/子级主机、传输、方向、状态、深度与叶子产物元数据。只读操作，不含任何密钥。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"parent_host_id": capParam("string", "按父级主机过滤（可空）"),
				"state":          capParam("string", "按状态过滤（可空）"),
			}),
		capabilityOp("host.topology", "查看网络拓扑",
			"聚合受控主机、横向链路与一键投递终态，返回拓扑节点与边。只读操作，不含任何密钥，也不写执行日志。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"worker": capParam("string", "监听器节点名（可空，聚合全部）"),
			}),
		capabilityOp("host.lateral.create", "创建横向链路",
			"在在线父级上创建横向链路：编译叶子载荷并推文件节点，返回 object key 与 sha256。technique=manual 时操作员自行投递。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"parent_host_id": capParam("string", "在线父级主机标识"),
				"transport":      capParam("string", "传输：smb / tcp"),
				"direction":      capParam("string", "方向：bind / reverse"),
				"target_host":    capParam("string", "目标 IP/主机名"),
				"os":             capParam("string", "叶子目标系统"),
				"arch":           capParam("string", "叶子目标架构"),
			},
			"parent_host_id", "transport", "direction", "target_host"),
		capabilityOp("host.lateral.start", "启动横向链路",
			"取链路 0xB6 任务内容并下发父级（首启与父级重启后的恢复共用同一入口）。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"link_id":        capParam("string", "链路标识"),
				"parent_host_id": capParam("string", "父级主机标识"),
			},
			"link_id", "parent_host_id"),
		capabilityOp("host.lateral.close", "关闭横向链路",
			"撤销链路：关闭中继与链路会话，并尽力下发 0xB7 停止父级中继。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"link_id":        capParam("string", "链路标识"),
				"parent_host_id": capParam("string", "父级主机标识"),
			},
			"link_id", "parent_host_id"),
		capabilityOp("host.lateral.remove", "删除横向链路",
			"删除一条已关闭或已过期的链路记录（仅 closed/expired 可删）。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"link_id":        capParam("string", "链路标识"),
				"parent_host_id": capParam("string", "父级主机标识"),
			},
			"link_id", "parent_host_id"),
		capabilityOp("host.lateral.exec", "一键横向投递",
			"创建链路并自动投递叶子载荷到目标执行（psexec=Windows ADMIN$+服务，ssh=Linux SSH），成功后可自动启动链路。凭据即用即弃或引用凭据本，不回显。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"parent_host_id": capParam("string", "在线父级主机标识"),
				"technique":      capParam("string", "投递技术：psexec / ssh"),
				"transport":      capParam("string", "传输（psexec 配 smb、ssh 配 tcp）"),
				"direction":      capParam("string", "方向：bind / reverse"),
				"target_host":    capParam("string", "目标 IP/主机名"),
				"cred_kind":      capParam("string", "凭据形态：pw / token"),
				"username":       capParam("string", "凭据用户名（pw 时）"),
				"password":       capParam("string", "凭据口令（pw 时，掩码）"),
				"cred_ref":       capParam("string", "凭据本记录 id（与 username/password 二选一）"),
				"cleanup":        capParam("string", "清理策略：full / service / none"),
				"auto_start":     capParam("boolean", "成功后自动启动链路（缺省 true）"),
			},
			"parent_host_id", "technique", "transport", "direction", "target_host", "cred_kind"),
		capabilityOp("host.exec", "在主机执行程序",
			"在指定在线主机上直接拉起可执行文件（0xB2），可带命令行参数；与 host.cmd 的 shell 执行不同。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id": capParam("string", "主机标识"),
				"path":    capParam("string", "主机上的可执行文件路径"),
				"args":    capParam("string", "命令行参数（可空）"),
			},
			"host_id", "path"),
		capabilityOp("host.file.zip", "压缩主机文件或目录",
			"在指定在线主机上把文件或目录压缩为 zip（0xA9）。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":     capParam("string", "主机标识"),
				"target_path": capParam("string", "要压缩的路径"),
				"save_name":   capParam("string", "压缩包文件名"),
			},
			"host_id", "target_path", "save_name"),
		capabilityOp("host.dir.create", "在主机创建目录",
			"在指定在线主机上创建目录（0xB1）。os_type 用于按目标系统拼接路径（缺省按 Linux 规则）。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":     capParam("string", "主机标识"),
				"target_path": capParam("string", "父目录路径"),
				"dir_name":    capParam("string", "目录名"),
				"os_type":     capParam("string", "目标系统（可空）", "windows", "linux"),
			},
			"host_id", "target_path", "dir_name"),
		capabilityOp("host.file.rename", "重命名主机文件",
			"重命名指定在线主机上的文件（0xB0）。os_type 用于按目标系统拼接路径（缺省按 Linux 规则）。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":     capParam("string", "主机标识"),
				"target_path": capParam("string", "原文件路径"),
				"new_name":    capParam("string", "新文件名"),
				"os_type":     capParam("string", "目标系统（可空）", "windows", "linux"),
			},
			"host_id", "target_path", "new_name"),
		capabilityOp("host.tasklog.clear", "清空主机任务日志",
			"清空指定主机的全部任务执行日志。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{"host_id": capParam("string", "主机标识")},
			"host_id"),
		capabilityOp("worker.server.get", "查询后门回连地址",
			"返回本监听器节点用于生成后门的回连地址、端口与路由（来自节点自述 meta_json）。只读操作。",
			"节点管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"listener": capParam("string", "监听器节点名称（缺省取最早添加的节点）"),
			}),
		capabilityOp("worker.server.set", "修改后门回连地址",
			"修改本监听器节点的后门回连地址与端口（同步后续编译，只影响新生成的载荷）。",
			"节点管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"listener": capParam("string", "监听器节点名称（缺省取最早添加的节点）"),
				"ip":       capParam("string", "新的回连 IP 或主机名"),
				"port":     capParam("integer", "新的回连端口"),
			},
			"ip", "port"),
		capabilityOp("worker.console.exec", "在监听器节点控制台执行命令",
			"向本监听器节点发送一条控制台命令并返回文本输出。命令集由节点实现者自定义，先执行 help 查看可用命令。",
			"节点管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"name":    capParam("string", "监听器节点名称"),
				"command": capParam("string", "整行命令（如 help）"),
			},
			"name", "command"),
		capabilityOp("host.terminal.open", "打开超级终端会话",
			"为主机申请超级终端会话：向终端节点铸发一次性会话凭证，并经本监听器节点下发 0xB3 让后门接入；返回终端 ws 地址与操作员凭证（单次使用、短 TTL）。终端字节流由客户端直连终端节点，不经过 master。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":       capParam("string", "主机标识"),
				"terminal_node": capParam("string", "终端节点名称（缺省取最早添加的终端节点）"),
				"exec":          capParam("string", "终端可执行路径（可空，按主机平台选择）"),
			},
			"host_id"),
		capabilityOp("host.terminal.relay.open", "打开超级终端中转",
			"为主机打开一条 AI 终端中转：由 master 持一次性会话凭证直连终端节点，返回 relay_id 供后续执行命令与读取输出。终端字节流在 AI 路径上经过 master，返回值不含任何凭证。打开后需等待后门接入终端才能拿到输出。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":       capParam("string", "主机标识"),
				"terminal_node": capParam("string", "终端节点名称（缺省取最早添加的终端节点）"),
				"exec":          capParam("string", "终端可执行路径（可空，按主机平台选择）"),
			},
			"host_id"),
		capabilityOp("plugin.load", "让主机加载插件",
			"让指定在线主机加载已登记的插件（0xA8）：BOF 插件按 manifest 打包参数后内存加载，非 BOF 插件按字符串参数落盘执行。",
			"插件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":   capParam("string", "主机标识"),
				"plugin_id": capParam("string", "插件元数据 id（plugin.list 的 id）"),
				"file_node": capParam("string", "文件管理节点名称（缺省取最早添加）"),
				"params":    capParam("object", "BOF 参数对象（键为 manifest 声明的参数名）"),
				"arguments": capParam("string", "非 BOF 插件的参数字符串"),
			},
			"host_id", "plugin_id"),
		capabilityOp("proxy.forward.create", "创建端口转发",
			"经本监听器节点向主机下发 0xB5 建立端口转发：先由代理节点绑定监听端口并铸发转发 key，再把控制地址、key、目标与转发 ID 下发到主机。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"proxy_node":      capParam("string", "代理节点名称（缺省取最早添加）"),
				"listener_worker": capParam("string", "主机归属的监听器节点名称（可空，由 master 解析）"),
				"host_id":         capParam("string", "主机标识"),
				"listen_port":     capParam("integer", "代理节点监听端口"),
				"target":          capParam("string", "固定目标 host:port"),
				"remark":          capParam("string", "备注（可空）"),
			},
			"host_id", "listen_port", "target"),
		capabilityOp("implant.menu", "查询后门生成参数菜单",
			"返回监听器节点的五段式生成参数菜单（目标系统、系统架构、编译选项、载荷生成、特殊参数），含禁用原因与默认值；菜单键可直接用于 implant.generate。只读操作。",
			"后门生成器", RiskSafe,
			map[string]CapabilityParamProperty{
				"listener": capParam("string", "监听器节点名称（缺省取最早添加的监听器节点）"),
				"os":       capParam("string", "目标系统（可空）", "windows", "linux"),
				"arch":     capParam("string", "目标架构（可空）", "amd64", "386", "arm64"),
			}),
		capabilityOp("implant.generate", "生成后门载荷",
			"按监听器节点的生成菜单生成后门产物并写入文件节点的产物分区。敏感载荷（shellcode/stager/linux loader）仍受 implant:danger 权限约束。",
			"后门生成器", RiskNormal,
			map[string]CapabilityParamProperty{
				"listener":  capParam("string", "监听器节点名称"),
				"file_node": capParam("string", "文件管理节点名称"),
				"os":        capParam("string", "目标系统", "windows", "linux"),
				"arch":      capParam("string", "目标架构", "amd64", "386", "arm64"),
				"payload":   capParam("string", "载荷类型键（取自生成菜单）"),
				"compile":   capParam("string", "编译选项键（可空）"),
				"special":   capParam("string", "特殊参数（可空）"),
			},
			"listener", "file_node", "os", "arch", "payload"),
	}
	return m
}

// DefaultListenerCapability 返回 SDK 监听器未显式提供能力清单时的缺省清单。
//
// 只包含两部分的并集：
//   - Service 接口保证的核心操作（主机列表/详情/命令/目录/任务日志/备注/移除等）；
//   - 可选接口（Builder、ConsoleProvider、HostCommandProvider、LateralProvider）
//     对应的操作，随后由 listenerworker 启动期的 gates 按实际实现裁剪。
//
// host.inject、host.clone、host.proc.kill、host.terminal.*、proxy.forward.create、
// host.file.*、plugin.load 等依赖具体后门或其它数据面节点的操作**不在缺省清单内**：
// 这些能力无法从 Service 接口推断，必须由实现者在 Options.Capability 里显式声明，
// 否则 master/MCP 会把节点实际点不动的入口暴露给操作员。
func DefaultListenerCapability() *CapabilityManifest {
	m := builtinListenerCapability()
	keep := map[string]struct{}{
		// Service 接口保证的核心操作。
		"host.list":          {},
		"host.detail":        {},
		"host.cmd":           {},
		"host.dir.list":      {},
		"host.proc.list":     {},
		"host.tasklog":       {},
		"host.task.get":      {},
		"host.tasklog.clear": {},
		"host.remove":        {},
		"host.remark":        {},
		"worker.server.get":  {},
		"worker.server.set":  {},
		// 可选接口对应的操作；未实现时由启动期 gates 剔除。
		"implant.menu":        {},
		"implant.generate":    {},
		"host.command":        {},
		"host.command.help":   {},
		"worker.console.exec": {},
		"host.lateral.list":   {},
		"host.lateral.create": {},
		"host.lateral.start":  {},
		"host.lateral.close":  {},
		"host.lateral.remove": {},
		"host.lateral.exec":   {},
	}
	ops := make([]CapabilityOperation, 0, len(keep))
	for _, op := range m.Operations {
		if _, ok := keep[op.ID]; ok {
			ops = append(ops, op)
		}
	}
	m.Operations = ops
	return m
}

func builtinFileCapability() *CapabilityManifest {
	// 文件节点只有一个规范标识（file/v1）：临时上传凭证（file.curlkey.*）与
	// 平台级凭据本（file.cred.*）都是**可选方法**，节点实现与否由自述清单
	// 体现——未实现的可选接口对应的操作由 SDK 在组装自述清单时裁掉，
	// master 按自述清单判定（未声明即对操作员与 MCP 隐藏，fail-closed）。
	// 因此新增可选能力**不升规范标识**，标识恒为 v1。
	m := emptyCapability(CapKindFile, "file/v1")
	m.Operations = []CapabilityOperation{
		capabilityOp("host.file.upload", "投递文件到主机",
			"先把操作员提供的文件上传到文件节点，再向主机下发投递任务（0xA5）。文件内容以 Base64 传入，适合中小文件；大文件建议走控制台。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":        capParam("string", "主机标识"),
				"file_node":      capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"filename":       capParam("string", "落地文件名"),
				"target_dir":     capParam("string", "目标目录"),
				"content_base64": capParam("string", "文件内容的 Base64 编码"),
			},
			"host_id", "filename", "target_dir", "content_base64"),
		capabilityOp("host.file.download", "从主机回传文件",
			"向指定在线主机下发文件回传任务（0xA6）；回传完成后文件出现在文件节点回传分区，可用 file.sync.list 查询并取得临时访问凭证。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":   capParam("string", "主机标识"),
				"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"path":      capParam("string", "主机上的文件绝对路径"),
			},
			"host_id", "path"),
		capabilityOp("host.file.dispatch", "把文件库对象投递到主机",
			"把本文件节点 file 桶（文件存储区）里已登记的对象投递到指定主机（0xA5）；文件字节流由后门直连文件节点取，不经过 master。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":  capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"object_key": capParam("string", "文件存储区对象 key"),
				"host_id":    capParam("string", "主机标识"),
				"target_dir": capParam("string", "目标目录"),
				"filename":   capParam("string", "落地文件名（缺省取元数据里的文件名）"),
			},
			"object_key", "host_id", "target_dir"),
		capabilityOp("file.store.list", "列出文件存储区",
			"列出文件节点 file 桶（操作员上传的持久文件）的元数据，含对象 key、文件名、大小、上传人与时间。只读操作。",
			"文件管理", RiskSafe,
			map[string]CapabilityParamProperty{"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）")}),
		capabilityOp("file.store.upload", "上传文件到文件存储区",
			"把小文件（Base64，≤3 MiB）上传到本文件节点的 file 桶并登记元数据，上传后可经 host.file.dispatch 重复投递到主机。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":      capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"filename":       capParam("string", "文件名"),
				"content_base64": capParam("string", "文件内容的 Base64 编码"),
			},
			"filename", "content_base64"),
		capabilityOp("file.store.register", "登记已直传的文件对象",
			"把已直传到 file 桶的对象登记进元数据（对象 key 来自 file.object.grant 的 push 授权）。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":  capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"object_key": capParam("string", "对象 key（push 授权返回）"),
				"filename":   capParam("string", "文件名"),
			},
			"object_key", "filename"),
		capabilityOp("file.object.grant", "申请文件对象直传凭证",
			"按分区与对象 key 申请短时直传凭证（下载或上传），凭凭证可直连文件节点收发字节流，字节流不经 master。凭证只在本次响应里出现，不入日志与审批记录。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":  capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"bucket":     capParam("string", "分区", "sync", "file", "temp", "plugin", "trojan", "shellcode"),
				"object_key": capParam("string", "对象 key（下载时必填）"),
				"direction":  capParam("string", "方向", "pull", "push"),
				"filename":   capParam("string", "上传文件名（push 时必填）"),
			},
			"bucket", "direction"),
		capabilityOp("file.sync.list", "列出主机回传文件",
			"列出文件节点 sync 桶（从主机回传的文件）的元数据，含对象 key、文件名、大小与时间。只读操作。",
			"文件管理", RiskSafe,
			map[string]CapabilityParamProperty{"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）")}),
		capabilityOp("file.curlkey.create", "申请临时上传凭证",
			"给「只有 curl 的目标机」申请一把 16 位一次性上传凭证，返回可直接执行的 curl 命令；目标机用它把文件推到文件节点，文件落回传分区。凭证受理一次即失效，凭证本体只在本次响应里出现，不入日志与审批记录。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":   capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"ttl_seconds": capParam("integer", "凭证有效期秒数（0 取节点配置，范围 60-3600）"),
			}),
		capabilityOp("file.curlkey.list", "列出临时上传凭证",
			"列出文件节点上存活的临时上传凭证（标识、申请人、创建时间、到期时间与状态）。只回元数据，永不回显凭证本体。只读操作。",
			"文件管理", RiskSafe,
			map[string]CapabilityParamProperty{"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）")}),
		capabilityOp("file.curlkey.revoke", "撤销临时上传凭证",
			"按凭证标识撤销一把尚未使用的临时上传凭证，撤销后立即不可用；已被用掉的凭证撤销失败。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"key_id":    capParam("string", "凭证标识（file.curlkey.list 返回的 key_id）"),
			},
			"key_id"),
		capabilityOp("file.cred.list", "列出凭据本",
			"列出本文件节点凭据本的元数据（用户名、类型、备注、创建人、使用次数与最近使用）；不含明文与密文。只读操作。",
			"文件管理", RiskSafe,
			map[string]CapabilityParamProperty{"file_node": capParam("string", "文件管理节点名称")}),
		capabilityOp("file.cred.get", "读取凭据明文",
			"按凭据 id 取回本文件节点凭据本里的一条凭据明文（口令/哈希/私钥）。明文只在本次响应里出现，不入日志与审批记录。",
			"文件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node": capParam("string", "文件管理节点名称"),
				"id":        capParam("string", "凭据 id（file.cred.list 返回的 id）"),
			},
			"id"),
		capabilityOp("file.cred.put", "保存凭据",
			"在本文件节点凭据本新增或替换一条凭据（密文落节点本地）。响应只回 id，不回显明文（需要时用 file.cred.get 取回）。",
			"文件管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"file_node": capParam("string", "文件管理节点名称"),
				"id":        capParam("string", "凭据 id（可空=新建，非空=替换）"),
				"username":  capParam("string", "用户名（含域前缀）"),
				"kind":      capParam("string", "凭据类型", "pw", "hash", "sshkey"),
				"secret":    capParam("string", "明文凭据材料（提交后可用 file.cred.get 按需取回）"),
				"remark":    capParam("string", "备注（可空）"),
			},
			"username", "secret"),
		capabilityOp("file.cred.del", "删除凭据",
			"删除本文件节点凭据本里的一条凭据（幂等）。",
			"文件管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"file_node": capParam("string", "文件管理节点名称"),
				"id":        capParam("string", "凭据 id"),
			},
			"id"),
		capabilityOp("file.meta.delete", "删除文件库对象元数据",
			"删除文件节点指定分区中的对象元数据与字节内容。不可恢复，MCP 调用会被拦截并等待操作员在控制台人工审批。",
			"文件管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"file_node": capParam("string", "文件管理节点名称"),
				"bucket":    capParam("string", "分区", "sync", "file", "plugin", "trojan"),
				"id":        capParam("string", "元数据记录 id（列表返回的 id）"),
			},
			"file_node", "bucket", "id"),
		capabilityOp("implant.generate", "生成后门载荷",
			"按监听器节点的生成菜单生成后门产物并写入本文件节点的产物分区。",
			"后门生成器", RiskNormal,
			map[string]CapabilityParamProperty{
				"listener":  capParam("string", "监听器节点名称"),
				"file_node": capParam("string", "文件管理节点名称"),
				"os":        capParam("string", "目标系统", "windows", "linux"),
				"arch":      capParam("string", "目标架构", "amd64", "386", "arm64"),
				"payload":   capParam("string", "载荷类型键（取自生成菜单）"),
				"compile":   capParam("string", "编译选项键（可空）"),
				"special":   capParam("string", "特殊参数（可空）"),
			},
			"listener", "file_node", "os", "arch", "payload"),
		capabilityOp("plugin.list", "列出插件",
			"列出本文件节点已登记的插件元数据（插件名、文件类型、执行方式、版本、作者、说明与 manifest）。只读操作。",
			"插件管理", RiskSafe,
			map[string]CapabilityParamProperty{"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）")}),
		capabilityOp("plugin.info", "加工插件包",
			"把已上传到 temp 分区的插件 zip 解包、校验并登记为插件（0xA8 的取件来源）。加工会删除 temp 对象。",
			"插件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"file_node":  capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"object_key": capParam("string", "temp 分区对象 key（file.object.grant 返回）"),
			},
			"file_node", "object_key"),
		capabilityOp("plugin.load", "让主机加载插件",
			"让指定在线主机加载本文件节点中已登记的插件（0xA8）：BOF 插件按 manifest 打包参数后内存加载，非 BOF 插件按字符串参数落盘执行。",
			"插件管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":   capParam("string", "主机标识"),
				"plugin_id": capParam("string", "插件元数据 id（plugin.list 的 id）"),
				"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）"),
				"params":    capParam("object", "BOF 参数对象（键为 manifest 声明的参数名）"),
				"arguments": capParam("string", "非 BOF 插件的参数字符串"),
			},
			"host_id", "plugin_id"),
		capabilityOp("implant.artifact.list", "列出后门产物",
			"列出本文件节点中生成的后门产物元数据；同时给出删除用的记录 id 与下载用的 object_key（两者不得混用）。只读操作。",
			"后门生成器", RiskSafe,
			map[string]CapabilityParamProperty{"file_node": capParam("string", "文件管理节点名称（缺省取最早添加的文件节点）")}),
		capabilityOp("implant.artifact.delete", "删除后门产物",
			"删除文件节点中生成的后门产物（元数据与字节内容）。不可恢复，MCP 调用会被拦截并等待操作员在控制台人工审批。",
			"后门生成器", RiskDangerous,
			map[string]CapabilityParamProperty{
				"file_node": capParam("string", "文件管理节点名称"),
				"id":        capParam("string", "产物元数据 id（列表返回的 id）"),
			},
			"file_node", "id"),
	}
	return m
}

// builtinPtyCapability 是终端节点的内置能力清单。
//
// 超级终端要由主机归属的监听器节点下发 0xB3，因此该操作同时声明在 http 与 pty
// 清单中（工具目录按 RequiredKinds 逐类型检查，任一类型缺声明即整组隐藏）。
func builtinPtyCapability() *CapabilityManifest {
	m := emptyCapability(CapKindPty, "pty/v1")
	m.Operations = []CapabilityOperation{
		capabilityOp("host.terminal.open", "打开超级终端会话",
			"为主机申请超级终端会话：本节点铸发一次性会话凭证，由监听器节点下发 0xB3 让后门接入；返回终端 ws 地址与操作员凭证（单次使用、短 TTL）。终端字节流由客户端直连本节点，不经过 master。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":       capParam("string", "主机标识"),
				"terminal_node": capParam("string", "终端节点名称（缺省取最早添加的终端节点）"),
				"exec":          capParam("string", "终端可执行路径（可空，按主机平台选择）"),
			},
			"host_id"),
		capabilityOp("host.terminal.relay.open", "打开超级终端中转",
			"为主机打开一条 AI 终端中转：由 master 持一次性会话凭证直连本终端节点，返回 relay_id 供后续执行命令与读取输出。终端字节流在 AI 路径上经过 master，返回值不含任何凭证。打开后需等待后门接入终端才能拿到输出。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"host_id":       capParam("string", "主机标识"),
				"terminal_node": capParam("string", "终端节点名称（缺省取最早添加的终端节点）"),
				"exec":          capParam("string", "终端可执行路径（可空，按主机平台选择）"),
			},
			"host_id"),
		capabilityOp("host.terminal.relay.exec", "在超级终端中转执行命令",
			"在指定中转里执行一条命令并回传采集窗口内的输出。命中危险命令模式（内置清单 + 控制台追加模式）的调用不会执行，会落待审批记录等待操作员人工审批。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"relay_id":  capParam("string", "中转标识（host.terminal.relay.open 返回）"),
				"command":   capParam("string", "要执行的命令"),
				"wait_ms":   capParam("integer", "采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": capParam("integer", "单次返回的输出字节上限（缺省 65536）"),
			},
			"relay_id", "command"),
		capabilityOp("host.terminal.relay.read", "读取超级终端中转输出",
			"只读取中转里尚未取走的输出（不写入终端）。后门尚未接入时返回空输出，可稍后重试。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"relay_id":  capParam("string", "中转标识"),
				"wait_ms":   capParam("integer", "采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": capParam("integer", "单次返回的输出字节上限（缺省 65536）"),
			},
			"relay_id"),
		capabilityOp("host.terminal.relay.close", "关闭超级终端中转",
			"关闭并回收一条超级终端中转：断开 master 与终端节点的连接，并通知节点释放会话。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"relay_id": capParam("string", "中转标识"),
			},
			"relay_id"),
		capabilityOp("host.terminal.relay.list", "列出超级终端中转",
			"列出本 key 名下的超级终端中转（标识、类型、主机、节点、最近使用时间与已采集字节数）。只读操作。",
			"主机管理", RiskSafe, nil),
	}
	return m
}

// builtinNcCapability 是 NC 监听器节点的内置能力清单。
func builtinNcCapability() *CapabilityManifest {
	m := emptyCapability(CapKindNc, "nc/v1")
	m.Operations = []CapabilityOperation{
		capabilityOp("nc.host.list", "列出 NC 反弹主机",
			"列出本节点接管的反弹主机（在线优先）：反弹 IP/端口、监听端口、上线时间、备注、终端占用与在线状态。只读操作。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{"nc_node": capParam("string", "NC 监听器节点名称（缺省取最早添加的节点）")}),
		capabilityOp("nc.host.remark", "设置 NC 主机备注",
			"修改本节点上一条反弹主机的备注（空字符串表示清空）。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"nc_node": capParam("string", "NC 监听器节点名称（缺省取最早添加的节点）"),
				"host_id": capParam("string", "NC 主机标识（nc.host.list 的 id）"),
				"remark":  capParam("string", "备注内容（空字符串表示清空）"),
			},
			"host_id"),
		capabilityOp("nc.host.close", "下线 NC 反弹主机",
			"下线一条在线 NC 反弹主机：关闭裸 TCP 连接并置为离线，历史记录保留。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"nc_node": capParam("string", "NC 监听器节点名称（缺省取最早添加的节点）"),
				"host_id": capParam("string", "NC 主机标识"),
			},
			"host_id"),
		capabilityOp("nc.host.remove", "删除 NC 主机记录",
			"删除一条离线 NC 反弹主机记录。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"主机管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"nc_node": capParam("string", "NC 监听器节点名称（缺省取最早添加的节点）"),
				"host_id": capParam("string", "NC 主机标识"),
			},
			"host_id"),
		capabilityOp("nc.host.session", "申请 NC 终端凭证",
			"为在线 NC 主机申请一次性操作员终端凭证：返回终端 ws 地址与操作员 token（单次使用、短 TTL）。终端字节流由客户端直连 NC 节点，不经过 master。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"nc_node": capParam("string", "NC 监听器节点名称（缺省取最早添加的节点）"),
				"host_id": capParam("string", "NC 主机标识"),
			},
			"host_id"),
		capabilityOp("nc.relay.open", "打开 NC 终端中转",
			"为在线 NC 反弹主机打开一条终端中转：由 master 持一次性操作员凭证直连本 NC 节点并挂载终端，返回 relay_id 供后续执行命令与读取输出。挂载即回放该主机的历史输出。返回值不含任何凭证。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"nc_node": capParam("string", "NC 监听器节点名称（缺省取最早添加的节点）"),
				"host_id": capParam("string", "NC 主机标识"),
			},
			"host_id"),
		capabilityOp("nc.relay.exec", "在 NC 终端中转执行命令",
			"在指定 NC 中转里执行一条命令并回传采集窗口内的输出。命中危险命令模式（内置清单 + 控制台追加模式）的调用不会执行，会落待审批记录等待操作员人工审批。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"relay_id":  capParam("string", "中转标识（nc.relay.open 返回）"),
				"command":   capParam("string", "要执行的命令"),
				"wait_ms":   capParam("integer", "采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": capParam("integer", "单次返回的输出字节上限（缺省 65536）"),
			},
			"relay_id", "command"),
		capabilityOp("nc.relay.read", "读取 NC 终端中转输出",
			"只读取 NC 中转里尚未取走的输出（不写入终端）。",
			"主机管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"relay_id":  capParam("string", "中转标识"),
				"wait_ms":   capParam("integer", "采集窗口毫秒数（缺省 3000，上限 60000）"),
				"max_bytes": capParam("integer", "单次返回的输出字节上限（缺省 65536）"),
			},
			"relay_id"),
		capabilityOp("nc.relay.close", "关闭 NC 终端中转",
			"关闭并回收一条 NC 终端中转：断开 master 与 NC 节点的连接，释放该主机的终端占用。",
			"主机管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"relay_id": capParam("string", "中转标识"),
			},
			"relay_id"),
		capabilityOp("nc.relay.list", "列出 NC 终端中转",
			"列出本 key 名下的 NC 终端中转（标识、类型、主机、节点、最近使用时间与已采集字节数）。只读操作。",
			"主机管理", RiskSafe, nil),
	}
	return m
}

// builtinProxyCapability 是代理节点的内置能力清单。
func builtinProxyCapability() *CapabilityManifest {
	m := emptyCapability(CapKindProxy, "proxy/v1")
	m.Operations = []CapabilityOperation{
		capabilityOp("proxy.forward.list", "列出端口转发",
			"列出本代理节点上的全部端口转发（监听地址、目标、关联主机、状态、连接数、流量、备注）。只读操作。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{"proxy_node": capParam("string", "代理节点名称（缺省取最早添加的节点）")}),
		capabilityOp("proxy.forward.create", "创建端口转发",
			"在代理节点绑定监听端口并铸发 16 位转发 key，再由监听器节点向主机下发 0xB5；任一步失败会回收已创建的转发。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"proxy_node":      capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"listener_worker": capParam("string", "主机归属的监听器节点名称（可空，由 master 解析）"),
				"host_id":         capParam("string", "主机标识"),
				"listen_port":     capParam("integer", "代理节点监听端口"),
				"target":          capParam("string", "固定目标 host:port"),
				"remark":          capParam("string", "备注（可空）"),
			},
			"host_id", "listen_port", "target"),
		capabilityOp("proxy.forward.close", "关闭端口转发",
			"关闭一条转发的监听器、控制隧道与全部活动连接；转发记录保留，可重新下发恢复。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"proxy_node": capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"forward_id": capParam("string", "转发标识（proxy.forward.list 的 id）"),
			},
			"forward_id"),
		capabilityOp("proxy.forward.remove", "删除端口转发",
			"删除一条转发记录（代理节点会先关停活动转发）。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"代理管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"proxy_node": capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"forward_id": capParam("string", "转发标识"),
			},
			"forward_id"),
		capabilityOp("proxy.forward.remark", "设置转发备注",
			"修改一条转发的备注（空字符串表示清空）。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"proxy_node": capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"forward_id": capParam("string", "转发标识"),
				"remark":     capParam("string", "备注内容（空字符串表示清空）"),
			},
			"forward_id"),
		capabilityOp("proxy.forward.redispatch", "重新下发端口转发",
			"把已创建转发的 0xB5 任务重新下发到主机（后门进程重启后的恢复手段）；控制凭据只在本节点内存中使用，不返回给调用方。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"proxy_node": capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"forward_id": capParam("string", "转发标识"),
			},
			"forward_id"),
		capabilityOp("proxy.port.recommend", "推荐转发端口",
			"在代理节点的允许端口区间内探测并推荐一个空闲监听端口（跳过节点自身端口与已占用端口）。只读操作。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"worker": capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"port":   capParam("integer", "端口；0 表示推荐空闲端口"),
			}),
		capabilityOp("proxy.port.check", "校验转发端口",
			"校验指定监听端口在代理节点上是否可用（越界、节点保留端口、已被转发占用与试绑失败都会返回可读原因）。只读操作。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"worker": capParam("string", "代理节点名称（缺省取最早添加的节点）"),
				"port":   capParam("integer", "待校验的监听端口"),
			},
			"port"),
		capabilityOp("proxy.forward.probe", "探测转发目标",
			"经一条 active 转发探测目标连通性并测量往返时延：mode=socks5 以 SOCKS5 客户端 CONNECT 到目标；mode=port 的 target 必须等于该转发自己的固定目标（节点自签票据连本机监听口探测）。TOP 编排与连通性排查用。只读操作，不产生转发记录、不改变转发状态。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"forward_id": capParam("string", "转发标识（active 的 mode=socks5 或 mode=port 转发）"),
				"target":     capParam("string", "探测目标 host:port（mode=port 时必须等于该转发的固定目标）"),
				"timeout_ms": capParam("integer", "超时毫秒数（缺省 8000）"),
			},
			"forward_id", "target"),
		capabilityOp("proxy.link.list", "列出代理互联通道",
			"列出代理节点之间的 SOCKS5 互联通道（上游节点地址、上游转发、状态、累计流量与最近成功时间）。应答不含任何凭据。只读操作。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"worker": capParam("string", "下游代理节点名称（缺省取最早添加的节点）"),
			}),
		capabilityOp("proxy.link.create", "创建代理互联通道",
			"在两台代理节点之间建立 SOCKS5 互联通道：上游节点创建 worker 出口的 SOCKS5 转发，下游节点保存加密凭据并做一次握手探测。凭据只在下游节点加密落库，不返回给调用方。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"worker":          capParam("string", "下游代理节点名称（缺省取最早添加的节点）"),
				"upstream_worker": capParam("string", "上游代理节点名称"),
				"name":            capParam("string", "链路名称（可空）"),
				"remark":          capParam("string", "备注（可空）"),
			},
			"upstream_worker"),
		capabilityOp("proxy.link.remove", "删除代理互联通道",
			"删除一条代理互联通道（仍被 active 转发引用时拒绝删除）。不可恢复，MCP 调用会被拦截并等待操作员人工审批。",
			"代理管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"worker":  capParam("string", "下游代理节点名称（缺省取最早添加的节点）"),
				"link_id": capParam("string", "互联通道标识"),
			},
			"link_id"),
		capabilityOp("proxy.top.graph", "代理 TOP 关系图",
			"返回代理 TOP 的只读关系图：代理节点、已建链主机、内网叶子、未建代理主机与计划边（含端口、目标、模式、状态与未代理主机清单）。只读操作。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"worker": capParam("string", "代理节点名称过滤（可空=全部在线代理节点）"),
			}),
		capabilityOp("proxy.top.status", "查询编排任务状态",
			"返回当前代理 TOP 编排任务的状态、逐步进度（节点/边状态、rtt、错误与资源标识）与失败原因。只读操作。",
			"代理管理", RiskSafe,
			map[string]CapabilityParamProperty{
				"plan_id": capParam("string", "编排计划标识（可空=当前 plan）"),
			}),
		capabilityOp("proxy.top.save", "保存 TOP 编排草稿",
			"把 TOP 画布上的节点与边保存为编排草稿（执行中的任务不可修改）。",
			"代理管理", RiskNormal,
			map[string]CapabilityParamProperty{
				"worker": capParam("string", "代理节点名称过滤（可空=全部在线代理节点）"),
				"name":   capParam("string", "草稿名称"),
				"graph":  capParam("object", "图数据 {nodes, edges}"),
			},
			"graph"),
		capabilityOp("proxy.top.run", "执行 TOP 编排",
			"按拓扑序串行执行 TOP 草稿：创建转发/互联通道并探测连通性；任一步失败立即终止。执行期间图锁定。危险操作，MCP 调用会被拦截并等待操作员人工审批。",
			"代理管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"plan_id": capParam("string", "编排计划标识（可空=当前 plan）"),
			}),
		capabilityOp("proxy.top.abort", "终止 TOP 编排",
			"终止执行中的编排任务，取消剩余步骤并尽力回收本次已创建的资源。危险操作，MCP 调用会被拦截并等待操作员人工审批。",
			"代理管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"plan_id": capParam("string", "编排计划标识（可空=当前 plan）"),
			}),
		capabilityOp("proxy.top.restore", "恢复改动前 TOP",
			"删除本次执行创建的转发与互联通道，把 TOP 图恢复为执行前快照（状态回到 draft）。危险操作，MCP 调用会被拦截并等待操作员人工审批。",
			"代理管理", RiskDangerous,
			map[string]CapabilityParamProperty{
				"plan_id": capParam("string", "编排计划标识（可空=当前 plan）"),
			}),
	}
	return m
}
