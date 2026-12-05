// Package local 是存储接口的本地文件系统实现。
// 目录布局：<root>/<bucket>/<key>
package local

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"xuantong/internal/fileworker/storage"
)

// Driver 本地文件系统驱动。
type Driver struct {
	root string
}

// NewLocal 创建本地驱动并确保各分区目录存在。
func NewLocal(root string) (*Driver, error) {
	if root == "" {
		root = "./data"
	}
	d := &Driver{root: root}
	for _, b := range storage.Buckets {
		// 目录 0700：分区内装着植入体、插件、shellcode 与从受害机回传的文件，
		// 都是操作员的作战素材，不该让同机的其他用户能列目录。
		if err := os.MkdirAll(filepath.Join(root, b), 0700); err != nil {
			return nil, err
		}
	}
	// 收紧存量对象的权限：新建文件用 0600，但部署升级前的对象仍是 0644。
	// 不修正的话，权限收紧只对新增文件生效。
	if err := d.tightenExistingPerms(); err != nil {
		return nil, err
	}
	return d, nil
}

// tightenExistingPerms 把存量对象与目录的权限收紧到仅属主可读写。
//
// 只处理本驱动自己管理的分区目录，不触碰根目录外的任何路径。
func (d *Driver) tightenExistingPerms() error {
	for _, b := range storage.Buckets {
		dir := filepath.Join(d.root, b)
		if err := os.Chmod(dir, 0700); err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			p := filepath.Join(dir, entry.Name())
			if err := os.Chmod(p, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}

// path 解析对象路径，并做完整性与白名单校验，杜绝路径穿越。
func (d *Driver) path(bucket, key string) (string, error) {
	if !storage.ValidBucket(bucket) {
		return "", &storage.ErrNotFound{Bucket: bucket, Key: key}
	}
	if !storage.ValidKey(key) {
		return "", &storage.ErrNotFound{Bucket: bucket, Key: key}
	}
	return filepath.Join(d.root, bucket, key), nil
}

type writer struct{ f *os.File }

func (w *writer) WriteAt(p []byte, off int64) (int, error) { return w.f.WriteAt(p, off) }
func (w *writer) Close() error                             { return w.f.Close() }

// NewWriter 打开（或创建）对象写入器。
func (d *Driver) NewWriter(bucket, key string) (storage.Writer, error) {
	p, err := d.path(bucket, key)
	if err != nil {
		return nil, err
	}
	// 文件 0600：分区内是植入体、插件、shellcode、stager 载荷，以及从受害机
	// 回传的文件。0644（世界可读）意味着同机任何用户都能取走这些内容——
	// 对防守方而言这是现成的作战素材与取证线索。
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	return &writer{f: f}, nil
}

// Truncate 精确设置对象长度。
func (d *Driver) Truncate(bucket, key string, size int64) error {
	p, err := d.path(bucket, key)
	if err != nil {
		return err
	}
	return os.Truncate(p, size)
}

type reader struct {
	f *os.File
	n int64
}

func (r *reader) Read(p []byte) (int, error)              { return r.f.Read(p) }
func (r *reader) ReadAt(p []byte, off int64) (int, error) { return r.f.ReadAt(p, off) }
func (r *reader) Close() error                            { return r.f.Close() }
func (r *reader) Size() int64                             { return r.n }

// NewReader 打开对象读取器。
func (d *Driver) NewReader(bucket, key string) (storage.Reader, error) {
	p, err := d.path(bucket, key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &storage.ErrNotFound{Bucket: bucket, Key: key}
		}
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &reader{f: f, n: st.Size()}, nil
}

// Stat 返回对象信息。
func (d *Driver) Stat(bucket, key string) (storage.ObjectInfo, error) {
	p, err := d.path(bucket, key)
	if err != nil {
		return storage.ObjectInfo{}, err
	}
	st, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return storage.ObjectInfo{}, &storage.ErrNotFound{Bucket: bucket, Key: key}
		}
		return storage.ObjectInfo{}, err
	}
	return storage.ObjectInfo{Bucket: bucket, Key: key, Size: st.Size(), ModTime: st.ModTime()}, nil
}

// Delete 删除对象，不存在时视为成功（幂等）。
func (d *Driver) Delete(bucket, key string) error {
	p, err := d.path(bucket, key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// List 列出分区内以 prefix 开头的对象。
func (d *Driver) List(bucket, prefix string) ([]storage.ObjectInfo, error) {
	if !storage.ValidBucket(bucket) {
		return nil, &storage.ErrNotFound{Bucket: bucket}
	}
	dir := filepath.Join(d.root, bucket)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []storage.ObjectInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if len(prefix) > 0 && len(name) >= len(prefix) && name[:len(prefix)] != prefix {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, storage.ObjectInfo{
			Bucket:  bucket,
			Key:     name,
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	return out, nil
}

// Root 返回存储根目录，供需要直接访问文件系统时使用。
func (d *Driver) Root() string { return d.root }

var _ storage.Driver = (*Driver)(nil)
var _ io.Closer = (*reader)(nil)
var _ = time.Now
