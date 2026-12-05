package rpcserver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// 内置 http 监听器的标准菜单键。自定义监听器可使用自己的键，
// master 与前端只按菜单内容渲染与校验。
const (
	PayloadTrojan           = "trojan"
	PayloadWindowsShellcode = "windows_shellcode"
	PayloadStager           = "stager"
	PayloadLinuxLoader      = "linux_loader"

	OptionUPX    = "upx"
	OptionGarble = "garble"
	OptionNoCGO  = "nocgo"

	// OptionLegacyWindows 让 Windows 载荷改用兼容 Win7/2008R2/2012 的旧版
	// Go 工具链（≤1.21）编译。
	//
	// Go 1.21 起链接器把 PE 子系统版本钉到 10.0，老系统在加载阶段直接拒绝；
	// 旧版工具链产出 6.1，Win7~Win11 全系可运行。该选项与 garble 互斥
	// （garble 绑定当前工具链），选中时忽略 garble。
	OptionLegacyWindows = "legacy_windows"

	// OptionFileTransport 是「文件传输方式」互斥组的标识。
	//
	// 文件收发走 HTTP 还是 WebSocket 在**编译期**确定：后门产物里只保留所选
	// 传输的一条收发路径，不并存两套实现。
	OptionFileTransport = "file_transport"
	// OptionTransportHTTP / OptionTransportWS 是该互斥组的两个选项键。
	OptionTransportHTTP = "file_transport_http"
	OptionTransportWS   = "file_transport_ws"

	menuDefaultOS   = "windows"
	menuDefaultArch = "amd64"
)

// GetBuilderMenu 返回按当前 os/arch 求值的标准五段式生成参数菜单。
func (s *Server) GetBuilderMenu(ctx context.Context, req *pb.BuilderMenuReq) (*pb.BuilderMenuRsp, error) {
	menu, msg := s.builderMenu(req.GetOs(), req.GetArch())
	return &pb.BuilderMenuRsp{Ok: true, Message: msg, Menu: menu}, nil
}

