package core

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMemfdLoadWritesAll(t *testing.T) {
	payload := []byte("hello-memfd")
	f, err := memfdLoad("xt-data", payload)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	defer f.Close()
	got := make([]byte, len(payload))
	if _, err := f.ReadAt(got, 0); err != nil {
		t.Fatalf("回读 memfd: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("memfd 内容不一致：%q", got)
	}
}

func TestMemfdExecDefault(t *testing.T) {
	// 用 shebang 脚本验证直接 exec：不依赖载荷二进制是否做 argv[0] 自校验。
	payload := []byte("#!/bin/sh\necho memfd-ok\n")
	f, err := memfdLoad("xt-test", payload)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	out := runMemfd(f, "", "")
	if strings.TrimSpace(out) != "memfd-ok" {
		t.Fatalf("默认执行方式输出不符：%q", out)
	}
	if _, err := f.Stat(); err == nil {
		t.Fatal("runMemfd 返回后 memfd 描述符未关闭")
	}
}

func TestMemfdExecShell(t *testing.T) {
	data, err := os.ReadFile("/bin/sh")
	if err != nil {
		t.Skip("目标机缺少 /bin/sh")
	}
	f, err := memfdLoad("xt-test", data)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	out := runMemfd(f, "sh", "-c 'echo via-sh'")
	if strings.TrimSpace(out) != "via-sh" {
		t.Fatalf("sh 执行方式输出不符：%q", out)
	}
}

// 插件挂死时必须在时间上限内结束任务，并给出可读的超时原因。
func TestMemfdExecTimeout(t *testing.T) {
	payload := []byte("#!/bin/sh\nsleep 30\n")
	f, err := memfdLoad("xt-test", payload)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	start := time.Now()
	out := runMemfdTimeout(f, "", "", 200*time.Millisecond)
	elapsed := time.Since(start)
	if !strings.Contains(out, "超时") {
		t.Fatalf("超时未回报可读原因：%q", out)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("超时未生效，耗时 %s", elapsed)
	}
	if _, err := f.Stat(); err == nil {
		t.Fatal("超时返回后 memfd 描述符未关闭")
	}
}

// 输出超限只截断，不打断子进程，结果末尾带截断提示。
func TestMemfdExecOutputLimit(t *testing.T) {
	payload := []byte("#!/bin/sh\nhead -c 1048576 /dev/zero | tr '\\0' 'a'\n")
	f, err := memfdLoad("xt-test", payload)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	out := runMemfd(f, "", "")
	if !strings.Contains(out, "已截断") {
		t.Fatalf("输出超限未提示截断：%q", out[:min(len(out), 120)])
	}
	if len(out) > pluginOutputLimit+1024 {
		t.Fatalf("输出未封顶：%d 字节", len(out))
	}
}

// 子进程非零退出时回报退出状态并附标准错误。
func TestMemfdExecNonZeroExit(t *testing.T) {
	payload := []byte("#!/bin/sh\necho boom >&2\nexit 3\n")
	f, err := memfdLoad("xt-test", payload)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	out := runMemfd(f, "", "")
	if !strings.Contains(out, "boom") {
		t.Fatalf("非零退出未附标准错误：%q", out)
	}
}

// 操作员经 0xAB 终止时按进程组 SIGKILL、回报可读原因并回带已收集输出。
func TestMemfdExecOperatorKill(t *testing.T) {
	payload := []byte("#!/bin/sh\necho killed-partial\nsleep 30\n")
	f, err := memfdLoad("xt-test", payload)
	if err != nil {
		t.Fatalf("memfdLoad: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan string, 1)
	go func() { done <- runMemfdCtx(f, "", "", ctx, nil) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case out := <-done:
		if !strings.Contains(out, "操作员强制终止") {
			t.Fatalf("kill 未回报可读原因：%q", out)
		}
		if !strings.Contains(out, "killed-partial") {
			t.Fatalf("kill 未回带已收集输出：%q", out)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("kill 后插件进程组未退出")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
