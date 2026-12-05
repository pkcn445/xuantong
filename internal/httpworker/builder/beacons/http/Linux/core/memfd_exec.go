package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// memfdName 是匿名内存文件在 /proc/<pid>/fd 中的显示名。
const memfdName = "cache.bin"

// memfdExecPath 是子进程里 memfd 描述符的固定路径。
// os/exec 的 ExtraFiles 会把描述符复制到子进程的 3 号位，因此下标是确定的。
const memfdExecPath = "/proc/self/fd/3"

// pluginOutputLimit 是插件标准输出与标准错误各自的上限。
// 与 BOF 加载器的输出上限（512 KiB）同值：插件与 BOF 都是不受信任的输出源。
const pluginOutputLimit = 512 * 1024

// pluginKillWait 是终止插件后等待子进程退出的上限（不是插件执行上限）。
const pluginKillWait = 5 * time.Second

// memfdLoad 把插件字节写入匿名内存文件并返回描述符，不触碰文件系统。
func memfdLoad(name string, data []byte) (*os.File, error) {
	if name == "" {
		name = memfdName
	}
	fd, err := unix.MemfdCreate(name, unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	if f == nil {
		unix.Close(fd)
		return nil, errors.New("创建内存文件句柄失败")
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// runMemfd 以 memfd 为可执行文件启动子进程并回收输出。
//
// 插件不设固定执行上限：生命周期由操作员经 0xAB 治理（runMemfdCtx 的 ctx
// 取消即按进程组终止）。子进程仍受输出上限约束，超限只截断不打断。
func runMemfd(f *os.File, executor, param string) string {
	return runMemfdCtx(f, executor, param, context.Background(), nil)
}

// runMemfdCtx 是带调用方 ctx 的 runMemfd：ctx 取消（0xAB kill）即按进程组
// SIGKILL 终止插件。run 非空时在子进程启动后把 PID 与输出缓冲挂到登记条目上
// （0xAB list 读它报告进度），可为 nil。
//
// 子进程自成进程组：sh/bash 执行方式下插件是孙进程，只终止直接子进程收不干净。
func runMemfdCtx(f *os.File, executor, param string, ctx context.Context, run *pluginRun) string {
	return runMemfdInner(f, executor, param, ctx, 0, run)
}

// runMemfdTimeout 是带显式时间上限的 runMemfd，保留给毫秒级超时路径单测；
// 生产路径不再使用固定上限。
func runMemfdTimeout(f *os.File, executor, param string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return runMemfdInner(f, executor, param, ctx, timeout, nil)
}

// runMemfdInner 是执行本体。timeout 只用于区分终止原因文案：0 表示调用方
// ctx 治理（操作员终止），正数表示测试用的显式超时。
func runMemfdInner(f *os.File, executor, param string, ctx context.Context, timeout time.Duration, run *pluginRun) string {
	defer f.Close()

	var cmd *exec.Cmd
	switch executor {
	case "sh":
		cmd = exec.CommandContext(ctx, "sh", "-c", memfdExecPath+" "+param)
	case "bash":
		cmd = exec.CommandContext(ctx, "bash", "-c", memfdExecPath+" "+param)
	default:
		// argv[0] 用 memfd 名而不是 fd 路径：部分加固内核/沙箱会比对
		// argv[0] 与可执行文件名，fd 路径的基名 "3" 可能被拒绝。
		args := []string{f.Name()}
		if strings.TrimSpace(param) != "" {
			args = append(args, param)
		}
		cmd = exec.CommandContext(ctx, memfdExecPath)
		cmd.Args = args
	}
	// 自成进程组：终止时整组杀才收得干净。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// ctx 结束按进程组终止；WaitDelay 保证子进程无视终止信号时等待仍能收敛。
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = pluginKillWait
	// ExtraFiles[0] 对应子进程的 3 号描述符，/proc/self/fd/3 由此可解析到 memfd。
	cmd.ExtraFiles = []*os.File{f}

	stdout := &cappedBuffer{limit: pluginOutputLimit}
	stderr := &cappedBuffer{limit: pluginOutputLimit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return pluginStopResult(timeout, stdout, stderr)
		}
		return err.Error() + "（目标内核可能启用了 vm.memfd_noexec 或未挂载 /proc）"
	}
	if run != nil {
		run.attach(int32(cmd.Process.Pid), stdout, stderr)
	}
	err := cmd.Wait()
	if ctx.Err() != nil {
		return pluginStopResult(timeout, stdout, stderr)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			msg := err.Error()
			if s := strings.TrimSpace(stderr.String()); s != "" {
				msg += "\n" + s
			}
			return msg
		}
		return err.Error() + "（目标内核可能启用了 vm.memfd_noexec 或未挂载 /proc）"
	}

	out := stdout.String()
	if stdout.Truncated() {
		out += "\n[输出超过 512 KiB 上限，已截断]"
	}
	return out
}

// pluginStopMessage 区分测试用超时与操作员终止两种终止原因。
func pluginStopMessage(timeout time.Duration) string {
	if timeout > 0 {
		return fmt.Sprintf("插件执行超时（超过 %s，已终止插件进程组）", timeout)
	}
	return "插件已被操作员强制终止（进程组 SIGKILL）"
}

// pluginStopResult 在终止回执后附上终止前已收集的输出（受输出上限约束）。
func pluginStopResult(timeout time.Duration, stdout, stderr *cappedBuffer) string {
	msg := pluginStopMessage(timeout)
	if s := strings.TrimSpace(stdout.String()); s != "" {
		msg += "\n" + s
	}
	if s := strings.TrimSpace(stderr.String()); s != "" {
		msg += "\n" + s
	}
	if stdout.Truncated() || stderr.Truncated() {
		msg += "\n[输出超过 512 KiB 上限，已截断]"
	}
	return msg
}

// cappedBuffer 是定容输出缓冲。
//
// 超出上限的部分被丢弃，但写入永远返回成功——返回错误会让子进程的写失败，
// 插件可能因此异常退出或行为异常；丢弃则插件正常跑完，只是输出被截断。
// 子进程的管道拷贝协程写入与 0xAB list 的并发读取都要经过 mu。
type cappedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if remaining := c.limit - c.buf.Len(); remaining > 0 {
		if len(p) <= remaining {
			c.buf.Write(p)
		} else {
			c.buf.Write(p[:remaining])
			c.truncated = true
		}
	} else if len(p) > 0 {
		c.truncated = true
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// Len 返回当前已缓冲的字节数（供 0xAB list 报告已收输出）。
func (c *cappedBuffer) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Len()
}

// Truncated 报告输出是否被上限截断。
func (c *cappedBuffer) Truncated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.truncated
}
