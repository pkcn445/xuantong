package model

import (
	"sort"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MCP 调用计数（master.db）：
//   - mcp_call_stat：按「日期 × 工具操作 id」累计 MCP 工具调用的成功、失败与被拦截次数。
//
// 计数独立于执行日志：执行日志可被 log:danger 持有者清空，若统计依附在审计流水上
// 会随清空归零；且拦截与调用分属两种审计动作，口径需要跨动作缝合。因此计数在
// MCP 服务判定出终态的那一刻单独落库。

// MCP 调用的三类计数结果。
const (
	// McpCallOutcomeSuccess：工具执行器返回无错误。
	McpCallOutcomeSuccess = "success"
	// McpCallOutcomeFailure：参数非法、权限不足、所需节点不可用或执行出错。
	McpCallOutcomeFailure = "failure"
	// McpCallOutcomeIntercept：危险操作被拦截、等待人工审批，工具并未执行。
	McpCallOutcomeIntercept = "intercept"
)

// McpCallStat 是 MCP 工具调用的按日、按操作 id 计数。
//
// 日期使用服务器本地日期（YYYY-MM-DD），与 task_stat、dashboard_daily 一致，
// 操作员看趋势时「今天」与日志里的日期对得上。
type McpCallStat struct {
	Date      string `gorm:"primaryKey" json:"date"`  // YYYY-MM-DD
	OpId      string `gorm:"primaryKey" json:"op_id"` // 工具操作 id（如 host.cmd）
	Success   int64  `json:"success"`                 // 执行成功次数
	Failure   int64  `json:"failure"`                 // 参数非法 / 权限不足 / 执行出错
	Intercept int64  `json:"intercept"`               // 危险操作被拦截待审批
	Updated   int64  `json:"updated"`                 // Unix 秒
}

// TableName 指定表名。
func (McpCallStat) TableName() string { return "mcp_call_stat" }

// McpCallStatSummary 是一组 MCP 调用计数的汇总口径。
type McpCallStatSummary struct {
	Total     int64 `json:"total"`
	Success   int64 `json:"success"`
	Failure   int64 `json:"failure"`
	Intercept int64 `json:"intercept"`
}

// McpCallStatOpSummary 是单个工具操作 id 的调用汇总。
type McpCallStatOpSummary struct {
	OpId      string `json:"op_id"`
	Total     int64  `json:"total"`
	Success   int64  `json:"success"`
	Failure   int64  `json:"failure"`
	Intercept int64  `json:"intercept"`
}

// RecordMcpCallStat 把某次 MCP 工具调用计入指定日期与操作 id 的计数。
//
// 幂等自增：同一天同一操作重复调用只会让对应计数加一，不会插入重复行。
// outcome 取值见 McpCallOutcome*；未知取值直接忽略（不写库）。
func RecordMcpCallStat(date, opId, outcome string) error {
	if date == "" || opId == "" {
		return nil
	}
	now := time.Now().Unix()
	row := &McpCallStat{Date: date, OpId: opId, Updated: now}
	var column string
	switch outcome {
	case McpCallOutcomeSuccess:
		column = "success"
		row.Success = 1
	case McpCallOutcomeFailure:
		column = "failure"
		row.Failure = 1
	case McpCallOutcomeIntercept:
		column = "intercept"
		row.Intercept = 1
	default:
		return nil
	}
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "date"}, {Name: "op_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			column:    gorm.Expr(column + " + 1"),
			"updated": now,
		}),
	}).Create(row).Error
}

// McpCallStatTotals 返回全部日期的累计计数。
func McpCallStatTotals() (McpCallStatSummary, error) {
	var out McpCallStatSummary
	err := DB.Model(&McpCallStat{}).Select(
		"COALESCE(SUM(success), 0) AS success," +
			"COALESCE(SUM(failure), 0) AS failure," +
			"COALESCE(SUM(intercept), 0) AS intercept",
	).Scan(&out).Error
	if err != nil {
		return out, err
	}
	out.Total = out.Success + out.Failure + out.Intercept
	return out, nil
}

// McpCallStatByDates 按日期批量取调用计数；缺失日期不出现在返回的 map 中。
func McpCallStatByDates(dates []string) (map[string]McpCallStatSummary, error) {
	out := map[string]McpCallStatSummary{}
	if len(dates) == 0 {
		return out, nil
	}
	var rows []McpCallStat
	if err := DB.Where("date IN ?", dates).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		cur := out[row.Date]
		cur.Success += row.Success
		cur.Failure += row.Failure
		cur.Intercept += row.Intercept
		cur.Total = cur.Success + cur.Failure + cur.Intercept
		out[row.Date] = cur
	}
	return out, nil
}

// McpCallStatByOps 返回按操作 id 聚合的调用明细，按总调用数降序。
func McpCallStatByOps() ([]McpCallStatOpSummary, error) {
	var rows []McpCallStatOpSummary
	err := DB.Model(&McpCallStat{}).
		Select("op_id," +
			"COALESCE(SUM(success), 0) AS success," +
			"COALESCE(SUM(failure), 0) AS failure," +
			"COALESCE(SUM(intercept), 0) AS intercept").
		Group("op_id").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Total = rows[i].Success + rows[i].Failure + rows[i].Intercept
	}
	// 排序放在 Go 侧：避免依赖各数据库对表达式排序的支持差异。
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].OpId < rows[j].OpId
	})
	return rows, nil
}
