// Command fmtcheck 检查 SDK 内所有非 vendor 的 Go 源码是否已 gofmt。
//
// 与直接 `gofmt -l` 的区别：它先把 CRLF 归一化为 LF 再比较，因此 Windows
// 检出（core.autocrlf=true）不会把整棵树误报成未格式化。
//
// 用法（在 sdk/ 目录）：go run ./cmd/fmtcheck
// 退出码：0=全部已格式化，1=存在未格式化文件或语法错误。
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	write := flag.Bool("w", false, "把未格式化的文件原地写回（CRLF 归一化为 LF）")
	flag.Parse()

	var bad []string
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "获取工作目录失败：", err)
		os.Exit(1)
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == "vendor" || name == ".git" || name == "dist" || strings.HasPrefix(name, ".") {
				if path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		src, err := os.ReadFile(path)
		if err != nil {
			bad = append(bad, rel+"（读取失败："+err.Error()+"）")
			return nil
		}
		normalized := bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		formatted, err := format.Source(normalized)
		if err != nil {
			bad = append(bad, rel+"（语法错误："+err.Error()+"）")
			return nil
		}
		if !bytes.Equal(normalized, formatted) {
			bad = append(bad, rel)
			if *write {
				if err := os.WriteFile(path, formatted, 0o644); err != nil {
					fmt.Fprintln(os.Stderr, "写入失败 "+rel+"：", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "遍历源码失败：", err)
		os.Exit(1)
	}
	if *write {
		fmt.Printf("已格式化 %d 个文件\n", len(bad))
		return
	}
	if len(bad) > 0 {
		fmt.Println("以下文件未格式化：")
		for _, f := range bad {
			fmt.Println("  " + f)
		}
		os.Exit(1)
	}
	fmt.Println("gofmt 检查通过")
}
