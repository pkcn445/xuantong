//go:build windows

package bof

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	memCommit  = 0x1000
	memReserve = 0x2000
	memRelease = 0x8000

	pageReadOnly         = 0x02
	pageReadWrite        = 0x04
	pageExecuteRead      = 0x20
	pageExecuteReadWrite = 0x40
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procVirtualAlloc      = modKernel32.NewProc("VirtualAlloc")
	procVirtualFree       = modKernel32.NewProc("VirtualFree")
	procVirtualProtect    = modKernel32.NewProc("VirtualProtect")
	procFlushInstruction  = modKernel32.NewProc("FlushInstructionCache")
	procGetCurrentProcess = modKernel32.NewProc("GetCurrentProcess")
	procGetCurrentThread  = modKernel32.NewProc("GetCurrentThread")
	procLoadLibraryA      = modKernel32.NewProc("LoadLibraryA")
	procGetProcAddress    = modKernel32.NewProc("GetProcAddress")
	procGetModuleHandleA  = modKernel32.NewProc("GetModuleHandleA")
	procTlsAlloc          = modKernel32.NewProc("TlsAlloc")
	procTlsSetValue       = modKernel32.NewProc("TlsSetValue")
	procTlsGetValue       = modKernel32.NewProc("TlsGetValue")
	procCloseHandle       = modKernel32.NewProc("CloseHandle")
	procDuplicateHandle   = modKernel32.NewProc("DuplicateHandle")
	procTerminateThread   = modKernel32.NewProc("TerminateThread")
)

// winMem maps the bof.Memory interface onto a VirtualAlloc'd image.
type winMem struct {
	base uintptr
	size uintptr
}

func (m *winMem) Base() uintptr { return m.base }

func (m *winMem) Read(addr uintptr, n int) []byte {
	if n <= 0 {
		return nil
	}
	if addr == 0 {
		return make([]byte, n)
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(addr)), n)
}

func (m *winMem) Write(addr uintptr, b []byte) {
	if len(b) == 0 || addr == 0 {
		return
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(addr)), len(b)), b)
}

// cString reads a NUL-terminated string without touching bytes past the NUL
// (the slice header alone does not dereference memory).
func cString(p uintptr, max int) string {
	if p == 0 || max <= 0 {
		return ""
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(p)), max)
	n := 0
	for n < max && b[n] != 0 {
		n++
	}
	return string(b[:n])
}

// cstrBytes converts a Go string to a NUL-terminated byte slice for Win32 A
// APIs.
func cstrBytes(s string) ([]byte, error) {
	if strings.IndexByte(s, 0) >= 0 {
		return nil, fmt.Errorf("字符串包含 NUL")
	}
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b, nil
}

func allocImage(size uintptr) (uintptr, error) {
	if size == 0 {
		size = 0x1000
	}
	r, _, err := procVirtualAlloc.Call(0, size, memCommit|memReserve, pageExecuteReadWrite)
	if r == 0 {
		return 0, fmt.Errorf("VirtualAlloc 失败: %v", err)
	}
	return r, nil
}

func allocNative(size int, protect uintptr) (uintptr, error) {
	if size <= 0 {
		size = 1
	}
	r, _, err := procVirtualAlloc.Call(0, uintptr(size), memCommit|memReserve, protect)
	if r == 0 {
		return 0, fmt.Errorf("VirtualAlloc 失败: %v", err)
	}
	return r, nil
}

func freeNative(p uintptr) {
	if p != 0 {
		procVirtualFree.Call(p, 0, memRelease)
	}
}

func protectSections(l *Layout) {
	if l == nil {
		return
	}
	for _, p := range l.Sections {
		if p.Size == 0 {
			continue
		}
		prot := uintptr(pageReadOnly)
		ex := p.Characteristics&ScnMemExecute != 0
		wr := p.Characteristics&ScnMemWrite != 0
		switch {
		case ex && wr:
			prot = pageExecuteReadWrite
		case ex:
			prot = pageExecuteRead
		case wr:
			prot = pageReadWrite
		}
		var old uint32
		procVirtualProtect.Call(l.Base+p.Offset, p.Size, prot, uintptr(unsafe.Pointer(&old)))
	}
}

func flushCode(base, size uintptr) {
	if base == 0 || size == 0 {
		return
	}
	proc, _, _ := procGetCurrentProcess.Call()
	procFlushInstruction.Call(proc, base, size)
}
