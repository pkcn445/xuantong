package lateral

import "context"

type linkIDKey struct{}

// WithLinkID 把链路标识注入虚拟连接的请求上下文。
func WithLinkID(ctx context.Context, linkID string) context.Context {
	return context.WithValue(ctx, linkIDKey{}, linkID)
}

// LinkIDFromContext 取出虚拟连接的链路标识；直连连接返回空。
func LinkIDFromContext(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(linkIDKey{}).(string)
	return v, ok && v != ""
}
