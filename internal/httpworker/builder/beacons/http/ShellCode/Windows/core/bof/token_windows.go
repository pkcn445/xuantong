//go:build windows

package bof

import (
	"syscall"
	"unsafe"
)

const (
	tokenQuery             = 0x0008
	tokenDuplicate         = 0x0002
	tokenElevation         = 20
	tokenTypeInfo          = 8
	tokenTypeImpersonation = 2
	securityImpersonation  = 2
)

var (
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")

	procImpersonateLoggedOnUser = modAdvapi32.NewProc("ImpersonateLoggedOnUser")
	procRevertToSelf            = modAdvapi32.NewProc("RevertToSelf")
	procOpenThreadToken         = modAdvapi32.NewProc("OpenThreadToken")
	procOpenProcessToken        = modAdvapi32.NewProc("OpenProcessToken")
	procGetTokenInformation     = modAdvapi32.NewProc("GetTokenInformation")
	procDuplicateTokenEx        = modAdvapi32.NewProc("DuplicateTokenEx")
)

// useToken implements BeaconUseToken. Cobalt Strike callers commonly pass a
// primary token from OpenProcessToken, while ImpersonateLoggedOnUser only
// accepts an impersonation token. Query the token type first: an
// impersonation token is used directly (preserving its level), a primary
// token is duplicated to SecurityImpersonation. If the handle cannot be
// queried or duplicated (for example only TOKEN_IMPERSONATE was granted),
// fall back to the old direct call so impersonation tokens without
// TOKEN_QUERY keep working.
func useToken(h uintptr) uintptr {
	if h == 0 {
		return 0
	}
	var tokenType, returned uint32
	if r, _, _ := procGetTokenInformation.Call(h, tokenTypeInfo,
		uintptr(unsafe.Pointer(&tokenType)), 4,
		uintptr(unsafe.Pointer(&returned))); r != 0 && tokenType == tokenTypeImpersonation {
		if r, _, _ = procImpersonateLoggedOnUser.Call(h); r != 0 {
			return 1
		}
		return 0
	}

	var dup uintptr
	if r, _, _ := procDuplicateTokenEx.Call(h, tokenQuery|tokenDuplicate, 0,
		securityImpersonation, tokenTypeImpersonation,
		uintptr(unsafe.Pointer(&dup))); r != 0 && dup != 0 {
		defer procCloseHandle.Call(dup)
		if r, _, _ = procImpersonateLoggedOnUser.Call(dup); r != 0 {
			return 1
		}
		return 0
	}

	if r, _, _ := procImpersonateLoggedOnUser.Call(h); r != 0 {
		return 1
	}
	return 0
}

func revertToken() uintptr {
	if r, _, _ := procRevertToSelf.Call(); r != 0 {
		return 1
	}
	return 0
}

func isAdmin() uintptr {
	thread, _, _ := procGetCurrentThread.Call()
	process, _, _ := procGetCurrentProcess.Call()
	var tok uintptr
	r, _, _ := procOpenThreadToken.Call(thread, tokenQuery, 1, uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		r, _, _ = procOpenProcessToken.Call(process, tokenQuery, uintptr(unsafe.Pointer(&tok)))
	}
	if r == 0 {
		return 0
	}
	defer procCloseHandle.Call(tok)
	var elev uint32
	var ret uint32
	r, _, _ = procGetTokenInformation.Call(tok, tokenElevation,
		uintptr(unsafe.Pointer(&elev)), 4, uintptr(unsafe.Pointer(&ret)))
	if r == 0 || elev == 0 {
		return 0
	}
	return 1
}
