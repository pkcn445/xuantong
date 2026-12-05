// Package meta 管理文件 worker 的元数据（回传文件、插件、木马）。
//
// 约定：表里的"路径"字段一律存存储对象 key（不是文件系统路径），
// 具体落盘位置由 storage 驱动决定，这样切换到 OSS 时元数据无需变动。
package meta

import (
	"strings"
	"time"

	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// ---------- 回传文件（file_sync） ----------

// AddSyncFile 登记一个后门回传的文件，key 为存储对象 key。
func AddSyncFile(filename, key, sizeText string) error {
	rec := model.SyncFile{
		Id:           util.CreateUUID(),
		Filename:     filename,
		Path:         key,
		Size:         sizeText,
		SyncFileTime: time.Now().Unix(),
	}
	return model.DB.Create(&rec).Error
}

// ListSyncFiles 按时间倒序列出回传文件。
func ListSyncFiles() ([]model.SyncFile, error) {
	var out []model.SyncFile
	err := model.DB.Order("sync_file_time desc").
		Select("id", "filename", "path", "size", "sync_file_time").Find(&out).Error
	return out, err
}

// GetSyncFile 按 id 取回传文件记录。
func GetSyncFile(id string) (*model.SyncFile, error) {
	var rec model.SyncFile
	if err := model.DB.Where("id=?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

// DeleteSyncFile 删除回传文件记录。
func DeleteSyncFile(id string) error {
	return model.DB.Where("id=?", id).Delete(&model.SyncFile{}).Error
}

// ---------- 插件（plugin） ----------

// AddPlugin 登记一个插件，key 为插件二进制在存储里的对象 key。
// manifest 是 BOF 插件的规范化清单，非 BOF 插件传空串。
// arch 是插件包声明的架构，未声明传空串。
// category 是插件分类的规范 ID，未声明或无法识别时传 other。
func AddPlugin(pluginname, filename, filetype, executor, version, author, descript, category, arch, manifest, key string) error {
	rec := model.Plugin{
		Id:         key,
		Pluginname: pluginname,
		Filename:   filename,
		Filetype:   filetype,
		Category:   category,
		Executor:   executor,
		Version:    version,
		Author:     author,
		Descript:   descript,
		Arch:       arch,
		Manifest:   manifest,
		PluginTime: time.Now().Unix(),
	}
	return model.DB.Create(&rec).Error
}

// ListPlugins 按时间倒序列出插件。
func ListPlugins() ([]model.Plugin, error) {
	var out []model.Plugin
	err := model.DB.Order("plugin_time desc").Find(&out).Error
	return out, err
}

// GetPluginByName 按插件名取插件（用于下发 0xA8 加载任务）。
func GetPluginByName(name string) (*model.Plugin, error) {
	var rec model.Plugin
	if err := model.DB.Where("pluginname=?", name).First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetPluginByID 按 id 取插件。
func GetPluginByID(id string) (*model.Plugin, error) {
	var rec model.Plugin
	if err := model.DB.Where("id=?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

// DeletePlugin 删除插件记录。
func DeletePlugin(id string) error {
	return model.DB.Where("id=?", id).Delete(&model.Plugin{}).Error
}

// ---------- 木马产物（trojan） ----------

// SplitTrojanExtra 拆解 "user|type|payload_salt" 形式的附加字段。
//
// 第三段是载荷标识（hex 32 字符）：监听器用它确认上线客户端就是自己发出去的
// 那份载荷。旧记录与旧调用方只有两段——此时载荷标识为空，不影响其它字段。
func SplitTrojanExtra(extra string) (user, typ, salt string) {
	parts := strings.SplitN(extra, "|", 3)
	switch len(parts) {
	case 3:
		return parts[0], parts[1], parts[2]
	case 2:
		return parts[0], parts[1], ""
	default:
		return extra, "", ""
	}
}

// AddTrojan 登记一个编译产物，key 为存储对象 key。
// payloadSalt 是这份产物的载荷标识（hex 32 字符）：空表示该产物不做控制面
// v2 握手（例如 stager）或登记时还没有载荷证明。
func AddTrojan(id, filename, size, user, typ, payloadSalt string) error {
	rec := model.CreateTrojan{
		Id:          id,
		Filename:    filename,
		Size:        size,
		User:        user,
		Type:        typ,
		PayloadSalt: payloadSalt,
		TrojanTime:  time.Now().Unix(),
	}
	return model.DB.Create(&rec).Error
}

// ListTrojans 按时间倒序列出木马产物。
func ListTrojans() ([]model.CreateTrojan, error) {
	var out []model.CreateTrojan
	err := model.DB.Order("trojan_time desc").Find(&out).Error
	return out, err
}

// GetTrojan 按 id 取木马产物记录。
func GetTrojan(id string) (*model.CreateTrojan, error) {
	var rec model.CreateTrojan
	if err := model.DB.Where("id=?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

// DeleteTrojan 删除木马产物记录。
func DeleteTrojan(id string) error {
	return model.DB.Where("id=?", id).Delete(&model.CreateTrojan{}).Error
}

// ---------- 存储文件（file_store） ----------

// AddFile 登记一个操作员上传的存储文件。
// id 即对象 key（服务端生成），与回传文件不同——这里主键与对象 key 是同一个标识。
func AddFile(id, filename, sizeText, username string) error {
	rec := model.FileStore{
		Id:         id,
		Filename:   filename,
		Size:       sizeText,
		Username:   username,
		UploadTime: time.Now().Unix(),
	}
	return model.DB.Create(&rec).Error
}

// ListFiles 按上传时间倒序列出存储文件。
func ListFiles() ([]model.FileStore, error) {
	var out []model.FileStore
	err := model.DB.Order("upload_time desc").Find(&out).Error
	return out, err
}

// GetFile 按对象 key 取存储文件记录。
func GetFile(id string) (*model.FileStore, error) {
	var rec model.FileStore
	if err := model.DB.Where("id=?", id).First(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

// DeleteFile 删除存储文件记录。
func DeleteFile(id string) error {
	return model.DB.Where("id=?", id).Delete(&model.FileStore{}).Error
}
