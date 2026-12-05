package beaconsdk

// Result 是任务结果的信封。time 是下发任务的原样令牌（监听器生成、beacon
// 回带），监听器按 (host_id, token) 精确回写——**不要**退回按秒级时间戳匹配，
// 同秒多任务会互相串写。
//
// sleep 是 additive 附加字段：上报时的当前基础 sleep 秒数，供监听器刷新在线
// 判定余量（尤其 0x002 把 sleep 调大后，避免主机被误判离线）；无关时填 0。
type Result struct {
	ID     string `json:"id"`
	Time   int64  `json:"time"`
	Result string `json:"result"`
	Sleep  int    `json:"sleep,omitempty"`
}

// LostResultNotice 是结果待发队列溢出时、为被丢弃结果补发的丢失回执正文。
// 回执携带原任务令牌，按 (host_id, token) 回写到同一条任务记录——任务记录
// 要么有真实结果，要么有失败 / 丢失标记，MUST NOT 永远空着。
//
// 文案与内置后门逐字一致（由主仓 builder 的 parity 测试守护）。
const LostResultNotice = "结果丢失：本地结果队列已满，该任务的结果未能上报"

// 结果待发队列的护栏口径（规范要求，数值与内置后门一致）：
const (
	// MaxPendingResults 是待发结果队列上限：溢出时丢最老的一条并补丢失回执。
	MaxPendingResults = 64
	// MaxLostResults 是丢失回执队列自身的上限：满了同样丢最老的一条。
	MaxLostResults = 64
)
