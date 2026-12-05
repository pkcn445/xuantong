package model

import "xuantong/sdk/util"

// PayloadArtifact 是 master 侧的 shellcode 产物台账。
//
// 记录「哪个监听器、在哪个文件节点、生成了哪份产物」，供进程注入按主机所属
// 监听器解析最新 windows 载荷；sha256 与对象内容绑定，固定 key 被覆盖时由
// 后门校验后 fail-closed。
type PayloadArtifact struct {
	Id             string `gorm:"primaryKey" json:"id"`
	ListenerName   string `gorm:"index" json:"listener_name"`
	FileworkerName string `json:"fileworker_name"`
	Kind           string `json:"kind"`       // windows / stager / linux
	ObjectKey      string `json:"object_key"` // 文件节点 shellcode 分区的对象 key
	Filename       string `json:"filename"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	// PayloadSalt 是这份产物的载荷标识（hex 32 字符）：监听器用它确认上线的
	// 客户端就是自己发出去的那份产物。stager 不做控制面 v2 握手，恒为空。
	PayloadSalt string `json:"payload_salt"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   int64  `json:"created_at"` // Unix 秒
}

// TableName 指定表名（与其它模型一致显式声明）。
func (PayloadArtifact) TableName() string {
	return "payload_artifact"
}

// NewPayloadArtifact 构造一条产物台账记录。
func NewPayloadArtifact(listener, fileworker, kind, objectKey, filename string, size int64, sha256, createdBy string, createdAt int64) *PayloadArtifact {
	return &PayloadArtifact{
		Id:             util.CreateUUID(),
		ListenerName:   listener,
		FileworkerName: fileworker,
		Kind:           kind,
		ObjectKey:      objectKey,
		Filename:       filename,
		Size:           size,
		SHA256:         sha256,
		CreatedBy:      createdBy,
		CreatedAt:      createdAt,
	}
}

// LatestPayloadArtifact 返回某监听器某类产物的最新一条记录。
func LatestPayloadArtifact(listener, kind string) (*PayloadArtifact, error) {
	var item PayloadArtifact
	err := DB.Where("listener_name = ? AND kind = ?", listener, kind).
		Order("created_at desc").
		First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item, nil
}
