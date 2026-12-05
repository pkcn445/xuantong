// 插件声明的架构别名归一化。
//
// 插件包的 config.json 各自写法不同（x64 / x86_64 / amd64，aarch64 / arm64），
// 而文件节点校验 ELF 头、master 比对主机上报的 GOARCH 时必须用同一张映射表——
// 否则同一个插件会在两处得出不同结论。
package pluginsdk

import "strings"

const (
	// AMD64 是 x86-64 的归一化口径，与后门上报的 GOARCH 一致。
	AMD64 = "amd64"
	// ARM64 是 AArch64 的归一化口径，与后门上报的 GOARCH 一致。
	ARM64 = "arm64"
)

// NormalizeArch 把架构声明归一化到 GOARCH 口径。
// 未声明或无法识别的写法返回空串——调用方据此判定「无从判断」而不是「不匹配」。
func NormalizeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "amd64", "x64", "x86_64":
		return AMD64
	case "arm64", "aarch64":
		return ARM64
	}
	return ""
}
