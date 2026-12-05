// Command pluginbuild 校验并打包玄同插件包。
//
// 用法：
//
//	pluginbuild build    -src <源码目录> [-out <插件包.zip>]
//	pluginbuild packargs -src <源码目录> -args '<JSON 对象>'
//
// build 读源码目录里的 config.json，按插件类型定位并校验载荷，产出符合平台
// 约定的插件包（单一顶层目录，内含 config.json 与载荷）。
//
// packargs 按 BOF 清单打包一组参数并以十六进制输出，供 C 作者核对
// BeaconDataParse 读到的字节布局。
package main

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"xuantong/sdk/pluginsdk"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("缺少子命令")
	}
	switch args[0] {
	case "build":
		return runBuild(args[1:])
	case "packargs":
		return runPackArgs(args[1:])
	case "-h", "--help", "help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("未知子命令 %q", args[0])
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `用法：
  pluginbuild build    -src <源码目录> [-out <插件包.zip>]
  pluginbuild packargs -src <源码目录> -args '<JSON 对象>'

build    校验 config.json 与载荷后产出插件包
packargs 按 BOF 清单打包参数并以十六进制输出
`)
}

func runBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	src := fs.String("src", ".", "插件源码目录（内含 config.json 与载荷）")
	out := fs.String("out", "", "输出的插件包路径（缺省取 <源码目录名>.zip）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	archive := *out
	if archive == "" {
		archive = filepath.Base(filepath.Clean(*src)) + ".zip"
	}
	res, err := pluginsdk.Build(*src, archive)
	if err != nil {
		return err
	}
	fmt.Printf("插件包：%s\n", res.Archive)
	fmt.Printf("  顶层目录：%s\n", res.TopDir)
	fmt.Printf("  插件名：%s\n", res.Config.Pluginname)
	fmt.Printf("  文件类型：%s\n", res.Config.Kind())
	if res.Config.Category != "" {
		fmt.Printf("  插件分类：%s（%s）\n", res.Config.Category, pluginsdk.CategoryLabel(res.Config.Category))
	}
	if res.Config.Arch != "" {
		fmt.Printf("  声明架构：%s\n", res.Config.Arch)
	}
	if res.Config.Kind() == pluginsdk.KindBOF {
		fmt.Printf("  入口符号：%s\n", res.Config.Entry)
		fmt.Printf("  参数个数：%d\n", len(res.Config.Args))
	}
	fmt.Printf("  载荷：%s（%d 字节）\n", res.PayloadName, res.PayloadSize)
	fmt.Printf("  sha256：%s\n", res.SHA256)
	return nil
}

func runPackArgs(args []string) error {
	fs := flag.NewFlagSet("packargs", flag.ContinueOnError)
	src := fs.String("src", ".", "插件源码目录（内含 config.json）")
	raw := fs.String("args", "", "参数对象（JSON），按 BOF 清单打包")
	if err := fs.Parse(args); err != nil {
		return err
	}
	confRaw, err := os.ReadFile(filepath.Join(*src, pluginsdk.ConfigFileName))
	if err != nil {
		return fmt.Errorf("读取插件配置失败: %w", err)
	}
	cfg, err := pluginsdk.ParseConfig(confRaw)
	if err != nil {
		return err
	}
	if cfg.Kind() != pluginsdk.KindBOF {
		return fmt.Errorf("只有 BOF 插件带类型化参数（当前文件类型：%s）", cfg.Kind())
	}
	manifest, err := cfg.Manifest()
	if err != nil {
		return err
	}
	values := map[string]any{}
	if trimmed := strings.TrimSpace(*raw); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
			return fmt.Errorf("参数不是合法的 JSON 对象: %w", err)
		}
	}
	packed, err := pluginsdk.Pack(manifest, values)
	if err != nil {
		return err
	}
	fmt.Printf("%s\n", hex.EncodeToString(packed))
	return nil
}
