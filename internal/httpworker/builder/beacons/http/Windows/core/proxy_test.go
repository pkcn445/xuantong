package core

import (
	"io"
	"net"
	"testing"
	"time"
)

// 本文件是 0xB5 六段内容 / open 控制帧 / 0xB6 中继内容解析，以及中继字节泵的
// 纯逻辑单测。四棵模板树共享同一份（测试不依赖 module 导入名），由各树自己的
// go test 执行。

const testProxyKey = "0123456789abcdef"

// TestParseProxyTask 覆盖 0xB5 六段解析、旧四段兼容与各类非法内容。
func TestParseProxyTask(t *testing.T) {
	cases := []struct {
		name          string
		content       string
		wantMode      string
		wantTransport string
		wantTarget    string
		wantHostPort  string
		wantErr       bool
	}{
		{
			name:          "旧四段缺省 port/direct",
			content:       "ws://10.0.0.9:27006/r|" + testProxyKey + "|127.0.0.1:3389|fwd-1",
			wantMode:      proxyModePort,
			wantTransport: proxyTransportDirect,
			wantTarget:    "127.0.0.1:3389",
		},
		{
			name:          "六段固定目标",
			content:       "ws://10.0.0.9:27006/r|" + testProxyKey + "|127.0.0.1:3389|fwd-1|port|direct",
			wantMode:      proxyModePort,
			wantTransport: proxyTransportDirect,
			wantTarget:    "127.0.0.1:3389",
		},
		{
			name:          "六段动态目标",
			content:       "ws://10.0.0.9:27006/r|" + testProxyKey + "|-|fwd-2|socks5|direct",
			wantMode:      proxyModeSOCKS5,
			wantTransport: proxyTransportDirect,
			wantTarget:    "-",
		},
		{
			name:          "动态目标回落固定目标",
			content:       "ws://1.2.3.4:27006/r|" + testProxyKey + "|10.0.0.5:445|fwd-3|socks5",
			wantMode:      proxyModeSOCKS5,
			wantTransport: proxyTransportDirect,
			wantTarget:    "10.0.0.5:445",
		},
		{
			name:          "横向传输取控制地址 host:port",
			content:       "ws://10.0.0.9:27006/r?type=t|" + testProxyKey + "|-|fwd-4|socks5|lateral",
			wantMode:      proxyModeSOCKS5,
			wantTransport: proxyTransportLateral,
			wantTarget:    "-",
			wantHostPort:  "10.0.0.9:27006",
		},
		{
			name:    "wss 横向不支持",
			content: "wss://10.0.0.9:27006/r|" + testProxyKey + "|-|fwd-5|socks5|lateral",
			wantErr: true,
		},
		{
			name:    "段数不足",
			content: "ws://h|" + testProxyKey + "|1.2.3.4:80",
			wantErr: true,
		},
		{
			name:    "key 长度非法",
			content: "ws://h|short|1.2.3.4:80|fwd-1",
			wantErr: true,
		},
		{
			name:    "控制地址协议非法",
			content: "http://h|" + testProxyKey + "|1.2.3.4:80|fwd-1",
			wantErr: true,
		},
		{
			name:    "固定目标非法",
			content: "ws://h|" + testProxyKey + "|noport|fwd-1",
			wantErr: true,
		},
		{
			name:    "未知目标模式",
			content: "ws://h|" + testProxyKey + "|1.2.3.4:80|fwd-1|bogus",
			wantErr: true,
		},
		{
			name:    "未知数据面传输",
			content: "ws://h|" + testProxyKey + "|1.2.3.4:80|fwd-1|port|bogus",
			wantErr: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			task, err := parseProxyTask(c.content)
			if c.wantErr {
				if err == nil {
					t.Fatalf("应报错，实际解析成功：%+v", task)
				}
				return
			}
			if err != nil {
				t.Fatalf("解析失败：%v", err)
			}
			if task.mode != c.wantMode || task.transport != c.wantTransport || task.target != c.wantTarget {
				t.Fatalf("解析结果不符：%+v", task)
			}
			if task.lateralHostPort != c.wantHostPort {
				t.Fatalf("横向 host:port 不符：%q", task.lateralHostPort)
			}
		})
	}
}

