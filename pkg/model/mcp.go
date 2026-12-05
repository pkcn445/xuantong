package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"xuantong/sdk/util"
)

// MCP 接入面（master.db）：
//   - mcp_key：操作员创建的 16 位调用 key（密文落库，明文只在创建响应回显一次）
//   - mcp_approval：危险操作的拦截/审批记录（持久化，重启不丢）
//   - mcp_setting：服务开关与审批 TTL（单行配置）
//
// key 绑定创建者账号：MCP 调用按该账号当前角色实时解析权限，审计也记在该账号名下。

// MCP 审批状态。
const (
	McpApprovalPending  = "pending"
	McpApprovalApproved = "approved"
	McpApprovalRejected = "rejected"
	McpApprovalExpired  = "expired"
)

// DefaultMcpApprovalTTLSeconds 是待审批记录的缺省存活时间（10 分钟）。
const DefaultMcpApprovalTTLSeconds = 600

// 危险命令追加模式的规模上限：条目数与单条长度都有限，防止清单膨胀成
// 一个隐蔽的拒绝服务入口（超长正则编译很贵）。
const (
	MaxDangerPatterns     = 32
	MaxDangerPatternRunes = 256
)

// McpKey 是一条 MCP 调用 key。
type McpKey struct {
	Id            string `gorm:"primaryKey" json:"id"`
	KeyCipher     string `json:"-"`                           // secure_key AES 密文，绝不外泄
	BoundUsername string `gorm:"index" json:"bound_username"` // 绑定账号（无法改绑）
	Remark        string `json:"remark"`                      // 备注
	CreatedBy     string `json:"created_by"`                  // 创建人（与绑定账号一致）
	CreatedAt     int64  `json:"created_at"`                  // Unix 秒
	LastUsedAt    int64  `json:"last_used_at"`                // Unix 秒，0 表示从未使用
	Enabled       bool   `gorm:"index" json:"enabled"`        // 禁用后立即失效
}

// TableName 指定表名。
func (McpKey) TableName() string { return "mcp_key" }

// McpApproval 是一条被拦截的危险操作审批记录（也是拦截记录）。
type McpApproval struct {
	Id            string `gorm:"primaryKey" json:"id"`        // approval_id（UUID）
	KeyId         string `gorm:"index" json:"key_id"`         // 发起调用的 key
	BoundUsername string `gorm:"index" json:"bound_username"` // key 绑定账号
	OpId          string `gorm:"index" json:"op_id"`          // 操作 id（如 host.file.delete）
	ArgsJSON      string `json:"args_json"`                   // 白名单提取后的参数摘要（已脱敏/截断）
	ArgsExecJSON  string `json:"args_exec_json"`              // 完整业务参数（凭证掩码、业务参数不截断），供批准后忠实重放
	Status        string `gorm:"index" json:"status"`         // pending / approved / rejected / expired
	RequestedAt   int64  `json:"requested_at"`                // Unix 秒
	ExpiresAt     int64  `gorm:"index" json:"expires_at"`     // Unix 秒
	DecidedBy     string `json:"decided_by"`                  // 审批人
	DecidedAt     int64  `json:"decided_at"`                  // Unix 秒
	ResultJSON    string `json:"result_json"`                 // 批准执行后的结果摘要
	Message       string `json:"message"`                     // 拒绝理由/执行错误
}

// TableName 指定表名。
func (McpApproval) TableName() string { return "mcp_approval" }

// McpSetting 是 MCP 服务的单行配置。
type McpSetting struct {
	Id                 uint   `gorm:"primaryKey" json:"id"` // 固定 1
	Enabled            bool   `json:"enabled"`
	ApprovalTtlSeconds int    `json:"approval_ttl_seconds"`
	DangerPatterns     string `json:"danger_patterns"` // 危险命令追加模式（JSON 字符串数组）
	UpdatedBy          string `json:"updated_by"`
	UpdatedAt          int64  `json:"updated_at"` // Unix 秒
}

// TableName 指定表名。
func (McpSetting) TableName() string { return "mcp_setting" }

// ---------- mcp_key ----------

// CreateMcpKey 新建一条 key。
func CreateMcpKey(k *McpKey) error {
	return DB.Create(k).Error
}

// ListMcpKeys 返回全部 key（新的在前）。
func ListMcpKeys() ([]McpKey, error) {
	var list []McpKey
	err := DB.Order("created_at desc").Find(&list).Error
	return list, err
}

