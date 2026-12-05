package model

// FileCredential 是文件节点凭据本的一条元数据记录。
//
// 凭据密文**不在本表**：它存在 cred 分区的对象里（对象 key 即凭据 id），
// 由文件节点用 cred_secret 派生的密钥加密。本表只承载「这条凭据是什么、
// 谁建的、用过几次」这类可读元数据——整库可读也不泄密。
//
// 凭据是平台级资产，持有方唯一化为文件节点：任何监听器的父级都能引用同
// 一条凭据做横向投递，master 只在编排时经 GetCredential 内存经手一次明文。
type FileCredential struct {
	// Id 是凭据标识（32 位十六进制），同时是 cred 分区里密文对象的对象 key。
	Id string `json:"id" gorm:"primary_key" gorm:"index"`
	// Username 是凭据归属的用户名（含域前缀）。
	Username string `json:"username" gorm:"index"`
	// Kind 是凭据类型：pw（用户名口令）/ hash（哈希类材料）/ sshkey（SSH 私钥）。
	Kind string `json:"kind"`
	// Remark 是操作员备注。
	Remark string `json:"remark"`
	// CreatedBy 是录入者（审计归属）。
	CreatedBy string `json:"created_by"`
	// CreatedAt 是录入时间（Unix 秒）。
	CreatedAt int64 `json:"created_at"`
	// LastUsedAt 是最近一次被编排消费的时间（Unix 秒），0 表示从未被消费。
	LastUsedAt int64 `json:"last_used_at"`
	// UseCount 是累计消费次数。
	UseCount int64 `json:"use_count"`
}

// TableName 指定表名。
func (FileCredential) TableName() string { return "file_cred" }

// 凭据类型。v1 的投递消费方只接受 pw，其余两类只存不用。
const (
	// CredKindPW 是用户名 + 口令形态。
	CredKindPW = "pw"
	// CredKindHash 是哈希类凭据材料（NTLM 等）。
	CredKindHash = "hash"
	// CredKindSSHKey 是 SSH 私钥（多行 PEM）。
	CredKindSSHKey = "sshkey"
)

// CredKinds 是全部合法凭据类型。
var CredKinds = []string{CredKindPW, CredKindHash, CredKindSSHKey}

// ValidCredKind 判断凭据类型是否合法（空值按缺省 pw 处理）。
func ValidCredKind(kind string) bool {
	for _, k := range CredKinds {
		if k == kind {
			return true
		}
	}
	return false
}
