package pluginsdk

import "strings"

// 插件分类的规范 ID。分类是插件开发标准的一部分：作者在 config.json 里声明，
// 平台按它归档、展示与检索。规范 ID 一经发布不得改名（改名等于破坏存量数据）。
const (
	// CategoryPrivilegeEscalation 是权限提升类：UAC 绕过、令牌窃取、本地提权。
	CategoryPrivilegeEscalation = "privilege_escalation"
	// CategoryLateralMovement 是横向移动类：远程执行、横向投递、跨主机会话。
	CategoryLateralMovement = "lateral_movement"
	// CategoryCredentialAccess 是凭据获取类：口令、哈希、票据、私钥。
	CategoryCredentialAccess = "credential_access"
	// CategoryPersistence 是权限维持类：服务、计划任务、启动项、驻留。
	CategoryPersistence = "persistence"
	// CategoryProxy 是代理类：SOCKS、端口转发、隧道与流量代理。
	CategoryProxy = "proxy"
	// CategoryOther 是兜底类：侦察、信息收集、影响，以及无法归入上述分类的插件。
	CategoryOther = "other"
)

// Category 是插件分类目录的一项。
type Category struct {
	// ID 是规范 ID，落库与接口取值都用它。
	ID string `json:"id"`
	// Label 是中文名，用于控制台展示。
	Label string `json:"label"`
	// English 是英文名，便于与 Cobalt Strike / MITRE 口径对齐。
	English string `json:"en"`
	// MITRE 是对应的 MITRE ATT&CK 战术编号；代理类对应命令与控制（TA0011），
	// 其他类没有对应战术，留空。
	MITRE string `json:"mitre,omitempty"`
	// Description 是一句话说明，用于选择器提示与文档。
	Description string `json:"description"`
}

// categoryCatalog 是分类的唯一事实来源。顺序即控制台分类栏顺序。
var categoryCatalog = []Category{
	{
		ID:          CategoryPrivilegeEscalation,
		Label:       "权限提升",
		English:     "Privilege Escalation",
		MITRE:       "TA0004",
		Description: "提升到更高权限（SYSTEM/root/域管），含 UAC 绕过、令牌窃取与本地提权。",
	},
	{
		ID:          CategoryLateralMovement,
		Label:       "横向移动",
		English:     "Lateral Movement",
		MITRE:       "TA0008",
		Description: "以当前主机为跳板进入其它主机，含 SMB/WinRM/SSH 投递、远程执行与横向链路。",
	},
	{
		ID:          CategoryCredentialAccess,
		Label:       "凭据获取",
		English:     "Credential Access",
		MITRE:       "TA0006",
		Description: "从内存、注册表、文件或登录会话中获取口令、哈希、票据与私钥。",
	},
	{
		ID:          CategoryPersistence,
		Label:       "权限维持",
		English:     "Persistence",
		MITRE:       "TA0003",
		Description: "在重启、重登录或更换会话后仍然保持访问，含服务、计划任务、启动项与后门驻留。",
	},
	{
		ID:          CategoryProxy,
		Label:       "代理",
		English:     "Proxy",
		MITRE:       "TA0011",
		Description: "建立内网隧道与流量代理，含 SOCKS、端口转发与协议封装。",
	},
	{
		ID:          CategoryOther,
		Label:       "其他",
		English:     "Other",
		Description: "侦察、信息收集、影响，以及无法归入上述分类的插件。",
	},
}

