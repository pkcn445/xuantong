// Package credential 实现文件节点的凭据本（平台级凭据资产层）。
//
// 存储模型：一条凭据 = cred 分区里的一个对象（AES-256-GCM 密文，hex(nonce‖ct)，
// 对象 key 即凭据 id）+ 一行 file_cred 元数据（表内无任何明文或密文列）。
// 这样做的收益是「桶」的语义自然继承：分区用量统计、对象运维、换 OSS 后端、
// 分区内 0600 权限收紧全部复用既有机制，而元数据库全库可读也不泄密。
//
// 加密：密钥由节点本地秘密 cred_secret 经域分离（信息域 xt-cred/v1/store-key）
// 派生 AES-256-GCM 密钥；cred_secret 首次正常启动生成、绝不轮换——轮换即全部
// 凭据不可解密（与监听器 payload_secret 同级约定，文档已声明）。
//
// 信任模型：凭据密文只存持有它的文件节点，不同步到 master 或其它节点；master
// 只在编排横向投递时经 GetCredential 内存经手一次明文，任何接口都不回显明文。
package credential

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"xuantong/internal/fileworker/storage"
	"xuantong/pkg/model"
)

// credKeyDomain 是凭据加密密钥的信息域。
//
// 与节点内其它任何密钥材料域分离：任一域的密钥泄露都推不出另一域的密钥。
const credKeyDomain = "xt-cred/v1/store-key"

// MaxSecretBytes 是单条凭据明文的长度上限（64 KiB）。
//
// sshkey 形态是多行 PEM，体积比口令大得多；但任何形态都不该超过这个量级，
// 超长多半是误粘了别的内容。
const MaxSecretBytes = 64 << 10

// Store 是凭据本：加密密钥 + 对象存储 + 元数据表。
type Store struct {
	db   *gorm.DB
	drv  storage.Driver
	gcm  cipher.AEAD
	logf func(path, msg string)
}

// New 创建凭据本。secret 是节点本地秘密（32 字节）。
func New(db *gorm.DB, drv storage.Driver, secret []byte, logf func(path, msg string)) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}
	if drv == nil {
		return nil, fmt.Errorf("存储驱动未初始化")
	}
	if len(secret) != 32 {
		return nil, fmt.Errorf("凭据本密钥材料未初始化（需要 32 字节节点秘密）")
	}
	h := hmac.New(sha256.New, secret)
	_, _ = h.Write([]byte(credKeyDomain))
	key := h.Sum(nil)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, drv: drv, gcm: gcm, logf: logf}, nil
}

func (s *Store) log(path, msg string) {
	if s.logf != nil {
		s.logf(path, msg)
	}
}

func (s *Store) encrypt(plain []byte) (string, error) {
	nonce := make([]byte, s.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := s.gcm.Seal(nil, nonce, plain, nil)
	return hex.EncodeToString(append(nonce, ct...)), nil
}

func (s *Store) decrypt(enc string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(enc))
	if err != nil || len(raw) < s.gcm.NonceSize() {
		return nil, fmt.Errorf("凭据密文损坏")
	}
	return s.gcm.Open(nil, raw[:s.gcm.NonceSize()], raw[s.gcm.NonceSize():], nil)
}

// PutIn 是新增/替换凭据的入参。
type PutIn struct {
	ID       string
	Username string
	Kind     string
	Secret   string
	Remark   string
	Operator string
}

