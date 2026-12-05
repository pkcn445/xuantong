package beaconsdk

// HostInfo 是上线时上报的主机信息模型。JSON 字段与内置后门的 Hostinfo 一致、
// 语义与 HostInfoMsg 对齐：监听器把它翻译成自家控制面的上线报文，再经
// ListHosts / GetHostInfo 透传 master。
//
// 其中 Id / BeaconId / Caps / SleepTime / JitterPercent / Current_Process 是
// 平台消费的关键字段：
//
//   - Id 与 BeaconId：稳定主机标识（beacon_id）。派生方式由监听器定义（内置
//     HTTP 实现为 beacon_salt + 主机指纹）；同一主机的标识 MUST 跨重启稳定，
//     否则每次上线都会被当成新主机。
//   - Caps：逗号分隔的能力标识（用 Caps() 拼装），master 的门控依据。
//   - SleepTime / JitterPercent：当前心跳与抖动，监听器据此推导在线判定窗口。
//   - Current_Process：后门自身 PID（十进制字符串），进程浏览器的高亮与自保护
//     依据。
type HostInfo struct {
	Id              string `json:"id"`
	Hostname        string `json:"hostname"`
	Username        string `json:"username"`
	OsVersion       string `json:"os_version"`
	OsType          string `json:"os_type"`
	Cpu             string `json:"cpu"`
	LocalIp         string `json:"local_ip"`
	RemoteIp        string `json:"remote_ip"`
	CodeType        string `json:"code_type"`
	SleepTime       string `json:"sleep_time"`
	AliveTime       int64  `json:"alive_time"`
	Remark          string `json:"remark"`
	Current_Process string `json:"current_process"`
	Caps            string `json:"caps"`
	BeaconId        string `json:"beacon_id"`
	JitterPercent   int    `json:"jitter_percent"`
}
