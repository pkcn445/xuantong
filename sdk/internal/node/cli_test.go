package node

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestCLIInit 断言 --init 只走 Init，不启动节点，并原样传递 --set。
func TestCLIInit(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")

	var gotPath string
	var gotSets []string
	ran := false
	cli := CLI{
		Kind:       "listener",
		ConfigPath: filepath.Join(dir, "listener_sdk.json"),
		Init: func(path string, sets []string) error {
			gotPath = path
			gotSets = sets
			return nil
		},
		RegenKey: func(string) (string, error) { return "", errors.New("不应调用") },
	}
	err := cli.RunArgs(context.Background(), []string{
		"--init", "--config", configPath,
		"--set", "name=demo", "--set", "rpc_listen=127.0.0.1:7970",
	}, func(string) error {
		ran = true
		return nil
	})
	if err != nil {
		t.Fatalf("RunArgs 失败：%v", err)
	}
	if ran {
		t.Fatal("--init 不应启动节点")
	}
	if gotPath != configPath {
		t.Fatalf("Init 收到路径 %q，期望 %q", gotPath, configPath)
	}
	if len(gotSets) != 2 || gotSets[0] != "name=demo" || gotSets[1] != "rpc_listen=127.0.0.1:7970" {
		t.Fatalf("--set 未原样传递：%v", gotSets)
	}
}

// TestCLIRunUsesConfig 断言正常启动把 -c 解析出的路径交给 Run。
func TestCLIRunUsesConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "node.json")
	var gotPath string
	cli := CLI{Kind: "pty", ConfigPath: filepath.Join(dir, "pty_sdk.json")}
	err := cli.RunArgs(context.Background(), []string{"-c", configPath}, func(path string) error {
		gotPath = path
		return nil
	})
	if err != nil {
		t.Fatalf("RunArgs 失败：%v", err)
	}
	if gotPath != configPath {
		t.Fatalf("Run 收到路径 %q，期望 %q", gotPath, configPath)
	}
}

// TestCLIRegenKey 断言 --regen-key 只轮换密钥，不启动节点。
func TestCLIRegenKey(t *testing.T) {
	regenPath := ""
	ran := false
	cli := CLI{
		Kind:       "file",
		ConfigPath: "file_sdk.json",
		RegenKey: func(path string) (string, error) {
			regenPath = path
			return "0123456789abcdef", nil
		},
	}
	err := cli.RunArgs(context.Background(), []string{"--regen-key", "--config", "custom.json"}, func(string) error {
		ran = true
		return nil
	})
	if err != nil {
		t.Fatalf("RunArgs 失败：%v", err)
	}
	if ran {
		t.Fatal("--regen-key 不应启动节点")
	}
	if regenPath != "custom.json" {
		t.Fatalf("RegenKey 收到路径 %q", regenPath)
	}
}

// TestCLIRejectsSetWithoutInit 断言 --set 不能单独用于运行期。
func TestCLIRejectsSetWithoutInit(t *testing.T) {
	cli := CLI{Kind: "nc"}
	err := cli.RunArgs(context.Background(), []string{"--set", "name=a"}, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "--set") {
		t.Fatalf("期望 --set 报错，实际：%v", err)
	}
}

// TestCLIRejectsInitAndRegen 断言 --init 与 --regen-key 互斥。
func TestCLIRejectsInitAndRegen(t *testing.T) {
	cli := CLI{Kind: "proxy", Init: func(string, []string) error { return nil }, RegenKey: func(string) (string, error) { return "", nil }}
	err := cli.RunArgs(context.Background(), []string{"--init", "--regen-key"}, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "不能同时") {
		t.Fatalf("期望互斥报错，实际：%v", err)
	}
}

// TestCLIRejectsUnknownArg 断言多余的位置参数不会被静默忽略。
func TestCLIRejectsUnknownArg(t *testing.T) {
	cli := CLI{Kind: "listener"}
	err := cli.RunArgs(context.Background(), []string{"extra"}, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "未知参数") {
		t.Fatalf("期望未知参数报错，实际：%v", err)
	}
}
