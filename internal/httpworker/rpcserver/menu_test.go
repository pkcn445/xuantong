package rpcserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"xuantong/internal/httpworker/builder"
	"xuantong/internal/httpworker/hostmgr"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

func testBuilderServer(t *testing.T, toolMissing bool) *Server {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{
		"http/Windows",
		"http/Linux",
		"http/ShellCode/Windows",
		"http/ShellCode/Linux",
		"http/ShellCode/C",
	} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatalf("创建测试模板目录失败：%v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "http/ShellCode/C/shellcode.c"), []byte("int main(){}"), 0644); err != nil {
		t.Fatalf("写入 stager 测试源码失败：%v", err)
	}
	lookup := func(name string) (string, error) {
		if toolMissing {
			return "", fmt.Errorf("not found")
		}
		return name, nil
	}
	return &Server{
		Builder: &builder.Builder{
			BeaconsDir: root,
			Protocol:   "http",
			GoBin:      "go",
			MangleBin:  "mangle",
			GarbleBin:  "garble",
			UPXBin:     "upx",
			MingwGCC:   "gcc",
		},
		ToolLookup: lookup,
		Hosts:      hostmgr.New(),
	}
}

func getTestMenu(t *testing.T, s *Server, osName, arch string) (*pb.BuilderMenu, string) {
	t.Helper()
	rsp, err := s.GetBuilderMenu(context.Background(), &pb.BuilderMenuReq{Os: osName, Arch: arch})
	if err != nil {
		t.Fatalf("GetBuilderMenu 失败：%v", err)
	}
	if !rsp.GetOk() || rsp.GetMenu() == nil {
		t.Fatalf("GetBuilderMenu 返回空菜单：%+v", rsp)
	}
	if err := workersdk.ValidateBuilderMenu(rsp.GetMenu()); err != nil {
		t.Fatalf("菜单校验失败：%v", err)
	}
	return rsp.GetMenu(), rsp.GetMessage()
}

func TestBuilderMenu(t *testing.T) {
	s := testBuilderServer(t, false)

	menu, msg := getTestMenu(t, s, "windows", "amd64")
	if msg != "" || !menu.GetAvailable() {
		t.Fatalf("Windows/amd64 应有可用载荷：msg=%q available=%v", msg, menu.GetAvailable())
	}
	if opt := workersdk.FindPayloadOption(menu, PayloadTrojan); opt == nil || !opt.GetEnabled() {
		t.Fatalf("Windows/amd64 的木马应可用：%+v", opt)
	}
	if opt := workersdk.FindPayloadOption(menu, PayloadWindowsShellcode); opt == nil || !opt.GetEnabled() {
		t.Fatalf("Windows/amd64 的 Windows shellcode 应可用：%+v", opt)
	}
	if opt := workersdk.FindPayloadOption(menu, PayloadStager); opt == nil || !opt.GetEnabled() {
		t.Fatalf("Windows/amd64 的 stager 应可用：%+v", opt)
	}
	if opt := workersdk.FindPayloadOption(menu, PayloadLinuxLoader); opt == nil || opt.GetEnabled() {
		t.Fatalf("Windows/amd64 的 Linux 加载器应禁用：%+v", opt)
	}
	if menu.GetSpecialParams().GetEnabled() {
		t.Fatal("内置节点的特殊参数段应禁用")
	}
	if menu.GetSpecialParams().GetDisabledReason() == "" {
		t.Fatal("特殊参数段禁用时必须给出原因")
	}

	linuxMenu, msg := getTestMenu(t, s, "linux", "amd64")
	if msg != "" || !linuxMenu.GetAvailable() {
		t.Fatalf("Linux/amd64 应有可用载荷：msg=%q available=%v", msg, linuxMenu.GetAvailable())
	}
	if opt := workersdk.FindPayloadOption(linuxMenu, PayloadLinuxLoader); opt == nil || !opt.GetEnabled() {
		t.Fatalf("Linux/amd64 的 Linux 加载器应可用：%+v", opt)
	}
	if opt := workersdk.FindPayloadOption(linuxMenu, PayloadWindowsShellcode); opt == nil || opt.GetEnabled() {
		t.Fatalf("Linux/amd64 的 Windows shellcode 应禁用：%+v", opt)
	}
	if opt := workersdk.FindPayloadOption(linuxMenu, PayloadStager); opt == nil || opt.GetEnabled() {
		t.Fatalf("Linux/amd64 的 stager 应禁用：%+v", opt)
	}

	x86Menu, _ := getTestMenu(t, s, "windows", "386")
	if opt := workersdk.FindPayloadOption(x86Menu, PayloadWindowsShellcode); opt == nil || opt.GetEnabled() {
		t.Fatalf("Windows/386 的 Windows shellcode 应禁用：%+v", opt)
	}
	if opt := workersdk.FindPayloadOption(x86Menu, PayloadTrojan); opt == nil || !opt.GetEnabled() {
		t.Fatalf("Windows/386 的木马应可用：%+v", opt)
	}

	aliasMenu, _ := getTestMenu(t, s, "Windows", "x64")
	if aliasMenu.GetOs() != "windows" || aliasMenu.GetArch() != "amd64" {
		t.Fatalf("别名未归一化：os=%q arch=%q", aliasMenu.GetOs(), aliasMenu.GetArch())
	}

	for _, section := range []*pb.BuilderSection{
		menu.GetTargetOs(), menu.GetTargetArch(), menu.GetCompileOptions(), menu.GetPayloadGeneration(), menu.GetSpecialParams(),
	} {
		if section == nil || section.GetHelp() == "" {
			t.Fatalf("五段菜单存在空帮助段：%+v", section)
		}
	}
}

func TestBuilderMenuToolchainMissing(t *testing.T) {
	s := testBuilderServer(t, true)
	menu, msg := getTestMenu(t, s, "windows", "amd64")
	if menu.GetAvailable() {
		t.Fatal("工具链缺失时不应有可用载荷")
	}
	if msg == "" {
		t.Fatal("无可用载荷时必须给出汇总原因")
	}
	for _, value := range []string{PayloadTrojan, PayloadWindowsShellcode, PayloadStager, PayloadLinuxLoader} {
		opt := workersdk.FindPayloadOption(menu, value)
		if opt == nil || opt.GetEnabled() {
			t.Fatalf("工具链缺失时载荷 %s 应禁用：%+v", value, opt)
		}
		if opt.GetDisabledReason() == "" {
			t.Fatalf("载荷 %s 禁用时必须给出原因", value)
		}
	}
}
