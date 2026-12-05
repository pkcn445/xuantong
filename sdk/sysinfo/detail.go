package sysinfo

import "encoding/json"

// DetailJSON 返回 worker 状态里通用的状态详情：{"system": {...}}。
// 采样失败时仍返回合法 JSON，前端按不可用处理。
func DetailJSON() string {
	raw, err := json.Marshal(map[string]any{"system": Summary()})
	if err != nil {
		return "{}"
	}
	return string(raw)
}
