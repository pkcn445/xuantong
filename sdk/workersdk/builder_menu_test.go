package workersdk

import "testing"
import pb "xuantong/sdk/proto"

func testOption(value, label string) *pb.BuilderOption {
	return &pb.BuilderOption{Value: value, Label: label, Help: label + "的帮助说明", Enabled: true}
}

func testSection(help string, options ...*pb.BuilderOption) *pb.BuilderSection {
	return &pb.BuilderSection{Help: help, Enabled: true, Options: options}
}

func validBuilderMenu() *pb.BuilderMenu {
	return &pb.BuilderMenu{
		MenuVersion:    BuilderMenuVersion,
		Os:             "windows",
		Arch:           "amd64",
		Available:      true,
		TargetOs:       testSection("选择目标系统", testOption("windows", "Windows"), testOption("linux", "Linux")),
		TargetArch:     testSection("选择目标架构", testOption("amd64", "64 位")),
		CompileOptions: testSection("选择编译选项", testOption("nocgo", "nocgo")),
		PayloadGeneration: testSection("选择载荷", &pb.BuilderOption{
			Value: "trojan", Label: "生成后门", Help: "生成可执行后门", Enabled: true,
		}),
		SpecialParams: &pb.BuilderSection{Help: "特殊参数说明", Enabled: false, DisabledReason: "内置节点不使用"},
	}
}

func TestValidateBuilderMenu(t *testing.T) {
	if err := ValidateBuilderMenu(validBuilderMenu()); err != nil {
		t.Fatalf("合法菜单被拒绝：%v", err)
	}
	if err := ValidateBuilderMenu(DisabledBuilderMenu("windows", "amd64", "节点版本过旧")); err != nil {
		t.Fatalf("禁用菜单被拒绝：%v", err)
	}
}

func TestValidateBuilderMenuRejectsMissingSection(t *testing.T) {
	m := validBuilderMenu()
	m.SpecialParams = nil
	if err := ValidateBuilderMenu(m); err == nil {
		t.Fatal("缺少特殊参数段应被拒绝")
	}
}

func TestValidateBuilderMenuRejectsDuplicateValue(t *testing.T) {
	m := validBuilderMenu()
	m.CompileOptions.Options = append(m.CompileOptions.Options, testOption("nocgo", "重复"))
	if err := ValidateBuilderMenu(m); err == nil {
		t.Fatal("重复 value 应被拒绝")
	}
}

func TestValidateBuilderMenuRejectsDisabledWithoutReason(t *testing.T) {
	m := validBuilderMenu()
	m.PayloadGeneration.Options[0].Enabled = false
	m.PayloadGeneration.Options[0].DisabledReason = ""
	if err := ValidateBuilderMenu(m); err == nil {
		t.Fatal("禁用选项缺少原因应被拒绝")
	}
}

func TestFindBuilderOptions(t *testing.T) {
	m := validBuilderMenu()
	if got := FindPayloadOption(m, "trojan"); got == nil || got.Label != "生成后门" {
		t.Fatalf("未找到载荷选项：%+v", got)
	}
	if got := FindCompileOption(m, "nocgo"); got == nil || got.Value != "nocgo" {
		t.Fatalf("未找到编译选项：%+v", got)
	}
	if got := FindPayloadOption(m, "missing"); got != nil {
		t.Fatalf("不存在的选项应返回 nil：%+v", got)
	}
}

// exclusiveMenu 构造一份带互斥单选组的菜单。
func exclusiveMenu() *pb.BuilderMenu {
	m := validBuilderMenu()
	m.CompileOptions = testSection("选择编译选项",
		testOption("nocgo", "nocgo"),
		&pb.BuilderOption{Value: "http", Label: "文件传输·HTTP", Help: "走 HTTP 数据面", Enabled: true, ExclusiveGroup: "file_transport"},
		&pb.BuilderOption{Value: "ws", Label: "文件传输·WebSocket", Help: "走 WebSocket 数据面", Enabled: true, ExclusiveGroup: "file_transport", DefaultSelected: true},
	)
	return m
}

func TestValidateBuilderMenuAllowsExclusiveGroup(t *testing.T) {
	if err := ValidateBuilderMenu(exclusiveMenu()); err != nil {
		t.Fatalf("带互斥组的菜单应合法：%v", err)
	}
}

func TestValidateBuilderMenuRejectsMultipleDefaultsInGroup(t *testing.T) {
	m := exclusiveMenu()
	m.CompileOptions.Options[1].DefaultSelected = true
	if err := ValidateBuilderMenu(m); err == nil {
		t.Fatal("同一互斥组有多个默认选中项时应拒绝")
	}
}

func TestValidateExclusiveSelection(t *testing.T) {
	m := exclusiveMenu()
	if err := ValidateExclusiveSelection(m, []string{"nocgo"}); err != nil {
		t.Fatalf("普通选项应通过：%v", err)
	}
	if err := ValidateExclusiveSelection(m, []string{"nocgo", "http"}); err != nil {
		t.Fatalf("同组选一项应通过：%v", err)
	}
	if err := ValidateExclusiveSelection(m, []string{"http", "ws"}); err == nil {
		t.Fatal("同组多选应被拒绝")
	}
}
