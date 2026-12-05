// Package storage 定义文件 worker 的存储抽象。
//
// 三种传输形态统一收敛到同一套接口：
//   - 操作员分片上传、HTTP 断点续传推送 → NewWriter + WriteAt（乱序偏移写）
//   - WebSocket 顺序推送               → NewWriter + WriteAt 递增偏移
//   - WebSocket 顺序拉取、HTTP 分片拉取 → NewReader（io.Reader + io.ReaderAt）
//
// 本地驱动直接映射到 os.File；接入 OSS 时用分片上传 + Range 读实现同一接口，
// 业务代码不需要改动。
package storage

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// 逻辑分区。落盘位置与 OSS 前缀由驱动决定，业务侧只认这些名字。
const (
	BucketTemp      = "temp"      // 操作员上传给后门的中转文件（取走后删除）
	BucketSync      = "sync"      // 后门回传给服务器的文件
	BucketPlugin    = "plugin"    // 插件包与编译产物
	BucketTrojan    = "trojan"    // 后门二进制产物
	BucketShellcode = "shellcode" // shellcode 产物
	BucketFile      = "file"      // 操作员上传的任意文件（持久存放，取件不删源）
	// BucketCred 是凭据本分区：凭据密文对象。
	//
	// 该分区只经控制面 RPC 读写（PutCredential 等），对一切数据面凭证
	// （被控端面与操作员面）一律拒绝——被控端永远触不到凭据。
	BucketCred = "cred"
)

// Buckets 是全部合法分区。
var Buckets = []string{BucketTemp, BucketSync, BucketPlugin, BucketTrojan, BucketShellcode, BucketFile, BucketCred}

// DispatchKeyPrefix 是注入分发物的对象 key 前缀。
//
// 注入与进程克隆的分发副本以该前缀开头落到中转分区（temp）：文件节点据此
// 识别分发物，对它套用更严的生命周期（30 分钟自动失效、100 MiB 容量封顶），
// 其余中转对象（插件包等）不受影响。前缀刻在对象 key 上，节点重启后仍能识别
// 存量分发物，不依赖进程内状态或数据库记录。
//
// 前缀由 master 在铸发分发物时使用（见 master 的注入编排），两边引用同一份
// 常量，避免各自硬编码导致漂移。
const DispatchKeyPrefix = "vb-inject-"

// IsDispatchKey 判断对象 key 是否为注入分发物。
func IsDispatchKey(key string) bool {
	return strings.HasPrefix(key, DispatchKeyPrefix)
}

// ObjectInfo 描述一个存储对象。
type ObjectInfo struct {
	Bucket   string
	Key      string
	Filename string // 展示用原始文件名（可空）
	Size     int64
	ModTime  time.Time
}

// Writer 支持随机偏移写入，用于分片乱序上传。
type Writer interface {
	WriteAt(p []byte, off int64) (int, error)
	Close() error
}

// Reader 支持顺序读与随机偏移读。
type Reader interface {
	io.Reader
	io.ReaderAt
	io.Closer
	Size() int64
}

// Driver 是存储驱动的统一接口。
type Driver interface {
	// NewWriter 创建或打开对象写入器（已存在则从原内容继续写）。
	NewWriter(bucket, key string) (Writer, error)
	// Truncate 把对象长度精确设置为 size，用于分片上传收尾。
	Truncate(bucket, key string, size int64) error
	// NewReader 打开对象读取器，对象不存在时返回 ErrNotFound。
	NewReader(bucket, key string) (Reader, error)
	Stat(bucket, key string) (ObjectInfo, error)
	Delete(bucket, key string) error
	List(bucket, prefix string) ([]ObjectInfo, error)
}

// ErrNotFound 表示对象不存在。
type ErrNotFound struct{ Bucket, Key string }

func (e *ErrNotFound) Error() string {
	return fmt.Sprintf("对象不存在：%s/%s", e.Bucket, e.Key)
}

var (
	bucketSet = func() map[string]bool {
		m := make(map[string]bool, len(Buckets))
		for _, b := range Buckets {
			m[b] = true
		}
		return m
	}()
	// 对象 key 白名单：字母数字与 . _ -
	keyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// ValidBucket 校验分区名。
func ValidBucket(bucket string) bool { return bucketSet[bucket] }

// ValidKey 校验对象 key。
// key 一律由服务端生成或前端传时间戳，白名单校验可杜绝路径穿越。
func ValidKey(key string) bool { return keyRe.MatchString(key) }