// TestParseProxyOpenFrame 覆盖 open 控制帧的两种段布局（口径见设计 §3）。
func TestParseProxyOpenFrame(t *testing.T) {
	cases := []struct {
		name      string
		frame     string
		mode      string
		wantToken string
		wantKey   string
		wantDest  string
		wantVer   int
		wantErr   bool
	}{
		{
			name:      "port 三段旧格式",
			frame:     "open|tok-1|00112233445566778899aabbccddeeff",
			mode:      proxyModePort,
			wantToken: "tok-1",
			wantKey:   "00112233445566778899aabbccddeeff",
		},
		{
			name:      "port 四段带密文版本",
			frame:     "open|tok-1|00112233445566778899aabbccddeeff|3",
			mode:      proxyModePort,
			wantToken: "tok-1",
			wantKey:   "00112233445566778899aabbccddeeff",
			wantVer:   3,
		},
		{
			name:      "socks5 动态目标",
			frame:     "open|tok-2|00112233445566778899aabbccddeeff|10.0.0.9:3389",
			mode:      proxyModeSOCKS5,
			wantToken: "tok-2",
			wantKey:   "00112233445566778899aabbccddeeff",
			wantDest:  "10.0.0.9:3389",
		},
		{
			name:      "socks5 动态目标加密文版本",
			frame:     "open|tok-2|00112233445566778899aabbccddeeff|10.0.0.9:3389|3",
			mode:      proxyModeSOCKS5,
			wantToken: "tok-2",
			wantKey:   "00112233445566778899aabbccddeeff",
			wantDest:  "10.0.0.9:3389",
			wantVer:   3,
		},
		{
			name:      "socks5 空目标回落固定目标",
			frame:     "open|tok-3|00112233445566778899aabbccddeeff||3",
			mode:      proxyModeSOCKS5,
			wantToken: "tok-3",
			wantKey:   "00112233445566778899aabbccddeeff",
			wantVer:   3,
		},
		{name: "空帧", frame: "", mode: proxyModePort, wantErr: true},
		{name: "令牌缺失", frame: "open||key", mode: proxyModePort, wantErr: true},
		{name: "key 缺失", frame: "open|tok|", mode: proxyModePort, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fo, err := parseProxyOpenFrame(c.frame, c.mode)
			if c.wantErr {
				if err == nil {
					t.Fatalf("应报错，实际解析成功：%+v", fo)
				}
				return
			}
			if err != nil {
				t.Fatalf("解析失败：%v", err)
			}
			if fo.token != c.wantToken || fo.streamKey != c.wantKey || fo.target != c.wantDest || fo.cipherVer != c.wantVer {
				t.Fatalf("解析结果不符：%+v", fo)
			}
		})
	}
}

// TestProxyWSHostPort 覆盖横向传输的 host:port 提取与 wss 拒绝。
func TestProxyWSHostPort(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "ws://10.0.0.9:27006/proxy/uuid", want: "10.0.0.9:27006"},
		{in: "ws://10.0.0.9/proxy/uuid", want: "10.0.0.9:80"},
		{in: "ws://[::1]:27006/x", want: "[::1]:27006"},
		{in: "wss://10.0.0.9:27006/x", wantErr: true},
		{in: "http://10.0.0.9:27006/x", wantErr: true},
	}
	for _, c := range cases {
		got, err := proxyWSHostPort(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("%q 应报错，实际得到 %q", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Fatalf("%q 解析不符：%q %v", c.in, got, err)
		}
	}
}

// TestValidateProxyTarget 覆盖目标格式校验。
func TestValidateProxyTarget(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:3389", "[::1]:445", "example.local:8080"} {
		if err := validateProxyTarget(ok); err != nil {
			t.Fatalf("%q 应合法：%v", ok, err)
		}
	}
	for _, bad := range []string{"", "noport", "host:", ":80", "host:0", "host:70000", "a:b:80"} {
		if err := validateProxyTarget(bad); err == nil {
			t.Fatalf("%q 应非法", bad)
		}
	}
}