// builderMenu 构造五段菜单；第二个返回值在没有任何可用载荷时给出汇总原因。
func (s *Server) builderMenu(osName, arch string) (*pb.BuilderMenu, string) {
	osName = normalizeBuilderOS(osName)
	arch = normalizeBuilderArch(arch)

	goOK := s.toolAvailable(s.builderGoBin())
	mangleOK := s.toolAvailable(s.builderMangleBin())
	garbleOK := s.toolAvailable(s.builderGarbleBin())
	upxOK := s.toolAvailable(s.builderUPXBin())
	mingwOK := s.toolAvailable(s.builderMingwGCC())

	osUpper := strings.ToUpper(osName[:1]) + osName[1:]
	trojanTpl := s.hasBuilderTemplate(osUpper)
	winShellTpl := s.hasBuilderTemplate("ShellCode", "Windows")
	linuxShellTpl := s.hasBuilderTemplate("ShellCode", "Linux")
	stagerSrc := s.hasBuilderTemplate("ShellCode", "C", "shellcode.c")

	trojan := &pb.BuilderOption{
		Value: PayloadTrojan, Label: "生成后门", Help: "生成可执行后门（Windows 为 .exe，Linux 为 .elf），产物保存到文件管理节点的后门产物分区。",
		DefaultSelected: true,
	}
	switch {
	case !goOK:
		trojan.DisabledReason = "未配置 Go 编译工具链"
	case !mangleOK:
		trojan.DisabledReason = "未配置 Mangle 工具链"
	case !trojanTpl:
		trojan.DisabledReason = "缺少 " + osName + " 后门模板"
	}
	trojan.Enabled = trojan.DisabledReason == ""

	windowsShell := &pb.BuilderOption{
		Value: PayloadWindowsShellcode, Label: "Windows Shellcode", Help: "生成 Windows x64 shellcode，并作为 windows 常驻载荷供 stager 与 0xB4 注入使用。",
		AdminOnly: true,
	}
	switch {
	case osName != "windows":
		windowsShell.DisabledReason = "仅支持 Windows 目标"
	case arch != "amd64":
		windowsShell.DisabledReason = "仅支持 amd64 架构"
	case !goOK:
		windowsShell.DisabledReason = "未配置 Go 编译工具链"
	case !winShellTpl:
		windowsShell.DisabledReason = "缺少 Windows shellcode 模板"
	}
	windowsShell.Enabled = windowsShell.DisabledReason == ""

	stager := &pb.BuilderOption{
		Value: PayloadStager, Label: "stager 常驻载荷", Help: "生成 C stager 加载器，运行后拉取 windows 常驻载荷；请先用同一监听器与文件节点生成 Windows Shellcode。",
		AdminOnly: true,
	}
	switch {
	case osName != "windows":
		stager.DisabledReason = "仅支持 Windows 目标"
	case arch != "amd64":
		stager.DisabledReason = "仅支持 amd64 架构"
	case !mingwOK:
		stager.DisabledReason = "未配置 mingw 交叉编译工具链"
	case !stagerSrc:
		stager.DisabledReason = "缺少 stager C 源码"
	}
	stager.Enabled = stager.DisabledReason == ""

	linuxLoader := &pb.BuilderOption{
		Value: PayloadLinuxLoader, Label: "Linux Perl 加载器", Help: "生成 Linux Perl 加载器，产物保存到后门产物分区。",
		AdminOnly: true,
	}
	switch {
	case osName != "linux":
		linuxLoader.DisabledReason = "仅支持 Linux 目标"
	case arch != "amd64":
		linuxLoader.DisabledReason = "仅支持 amd64 架构"
	case !goOK:
		linuxLoader.DisabledReason = "未配置 Go 编译工具链"
	case !linuxShellTpl:
		linuxLoader.DisabledReason = "缺少 Linux 加载器模板"
	}
	linuxLoader.Enabled = linuxLoader.DisabledReason == ""

	payloads := []*pb.BuilderOption{trojan, windowsShell, stager, linuxLoader}
	available := false
	reasons := make([]string, 0, len(payloads))
	for _, p := range payloads {
		if p.Enabled {
			available = true
		} else if p.DisabledReason != "" {
			reasons = append(reasons, p.Label+"："+p.DisabledReason)
		}
	}

	upx := &pb.BuilderOption{
		Value: OptionUPX, Label: "UPX 压缩", Help: "对可执行后门启用 UPX 压缩，体积更小但可能增加杀软告警。",
	}
	if !upxOK {
		upx.DisabledReason = "未配置 UPX 工具链"
	}
	upx.Enabled = upx.DisabledReason == ""

	garble := &pb.BuilderOption{
		Value: OptionGarble, Label: "garble 混淆", Help: "对可执行后门启用 garble 混淆构建，仅 Windows 目标支持。",
	}
	switch {
	case osName != "windows":
		garble.DisabledReason = "garble 仅支持 Windows 目标"
	case !garbleOK:
		garble.DisabledReason = "未配置 garble 工具链"
	}
	garble.Enabled = garble.DisabledReason == ""

	nocgo := &pb.BuilderOption{
		Value: OptionNoCGO, Label: "nocgo", Help: "禁用 cgo 并静态链接，兼容性更好；默认开启。", DefaultSelected: true, Enabled: true,
	}
	// 兼容旧系统：改用旧版工具链产出 6.1 子系统的 PE，Win7/2008R2/2012 可加载。
	// 未配置 builder.go_legacy 时置灰（提示如何配置），避免选了却编不出来。
	legacy := &pb.BuilderOption{
		Value: OptionLegacyWindows, Label: "兼容 Win7/2008R2/2012",
		Help: "改用旧版 Go（≤1.21）编译，产物适用于 Windows 7 及以上；" +
			"仅 Windows 可执行后门生效，与 garble 互斥（选中时忽略 garble）。",
	}
	switch {
	case osName != "windows":
		legacy.DisabledReason = "仅 Windows 目标需要该选项"
	case strings.TrimSpace(s.builderLegacyGoBin()) == "":
		legacy.DisabledReason = "未配置旧版工具链（builder.go_legacy）"
	}
	legacy.Enabled = legacy.DisabledReason == ""
	legacy.DefaultSelected = legacy.Enabled && s.builderDefaultsLegacy()
	// 文件传输方式：同一互斥组内二选一（编译期确定后门走哪条数据面通道）。
	transportHTTP := &pb.BuilderOption{
		Value: OptionTransportHTTP, Label: "文件传输·HTTP",
		Help:           "文件收发走 HTTP 数据面（线上包上限 512 KiB）；与 WebSocket 二选一。",
		Enabled:        true,
		ExclusiveGroup: OptionFileTransport,
	}
	transportWS := &pb.BuilderOption{
		Value: OptionTransportWS, Label: "文件传输·WebSocket",
		Help:            "文件收发走 WebSocket 数据面（线上包上限 1 MiB）；与 HTTP 二选一。",
		Enabled:         true,
		ExclusiveGroup:  OptionFileTransport,
		DefaultSelected: true,
	}

	menu := &pb.BuilderMenu{
		MenuVersion: workersdk.BuilderMenuVersion,
		Os:          osName,
		Arch:        arch,
		Available:   available,
		TargetOs: &pb.BuilderSection{
			Help:    "选择载荷运行的目标操作系统；不可用项表示当前监听器不支持。",
			Enabled: true,
			Options: []*pb.BuilderOption{
				{Value: "windows", Label: "Windows", Help: "生成 Windows 目标载荷（.exe 或 Windows shellcode）。", DefaultSelected: osName == "windows", Enabled: true},
				{Value: "linux", Label: "Linux", Help: "生成 Linux 目标载荷（.elf 或 Perl 加载器）。", DefaultSelected: osName == "linux", Enabled: true},
			},
		},
		TargetArch: &pb.BuilderSection{
			Help:    "选择目标 CPU 架构；切换后菜单会按新组合重新计算可用载荷。",
			Enabled: true,
			Options: []*pb.BuilderOption{
				{Value: "amd64", Label: "64 位 (x86_64 / amd64)", Help: "64 位 x86 架构。", DefaultSelected: arch == "amd64", Enabled: true},
				{Value: "386", Label: "32 位 (x86 / 386)", Help: "32 位 x86 架构。", DefaultSelected: arch == "386", Enabled: true},
				{Value: "arm64", Label: "ARM64", Help: "64 位 ARM 架构。", DefaultSelected: arch == "arm64", Enabled: true},
				{Value: "arm", Label: "ARM32", Help: "32 位 ARM 架构。", DefaultSelected: arch == "arm", Enabled: true},
			},
		},
		CompileOptions: &pb.BuilderSection{
			Help:    "勾选编译期选项；置灰项表示当前目标不支持或工具链缺失。编译选项主要作用于可执行后门。",
			Enabled: true,
			Options: []*pb.BuilderOption{upx, garble, nocgo, legacy, transportHTTP, transportWS},
		},
		PayloadGeneration: &pb.BuilderSection{
			Help:    "点击按钮按当前系统/架构与编译选项生成对应载荷；产物统一保存到文件管理节点的后门产物分区，不在生成响应中直接下载。",
			Enabled: available,
			Options: payloads,
		},
		SpecialParams: &pb.BuilderSection{
			Help:           "监听器自定义参数，格式由监听器帮助定义；内置 http 节点暂不使用特殊参数。",
			Enabled:        false,
			DisabledReason: "内置 http 节点暂不使用特殊参数",
			Placeholder:    "每行 key=value（内置节点暂不支持）",
			MaxLength:      4096,
		},
	}
	if !menu.PayloadGeneration.Enabled {
		menu.PayloadGeneration.DisabledReason = strings.Join(reasons, "；")
	}
	if !available {
		return menu, "当前监听器没有可用载荷：" + strings.Join(reasons, "；")
	}
	return menu, ""
}

