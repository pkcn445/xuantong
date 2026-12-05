//go:build windows

package bof

import (
	"os"
	"strconv"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// formatBuf mirrors beacon.h's formatp on x64:
//
//	typedef struct { char *original; char *buffer; int length; int size; } formatp;
type formatBuf struct {
	Original uintptr
	Buffer   uintptr
	Length   int32
	Size     int32
}

func ensureBeaconAPI() { apiOnce.Do(buildBeaconAPI) }

func fmtPtr(p uintptr) *formatBuf {
	if p == 0 {
		return nil
	}
	return (*formatBuf)(unsafe.Pointer(p))
}

func cbDataParse(a1, a2, a3 uintptr) uintptr {
	DataParse(unsafe.Pointer(a1), a2, int32(a3))
	return 0
}

func cbDataInt(a1 uintptr) uintptr {
	return uintptr(uint32(DataInt(unsafe.Pointer(a1))))
}

func cbDataShort(a1 uintptr) uintptr {
	return uintptr(uint16(DataShort(unsafe.Pointer(a1))))
}

func cbDataLength(a1 uintptr) uintptr {
	return uintptr(uint32(DataLength(unsafe.Pointer(a1))))
}

func cbDataExtract(a1, a2 uintptr) uintptr {
	ptr, n := DataExtract(unsafe.Pointer(a1))
	if a2 != 0 {
		*(*int32)(unsafe.Pointer(a2)) = n
	}
	return ptr
}

func cbFormatAlloc(a1, a2 uintptr) uintptr {
	f := fmtPtr(a1)
	size := int32(a2)
	if f == nil || size <= 0 {
		return 0
	}
	// The BOF typically declares formatp on its stack without initializing
	// it, so do not trust/free the existing Buffer field here.
	p, err := allocNative(int(size), pageReadWrite)
	if err != nil {
		return 0
	}
	f.Original = p
	f.Buffer = p
	f.Length = 0
	f.Size = size
	return 0
}

func cbFormatReset(a1 uintptr) uintptr {
	if f := fmtPtr(a1); f != nil {
		f.Length = 0
	}
	return 0
}

func cbFormatFree(a1 uintptr) uintptr {
	f := fmtPtr(a1)
	if f == nil {
		return 0
	}
	if f.Buffer != 0 {
		freeNative(f.Buffer)
	}
	f.Original = 0
	f.Buffer = 0
	f.Length = 0
	f.Size = 0
	return 0
}

func formatAppend(f *formatBuf, data []byte) {
	if f == nil || f.Buffer == 0 || len(data) == 0 {
		return
	}
	remain := int(f.Size - f.Length)
	if remain <= 0 {
		return
	}
	if len(data) > remain {
		data = data[:remain]
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(f.Buffer+uintptr(f.Length))), len(data)), data)
	f.Length += int32(len(data))
}

func cbFormatAppend(a1, a2, a3 uintptr) uintptr {
	f := fmtPtr(a1)
	n := int32(a3)
	if f == nil || a2 == 0 || n <= 0 {
		return 0
	}
	if n > MaxOutput {
		n = MaxOutput
	}
	formatAppend(f, unsafe.Slice((*byte)(unsafe.Pointer(a2)), int(n)))
	return 0
}

// wString reads a NUL-terminated UTF-16LE string and decodes it to UTF-8;
// max counts UTF-16 code units, mirroring cString's byte cap.
func wString(p uintptr, max int) string {
	if p == 0 || max <= 0 {
		return ""
	}
	b := unsafe.Slice((*uint16)(unsafe.Pointer(p)), max)
	n := 0
	for n < max && b[n] != 0 {
		n++
	}
	return string(utf16.Decode(b[:n]))
}

func cbFormatPrintf(a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14 uintptr) uintptr {
	f := fmtPtr(a1)
	if f == nil || a2 == 0 {
		return 0
	}
	args := []uintptr{a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14}
	text := FormatPrintf(cString(a2, 8192), args, func(p uintptr, max int) string { return cString(p, max) }, wString)
	formatAppend(f, []byte(text))
	return 0
}

func cbFormatToString(a1, a2 uintptr) uintptr {
	f := fmtPtr(a1)
	if f == nil {
		if a2 != 0 {
			*(*int32)(unsafe.Pointer(a2)) = 0
		}
		return 0
	}
	if a2 != 0 {
		*(*int32)(unsafe.Pointer(a2)) = f.Length
	}
	return f.Buffer
}

func cbOutput(a1, a2, a3 uintptr) uintptr {
	emit(int32(a1), a2, int32(a3))
	return 0
}

func cbPrintf(a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14 uintptr) uintptr {
	if a2 == 0 {
		return 0
	}
	args := []uintptr{a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14}
	text := FormatPrintf(cString(a2, 8192), args, func(p uintptr, max int) string { return cString(p, max) }, wString)
	emitString(int32(a1), text)
	return 0
}

func cbSecurityCheckCookie(a1 uintptr) uintptr { return 0 }

func cbGetUserName(a1, a2 uintptr) uintptr {
	name := beaconUserName()
	if name == "" {
		return 0
	}
	return writeCString(a1, int32(a2), name)
}

func cbGetComputerName(a1, a2 uintptr) uintptr {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return 0
	}
	return writeCString(a1, int32(a2), host)
}

func cbGetProcessId() uintptr { return uintptr(os.Getpid()) }

func cbGetSessionId() uintptr { return uintptr(uint32(currentSessionId())) }

