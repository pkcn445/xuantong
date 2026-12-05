package pluginsdk

// Beacon API 的输出回调类型。取值与后门加载器实际识别的输出一致。
const (
	// CallbackOutput 是普通输出。
	CallbackOutput = 0x00
	// CallbackError 是错误输出，任务结果里带错误前缀。
	CallbackError = 0x0d
	// CallbackOutputOEM 是 OEM 编码输出，加载器按 GBK 回退解码。
	CallbackOutputOEM = 0x1e
	// CallbackOutputUTF8 是 UTF-8 输出。
	CallbackOutputUTF8 = 0x20
	// CallbackScreenshot 是截图输出（PNG/JPEG 二进制），聚合为带标记的
	// base64 块进任务结果，受 512 KiB 输出上限约束。取值与 Cobalt Strike
	// 内部回调类型一致。
	CallbackScreenshot = 0x03
	// CallbackKeystrokes 是键击输出（文本），与 CallbackOutput 同语义呈现。
	CallbackKeystrokes = 0x04
)

// BeaconAPIFunctions 是后门加载器向 BOF 提供的 Beacon API 名单。
//
// 这份名单与 include/xuantong_beacon.h 里声明的函数一一对应：头文件声明的
// 必须在名单里，名单里的也必须在头文件里（主仓的一致性测试逐项比对）。
// 名单本身由加载器的 API 表决定，加载器增减 API 时必须同步这里与头文件。
var BeaconAPIFunctions = []string{
	// 数据解析
	"BeaconDataParse",
	"BeaconDataInt",
	"BeaconDataShort",
	"BeaconDataLength",
	"BeaconDataExtract",
	// 格式化
	"BeaconFormatAlloc",
	"BeaconFormatReset",
	"BeaconFormatFree",
	"BeaconFormatAppend",
	"BeaconFormatPrintf",
	"BeaconFormatToString",
	// 输出
	"BeaconOutput",
	"BeaconPrintf",
	// 令牌
	"BeaconUseToken",
	"BeaconRevertToken",
	"BeaconIsAdmin",
	"BeaconIsAdmin64",
	// 进程
	"BeaconGetSpawnTo",
	"BeaconSpawnTemporaryProcess",
	// 注入
	"BeaconInjectProcess",
	"BeaconInjectTemporaryProcess",
	"BeaconCleanupProcess",
	// 值表
	"BeaconAddValue",
	"BeaconGetValue",
	"BeaconRemoveValue",
	// 回调
	"BeaconRegisterCallback",
	"BeaconUnregisterCallback",
	// 其它
	"BeaconGetCustomUserData",
	// 主机信息
	"BeaconGetUserName",
	"BeaconGetComputerName",
	"BeaconGetProcessId",
	"BeaconGetSessionId",
	"BeaconGetNamedPipeName",
	// 工具
	"toWideChar",
	"BeaconFormatInt",
	"BeaconDataPtr",
}

// BeaconAPIFunctionSet 返回 Beacon API 名单的集合形式，便于比对。
func BeaconAPIFunctionSet() map[string]bool {
	set := make(map[string]bool, len(BeaconAPIFunctions))
	for _, name := range BeaconAPIFunctions {
		set[name] = true
	}
	return set
}