// TestParseLateralRelayTask 覆盖 0xB6 ws 形式、stream 两种写法与非法内容。
func TestParseLateralRelayTask(t *testing.T) {
	cases := []struct {
		name          string
		content       string
		wantForm      string
		wantLinkID    string
		wantTransport string
		wantDirection string
		wantAddress   string
		wantTimeout   int
		wantRetry     int
		wantErr       bool
	}{
		{
			name:          "ws 形式",
			content:       "xtl1|ws|ws://h/relay|relay-key|link-1|tcp|bind|10.0.0.5:4444|900|7",
			wantForm:      lateralRelayFormWS,
			wantLinkID:    "link-1",
			wantTransport: "tcp",
			wantDirection: "bind",
			wantAddress:   "10.0.0.5:4444",
			wantTimeout:   900,
			wantRetry:     7,
		},
		{
			name:          "ws 形式缺省重试",
			content:       "xtl1|ws|ws://h/relay|rk|l|smb|reverse|\\\\t\\pipe\\p|600",
			wantForm:      lateralRelayFormWS,
			wantLinkID:    "l",
			wantTransport: "smb",
			wantDirection: "reverse",
			wantAddress:   "\\\\t\\pipe\\p",
			wantTimeout:   600,
			wantRetry:     5,
		},
		{
			name:          "stream 九段（第 3 段占位 -）",
			content:       "xtl1|stream|-|link-2|tcp|reverse|10.0.0.9:4444|600|5",
			wantForm:      lateralRelayFormStream,
			wantLinkID:    "link-2",
			wantTransport: "tcp",
			wantDirection: "reverse",
			wantAddress:   "10.0.0.9:4444",
			wantTimeout:   600,
			wantRetry:     5,
		},
		{
			name:          "stream 八段兼容写法",
			content:       "xtl1|stream|link-3|smb|bind|\\\\10.0.0.9\\pipe\\x1|700|5",
			wantForm:      lateralRelayFormStream,
			wantLinkID:    "link-3",
			wantTransport: "smb",
			wantDirection: "bind",
			wantAddress:   "\\\\10.0.0.9\\pipe\\x1",
			wantTimeout:   700,
			wantRetry:     5,
		},
		{name: "前缀非法", content: "bad1|ws|a|b|c|d|e|f|g", wantErr: true},
		{name: "ws 段数不足", content: "xtl1|ws|a", wantErr: true},
		{name: "stream 段数不足", content: "xtl1|stream|a|b|c", wantErr: true},
		{name: "未知载体形式", content: "xtl1|magic|a|b|c|d|e|f|g", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			task, err := parseLateralRelayTask(c.content)
			if c.wantErr {
				if err == nil {
					t.Fatalf("应报错，实际解析成功：%+v", task)
				}
				return
			}
			if err != nil {
				t.Fatalf("解析失败：%v", err)
			}
			if task.form != c.wantForm || task.linkID != c.wantLinkID ||
				task.transport != c.wantTransport || task.direction != c.wantDirection ||
				task.address != c.wantAddress || task.timeout != c.wantTimeout || task.retry != c.wantRetry {
				t.Fatalf("解析结果不符：%+v", task)
			}
		})
	}
}

// TestPumpLateralStream 用 net.Pipe 假链路验证 stream 形式中继的双向搬运与
// stop 关闭语义。
func TestPumpLateralStream(t *testing.T) {
	relayLocal, relayPeer := net.Pipe()
	leafLocal, leafPeer := net.Pipe()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		pumpLateralStream(relayLocal, leafLocal, stop)
		close(done)
	}()
	defer func() {
		_ = relayPeer.Close()
		_ = leafPeer.Close()
	}()

	readInto := func(conn net.Conn, want string) {
		t.Helper()
		buf := make([]byte, len(want))
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := io.ReadFull(conn, buf); err != nil {
			t.Fatalf("读取 %q 失败：%v", want, err)
		}
		if string(buf) != want {
			t.Fatalf("读到 %q，期望 %q", buf, want)
		}
	}
	writeAll := func(conn net.Conn, data string) {
		go func() { _, _ = conn.Write([]byte(data)) }()
	}

	// 叶子 → 中继：模拟叶子侧链路字节经父级搬给监听器中继。
	writeAll(leafPeer, "leaf-to-relay")
	readInto(relayPeer, "leaf-to-relay")
	// 中继 → 叶子：反方向。
	writeAll(relayPeer, "relay-to-leaf")
	readInto(leafPeer, "relay-to-leaf")

	close(stop)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stop 后中继泵未退出")
	}
}
