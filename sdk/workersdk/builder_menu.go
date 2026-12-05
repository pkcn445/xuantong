package workersdk

import (
	"fmt"
	"strings"
	"unicode/utf8"

	pb "xuantong/sdk/proto"
)

const (
	// BuilderMenuVersion 是标准生成参数菜单的版本标识。
	BuilderMenuVersion = "builder-menu/v1"
	// maxBuilderOptions 限制单段选项数量，避免自定义节点返回过大菜单。
	maxBuilderOptions = 64
	// maxBuilderTextRunes 限制菜单文本长度，避免自定义节点返回超长内容。
	maxBuilderTextRunes = 512
)

// ValidateBuilderMenu 校验监听器节点返回的标准五段式生成参数菜单。
//
// 约束：版本标识正确、五段齐全、段帮助非空、选项 value/label/help 非空、
// 段内 value 唯一、禁用项必须有原因，且文本长度与选项数量有上限。
func ValidateBuilderMenu(m *pb.BuilderMenu) error {
	if m == nil {
		return fmt.Errorf("生成参数菜单为空")
	}
	if m.MenuVersion != BuilderMenuVersion {
		return fmt.Errorf("菜单版本不受支持：%q（期望 %q）", m.MenuVersion, BuilderMenuVersion)
	}
	if strings.TrimSpace(m.Os) == "" || strings.TrimSpace(m.Arch) == "" {
		return fmt.Errorf("菜单未返回实际采用的目标系统/架构")
	}

	sections := []struct {
		name           string
		section        *pb.BuilderSection
		requireOptions bool
	}{
		{"目标系统", m.TargetOs, true},
		{"系统架构", m.TargetArch, true},
		{"编译选项", m.CompileOptions, true},
		{"载荷生成", m.PayloadGeneration, true},
		{"特殊参数", m.SpecialParams, false},
	}
	for _, item := range sections {
		if item.section == nil {
			return fmt.Errorf("%s段缺失", item.name)
		}
		if err := validateBuilderSection(item.name, item.section, item.requireOptions); err != nil {
			return err
		}
	}
	return nil
}

func validateBuilderSection(name string, s *pb.BuilderSection, requireOptions bool) error {
	if strings.TrimSpace(s.Help) == "" {
		return fmt.Errorf("%s段的帮助说明为空", name)
	}
	if err := checkBuilderText(name+"段帮助", s.Help); err != nil {
		return err
	}
	if !s.Enabled && strings.TrimSpace(s.DisabledReason) == "" {
		return fmt.Errorf("%s段不可用但未说明原因", name)
	}
	if requireOptions && len(s.Options) == 0 {
		return fmt.Errorf("%s段至少需要一个选项", name)
	}
	if len(s.Options) > maxBuilderOptions {
		return fmt.Errorf("%s段选项过多（%d > %d）", name, len(s.Options), maxBuilderOptions)
	}
	seen := make(map[string]struct{}, len(s.Options))
	for i, opt := range s.Options {
		if opt == nil {
			return fmt.Errorf("%s段第 %d 个选项为空", name, i)
		}
		if strings.TrimSpace(opt.Value) == "" {
			return fmt.Errorf("%s段第 %d 个选项缺少 value", name, i)
		}
		if _, dup := seen[opt.Value]; dup {
			return fmt.Errorf("%s段选项 value 重复：%q", name, opt.Value)
		}
		seen[opt.Value] = struct{}{}
		if strings.TrimSpace(opt.Label) == "" {
			return fmt.Errorf("%s段选项 %q 缺少 label", name, opt.Value)
		}
		if strings.TrimSpace(opt.Help) == "" {
			return fmt.Errorf("%s段选项 %q 缺少帮助说明", name, opt.Value)
		}
		if !opt.Enabled && strings.TrimSpace(opt.DisabledReason) == "" {
			return fmt.Errorf("%s段选项 %q 不可用但未说明原因", name, opt.Value)
		}
		if err := checkBuilderText(name+"段选项 "+opt.Value, opt.Label, opt.Help, opt.DisabledReason); err != nil {
			return err
		}
		if err := checkBuilderText(name+"段选项 "+opt.Value+" 的互斥组", opt.ExclusiveGroup); err != nil {
			return err
		}
	}
	// 同一互斥组内至多一个默认选中项：默认选择必须唯一。
	groupDefault := map[string]string{}
	for _, opt := range s.Options {
		group := strings.TrimSpace(opt.GetExclusiveGroup())
		if group == "" || !opt.GetDefaultSelected() {
			continue
		}
		if prev, dup := groupDefault[group]; dup {
			return fmt.Errorf("%s段互斥组 %q 有多个默认选中项（%q 与 %q）", name, group, prev, opt.GetValue())
		}
		groupDefault[group] = opt.GetValue()
	}
	return nil
}

