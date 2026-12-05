package node

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"xuantong/sdk/workersdk"
)

// CLI 是 SDK 节点的命令行引导。
//
// 平台安装包契约（xt-package/1）要求节点二进制至少支持：
//
//	-c / --config  指定配置文件
//	--init         只生成/补齐配置与 key.txt 后退出，不监听、不建库
//	--set k=v      覆盖配置字段（可重复，写回配置文件）
//	--regen-key    轮换接入密钥后退出
//
// 五类 SDK 包各自把 RunCLI 暴露给使用者；本类型负责把参数解析、init 与
// 正常启动串起来，避免每个第三方实现各写一套、各踩一遍坑。
//
// 未传 --init 时，--set 会被拒绝：运行期覆盖不落盘会让下一次重启回到旧值，
// 这类“看起来生效、实际没生效”的行为比直接报错更难排查。
type CLI struct {
	// Kind 是节点类别（listener/pty/file/nc/proxy），用于错误信息与 flagset 名。
	Kind string

	// ConfigPath 是配置文件缺省路径（如 ./listener_sdk.json）。
	ConfigPath string

	// Init 生成/补齐配置与 key.txt，不监听。sets 来自 --set。
	Init func(configPath string, sets []string) error

	// RegenKey 轮换接入密钥并写回 key.txt。
	RegenKey func(configPath string) (string, error)
}

// Run 解析 os.Args[1:]，然后执行 init、regen-key 或正常启动。
func (c CLI) Run(ctx context.Context, run func(configPath string) error) error {
	return c.RunArgs(ctx, os.Args[1:], run)
}

// RunArgs 与 Run 相同，但由调用方提供参数，便于测试与嵌入。
func (c CLI) RunArgs(ctx context.Context, args []string, run func(configPath string) error) error {
	if c.Kind == "" {
		return errors.New("CLI.Kind 不能为空")
	}
	if run == nil {
		return errors.New("CLI 缺少启动函数")
	}

	fs := flag.NewFlagSet(c.Kind+"worker", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	configPath := c.ConfigPath
	if configPath == "" {
		configPath = workersdk.DefaultConfigPath
	}
	// 同时注册 -c 与 --config：Go 的 flag 包对单横线和双横线一视同仁，
	// 因此 -c / --c / -config / --config 四种写法都落在这里。
	fs.StringVar(&configPath, "c", configPath, "配置文件路径")
	fs.StringVar(&configPath, "config", configPath, "配置文件路径（-c 的别名）")

	var sets workersdk.SetList
	fs.Var(&sets, "set", "覆盖配置字段，格式 <JSON路径>=<值>，可重复")
	initOnly := fs.Bool("init", false, "只生成/补齐配置与 key.txt 后退出")
	regen := fs.Bool("regen-key", false, "轮换接入密钥后退出")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("未知参数：%v", fs.Args())
	}
	switch {
	case *initOnly && *regen:
		return errors.New("--init 与 --regen-key 不能同时使用")
	case *regen:
		if c.RegenKey == nil {
			return errors.New("该节点不支持 --regen-key")
		}
		key, err := c.RegenKey(configPath)
		if err != nil {
			return err
		}
		// 密钥只在终端输出一次：运维需要它去 master 重新添加节点，
		// 但它不应进入安装日志（install.sh 会把 stdout/stderr 重定向到日志）。
		fmt.Fprintf(os.Stderr, "接入密钥已轮换（%s）：%s\n", workersdk.KeyPath(configPath), key)
		return nil
	case *initOnly:
		if c.Init == nil {
			return errors.New("该节点不支持 --init")
		}
		if err := c.Init(configPath, []string(sets)); err != nil {
			return err
		}
		// 不打印密钥本体：安装脚本从 key.txt 读取，日志里只留路径。
		fmt.Fprintf(os.Stderr, "配置已就绪：%s\n", configPath)
		fmt.Fprintf(os.Stderr, "接入密钥文件：%s\n", workersdk.KeyPath(configPath))
		return nil
	case len(sets) > 0:
		return errors.New("--set 只能与 --init 一起使用：运行期覆盖请直接修改配置文件")
	default:
		return run(configPath)
	}
}
