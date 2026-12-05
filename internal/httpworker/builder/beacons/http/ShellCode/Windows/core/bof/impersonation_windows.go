//go:build windows

package bof

// impersonationHook 由后门 core 在启动期注入：把 0xB9 当前活跃的模拟令牌
// 应用到 BOF 入口线程。
//
// 令牌由 core 的专用令牌线程持有，加载器不能反向 import core（会形成循环），
// 因此用回调解耦：hook 在调用线程上完成 ImpersonateLoggedOnUser，并返回
// 恢复函数。加载器只负责在 LockOSThread 之后调用它，保证整段 BOF 执行都
// 在该线程的有效令牌下运行（GetUserNameExW 等线程级 API 因此能看到被冒充
// 身份），执行结束后再 RevertToSelf。
var impersonationHook func() (revert func(), active bool)

// SetImpersonationHook 注册 BOF 入口线程的模拟钩子；应在启动期调用一次。
func SetImpersonationHook(h func() (func(), bool)) {
	impersonationHook = h
}

// applyImpersonation 在 BOF 入口线程上应用当前模拟；无活跃模拟时返回 nil。
func applyImpersonation() func() {
	h := impersonationHook
	if h == nil {
		return nil
	}
	revert, active := h()
	if !active {
		return nil
	}
	return revert
}
