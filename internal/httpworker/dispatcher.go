package httpworker

import (
	"net/http"
	"sync/atomic"

	"xuantong/internal/httpworker/transport"
	"xuantong/pkg/controlgin"
)

// dispatcher 是控制面的可换引擎。
//
// 塑形配置热改时挂载前缀、HTTP 方法与路由形状都可能变，而 Gin 的路由表在
// 注册后不可改——换配置必须重建引擎。这里用原子指针包住引擎：换指针是原子的，
// 正在处理的请求跑完旧引擎，新请求走新引擎，不需要停机。
type dispatcher struct {
	engine atomic.Value // http.Handler
}

// swap 原子换掉引擎。
func (d *dispatcher) swap(h http.Handler) { d.engine.Store(h) }

// ServeHTTP 把请求交给当前引擎。
func (d *dispatcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, _ := d.engine.Load().(http.Handler)
	if h == nil {
		http.NotFound(w, r)
		return
	}
	h.ServeHTTP(w, r)
}

// remountControlPlane 重建控制面引擎并原子切换。
//
// handler 实例、主机台账与数据库都不变——换的只是路由表。
func remountControlPlane(h transport.Handler, api []string, disp *dispatcher) error {
	app := controlgin.New()
	if err := h.RegisterRoutes(app, api); err != nil {
		return err
	}
	disp.swap(app)
	return nil
}
