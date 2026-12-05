package model

import (
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 主机信息
type HostInfo struct {
	Id             string `json:"id" gorm:"primary_key" gorm:"index"`
	Hostname       string `json:"hostname"`
	Username       string `json:"username"`
	OsVersion      string `json:"os_version"`
	OsType         string `json:"os_type"`
	Cpu            string `json:"cpu"`
	LocalIp        string `json:"local_ip"`
	RemoteIp       string `json:"remote_ip"`
	CodeType       string `json:"code_type"`
	SleepTime      string `json:"sleep_time"`
	AliveTime      int64  `json:"alive_time"`
	Remark         string `json:"remark"`
	CurrentProcess string `json:"current_process"`
	Caps           string `json:"caps"` // 后门任务能力（逗号分隔，如 proc_inject_v1）
	// BeaconId 是后门上报的稳定标识，仅用于校验请求头与载荷一致，不入库。
	BeaconId string `json:"beacon_id" gorm:"-"`
	// SessionKey 是控制面 v2 的会话密钥（hex），仅 persist_session=true 时写入；
	// 不对外 JSON 暴露，用于 worker 重启后恢复会话。
	SessionKey string `json:"-" gorm:"index"`
	// JitterPercent 是后门上报的 jitter 百分比，用于在线状态余量计算。
	JitterPercent int `json:"jitter_percent"`
	// LateralJSON 是内网主机的链路元数据（JSON 文本）；直连主机为空。
	// 由监听器节点按链路台账写入，MUST NOT 由后门自报。
	LateralJSON string `json:"lateral_json" gorm:"type:text"`
}

func (hostinfo HostInfo) TableName() string {
	return "c2_hostinfo"
}

// OnlineGrace 返回该主机的在线余量（秒）：sleep + sleep×jitter/100 + 60。
//
// 这是"最近心跳多久算在线"的唯一口径：主机列表的在线判定、在线主机统计与
// 台账容量治理的离线判定都用它，避免几处各算一套。
func (h HostInfo) OnlineGrace() int64 {
	sleep, err := strconv.Atoi(strings.TrimSpace(h.SleepTime))
	if err != nil || sleep < 1 {
		sleep = 60
	}
	jitter := h.JitterPercent
	if jitter < 0 {
		jitter = 0
	}
	return int64(sleep + sleep*jitter/100 + 60)
}

// PruneOfflineHosts 清理最久未上线的离线主机行，返回被删除的行数。
//
// excludeOnline 为 true 时跳过仍在线的主机（在线判定用 OnlineGrace）。
// limit 是本次最多删除的行数；查询时多看几倍候选，避免前排全是在线主机时
// 什么都删不掉。
func PruneOfflineHosts(db *gorm.DB, excludeOnline bool, limit int) (int64, error) {
	if db == nil || limit <= 0 {
		return 0, nil
	}
	var hosts []HostInfo
	if err := db.Select("id", "sleep_time", "jitter_percent", "alive_time").
		Order("alive_time ASC").Limit(limit * 4).Find(&hosts).Error; err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	ids := make([]string, 0, limit)
	for _, h := range hosts {
		if len(ids) >= limit {
			break
		}
		if excludeOnline && now-h.AliveTime <= h.OnlineGrace() {
			continue // 在线主机不清理
		}
		ids = append(ids, h.Id)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res := db.Where("id IN ?", ids).Delete(&HostInfo{})
	return res.RowsAffected, res.Error
}

// 包含进程的主机信息
type HostInfoProc struct {
	Id          string `json:"id" gorm:"index"`
	Hostname    string `json:"hostname"`
	Username    string `json:"username"`
	OsVersion   string `json:"os_version"`
	OsType      string `json:"os_type"`
	Cpu         string `json:"cpu"`
	LocalIp     string `json:"local_ip"`
	RemoteIp    string `json:"remote_ip"`
	CodeType    string `json:"code_type"`
	SleepTime   string `json:"sleep_time"`
	AliveTime   int64  `json:"alive_time"`
	Remark      string `json:"remark"`
	Process     string `json:"process"`                       // 旧格式进程缓存（"pid,name "），供旧 master/前端
	ProcessJSON string `json:"process_json" gorm:"type:text"` // 0xA2 v2 快照原文（旧后门/旧 worker 为空）
	ProcessAt   int64  `json:"process_at"`                    // worker 收到进程回报的 Unix 毫秒
}

func (hostinfoproc HostInfoProc) TableName() string {
	return "c2_hostinfo"
}

// 文件管理
type HostFileManager struct {
	Id      string `json:"id" gorm:"index;column:id"`
	Path    string `json:"path" gorm:"index"`
	Content string `json:"content"`
	None    string `json:"none" gorm:"primary_key"`
}

func (hostfilemanager HostFileManager) TableName() string {
	return "c2_hostfile"
}

type SyncFile struct {
	Id           string `json:"id" gorm:"primary_key" gorm:"index"`
	Filename     string `json:"filename"`
	Path         string `json:"path"`
	Size         string `json:"size"`
	SyncFileTime int64  `json:"sync_file_time"`
}

func (syncfile SyncFile) TableName() string {
	return "file_sync"
}

// 插件
type Plugin struct {
	Id         string `json:"id" gorm:"primary_key" gorm:"index"`
	Pluginname string `json:"pluginname"`
	Filename   string `json:"filename"`
	Filetype   string `json:"filetype"`
	// Category 是插件分类的规范 ID（privilege_escalation / ... / other）。
	// 存量记录与旧节点可能为空，消费方按 other 兜底。
	Category string `json:"category"`
	Executor string `json:"executor"`
	Version  string `json:"version"`
	Author   string `json:"author"`
	Descript string `json:"descript"`
	// Arch 是插件包 config.json 声明的架构（x64 / amd64 / arm64 …），未声明为空。
	// master 用它与目标主机架构做前置比对；存量记录为空时由后端按插件字节校验。
	Arch       string `json:"arch"`
	Manifest   string `json:"manifest" gorm:"type:text"` // BOF 插件清单（arch/entry/args），非 BOF 为空
	PluginTime int64  `json:"plugin_time"`
}

func (plugin Plugin) TableName() string {
	return "plugin"
}

// 木马生成
type CreateTrojan struct {
	Id         string `json:"id" gorm:"primary_key" gorm:"index"`
	Filename   string `json:"filename"`
	Size       string `json:"size"`
	User       string `json:"user"`
	Type       string `json:"type"`
	TrojanTime int64  `json:"trojan_time"`
	// PayloadSalt 是这份产物的载荷标识（hex 32 字符）：监听器用它确认上线的
	// 客户端就是自己发出去的那份载荷。空表示该产物不做控制面 v2 握手
	// （例如 stager）或登记时尚未引入载荷证明。
	PayloadSalt string `json:"payload_salt"`
}

func (createtrojan CreateTrojan) TableName() string {
	return "trojan"
}

// 存储文件：操作员上传到 file 分区的任意文件（持久存放，取件不删源）。
// 主键即对象 key，与回传文件不同——回传文件的主键与对象 key 是两个独立标识。
type FileStore struct {
	Id         string `json:"id" gorm:"primary_key" gorm:"index"`
	Filename   string `json:"filename"`
	Size       string `json:"size"`
	Username   string `json:"username"`
	UploadTime int64  `json:"upload_time"`
}

func (filestore FileStore) TableName() string {
	return "file_store"
}
