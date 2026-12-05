//go:build windows

package core

import (
	"errors"
	"net"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// overlappedPipeConn 是命名管道上的 net.Conn 实现，直接驱动 overlapped I/O。
//
// 为什么不用 os.NewFile 包装管道句柄：句柄由 CreateNamedPipe/CreateFile 以
// FILE_FLAG_OVERLAPPED 打开时，Go 运行时无法可靠地把它接进自己的 IOCP 轮询
// （尤其是 os.NewFile 走的是"非 Go 创建句柄"的慢路径）。握手帧写出去之后
// 读端等不到完成通知，链路就停在"已启动但叶子不接入"——跨主机 SMB 中继与
// 同机回环都会复现，Go 1.20 构建下必现。
//
// 这里每次读写各自建一个事件、带自己的 OVERLAPPED 结构等待完成：读与写分别
// 只在一个 goroutine 里调用（pumpLateral 的两个方向），互不共享 OVERLAPPED，
// 因此不存在同方向并发投递的问题。
type overlappedPipeConn struct {
	h    windows.Handle
	path string
}

func newOverlappedPipeConn(h windows.Handle, path string) *overlappedPipeConn {
	return &overlappedPipeConn{h: h, path: path}
}

func (c *overlappedPipeConn) Read(p []byte) (int, error) {
	return c.overlappedIO(p, true)
}

func (c *overlappedPipeConn) Write(p []byte) (int, error) {
	return c.overlappedIO(p, false)
}

// overlappedIO 发起一次 overlapped 读写并等待完成。
func (c *overlappedPipeConn) overlappedIO(buf []byte, read bool) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	ov := windows.Overlapped{HEvent: ev}
	var done uint32
	if read {
		err = windows.ReadFile(c.h, buf, &done, &ov)
	} else {
		err = windows.WriteFile(c.h, buf, &done, &ov)
	}
	switch {
	case err == nil:
		return int(done), nil
	case errors.Is(err, windows.ERROR_IO_PENDING):
		if _, werr := windows.WaitForSingleObject(ev, windows.INFINITE); werr != nil {
			return 0, werr
		}
		if err := windows.GetOverlappedResult(c.h, &ov, &done, false); err != nil {
			return 0, err
		}
		return int(done), nil
	default:
		return 0, err
	}
}

func (c *overlappedPipeConn) Close() error {
	if c.h == 0 {
		return nil
	}
	err := windows.CloseHandle(c.h)
	c.h = 0
	return err
}

func (c *overlappedPipeConn) LocalAddr() net.Addr  { return pipeAddr("lateral-local") }
func (c *overlappedPipeConn) RemoteAddr() net.Addr { return pipeAddr("lateral-parent") }

// 管道句柄不支持基于时间的 deadline；链路层用 ConnectTimeout 控制首包等待，
// 这里保持与旧实现一致的空实现。
func (c *overlappedPipeConn) SetDeadline(time.Time) error      { return nil }
func (c *overlappedPipeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *overlappedPipeConn) SetWriteDeadline(time.Time) error { return nil }

// openPipeClient 打开远端/本机命名管道客户端句柄（字节模式、overlapped）。
func openPipeClient(path string) (net.Conn, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p,
		windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	return newOverlappedPipeConn(h, path), nil
}

// createPipeServer 在当前主机上建一个字节模式、overlapped 的管道服务端并等待
// 父级连接；address 形如 \\.\pipe\xxx 或 \\host\pipe\xxx，取最后一段作为名字。
func createPipeServer(address string) (net.Conn, error) {
	name := address
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '\\' {
			name = name[i+1:]
			break
		}
	}
	path := `\\.\pipe\` + name
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateNamedPipe(ptr,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		4, 64<<10, 64<<10, 0, nil)
	if err != nil {
		return nil, err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	defer windows.CloseHandle(ev)
	ov := windows.Overlapped{HEvent: ev}
	err = windows.ConnectNamedPipe(h, &ov)
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		if _, werr := windows.WaitForSingleObject(ev, windows.INFINITE); werr != nil {
			_ = windows.CloseHandle(h)
			return nil, werr
		}
		var done uint32
		err = windows.GetOverlappedResult(h, &ov, &done, false)
	}
	if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return newOverlappedPipeConn(h, path), nil
}

// 编译期断言：管道连接实现 net.Conn。
var _ net.Conn = (*overlappedPipeConn)(nil)

// 保留 os 依赖：lateral_leaf.go 的 fileConn 仍用于 smb/reverse 的普通文件打开。
var _ = os.ErrClosed
