package workersdk

import (
	"log"
	"os"
)

// HideAccessKeyEnv 是关闭「启动时打印接入密钥」的环境变量名。
//
// 接入密钥是每个节点的全部控制权凭据：拿到它就能以本节点的身份调用
// 它的 gRPC 管理面（改配置、下发任务、读库）。worker 启动时把密钥打印到
// stdout 是既定的运维流程（操作员据此在 master 前端添加节点），但 stdout
// 在容器里会进 docker logs、在裸机上会进 journald / systemd 日志——
// 这些日志常被集中收集转发，凭据就此离开本机。
//
// 因此提供这个开关：日志会离开本机的部署关掉它，密钥改从 key.txt 取。
const HideAccessKeyEnv = "XT_HIDE_ACCESS_KEY"

// AccessKeyPrintPolicy 决定启动时如何处置接入密钥。
type AccessKeyPrintPolicy struct {
	// Hide 为 true 时不打印密钥本体，只提示密钥文件路径。
	Hide bool
}

// ResolveAccessKeyPrintPolicy 依据环境变量解析密钥打印策略。
//
// 环境变量取值：
//   - 未设置或空：打印密钥（默认，兼容既有运维流程）。
//   - "1" / "true" / "yes" / "on"（大小写不敏感）：不打印密钥本体。
//
// 判定刻意保守：只有明确的真值才隐藏。写错一个值最坏结果是密钥仍被打印
// （与今天一致），不会让操作员在终端前找不到密钥。
func ResolveAccessKeyPrintPolicy() AccessKeyPrintPolicy {
	switch os.Getenv(HideAccessKeyEnv) {
	case "1", "true", "TRUE", "True", "yes", "YES", "Yes", "on", "ON", "On":
		return AccessKeyPrintPolicy{Hide: true}
	default:
		return AccessKeyPrintPolicy{Hide: false}
	}
}

// PrintAccessKey 按策略输出接入密钥。
//
// keyPath 是 key.txt 的路径——隐藏密钥本体时必须告诉操作员去哪里取，
// 否则「终端不再输出密钥」就成了「密钥无处可寻」。
//
// 默认打印密钥：操作员据此在 master 前端添加节点，是既有流程。设置
// XT_HIDE_ACCESS_KEY 后改为只提示路径。
func PrintAccessKey(policy AccessKeyPrintPolicy, accessKey, keyPath string) {
	if policy.Hide {
		log.Printf("16 位接入密钥已隐藏（%s）；请从 %s 读取", HideAccessKeyEnv, keyPath)
		return
	}
	log.Printf("16 位接入密钥：%s", accessKey)
	log.Printf("（密钥也在 %s；日志会离开本机时设置 %s=1 可只提示路径）", keyPath, HideAccessKeyEnv)
}

// PrintAccessKeyFor 按策略输出接入密钥，并自行推导 key.txt 路径。
//
// configPath 是节点的本地配置文件路径——key.txt 与它同目录。
func PrintAccessKeyFor(configPath, accessKey string) {
	PrintAccessKey(ResolveAccessKeyPrintPolicy(), accessKey, KeyPath(configPath))
}