func cbGetNamedPipeName(a1, a2 uintptr) uintptr {
	addr, ok := lateralPipeName()
	if !ok {
		return 0
	}
	return writeCString(a1, int32(a2), addr)
}

func cbToWideChar(src, dst, max uintptr) uintptr {
	s := cString(src, 4096)
	if s == "" || dst == 0 || max <= 1 {
		return 0
	}
	b := []byte(s)
	n, _, _ := procMultiByteToWideChar.Call(cpUTF8, 0,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), dst, uintptr(max-1))
	if n == 0 {
		return 0
	}
	*(*uint16)(unsafe.Pointer(dst + n*2)) = 0
	return 1
}

func cbFormatInt(a1, a2 uintptr) uintptr {
	f := fmtPtr(a1)
	if f == nil {
		return 0
	}
	formatAppend(f, []byte(strconv.Itoa(int(int32(a2)))))
	return 0
}

func cbDataPtr(a1, a2 uintptr) uintptr {
	return DataPtr(unsafe.Pointer(a1), int32(a2))
}

func cbGetSpawnTo(a1, a2, a3 uintptr) uintptr {
	return resolveSpawnTo(a1, a2, a3)
}

func cbSpawnTemporaryProcess(a1, a2, a3, a4 uintptr) uintptr {
	return spawnTemporaryProcess(a1, a2, a3, a4)
}

func cbInjectProcess(a1, a2, a3, a4, a5, a6, a7 uintptr) uintptr {
	return injectProcess(a1, a2, a3, a4, a5, a6, a7)
}

func cbInjectTemporaryProcess(a1, a2, a3, a4, a5, a6 uintptr) uintptr {
	return injectTemporaryProcess(a1, a2, a3, a4, a5, a6)
}

func cbCleanupProcess(a1 uintptr) uintptr {
	return cleanupProcess(a1)
}

func cbUseToken(a1 uintptr) uintptr     { return useToken(a1) }
func cbRevertToken() uintptr            { return revertToken() }
func cbIsAdmin() uintptr                { return isAdmin() }
func cbGetCustomUserData() uintptr      { return 0 }
func cbAddValue(a1, a2 uintptr) uintptr { return addValue(a1, a2) }
func cbGetValue(a1 uintptr) uintptr     { return getValue(a1) }
func cbRemoveValue(a1 uintptr) uintptr  { return removeValue(a1) }

func buildBeaconAPI() {
	beaconAPI = map[string]uintptr{
		"BeaconDataParse":              syscall.NewCallback(cbDataParse),
		"BeaconDataInt":                syscall.NewCallback(cbDataInt),
		"BeaconDataShort":              syscall.NewCallback(cbDataShort),
		"BeaconDataLength":             syscall.NewCallback(cbDataLength),
		"BeaconDataExtract":            syscall.NewCallback(cbDataExtract),
		"BeaconFormatAlloc":            syscall.NewCallback(cbFormatAlloc),
		"BeaconFormatReset":            syscall.NewCallback(cbFormatReset),
		"BeaconFormatFree":             syscall.NewCallback(cbFormatFree),
		"BeaconFormatAppend":           syscall.NewCallback(cbFormatAppend),
		"BeaconFormatPrintf":           syscall.NewCallback(cbFormatPrintf),
		"BeaconFormatToString":         syscall.NewCallback(cbFormatToString),
		"BeaconOutput":                 syscall.NewCallback(cbOutput),
		"BeaconPrintf":                 syscall.NewCallback(cbPrintf),
		"BeaconUseToken":               syscall.NewCallback(cbUseToken),
		"BeaconRevertToken":            syscall.NewCallback(cbRevertToken),
		"BeaconIsAdmin":                syscall.NewCallback(cbIsAdmin),
		"BeaconGetSpawnTo":             syscall.NewCallback(cbGetSpawnTo),
		"BeaconSpawnTemporaryProcess":  syscall.NewCallback(cbSpawnTemporaryProcess),
		"BeaconInjectProcess":          syscall.NewCallback(cbInjectProcess),
		"BeaconInjectTemporaryProcess": syscall.NewCallback(cbInjectTemporaryProcess),
		"BeaconCleanupProcess":         syscall.NewCallback(cbCleanupProcess),
		"BeaconAddValue":               syscall.NewCallback(cbAddValue),
		"BeaconGetValue":               syscall.NewCallback(cbGetValue),
		"BeaconRemoveValue":            syscall.NewCallback(cbRemoveValue),
		"BeaconRegisterCallback":       syscall.NewCallback(cbRegisterCallback),
		"BeaconUnregisterCallback":     syscall.NewCallback(cbUnregisterCallback),
		"BeaconGetCustomUserData":      syscall.NewCallback(cbGetCustomUserData),
		"BeaconGetUserName":            syscall.NewCallback(cbGetUserName),
		"BeaconGetComputerName":        syscall.NewCallback(cbGetComputerName),
		"BeaconGetProcessId":           syscall.NewCallback(cbGetProcessId),
		"BeaconGetSessionId":           syscall.NewCallback(cbGetSessionId),
		"BeaconGetNamedPipeName":       syscall.NewCallback(cbGetNamedPipeName),
		"toWideChar":                   syscall.NewCallback(cbToWideChar),
		"BeaconFormatInt":              syscall.NewCallback(cbFormatInt),
		"BeaconDataPtr":                syscall.NewCallback(cbDataPtr),
	}
	beaconAPI["BeaconIsAdmin64"] = beaconAPI["BeaconIsAdmin"]
	securityCheck = syscall.NewCallback(cbSecurityCheckCookie)
	beaconAPI["__security_check_cookie"] = securityCheck
}
