package workersdk

import (
	"net"
	"os"
	"strings"
)

// DefaultPublicAddr 探测本机出口 IP，与监听端口拼成对外可达地址
// （写入后门的公网地址、或写进任务内容的数据面地址）。
func DefaultPublicAddr(listen string) string {
	_, port, err := net.SplitHostPort(listen)
	if err != nil || port == "" {
		return listen
	}
	return net.JoinHostPort(OutboundIP(), port)
}

// BrowserURL 把操作员面地址规范成浏览器可直接使用的绝对 URL。
//
// 配置文件里的 public_addr_api 是 host:port 形态（与后门数据面地址同形，
// 便于两侧复用同一台机器的地址），但浏览器拿到后必须拼成绝对 URL：
// 不带 scheme 的地址会被浏览器的 URL 解析器当成相对路径，解析到页面自己的
// origin 上，请求根本到不了文件节点（表现为跨域失败或拿到伪装页）。
// 已带 scheme 的原样返回（便于将来走 https 反代）。
func BrowserURL(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr
	}
	return "http://" + addr
}

// OutboundIP 通过一次不发包的 UDP 拨号取本机出口 IP。
func OutboundIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "127.0.0.1"
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
		return addr.IP.String()
	}
	return "127.0.0.1"
}

// DefaultName 用主机名做默认 worker 名，清洗掉不适合做标识的字符。
func DefaultName(prefix string) string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return prefix
	}
	if i := strings.IndexByte(host, '.'); i > 0 {
		host = host[:i]
	}
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			return r
		default:
			return -1
		}
	}, host)
	if cleaned == "" {
		return prefix
	}
	return prefix + "-" + cleaned
}
