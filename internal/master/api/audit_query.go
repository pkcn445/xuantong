package api

import (
	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
)

// optLogItem 是执行日志对前端的呈现形式（补 action_label）。
type optLogItem struct {
	Id             string `json:"id"`
	Username       string `json:"username"`
	Ip             string `json:"ip"`
	Action         string `json:"action"`
	ActionLabel    string `json:"action_label"`
	TargetType     string `json:"target_type"`
	TargetId       string `json:"target_id"`
	TargetName     string `json:"target_name"`
	Content        string `json:"content"`
	Result         string `json:"result"`
	Message        string `json:"message"`
	UserOptLogTime int64  `json:"user_opt_log_time"`
}

// OptLogList 分页查询执行日志（POST /api/v1/user/optlog）。
// 所有已登录操作员可读；查询本身不写日志。
func (h *Handler) OptLogList(c *gin.Context) {
	var params struct {
		Page     int    `json:"page"`
		PageSize int    `json:"page_size"`
		Username string `json:"username"`
		Action   string `json:"action"`
		Keyword  string `json:"keyword"`
		Start    int64  `json:"start"`
		End      int64  `json:"end"`
	}
	c.ShouldBindJSON(&params)

	page, err := model.QueryAuditLogs(model.AuditQuery{
		Page:     params.Page,
		PageSize: params.PageSize,
		Username: params.Username,
		Action:   params.Action,
		Keyword:  params.Keyword,
		Start:    params.Start,
		End:      params.End,
	})
	if err != nil {
		h.log(c.FullPath(), "查询执行日志失败！"+err.Error())
		failJSON(c, 500, "查询执行日志失败")
		return
	}

	items := make([]optLogItem, 0, len(page.Items))
	for _, row := range page.Items {
		items = append(items, optLogItem{
			Id:             row.Id,
			Username:       row.Username,
			Ip:             row.Ip,
			Action:         row.Action,
			ActionLabel:    model.AuditActionLabel(row.Action),
			TargetType:     row.TargetType,
			TargetId:       row.TargetId,
			TargetName:     row.TargetName,
			Content:        row.Content,
			Result:         row.Result,
			Message:        row.Message,
			UserOptLogTime: row.UserOptLogTime,
		})
	}
	c.JSON(200, gin.H{
		"code":    200,
		"message": "查询数据成功",
		"data": gin.H{
			"total":   page.Total,
			"items":   items,
			"actions": model.AuditActions,
		},
	})
}

// OptLogClear 清空执行日志（POST /api/v1/user/optlog/clear，仅管理员）。
// 删除全部记录后写入一条 log_clear 墓碑，清空动作本身可审计。
func (h *Handler) OptLogClear(c *gin.Context) {
	if !h.requirePerm(c, PermLogDanger) {
		return
	}
	if err := model.ClearAuditLogs(h.currentUser(c), c.ClientIP()); err != nil {
		h.log(c.FullPath(), "清空执行日志失败！"+err.Error())
		failJSON(c, 500, "清空执行日志失败")
		return
	}
	okJSON(c, "清空执行日志成功！")
}