// ValidateExclusiveSelection 校验选中的编译选项里互斥组至多选了一项。
//
// 编译选项段的二选一（如「文件传输走 HTTP 还是 WebSocket」）用互斥组表达：
// 同组多选是非法输入，master 与监听器节点在受理生成请求时都要校验——
// 前者是对外的第一道闸，后者防止绕过 master 直接调 RPC 的调用方。
//
// 返回可读的错误原因（不含任何选项内容）。
func ValidateExclusiveSelection(m *pb.BuilderMenu, selected []string) error {
	section := m.GetCompileOptions()
	if section == nil || len(section.Options) == 0 {
		return nil
	}
	groupOf := make(map[string]string, len(section.Options))
	for _, opt := range section.Options {
		if opt == nil {
			continue
		}
		group := strings.TrimSpace(opt.GetExclusiveGroup())
		if group == "" {
			continue
		}
		groupOf[opt.GetValue()] = group
	}
	picked := map[string]string{}
	for _, value := range selected {
		group, ok := groupOf[value]
		if !ok {
			continue
		}
		if prev, dup := picked[group]; dup {
			return fmt.Errorf("编译选项 %q 与 %q 属于同一互斥组（%s），只能选一项", prev, value, group)
		}
		picked[group] = value
	}
	return nil
}

func checkBuilderText(field string, values ...string) error {
	for _, value := range values {
		if utf8.RuneCountInString(value) > maxBuilderTextRunes {
			return fmt.Errorf("%s 文本过长（超过 %d 字符）", field, maxBuilderTextRunes)
		}
	}
	return nil
}

// DisabledBuilderMenu 构造一份五段齐全但全部禁用的菜单，
// 供 master 在监听器节点未实现菜单方法（旧版本）时回退展示。
func DisabledBuilderMenu(os, arch, reason string) *pb.BuilderMenu {
	if strings.TrimSpace(reason) == "" {
		reason = "监听器节点版本过旧，未提供标准生成参数菜单"
	}
	option := func(value, label string) *pb.BuilderOption {
		return &pb.BuilderOption{
			Value:          value,
			Label:          label,
			Help:           reason,
			Enabled:        false,
			DisabledReason: reason,
		}
	}
	section := func(name string, withOption bool) *pb.BuilderSection {
		s := &pb.BuilderSection{
			Help:           name + "不可用：" + reason,
			Enabled:        false,
			DisabledReason: reason,
		}
		if withOption {
			s.Options = []*pb.BuilderOption{option("unsupported", "不可用")}
		}
		return s
	}
	return &pb.BuilderMenu{
		MenuVersion:       BuilderMenuVersion,
		Os:                os,
		Arch:              arch,
		Available:         false,
		TargetOs:          section("目标系统", true),
		TargetArch:        section("系统架构", true),
		CompileOptions:    section("编译选项", true),
		PayloadGeneration: section("载荷生成", true),
		SpecialParams:     section("特殊参数", false),
	}
}

// FindPayloadOption 在载荷生成段查找指定 value 的选项。
func FindPayloadOption(m *pb.BuilderMenu, value string) *pb.BuilderOption {
	return findBuilderOption(m.GetPayloadGeneration(), value)
}

// FindCompileOption 在编译选项段查找指定 value 的选项。
func FindCompileOption(m *pb.BuilderMenu, value string) *pb.BuilderOption {
	return findBuilderOption(m.GetCompileOptions(), value)
}

func findBuilderOption(section *pb.BuilderSection, value string) *pb.BuilderOption {
	if section == nil {
		return nil
	}
	for _, opt := range section.Options {
		if opt != nil && opt.Value == value {
			return opt
		}
	}
	return nil
}

// ShellcodeResidentKey 返回该载荷类型在 shellcode 分区的常驻对象 key。
//
// 常驻载荷按固定 key 存放：进程注入与进程克隆链路（0xA3/0xB4）按 key 直取，
// 因此凭据必须把这个 key 绑死，上传方不得另指他处。
//
// 空串表示该载荷类型没有常驻副本（普通后门二进制、linux loader）。
func ShellcodeResidentKey(payload string) string {
	switch payload {
	case "windows_shellcode":
		return "windows"
	case "stager":
		return "stager"
	}
	return ""
}
