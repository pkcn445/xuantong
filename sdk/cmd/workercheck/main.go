// Command workercheck 对任意玄同 worker 节点做固定 RPC 合规检查。
//
// 它不要求节点使用 SDK 实现：只按 proto 方法表拨号探测，区分
// "可选方法未实现（允许降级）"与"必需方法缺失/身份错误/鉴权失效"。
//
// 用法（在 sdk/ 目录）：
//
//	go run ./cmd/workercheck -addr 127.0.0.1:7970 -key 0123456789abcdef -kind listener
//
// 退出码：0=合规，1=不合规，2=用法错误/无法连接。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"xuantong/sdk/conformance"
)

func main() {
	var (
		addr          = flag.String("addr", "", "节点 gRPC 地址（host:port）")
		key           = flag.String("key", "", "节点 16 位接入密钥（key.txt）")
		kind          = flag.String("kind", "", "节点类别：listener / pty / file / nc / proxy")
		timeout       = flag.Duration("timeout", 5*time.Second, "单次方法探测超时")
		asJSON        = flag.Bool("json", false, "输出 JSON 报告")
		skipAuthProbe = flag.Bool("skip-auth-probe", false, "跳过错误密钥探测")
	)
	flag.Parse()

	if strings.TrimSpace(*addr) == "" || strings.TrimSpace(*key) == "" || strings.TrimSpace(*kind) == "" {
		fmt.Fprintln(os.Stderr, "用法：workercheck -addr <host:port> -key <16位密钥> -kind <listener|pty|file|nc|proxy>")
		os.Exit(2)
	}
	if _, ok := conformance.LookupKind(strings.TrimSpace(*kind)); !ok {
		fmt.Fprintf(os.Stderr, "未知节点类别 %q\n", *kind)
		os.Exit(2)
	}

	ctx := context.Background()
	report, err := conformance.CheckNode(ctx, strings.TrimSpace(*addr), strings.TrimSpace(*key), strings.TrimSpace(*kind), conformance.Options{
		SkipAuthProbe: *skipAuthProbe,
		ProbeTimeout:  *timeout,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "检查失败：", err)
		os.Exit(2)
	}

	if *asJSON {
		data, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(data))
	} else {
		printReport(report)
	}

	switch {
	case report.OK:
		os.Exit(0)
	case !report.Reachable:
		os.Exit(2)
	default:
		os.Exit(1)
	}
}

// printReport 打印人类可读的检查报告。
func printReport(r *conformance.Report) {
	fmt.Printf("workercheck %s\n", r.ContractVersion)
	fmt.Printf("target  %s  kind=%s\n", r.Addr, r.Kind)
	if r.Spec != "" {
		fmt.Printf("node    %s  spec=%s  version=%s\n", r.Name, r.Spec, r.Version)
	}
	if r.Error != "" {
		fmt.Printf("error   %s\n", r.Error)
	}
	fmt.Println()

	width := 0
	for _, item := range r.Items {
		if len(item.Method) > width {
			width = len(item.Method)
		}
	}
	for _, item := range r.Items {
		optional := ""
		if item.Optional {
			optional = " (optional)"
		}
		fmt.Printf("[%-8s] %-*s%s  %s\n", item.State, width, item.Method, optional, item.Detail)
	}

	fmt.Println()
	switch {
	case r.OK:
		fmt.Printf("结论：合规（%s）\n", r.Level)
	case !r.Reachable:
		fmt.Println("结论：无法连接或鉴权未通过，无法判定")
	default:
		fmt.Println("结论：不合规")
	}
}
