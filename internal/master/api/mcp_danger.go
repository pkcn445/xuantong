package api

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
)

// 危险命令追加模式的控制面接口。
//
// 这批接口把「操作员自己配的拦截规则」从一段文本变成一份可逐条管理的清单：
// 追加/删除只收一条模式，服务端在事务里读出既有清单、变更、校验、写回，
// 调用方不再提交整份清单——整表替换在两个操作员各改各的清单时会后写覆盖
// 先写，把配好的规则无声冲掉。
//
// 清单正文归 mcp:danger 管（与 spec 一致：查看与编辑都要 mcp:danger）；
// 内置清单是代码常量，任何有查看权的操作员都可以看，因此单独一个只读接口。

// dangerPatternClearGuard 清空守卫：既有清单非空而请求要提交空列表时，
// 必须带显式确认标志。
//
// 为什么要有这道闸：master 内嵌前端、控制台前端与 master 同批升级，但浏览器
// 里可能残留着升级前打开的旧页面——它仍会按旧逻辑提交整份清单（此时它手里
// 的清单是空的，因为状态接口不再返回正文），点一次服务开关就会用空数组覆盖
// 掉操作员配好的规则。清空是破坏性动作，值得多一次显式确认。
func (h *Handler) dangerPatternClearGuard(requested *[]string, confirmed bool) error {
	if requested == nil || len(*requested) > 0 || confirmed {
		return nil
	}
	existing, err := model.DangerPatternList()
	if err != nil {
		// 既有清单本身就坏：没有可清空的东西，直接放行（整表保存是修复通道）。
		return nil
	}
	if len(existing) == 0 {
		return nil
	}
	return errors.New("清空危险命令追加模式需要显式确认")
}

// dangerPatternView 是危险模式清单的对外视图。
type dangerPatternView struct {
	Patterns     []model.DangerPatternEntry `json:"patterns"`
	Builtin      []builtinDangerRuleView    `json:"builtin"`
	BuiltinCount int                        `json:"builtin_count"`
	ExtraCount   int                        `json:"extra_count"`
	TotalCount   int                        `json:"total_count"`
	MaxCount     int                        `json:"max_count"`
	MaxRunes     int                        `json:"max_runes"`
	UpdatedBy    string                     `json:"updated_by"`
	UpdatedAt    int64                      `json:"updated_at"`
	Broken       bool                       `json:"broken"`
	BrokenReason string                     `json:"broken_reason"`
}

// buildDangerPatternView 组装清单视图。
//
// 清单整体损坏（不是 JSON 数组）时不报错：把 broken 标记带回去，操作员能看到
// 「清单坏了」并用整表保存修复，而不是连页都打不开。
func buildDangerPatternView() dangerPatternView {
	setting := model.GetMcpSetting()
	view := dangerPatternView{
		Patterns:     []model.DangerPatternEntry{},
		Builtin:      builtinDangerRuleViews(),
		BuiltinCount: builtinDangerPatternCount(),
		MaxCount:     model.MaxDangerPatterns,
		MaxRunes:     model.MaxDangerPatternRunes,
		UpdatedBy:    setting.UpdatedBy,
		UpdatedAt:    setting.UpdatedAt,
	}
	entries, err := model.DangerPatternEntries()
	if err != nil {
		view.Broken = true
		view.BrokenReason = err.Error()
		view.TotalCount = view.BuiltinCount
		return view
	}
	view.Patterns = entries
	view.ExtraCount = len(entries)
	view.TotalCount = view.BuiltinCount + view.ExtraCount
	return view
}

// McpDangerPatternList 列出危险命令追加模式清单
// （POST /api/v1/mcp/danger/list，要 mcp:danger）。
//
// 返回追加清单（逐条带校验结论）与内置清单（只读）。
func (h *Handler) McpDangerPatternList(c *gin.Context) {
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": buildDangerPatternView()})
}

// McpDangerBuiltinList 列出内置危险模式清单
// （POST /api/v1/mcp/danger/builtin，要 mcp:view）。
//
// 内置清单是代码常量、任何有查看权的操作员都可以看：操作员需要知道「哪些
// 命令本来就会被拦」，才判断得出要不要再追加自定义规则。
func (h *Handler) McpDangerBuiltinList(c *gin.Context) {
	views := builtinDangerRuleViews()
	c.JSON(200, gin.H{"code": 200, "message": "获取成功！", "data": gin.H{
		"builtin": views, "builtin_count": len(views),
	}})
}

// McpDangerPatternAdd 追加一条危险命令模式
// （POST /api/v1/mcp/danger/add，要 mcp:danger）。
//
// 只收一条模式：服务端在事务里读出既有清单再变更，调用方不提交整份清单。
func (h *Handler) McpDangerPatternAdd(c *gin.Context) {
	var params struct {
		Pattern string `json:"pattern"`
	}
	_ = c.ShouldBindJSON(&params)
	pattern := strings.TrimSpace(params.Pattern)
	if pattern == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	operator := h.currentUser(c)
	// 先单独校验这一条：报错要指向操作员刚提交的内容，而不是它在整份
	// 清单里的位置（追加到已有规则之后会报成「第 N 条」，看着费解）。
	if err := validateDangerPatternText(pattern); err != nil {
		h.auditDangerPattern(c, model.AuditActionMcpDangerAdd, operator, pattern, "追加危险命令模式", err.Error(), false)
		failJSON(c, 400, err.Error())
		return
	}
	_, err := model.UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		for _, item := range current {
			if item == pattern {
				return nil, model.ErrMcpDangerPatternDuplicate
			}
		}
		if len(current) >= model.MaxDangerPatterns {
			return nil, fmt.Errorf("追加模式条数已达上限 %d", model.MaxDangerPatterns)
		}
		return append(current, pattern), nil
	}, operator)
	if err != nil {
		h.auditDangerPattern(c, model.AuditActionMcpDangerAdd, operator, pattern, "追加危险命令模式", err.Error(), false)
		failJSON(c, 400, err.Error())
		return
	}
	h.auditDangerPattern(c, model.AuditActionMcpDangerAdd, operator, pattern, "追加危险命令模式", "", true)
	c.JSON(200, gin.H{"code": 200, "message": "追加成功！", "data": buildDangerPatternView()})
}

