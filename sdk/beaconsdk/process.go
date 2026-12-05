package beaconsdk

// ProcListV2 是 0xA2 进程列表的 v2 JSON 快照（caps 含 proc_list_v2 时经控制面
// 的进程回报通道上报；未声明该能力的旧格式为 "pid,name " 串）。
//
// 上限口径与内置后门一致：条目封顶 ProcMaxEntries，序列化后封顶 ProcMaxBytes，
// 超限置 Truncated 并裁剪条目（宁可少报也不能超限）。
type ProcListV2 struct {
	Version     int         `json:"version"`
	GeneratedAt int64       `json:"generated_at"`
	Total       int         `json:"total"`
	Truncated   bool        `json:"truncated,omitempty"`
	Error       string      `json:"error,omitempty"`
	Entries     []ProcEntry `json:"entries"`
}

// ProcEntry 是单条进程记录。
type ProcEntry struct {
	Pid     int32  `json:"pid"`
	Ppid    int32  `json:"ppid"`
	Name    string `json:"name"`
	User    string `json:"user"`
	Arch    string `json:"arch"`
	Session int32  `json:"session"`
	Path    string `json:"path"`
}

// 进程快照常量（与内置后门一致）。
const (
	// ProcSnapshotVersion 是 v2 快照的版本号。
	ProcSnapshotVersion = 2
	// ProcMaxEntries 是快照条目上限。
	ProcMaxEntries = 2048
	// ProcMaxBytes 是序列化后的字节上限。
	ProcMaxBytes = 512 * 1024
)
