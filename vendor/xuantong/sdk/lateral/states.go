package lateral

import "strings"

// 链路状态词表（全仓唯一一份）。
//
// 状态由监听器节点维护并通过主机信息与链路列表暴露给 master；master 的拓扑
// 视图按本词表渲染边的状态。第三方实现横向链路可选接口时 MUST 使用这些词，
// 不要自造同义词——词表不一致会让状态在图上无法归类。
const (
	// StatePending 是链路已创建但中继尚未建立（或已断开待重连）的状态。
	StatePending = "pending"
	// StateActive 是链路中继已建立、叶子在线的状态。
	StateActive = "active"
	// StateOffline 是链路曾建立过、当前中继断开的状态。
	StateOffline = "offline"
	// StateClosed 是操作员主动撤销链路的状态。
	StateClosed = "closed"
	// StateExpired 是链路超过待接入时限未建立的状态。
	StateExpired = "expired"
	// StateOrphaned 是父级被移除后代链路失去归属的状态。
	StateOrphaned = "orphaned"
)

// States 是全部合法链路状态，按生命周期顺序。
var States = []string{
	StatePending, StateActive, StateOffline,
	StateClosed, StateExpired, StateOrphaned,
}

// ValidState 判断 s 是否是合法链路状态。
//
// 大小写不敏感；空串不算合法状态（缺省状态由调用方补齐）。
func ValidState(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, one := range States {
		if s == one {
			return true
		}
	}
	return false
}
