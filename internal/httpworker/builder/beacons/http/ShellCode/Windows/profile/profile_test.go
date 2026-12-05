package profile

import (
	"testing"
	"time"
)

func TestURL(t *testing.T) {
	p := Profile{MountPrefix: "/assets", TimeoutSeconds: 30}
	if got, want := p.URL("1.2.3.4", "27001", "", "/r1"), "http://1.2.3.4:27001/assets/r1"; got != want {
		t.Fatalf("URL = %q，期望 %q", got, want)
	}
	p.TLSEnabled = true
	if got, want := p.URL("1.2.3.4", "27001", "", "/r1"), "https://1.2.3.4:27001/assets/r1"; got != want {
		t.Fatalf("URL = %q，期望 %q", got, want)
	}
	if got, want := p.URL("1.2.3.4", "27001", "cdn.example.com", "/r1"), "https://cdn.example.com/assets/r1"; got != want {
		t.Fatalf("YUN URL = %q，期望 %q", got, want)
	}
}

func TestEncodeDecode(t *testing.T) {
	data := []byte{0, 1, 2, 250, 255}
	for _, enc := range []string{"base64", "base64url", "hex"} {
		p := Profile{Encoding: enc}
		got, err := p.Decode(p.Encode(data))
		if err != nil || string(got) != string(data) {
			t.Fatalf("%s 往返失败: %v", enc, err)
		}
	}
}

func TestSleepDelay(t *testing.T) {
	p := Profile{SleepSeconds: 60, JitterPercent: 0}
	if got := p.SleepDelay(); got != 60 {
		t.Fatalf("jitter=0 时 sleep = %d", got)
	}
	p.JitterPercent = 20
	for i := 0; i < 100; i++ {
		got := p.SleepDelay()
		if got < 60 || got > 72 {
			t.Fatalf("sleep = %d，期望 60–72", got)
		}
	}
}

func TestBeaconIDStable(t *testing.T) {
	p := Profile{}
	a := p.BeaconID("0123456789abcdef0123456789abcdef")
	b := p.BeaconID("0123456789abcdef0123456789abcdef")
	if a != b || len(a) != 32 {
		t.Fatalf("beacon id 不稳定: %q %q", a, b)
	}
	c := p.BeaconID("ffffffffffffffffffffffffffffffff")
	if c == a {
		t.Fatal("不同 salt 应得到不同 beacon id")
	}
}

func TestWorkingHours(t *testing.T) {
	p := Profile{WorkStartMin: 9 * 60, WorkEndMin: 18 * 60, WorkDaysMask: 1 << 1}
	monday10 := time.Date(2026, 11, 9, 10, 0, 0, 0, time.Local) // 周一
	if !p.InWorkingHours(monday10) {
		t.Fatal("周一 10:00 应在工作窗口内")
	}
	sunday10 := time.Date(2026, 11, 8, 10, 0, 0, 0, time.Local)
	if p.InWorkingHours(sunday10) {
		t.Fatal("周日不应在工作窗口内")
	}
}

func TestKillDateReached(t *testing.T) {
	p := Profile{KillUnix: 1000}
	if p.KillDateReached(time.Unix(999, 0)) {
		t.Fatal("kill date 之前不应退出")
	}
	if !p.KillDateReached(time.Unix(1000, 0)) {
		t.Fatal("kill date 到期应退出")
	}
	if (Profile{}).KillDateReached(time.Now()) {
		t.Fatal("未配置 kill date 时不应退出")
	}
}

func TestBackoff(t *testing.T) {
	p := Profile{RetryBackoffSeconds: 5, RetryBackoffMaxSeconds: 40}
	if got := p.Backoff(1); got != 5 {
		t.Fatalf("Backoff(1) = %d", got)
	}
	if got := p.Backoff(10); got != 40 {
		t.Fatalf("Backoff 应封顶 40，实际 %d", got)
	}
}

// 后缀选取必须覆盖整个池，且不得选到池外的值。
func TestPickSuffix(t *testing.T) {
	p := Profile{}
	if got := p.PickSuffix(nil); got != "" {
		t.Fatalf("空池应返回空串，实际 %q", got)
	}
	pool := []string{"jquery.min.js", "app.css"}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		s := p.PickSuffix(pool)
		if s != pool[0] && s != pool[1] {
			t.Fatalf("选到池外后缀 %q", s)
		}
		seen[s] = true
	}
	if len(seen) != len(pool) {
		t.Fatalf("后缀选取未覆盖整个池：%v", seen)
	}
}

// URLWithSuffix 在路由后追加后缀；池为空时不追加。
func TestURLWithSuffix(t *testing.T) {
	p := Profile{MountPrefix: "/assets"}
	pool := []string{"a.js", "b.css"}
	for i := 0; i < 50; i++ {
		got := p.URLWithSuffix("1.2.3.4", "27001", "", "/r1", pool)
		if got != "http://1.2.3.4:27001/assets/r1/a.js" && got != "http://1.2.3.4:27001/assets/r1/b.css" {
			t.Fatalf("URL = %q，形状不对", got)
		}
	}
	if got, want := p.URLWithSuffix("1.2.3.4", "27001", "", "/r1", nil), "http://1.2.3.4:27001/assets/r1"; got != want {
		t.Fatalf("空池 URL = %q，期望 %q", got, want)
	}
}

// URLWithQuery 追加 query 参数；已有 query 时用 & 续接。
func TestURLWithQuery(t *testing.T) {
	p := Profile{}
	if got, want := p.URLWithQuery("http://h/r", "q", "a b"), "http://h/r?q=a+b"; got != want {
		t.Fatalf("URLWithQuery = %q，期望 %q", got, want)
	}
	if got, want := p.URLWithQuery("http://h/r?x=1", "q", "v"), "http://h/r?x=1&q=v"; got != want {
		t.Fatalf("URLWithQuery = %q，期望 %q", got, want)
	}
}
