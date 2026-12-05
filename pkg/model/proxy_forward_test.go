package model

import "testing"

// TestNormalizeProxyForwardModes 断言模式矩阵的归一与校验口径（worker 侧唯一判定）。
func TestNormalizeProxyForwardModes(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		exit    string
		relay   string
		want    [3]string
		wantErr bool
	}{
		{"全缺省", "", "", "", [3]string{"port", "beacon", "direct"}, false},
		{"显式存量", "port", "beacon", "direct", [3]string{"port", "beacon", "direct"}, false},
		{"socks5 worker", "socks5", "worker", "", [3]string{"socks5", "worker", "direct"}, false},
		{"socks5 upstream", "socks5", "upstream", "direct", [3]string{"socks5", "upstream", "direct"}, false},
		{"lateral 仅 beacon", "port", "beacon", "lateral", [3]string{"port", "beacon", "lateral"}, false},
		{"目标模式非法", "http", "", "", [3]string{}, true},
		{"出口模式非法", "port", "relay", "", [3]string{}, true},
		{"传输方式非法", "port", "beacon", "quic", [3]string{}, true},
		{"lateral 配 worker 出口非法", "port", "worker", "lateral", [3]string{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mode, exit, relay, err := NormalizeProxyForwardModes(tc.mode, tc.exit, tc.relay)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("期望报错，实际 mode=%q exit=%q relay=%q", mode, exit, relay)
				}
				return
			}
			if err != nil {
				t.Fatalf("归一失败：%v", err)
			}
			if got := [3]string{mode, exit, relay}; got != tc.want {
				t.Fatalf("归一结果 = %v，期望 %v", got, tc.want)
			}
		})
	}
}

// TestProxyForwardApplyModeDefaults 断言存量记录（模式列为空）读取时归一为缺省值。
func TestProxyForwardApplyModeDefaults(t *testing.T) {
	f := &ProxyForward{}
	f.ApplyModeDefaults()
	if f.Mode != ProxyForwardModePort || f.ExitMode != ProxyForwardExitBeacon || f.RelayTransport != ProxyForwardRelayDirect {
		t.Fatalf("存量记录归一错误：%+v", f)
	}
	if f.RequiresBeacon() != true || f.IsSocks5() {
		t.Fatalf("存量记录应视为固定目标 + 后门出口：%+v", f)
	}

	socks := &ProxyForward{Mode: ProxyForwardModeSocks5, ExitMode: ProxyForwardExitWorker}
	socks.ApplyModeDefaults()
	if socks.Target != "-" {
		t.Fatalf("SOCKS5 转发的目标段应归一为 -，实际 %q", socks.Target)
	}
	if socks.RequiresBeacon() || !socks.IsSocks5() {
		t.Fatalf("worker 出口不应依赖后门：%+v", socks)
	}
}

// TestProxyForwardRequiresBeacon 断言三种出口的「是否依赖后门」判定。
func TestProxyForwardRequiresBeacon(t *testing.T) {
	cases := map[string]bool{
		ProxyForwardExitBeacon:   true,
		ProxyForwardExitWorker:   false,
		ProxyForwardExitUpstream: false,
		"":                       true, // 空串按缺省 beacon
	}
	for exit, want := range cases {
		f := ProxyForward{ExitMode: exit}
		if got := f.RequiresBeacon(); got != want {
			t.Errorf("exit_mode=%q RequiresBeacon() = %v，期望 %v", exit, got, want)
		}
	}
}