// GetMcpKey 按主键取 key。
func GetMcpKey(id string) (*McpKey, error) {
	var k McpKey
	if err := DB.Where("id = ?", id).First(&k).Error; err != nil {
		return nil, err
	}
	return &k, nil
}

// DeleteMcpKey 删除一条 key。
func DeleteMcpKey(id string) error {
	return DB.Where("id = ?", id).Delete(&McpKey{}).Error
}

// TouchMcpKey 刷新 key 的最近使用时间。
func TouchMcpKey(id string) error {
	return DB.Model(&McpKey{}).Where("id = ?", id).Update("last_used_at", time.Now().Unix()).Error
}

// DisableMcpKeysByUsername 禁用某账号名下的全部 key（账号删除时调用）。
func DisableMcpKeysByUsername(username string) error {
	return DB.Model(&McpKey{}).Where("bound_username = ?", username).Update("enabled", false).Error
}

// ---------- mcp_approval ----------

// CreateMcpApproval 新建一条待审批记录。
func CreateMcpApproval(a *McpApproval) error {
	return DB.Create(a).Error
}

// GetMcpApproval 按 approval_id 取记录。
func GetMcpApproval(id string) (*McpApproval, error) {
	var a McpApproval
	if err := DB.Where("id = ?", id).First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// ListMcpApprovals 分页列出审批记录；status/opId 为空表示不过滤。
func ListMcpApprovals(status, opId string, page, pageSize int) ([]McpApproval, int64, error) {
	q := DB.Model(&McpApproval{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if opId != "" {
		q = q.Where("op_id = ?", opId)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var list []McpApproval
	err := q.Order("requested_at desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&list).Error
	return list, total, err
}

// ListMcpApprovalsForKey 列出某个 key 发起的审批记录（供 MCP 轮询工具使用）。
func ListMcpApprovalsForKey(keyId, status string, limit int) ([]McpApproval, error) {
	q := DB.Where("key_id = ?", keyId)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var list []McpApproval
	err := q.Order("requested_at desc").Limit(limit).Find(&list).Error
	return list, err
}

// UpdateMcpApprovalResult 回填批准执行后的结果与消息。
func UpdateMcpApprovalResult(id, resultJSON, message string) error {
	return DB.Model(&McpApproval{}).Where("id = ?", id).
		Updates(map[string]interface{}{"result_json": resultJSON, "message": message}).Error
}

// CountMcpApprovals 统计某状态的记录数（0 表示全部）。
func CountMcpApprovals(status string) (int64, error) {
	q := DB.Model(&McpApproval{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var n int64
	err := q.Count(&n).Error
	return n, err
}

// DecideMcpApproval 以 CAS 方式把 pending 记录改为终态。
//
// 返回 true 表示本次调用抢到了这条记录（RowsAffected=1），调用方据此保证
// 审批只执行一次；false 表示记录已被处理或已过期。
func DecideMcpApproval(id, status, decidedBy, resultJSON, message string) (bool, error) {
	res := DB.Model(&McpApproval{}).
		Where("id = ? AND status = ?", id, McpApprovalPending).
		Updates(map[string]interface{}{
			"status":      status,
			"decided_by":  decidedBy,
			"decided_at":  time.Now().Unix(),
			"result_json": resultJSON,
			"message":     message,
		})
	return res.RowsAffected == 1, res.Error
}

// ExpireMcpApprovals 把已过期的 pending 记录标记为 expired，返回影响行数。
func ExpireMcpApprovals(now int64) (int64, error) {
	res := DB.Model(&McpApproval{}).
		Where("status = ? AND expires_at <= ?", McpApprovalPending, now).
		Updates(map[string]interface{}{"status": McpApprovalExpired, "message": "审批超时自动拒绝"})
	return res.RowsAffected, res.Error
}

// ---------- mcp_setting ----------

// GetMcpSetting 读取 MCP 服务配置；不存在或读库异常时返回缺省值（服务默认关闭）。
func GetMcpSetting() *McpSetting {
	var s McpSetting
	if err := DB.Where("id = ?", 1).First(&s).Error; err != nil {
		return &McpSetting{Id: 1, Enabled: false, ApprovalTtlSeconds: DefaultMcpApprovalTTLSeconds}
	}
	if s.ApprovalTtlSeconds <= 0 || s.ApprovalTtlSeconds > 86400 {
		s.ApprovalTtlSeconds = DefaultMcpApprovalTTLSeconds
	}
	return &s
}

// SaveMcpSetting 写入单行配置。
//
// dangerPatterns 为 nil 表示本次**不改动**追加模式清单（部分更新不许顺手清掉
// 操作员配的规则）；非 nil 表示整表替换（空切片表示显式清空）。清单里的非法
// 正则、数量超限、条目过长都会让保存失败（既有清单保持不变），避免把一份坏
// 清单写进库再靠运行期兜底。
//
// 写入走**按列更新**：只碰本次请求涉及的列。这样开关服务不会顺手重写清单，
// 清单损坏也不会挡住开关服务。
func SaveMcpSetting(enabled bool, ttlSeconds int, dangerPatterns *[]string, updatedBy string) error {
	if ttlSeconds <= 0 || ttlSeconds > 86400 {
		ttlSeconds = DefaultMcpApprovalTTLSeconds
	}
	updates := map[string]any{
		"enabled":              enabled,
		"approval_ttl_seconds": ttlSeconds,
		"updated_by":           updatedBy,
		"updated_at":           time.Now().Unix(),
	}
	var patternsRaw string
	if dangerPatterns != nil {
		list, err := ValidateDangerPatterns(*dangerPatterns)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(list)
		if err != nil {
			return err
		}
		patternsRaw = string(raw)
		updates["danger_patterns"] = patternsRaw
	}
	// 单行配置可能尚未落库（首次保存前）：先按列更新，更新不到行再插入。
	res := DB.Model(&McpSetting{}).Where("id = ?", 1).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	row := McpSetting{
		Id: 1, Enabled: enabled, ApprovalTtlSeconds: ttlSeconds,
		DangerPatterns: patternsRaw, UpdatedBy: updatedBy, UpdatedAt: time.Now().Unix(),
	}
	// 冲突时只覆盖本次涉及的列：并发首写不该把对方的清单抹掉。
	assign := []string{"enabled", "approval_ttl_seconds", "updated_by", "updated_at"}
	if dangerPatterns != nil {
		assign = append(assign, "danger_patterns")
	}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns(assign),
	}).Create(&row).Error
}

// ParseDangerPatterns 解析已保存的追加模式清单（JSON 字符串数组）。
func ParseDangerPatterns(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("追加模式清单不是合法的 JSON 数组")
	}
	return ValidateDangerPatterns(list)
}

// ValidateDangerPatterns 校验追加模式清单：每条必须是合法正则，条数与单条
// 长度有上限；空白条目直接忽略。
func ValidateDangerPatterns(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	for i, item := range list {
		p := strings.TrimSpace(item)
		if p == "" {
			continue
		}
		if utf8.RuneCountInString(p) > MaxDangerPatternRunes {
			return nil, fmt.Errorf("第 %d 条追加模式过长（上限 %d 字符）", i+1, MaxDangerPatternRunes)
		}
		if _, err := regexp.Compile(p); err != nil {
			return nil, fmt.Errorf("第 %d 条追加模式不是合法正则：%v", i+1, err)
		}
		out = append(out, p)
	}
	if len(out) > MaxDangerPatterns {
		return nil, fmt.Errorf("追加模式条数超限：%d（上限 %d）", len(out), MaxDangerPatterns)
	}
	return out, nil
}

// DangerPatternList 读取已保存的追加模式清单；解析失败返回错误（调用方按
// fail-closed 处理：坏配置不该让危险命令判定整体失效）。
func DangerPatternList() ([]string, error) {
	return ParseDangerPatterns(GetMcpSetting().DangerPatterns)
}

// ---------- 危险命令追加模式：条目级管理 ----------

// 危险模式清单的哨兵错误。
var (
	// ErrMcpDangerPatternsCorrupt：库里存的清单不是 JSON 数组（配置损坏）。
	ErrMcpDangerPatternsCorrupt = errors.New("已保存的危险命令追加模式清单损坏")
	// ErrMcpDangerPatternDuplicate：待追加的模式已经在清单里。
	ErrMcpDangerPatternDuplicate = errors.New("该危险命令追加模式已存在")
	// ErrMcpDangerPatternNotFound：待删除的模式不在清单里。
	ErrMcpDangerPatternNotFound = errors.New("该危险命令追加模式不存在")
)

// DangerPatternEntry 是追加清单里的一条及其正则校验结论。
//
// 清单按条给出结论而不是整份一起报错：一条编不过的正则不该让操作员连
// 「还有哪些规则」都看不见——它照常列出，标成非法并附上原因，可以单独删掉。
type DangerPatternEntry struct {
	Pattern string `json:"pattern"`
	Valid   bool   `json:"valid"`
	Error   string `json:"error"`
}

// parseDangerPatternsLenient 宽松解析已存的清单：只要求是 JSON 字符串数组，
// 不校验每条正则。
func parseDangerPatternsLenient(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("%w：不是合法的 JSON 数组", ErrMcpDangerPatternsCorrupt)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		p := strings.TrimSpace(item)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// DangerPatternEntries 读取已保存的追加清单并逐条给出正则校验结论。
//
// 清单整体损坏（不是 JSON 数组）时返回错误；单条非法不影响其它条目。
func DangerPatternEntries() ([]DangerPatternEntry, error) {
	list, err := parseDangerPatternsLenient(GetMcpSetting().DangerPatterns)
	if err != nil {
		return nil, err
	}
	out := make([]DangerPatternEntry, 0, len(list))
	for _, p := range list {
		e := DangerPatternEntry{Pattern: p, Valid: true}
		if utf8.RuneCountInString(p) > MaxDangerPatternRunes {
			e.Valid = false
			e.Error = fmt.Sprintf("过长（上限 %d 字符）", MaxDangerPatternRunes)
		} else if _, err := regexp.Compile(p); err != nil {
			e.Valid = false
			e.Error = err.Error()
		}
		out = append(out, e)
	}
	return out, nil
}

// UpdateMcpDangerPatterns 在事务里读出既有清单、交给 mutate 变更、校验后写回。
//
// mutate 收到的是既有清单（宽松解析），返回变更后的清单。写回前一律经
// ValidateDangerPatterns 校验，非法清单不会落库。mutate 返回错误即整体放弃，
// 既有清单保持不变。
//
// 事务用 BEGIN IMMEDIATE（DSN 的 _txlock=immediate）：事务一开始就取写锁，
// 因此两个操作员并发按条增删时会串行执行，不会出现后写覆盖先写的丢更新。
//
// 只写 danger_patterns / updated_by / updated_at 三列：改规则不该顺手改掉
// 并发发生的服务开关或审批有效期。
func UpdateMcpDangerPatterns(mutate func(current []string) ([]string, error), updatedBy string) ([]string, error) {
	var out []string
	err := DB.Transaction(func(tx *gorm.DB) error {
		var s McpSetting
		qerr := tx.Where("id = ?", 1).First(&s).Error
		switch {
		case qerr == nil:
		case errors.Is(qerr, gorm.ErrRecordNotFound):
			// 单行配置尚未落库：按「清单为空」处理，末尾建行。
			s = McpSetting{Id: 1}
		default:
			return qerr
		}
		current, err := parseDangerPatternsLenient(s.DangerPatterns)
		if err != nil {
			return err
		}
		next, err := mutate(current)
		if err != nil {
			return err
		}
		list, err := ValidateDangerPatterns(next)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(list)
		if err != nil {
			return err
		}
		now := time.Now().Unix()
		if qerr != nil {
			return tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"danger_patterns", "updated_by", "updated_at"}),
			}).Create(&McpSetting{
				Id: 1, Enabled: false, ApprovalTtlSeconds: DefaultMcpApprovalTTLSeconds,
				DangerPatterns: string(raw), UpdatedBy: updatedBy, UpdatedAt: now,
			}).Error
		}
		return tx.Model(&McpSetting{}).Where("id = ?", 1).Updates(map[string]any{
			"danger_patterns": string(raw), "updated_by": updatedBy, "updated_at": now,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReplaceMcpDangerPatterns 整表替换追加清单，不读既有内容。
//
// 它是损坏清单的修复通道：UpdateMcpDangerPatterns 在清单解析失败时 fail-closed
// 拒绝，而这里不读既有值，因此能直接用一份合法清单覆盖掉坏内容。
func ReplaceMcpDangerPatterns(list []string, updatedBy string) ([]string, error) {
	validated, err := ValidateDangerPatterns(list)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(validated)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	err = DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&McpSetting{}).Where("id = ?", 1).Updates(map[string]any{
			"danger_patterns": string(raw), "updated_by": updatedBy, "updated_at": now,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"danger_patterns", "updated_by", "updated_at"}),
		}).Create(&McpSetting{
			Id: 1, Enabled: false, ApprovalTtlSeconds: DefaultMcpApprovalTTLSeconds,
			DangerPatterns: string(raw), UpdatedBy: updatedBy, UpdatedAt: now,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return validated, nil
}

// NewMcpApprovalId 生成审批记录主键。
func NewMcpApprovalId() string { return util.CreateUUID() }