// validateDangerPatternText 校验单条追加模式：长度上限与正则可编译。
//
// 与清单级的 ValidateDangerPatterns 分开：后者报「第 N 条」，对只提交了一条
// 的场景不适用。
func validateDangerPatternText(pattern string) error {
	if utf8.RuneCountInString(pattern) > model.MaxDangerPatternRunes {
		return fmt.Errorf("追加模式过长（上限 %d 字符）", model.MaxDangerPatternRunes)
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("追加模式不是合法正则：%v", err)
	}
	return nil
}

// McpDangerPatternDel 删除一条危险命令模式
// （POST /api/v1/mcp/danger/del，要 mcp:danger）。
//
// 按正则原文删除（不用下标：并发改动会让下标漂移）。清单里若有重复条目，
// 一次删掉全部相等的条目。
func (h *Handler) McpDangerPatternDel(c *gin.Context) {
	var params struct {
		Pattern string `json:"pattern"`
	}
	_ = c.ShouldBindJSON(&params)
	pattern := strings.TrimSpace(params.Pattern)
	if pattern == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	operator := h.currentUser(c)
	_, err := model.UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		out := make([]string, 0, len(current))
		found := false
		for _, item := range current {
			if item == pattern {
				found = true
				continue
			}
			out = append(out, item)
		}
		if !found {
			return nil, model.ErrMcpDangerPatternNotFound
		}
		return out, nil
	}, operator)
	if err != nil {
		h.auditDangerPattern(c, model.AuditActionMcpDangerDel, operator, pattern, "删除危险命令模式", err.Error(), false)
		failJSON(c, 400, err.Error())
		return
	}
	h.auditDangerPattern(c, model.AuditActionMcpDangerDel, operator, pattern, "删除危险命令模式", "", true)
	c.JSON(200, gin.H{"code": 200, "message": "删除成功！", "data": buildDangerPatternView()})
}

// McpDangerPatternSave 整表替换危险命令模式
// （POST /api/v1/mcp/danger/save，要 mcp:danger）。
//
// 批量编辑走这条路。它不读既有清单，因此也是损坏清单的修复通道。
func (h *Handler) McpDangerPatternSave(c *gin.Context) {
	var params struct {
		Patterns     []string `json:"patterns"`
		ConfirmClear bool     `json:"confirm_clear"`
	}
	_ = c.ShouldBindJSON(&params)
	// 去重但保留首次出现：历史整表替换允许重复条目，清洗掉更符合直觉。
	seen := make(map[string]bool, len(params.Patterns))
	list := make([]string, 0, len(params.Patterns))
	for _, item := range params.Patterns {
		p := strings.TrimSpace(item)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		list = append(list, p)
	}
	if err := h.dangerPatternClearGuard(&list, params.ConfirmClear); err != nil {
		h.audit(c, model.AuditActionMcpDangerSave, "mcp_danger", "danger_patterns",
			"批量保存危险命令模式", "尝试清空危险命令追加模式", false, err.Error())
		failJSON(c, 400, err.Error())
		return
	}
	operator := h.currentUser(c)
	if _, err := model.ReplaceMcpDangerPatterns(list, operator); err != nil {
		h.audit(c, model.AuditActionMcpDangerSave, "mcp_danger", "danger_patterns",
			"批量保存危险命令模式", strings.Join(list, " | "), false, err.Error())
		failJSON(c, 400, err.Error())
		return
	}
	h.audit(c, model.AuditActionMcpDangerSave, "mcp_danger", "danger_patterns",
		"批量保存危险命令模式", strings.Join(list, " | "), true, "")
	c.JSON(200, gin.H{"code": 200, "message": "保存成功！", "data": buildDangerPatternView()})
}

// auditDangerPattern 写危险模式的变更日志。
//
// 模式是操作员自己写的检测规则、不是凭据，但仍按长度上限截断，避免超长
// 条目撑爆日志行。正则原文同时进正文（执行日志列表展示的是正文，不展示
// target_id）与 target_id（便于按模式检索）。
func (h *Handler) auditDangerPattern(c *gin.Context, action, operator, pattern, content, message string, ok bool) {
	trimmed := pattern
	if utf8.RuneCountInString(trimmed) > model.MaxDangerPatternRunes {
		trimmed = string([]rune(trimmed)[:model.MaxDangerPatternRunes])
	}
	h.audit(c, action, "mcp_danger", trimmed, "危险命令追加模式",
		content+"："+trimmed+"，操作人："+operator, ok, message)
}
