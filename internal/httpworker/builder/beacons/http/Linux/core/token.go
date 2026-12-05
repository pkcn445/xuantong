package core

// LateralToken 处理 0xB9（令牌操纵）。令牌操纵是 Windows 专属能力
//（caps 声明 token_ops_v1）；Linux 后门对任何子动作都明确回报不支持，
// 与 0xB4 在 Linux 的降级口径一致。
func LateralToken(newkey, taskType string, taskTime int64, content string) {
	TaskRetInfo(newkey, "Linux暂不支持该功能！", taskTime)
}
