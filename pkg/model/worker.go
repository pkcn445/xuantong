package model

import (
	"time"

	"xuantong/sdk/util"
)

// Worker 是 master 台账里的一条 worker 记录（master.db）。
//
// worker 自持配置真相（worker.json + key.txt），启动时不注册；
// 本表由操作员在前端添加节点时 upsert 落库，master 重启不丢。之后 master→worker 的
// 全部业务调用按台账里的 Addr + 接入密钥按需拨号（平时不保持连接）。
//
// 接入密钥用 keys.secure_key 做 AES 加密后存储（KeyCipher），不落明文；
// MetaJSON 是 worker 通过 GetStatus 自述的公开端点信息（被控端可达地址、数据面路由等），
// 添加节点与探活时刷新，编排任务内容时从中取用。
type Worker struct {
	Id         string `gorm:"primaryKey" json:"id"`
	Kind       string `gorm:"index:idx_worker_kind_name,unique" json:"kind"` // http / pty / file / nc / proxy
	Name       string `gorm:"index:idx_worker_kind_name,unique" json:"name"` // 实例名（kind 内唯一）
	Addr       string `json:"addr"`                                          // master 拨号地址，如 1.2.3.4:7910
	KeyCipher  string `json:"-"`                                             // 接入密钥密文
	MetaJSON   string `json:"meta_json"`                                     // 公开端点信息（JSON 文本）
	DetailJSON string `json:"detail_json"`                                   // 最近一次探活的状态详情（JSON 文本，前端展示用）
	// CapabilityJSON 是节点自述的 AI 可读能力清单（xt-caps/v1）。为空表示旧 worker
	// 未上报，master 展示与 MCP 工具组装时回落到该类型的内置缺省清单。
	CapabilityJSON string `json:"capability_json"`
	Version        string `json:"version"`
	Spec           string `json:"spec"` // 规范标识：http/v1 / pty/v1 / file/v1 / nc/v1 / proxy/v1
	LastSeen       int64  `json:"last_seen"`
	LastError      string `json:"last_error"`
	Remark         string `json:"remark"`
	WorkerTime     int64  `json:"worker_time"`
}

// TableName 指定表名（与其它模型一致显式声明）。
func (Worker) TableName() string {
	return "worker"
}

// NewWorker 构造一条 worker 记录。
func NewWorker(kind, name, addr, keyCipher, metaJSON, version, spec, capabilityJSON string) *Worker {
	return &Worker{
		Id: util.CreateUUID(), Kind: kind, Name: name, Addr: addr,
		KeyCipher: keyCipher, MetaJSON: metaJSON, Version: version, Spec: spec,
		CapabilityJSON: capabilityJSON, WorkerTime: time.Now().Unix(),
	}
}

// ListWorkers 返回全部 worker（按添加时间排序，先添加的在前）；kind 为空取全部。
func ListWorkers(kind string) ([]Worker, error) {
	var list []Worker
	q := DB.Order("worker_time asc")
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	err := q.Find(&list).Error
	return list, err
}

// GetWorker 按 kind + name 取 worker 记录。
func GetWorker(kind, name string) (*Worker, error) {
	var w Worker
	if err := DB.Where("kind = ? AND name = ?", kind, name).First(&w).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

// FirstWorker 返回某类 worker 里最早添加的一条（前端未显式选择时的缺省目标）。
func FirstWorker(kind string) (*Worker, error) {
	var w Worker
	if err := DB.Where("kind = ?", kind).Order("worker_time asc").First(&w).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

// DeleteWorker 删除一条 worker 记录。
func DeleteWorker(kind, name string) error {
	return DB.Where("kind = ? AND name = ?", kind, name).Delete(&Worker{}).Error
}

// DeleteWorkersByKind 按类型删除全部 worker 记录，返回被删除的条数。
//
// 用于一次性清理已下线进程的台账残留（如 websocket_bind_worker 骨架的 kind='ws'）：
// 该进程从未承载业务，记录直接删除即可；pty_worker 是新进程、持有新的接入密钥，
// 需操作员重新添加，因此不做迁移。
func DeleteWorkersByKind(kind string) (int64, error) {
	res := DB.Where("kind = ?", kind).Delete(&Worker{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// MigrateWorkerKind 一次性迁移旧版 worker 类型标识。
//
// 旧版用 kind="c2" 表示指令控制 worker，拆分后该类型更名为 "http"
// （http_bind_worker），规范标识同步由 c2/v1 改为 http/v1。
// 联合键是 kind+name，就地改写可避免同名节点在台账里并存两条记录；
// 接入密钥、备注等字段原样保留。规范标识只对原本就是旧规范的记录改写。
// 返回被改写的记录数。
func MigrateWorkerKind(oldKind, newKind, oldSpec, newSpec string) (int64, error) {
	res := DB.Model(&Worker{}).
		Where("kind = ?", oldKind).
		Where("spec = ? OR spec = ''", oldSpec).
		Updates(map[string]any{"kind": newKind, "spec": newSpec})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// RenameWorkerKind 只改写 worker 的类别标识，规范标识原样保留。
//
// 用于「类别更名、协议身份不变」的迁移（如 http → listener）：协议的规范标识
// 与类别无关，改类别不该动它——包括那些规范标识已不是旧值、因而不会被
// MigrateWorkerKind 命中的记录。联合键是 kind+name，就地改写可避免同名节点
// 在台账里并存两条记录；接入密钥、备注等字段原样保留。返回被改写的记录数。
func RenameWorkerKind(oldKind, newKind string) (int64, error) {
	res := DB.Model(&Worker{}).
		Where("kind = ?", oldKind).
		Update("kind", newKind)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