// Put 新增（id 空）或替换（id 非空）一条凭据，返回凭据 id。
//
// 替换不累计创建信息：created_by/created_at 重置为本次操作。
func (s *Store) Put(in PutIn) (string, error) {
	username := strings.TrimSpace(in.Username)
	if username == "" || strings.ContainsAny(username, "|\r\n\t") {
		return "", fmt.Errorf("用户名不能为空且不含分隔符")
	}
	if in.Secret == "" {
		return "", fmt.Errorf("凭据材料不能为空")
	}
	if len(in.Secret) > MaxSecretBytes {
		return "", fmt.Errorf("凭据材料过长（上限 %d 字节）", MaxSecretBytes)
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = model.CredKindPW
	}
	if !model.ValidCredKind(kind) {
		return "", fmt.Errorf("不支持的凭据类型：%s", kind)
	}
	enc, err := s.encrypt([]byte(in.Secret))
	if err != nil {
		return "", fmt.Errorf("加密凭据失败：%w", err)
	}
	now := time.Now().Unix()
	id := strings.TrimSpace(in.ID)
	if id == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		id = hex.EncodeToString(b)
		// 先写对象再落行：中途崩溃留下的是无行孤儿对象（不可见、无害），
		// 反向顺序会留下一条指向不存在对象的元数据行。
		if err := s.writeCipher(id, enc); err != nil {
			return "", err
		}
		row := &model.FileCredential{
			Id: id, Username: username, Kind: kind,
			Remark: in.Remark, CreatedBy: in.Operator, CreatedAt: now,
		}
		if err := s.db.Create(row).Error; err != nil {
			_ = s.drv.Delete(storage.BucketCred, id)
			return "", err
		}
		s.log("/fileworker/credential", "新增凭据 "+id+"（"+username+"）操作员 "+in.Operator)
		return id, nil
	}
	if !storage.ValidKey(id) {
		return "", fmt.Errorf("凭据 id 非法")
	}
	res := s.db.Model(&model.FileCredential{}).Where("id=?", id).Updates(map[string]any{
		"username": username, "kind": kind,
		"remark": in.Remark, "created_by": in.Operator, "created_at": now,
	})
	if res.Error != nil {
		return "", res.Error
	}
	if res.RowsAffected == 0 {
		return "", fmt.Errorf("凭据 %s 不存在（替换失败）", id)
	}
	if err := s.writeCipher(id, enc); err != nil {
		return "", err
	}
	s.log("/fileworker/credential", "替换凭据 "+id+"（"+username+"）操作员 "+in.Operator)
	return id, nil
}

// writeCipher 把密文写进 cred 分区对象。
func (s *Store) writeCipher(id, enc string) error {
	w, err := s.drv.NewWriter(storage.BucketCred, id)
	if err != nil {
		return fmt.Errorf("写入凭据对象失败：%w", err)
	}
	data := []byte(enc)
	if _, err := w.WriteAt(data, 0); err != nil {
		_ = w.Close()
		return fmt.Errorf("写入凭据对象失败：%w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("写入凭据对象失败：%w", err)
	}
	// 密文是定长 hex 文本，截断到实际长度避免尾部残留旧字节。
	if err := s.drv.Truncate(storage.BucketCred, id, int64(len(data))); err != nil {
		return fmt.Errorf("写入凭据对象失败：%w", err)
	}
	return nil
}

// List 返回全部凭据的元数据（不含明文与密文）。
func (s *Store) List() ([]model.FileCredential, error) {
	var rows []model.FileCredential
	err := s.db.Order("created_at desc").Find(&rows).Error
	return rows, err
}

// Get 解密并返回一条凭据；写读取审计并累计使用计数。
func (s *Store) Get(id, operator string) (*model.FileCredential, []byte, error) {
	var row model.FileCredential
	if err := s.db.Where("id=?", id).First(&row).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil, fmt.Errorf("凭据不存在")
		}
		return nil, nil, err
	}
	reader, err := s.drv.NewReader(storage.BucketCred, id)
	if err != nil {
		return nil, nil, fmt.Errorf("读取凭据对象失败：%w", err)
	}
	buf := make([]byte, reader.Size())
	if _, err := reader.ReadAt(buf, 0); err != nil && len(buf) == 0 {
		_ = reader.Close()
		return nil, nil, fmt.Errorf("读取凭据对象失败：%w", err)
	}
	_ = reader.Close()
	plain, err := s.decrypt(string(buf))
	if err != nil {
		return nil, nil, fmt.Errorf("解密凭据失败（节点秘密可能已轮换）：%w", err)
	}
	now := time.Now().Unix()
	s.db.Model(&model.FileCredential{}).Where("id=?", id).Updates(map[string]any{
		"last_used_at": now,
		"use_count":    gorm.Expr("use_count + 1"),
	})
	row.LastUsedAt = now
	row.UseCount++
	// 读取留痕：只记凭据 id 与操作员，绝不记明文。
	s.log("/fileworker/credential", "读取凭据 "+id+" 操作员 "+operator)
	return &row, plain, nil
}

// Del 删除一条凭据（幂等：记录不存在即视为删除成功）。
func (s *Store) Del(id, operator string) error {
	res := s.db.Where("id=?", id).Delete(&model.FileCredential{}).Error
	if res != nil {
		return res
	}
	// 对象删除同样幂等：对象不存在时驱动返回未找到，忽略即可。
	_ = s.drv.Delete(storage.BucketCred, id)
	s.log("/fileworker/credential", "删除凭据 "+id+" 操作员 "+operator)
	return nil
}
