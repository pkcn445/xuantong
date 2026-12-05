//go:build linux

// hostinfo —— 玄同 ELF 插件加载测试样例（Linux）
//
// 功能：打印主机名、内核版本、架构与当前用户，用来验证 ELF 插件的
//
//	「内存加载 → 子进程执行 → 回收标准输出」链路是否打通。
//
// 参数：操作员下发时填写的字符串会作为单个 argv 传入（这里只做回显）。
package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
)

func main() {
	fmt.Printf("hostinfo: arch=%s/%s\n", runtime.GOOS, runtime.GOARCH)
	if host, err := os.Hostname(); err == nil {
		fmt.Printf("hostinfo: hostname=%s\n", host)
	}
	if uts, err := uname(); err == nil {
		fmt.Printf("hostinfo: kernel=%s %s\n", uts.sysname, uts.release)
	}
	fmt.Printf("hostinfo: uid=%d gid=%d\n", os.Getuid(), os.Getgid())
	if len(os.Args) > 1 && os.Args[1] != "" {
		fmt.Printf("hostinfo: arg=%s\n", os.Args[1])
	}
}

type utsname struct {
	sysname    string
	release    string
	version    string
	machine    string
	nodename   string
	domainname string
}

// uname 读内核版本信息。字段在 Linux 上是定长整型数组，逐字节转换。
func uname() (utsname, error) {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return utsname{}, err
	}
	return utsname{
		sysname:    charsToString(u.Sysname[:]),
		release:    charsToString(u.Release[:]),
		version:    charsToString(u.Version[:]),
		machine:    charsToString(u.Machine[:]),
		nodename:   charsToString(u.Nodename[:]),
		domainname: charsToString(u.Domainname[:]),
	}, nil
}

func charsToString(chars []int8) string {
	out := make([]byte, 0, len(chars))
	for _, c := range chars {
		if c == 0 {
			break
		}
		out = append(out, byte(c))
	}
	return string(out)
}
