package workersdk

import "flag"

// FlagPassed 报告命令行是否显式设置了名为 name 的标志。
// 必须在 flag.Parse 之后调用；用于区分“未传该参数”与“显式传了空值”。
func FlagPassed(name string) bool {
	passed := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			passed = true
		}
	})
	return passed
}