// toolAvailable 判断工具链路径是否可执行/可查找。
func (s *Server) toolAvailable(name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	lookup := s.ToolLookup
	if lookup == nil {
		lookup = exec.LookPath
	}
	_, err := lookup(name)
	return err == nil
}

// hasBuilderTemplate 判断协议模板树下是否存在指定文件或目录。
func (s *Server) hasBuilderTemplate(elem ...string) bool {
	if s.Builder == nil || strings.TrimSpace(s.Builder.BeaconsDir) == "" {
		return false
	}
	path := filepath.Join(append([]string{s.Builder.ProtocolDir()}, elem...)...)
	_, err := os.Stat(path)
	return err == nil
}

// builderCapable 判断本节点是否具备载荷编译能力：
// Go 工具链可用，且本协议的模板树存在。
//
// 判定刻意只到「节点级」：garble/UPX/Mangle/mingw 的缺失只影响部分载荷或
// 部分选项，由生成菜单按选项置灰表达，不影响本节点的编译能力结论。
func (s *Server) builderCapable() bool {
	return s.toolAvailable(s.builderGoBin()) && s.hasBuilderTemplate()
}

func (s *Server) builderGoBin() string {
	if s.Builder == nil {
		return ""
	}
	return s.Builder.GoBin
}

// builderLegacyGoBin 返回兼容旧系统的旧版 Go 路径（空=未配置）。
func (s *Server) builderLegacyGoBin() string {
	if s.Builder == nil {
		return ""
	}
	return s.Builder.LegacyGoBin
}

// builderDefaultsLegacy 表示节点配置要求 Windows 载荷默认走旧版工具链。
func (s *Server) builderDefaultsLegacy() bool {
	return s.Builder != nil && s.Builder.LegacyWindows
}

func (s *Server) builderMangleBin() string {	if s.Builder == nil {
		return ""
	}
	return s.Builder.MangleBin
}

func (s *Server) builderGarbleBin() string {
	if s.Builder == nil {
		return ""
	}
	return s.Builder.GarbleBin
}

func (s *Server) builderUPXBin() string {
	if s.Builder == nil {
		return ""
	}
	return s.Builder.UPXBin
}

func (s *Server) builderMingwGCC() string {
	if s.Builder == nil {
		return ""
	}
	return s.Builder.MingwGCC
}

func normalizeBuilderOS(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "windows", "win":
		return "windows"
	case "linux":
		return "linux"
	default:
		return menuDefaultOS
	}
}

func normalizeBuilderArch(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "amd64", "x64", "x86_64":
		return "amd64"
	case "386", "x32", "x86":
		return "386"
	case "arm64", "aarch64", "arm_x64":
		return "arm64"
	case "arm", "arm32", "arm_x32":
		return "arm"
	default:
		return menuDefaultArch
	}
}
