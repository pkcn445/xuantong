package api

import (
	"strings"
	"testing"
)

// TestMatchDangerousCommandBuiltin 覆盖内置危险模式的双侧命中与常见误伤。
func TestMatchDangerousCommandBuiltin(t *testing.T) {
	hits := []string{
		// Linux
		"rm -rf /",
		"rm -rf /var/data",
		"rm -f /etc/passwd",
		"sudo rm -rf /tmp/x",
		"rmdir /var/log",
		"unlink /tmp/a",
		"shred -u /tmp/a",
		"mkfs.ext4 /dev/sda1",
		"fdisk /dev/sda",
		"dd if=/dev/zero of=/dev/sda bs=1M",
		"find /var -name '*.log' -delete",
		"shutdown -h now",
		"reboot",
		"init 0",
		"kill -9 1234",
		"pkill -f nginx",
		"userdel -r bob",
		"chmod -R 777 /var/www",
		"chown -R nobody /data",
		"iptables -F",
		"systemctl stop nginx",
		"cat /dev/sda > /dev/sdb",
		"truncate -s 0 /var/log/syslog",
		"crontab -r",
		// Windows
		`del C:\Windows\System32\drivers\etc\hosts`,
		`erase C:\test.txt`,
		`rd /s /q C:\Windows`,
		`format c: /q`,
		`diskpart`,
		`taskkill /f /im svchost.exe`,
		`net user bob /delete`,
		`takeown /f C:\Windows`,
		`reg delete HKLM\SYSTEM /f`,
		`Remove-Item -Recurse C:\temp`,
		`Stop-Computer -Force`,
		`cipher /w:C:\temp`,
		`bcdedit /set testsigning on`,
		`Clear-EventLog -LogName System`,
		`vssadmin delete shadows /all`,
	}
	for _, cmd := range hits {
		hit, err := matchDangerousCommand(cmd, nil)
		if err != nil {
			t.Fatalf("判定 %q 报错：%v", cmd, err)
		}
		if hit == "" {
			t.Fatalf("命令 %q 应命中危险规则", cmd)
		}
		if !strings.Contains(hit, "规则") {
			t.Fatalf("命中原因不可读：%q", hit)
		}
	}

	// 侦察类与文件名相近的命令不应命中。
	safe := []string{
		"cat shutdown.txt",
		"ls -l /var/log",
		"grep -r rm /etc",
		"ps aux",
		"whoami",
		"uname -a",
		"tail -n 100 /var/log/syslog",
		"cat /dev/sda > /tmp/dump.bin",
		"echo done",
		"chmod 777 /tmp/a",
		"history",
	}
	for _, cmd := range safe {
		hit, err := matchDangerousCommand(cmd, nil)
		if err != nil {
			t.Fatalf("判定 %q 报错：%v", cmd, err)
		}
		if hit != "" {
			t.Fatalf("命令 %q 不应命中危险规则（命中：%s）", cmd, hit)
		}
	}
}

// TestMatchDangerousCommandSegments 多行/串联命令逐段判定。
func TestMatchDangerousCommandSegments(t *testing.T) {
	hit, err := matchDangerousCommand("echo hi\nrm -rf /data", nil)
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if hit == "" {
		t.Fatal("多行命令中的危险段未被识别")
	}

	hit, err = matchDangerousCommand("ls -l && whoami", nil)
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if hit != "" {
		t.Fatalf("无害的串联命令不应命中：%s", hit)
	}

	hit, err = matchDangerousCommand("echo start; format c: /q; echo end", nil)
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if hit == "" {
		t.Fatal("串联命令中的危险段未被识别")
	}
}

// TestMatchDangerousCommandBypass 覆盖常见的绕过写法：绝对路径、包装器、
// 解释器参数。判定层必须把它们与裸写法等价看待。
func TestMatchDangerousCommandBypass(t *testing.T) {
	hits := []string{
		// 绝对路径与裸命令等价。
		"/bin/rm -rf /",
		"/usr/bin/rm -rf /tmp/x",
		"/usr/bin/find /var -delete",
		"/usr/sbin/shutdown -h now",
		// 包装器 + 绝对路径。
		"sudo /bin/rm -rf /tmp/x",
		"busybox rm -rf /tmp/x",
		"/usr/bin/env rm -rf /tmp/x",
		// 解释器参数里的命令。
		"sh -c 'rm -rf /'",
		"bash -lc \"rm -rf /\"",
		"/bin/sh -c 'rm -rf /'",
		"powershell -Command 'Remove-Item C:\\temp'",
		"cmd /c del C:\\temp\\a",
		"C:\\Windows\\System32\\cmd.exe /c rd /s /q C:\\temp",
		// xargs 的带取值选项：命令藏在选项取值后面。
		"xargs -I {} rm -rf {}",
		"xargs -I{} rm -rf {}",
		"xargs -n 1 rm -rf {}",
		"xargs -r rm -rf", // -r 不带取值，命令照样要认出来
		"find /var/log -name '*.log' | xargs rm -rf",
	}
	for _, cmd := range hits {
		hit, err := matchDangerousCommand(cmd, nil)
		if err != nil {
			t.Fatalf("判定 %q 报错：%v", cmd, err)
		}
		if hit == "" {
			t.Fatalf("命令 %q 应命中危险规则", cmd)
		}
	}

	// 剥路径与展开解释器参数不得制造误伤。
	safe := []string{
		"/bin/ls -l /var/log",
		"/usr/bin/cat /etc/hosts",
		"/opt/app/run.sh --help",
		"sh -c 'echo hello'",
		"cmd /c echo hello",
	}
	for _, cmd := range safe {
		hit, err := matchDangerousCommand(cmd, nil)
		if err != nil {
			t.Fatalf("判定 %q 报错：%v", cmd, err)
		}
		if hit != "" {
			t.Fatalf("命令 %q 不应命中危险规则（命中：%s）", cmd, hit)
		}
	}
}

// TestMatchDangerousCommandExtra 覆盖控制台追加模式：命中、非法正则与整串匹配。
func TestMatchDangerousCommandExtra(t *testing.T) {
	hit, err := matchDangerousCommand("mysqldump --all-databases", []string{`mysqldump\s+--all-databases`})
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if hit == "" {
		t.Fatal("追加模式未命中")
	}
	if !strings.Contains(hit, "追加规则") {
		t.Fatalf("命中原因应标明来自追加规则：%s", hit)
	}

	// 非法正则 → 报错（调用方按 fail-closed 拒绝调用）。
	if _, err := matchDangerousCommand("ls", []string{"(["}); err == nil {
		t.Fatal("非法追加正则应返回错误")
	}

	// 追加模式为空不影响内置规则：内置清单不可被空清单关闭。
	hit, err = matchDangerousCommand("rm -rf /", []string{})
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if hit == "" {
		t.Fatal("空追加清单不应关闭内置规则")
	}
	hit, err = matchDangerousCommand("rm -rf /", nil)
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if hit == "" {
		t.Fatal("nil 追加清单不应关闭内置规则")
	}
}