// categoryAliases 是作者可能写出的别名（已归一为小写、空白分隔）。
// 规范 ID 本身由 NormalizeCategory 直接命中，不在此表重复。
var categoryAliases = map[string]string{
	// 权限提升
	"privesc":              CategoryPrivilegeEscalation,
	"privilege escalation": CategoryPrivilegeEscalation,
	"privilege elevation":  CategoryPrivilegeEscalation,
	"elevation":            CategoryPrivilegeEscalation,
	"elevate":              CategoryPrivilegeEscalation,
	"提权":                   CategoryPrivilegeEscalation,
	"权限提升":                 CategoryPrivilegeEscalation,
	// 横向移动
	"lateral":          CategoryLateralMovement,
	"lateral movement": CategoryLateralMovement,
	"move":             CategoryLateralMovement,
	"横向":               CategoryLateralMovement,
	"横向移动":             CategoryLateralMovement,
	// 凭据获取
	"credential":        CategoryCredentialAccess,
	"credentials":       CategoryCredentialAccess,
	"cred":              CategoryCredentialAccess,
	"credential access": CategoryCredentialAccess,
	"凭据":                CategoryCredentialAccess,
	"凭据获取":              CategoryCredentialAccess,
	"凭据窃取":              CategoryCredentialAccess,
	// 权限维持
	"persist":     CategoryPersistence,
	"persistence": CategoryPersistence,
	"维持":          CategoryPersistence,
	"权限维持":        CategoryPersistence,
	"持久化":         CategoryPersistence,
	"驻留":          CategoryPersistence,
	// 代理
	"pivot":     CategoryProxy,
	"tunnel":    CategoryProxy,
	"tunneling": CategoryProxy,
	"proxy":     CategoryProxy,
	"代理":        CategoryProxy,
	"隧道":        CategoryProxy,
	"内网代理":      CategoryProxy,
	// 其他
	"misc":          CategoryOther,
	"miscellaneous": CategoryOther,
	"general":       CategoryOther,
	"other":         CategoryOther,
	"其他":            CategoryOther,
	"其它":            CategoryOther,
}

// Categories 返回分类目录的副本（调用方修改返回值不会影响全局目录）。
func Categories() []Category {
	out := make([]Category, len(categoryCatalog))
	copy(out, categoryCatalog)
	return out
}

// NormalizeCategory 把作者声明的分类归一为规范 ID。
//
// 归一不区分大小写、忽略首尾空白，并把 `-` / `_` / 空白分隔的写法与中文别名
// 映射到规范 ID；无法识别时返回空串，由调用方决定是否兜底为 other。
func NormalizeCategory(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, c := range categoryCatalog {
		if lower == c.ID {
			return c.ID
		}
	}
	replacer := strings.NewReplacer("-", " ", "_", " ", "\t", " ", "\n", " ", "\r", " ")
	key := strings.Join(strings.Fields(replacer.Replace(lower)), " ")
	if id, ok := categoryAliases[key]; ok {
		return id
	}
	return ""
}

// CategoryID 返回插件应落库的分类：无法识别或为空时兜底为 other。
//
// 平台的接受口径是宽松的——存量插件包与未知分类都按 other 受理，不拒绝。
func CategoryID(raw string) string {
	if id := NormalizeCategory(raw); id != "" {
		return id
	}
	return CategoryOther
}

// CategoryByID 按规范 ID 或别名取分类目录项。
func CategoryByID(id string) (Category, bool) {
	canonical := NormalizeCategory(id)
	if canonical == "" {
		return Category{}, false
	}
	for _, c := range categoryCatalog {
		if c.ID == canonical {
			return c, true
		}
	}
	return Category{}, false
}

// CategoryLabel 返回分类的中文名；未知值按 other 处理。
func CategoryLabel(id string) string {
	if c, ok := CategoryByID(id); ok {
		return c.Label
	}
	return "其他"
}

// CategoryIDs 返回按目录顺序排列的规范 ID，供参数枚举与错误提示使用。
func CategoryIDs() []string {
	out := make([]string, 0, len(categoryCatalog))
	for _, c := range categoryCatalog {
		out = append(out, c.ID)
	}
	return out
}

// CategoryListText 返回「规范 ID（中文名）」的顿号分隔列表，用于错误信息。
func CategoryListText() string {
	parts := make([]string, 0, len(categoryCatalog))
	for _, c := range categoryCatalog {
		parts = append(parts, c.ID+"（"+c.Label+"）")
	}
	return strings.Join(parts, "、")
}
