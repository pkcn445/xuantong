package sysinfo

import "testing"

func TestParseCPUStat(t *testing.T) {
	text := "cpu  100 0 50 1000 20 0 0 0 0 0\ncpu0 10 0 5 100 2 0 0 0 0 0\n"
	st, ok := parseCPUStat(text)
	if !ok {
		t.Fatal("parseCPUStat 返回失败")
	}
	if st.idle != 1020 {
		t.Fatalf("idle = %d，期望 1020", st.idle)
	}
	if st.total != 1170 {
		t.Fatalf("total = %d，期望 1170", st.total)
	}
}

func TestParseCPUStatMalformed(t *testing.T) {
	if _, ok := parseCPUStat("not a stat file"); ok {
		t.Fatal("异常输入不应解析成功")
	}
	if _, ok := parseCPUStat("cpu  1 2"); ok {
		t.Fatal("字段不足时不应解析成功")
	}
}

func TestParseMeminfo(t *testing.T) {
	text := "MemTotal:       16384000 kB\nMemFree:  1000 kB\nMemAvailable:    8192000 kB\n" +
		"SwapTotal:       2048000 kB\nSwapFree:        1024000 kB\n"
	total, available, swapTotal, swapFree := parseMeminfo(text)
	if total != 16384000 || available != 8192000 || swapTotal != 2048000 || swapFree != 1024000 {
		t.Fatalf("解析结果不符：%d %d %d %d", total, available, swapTotal, swapFree)
	}
}

func TestParseLoadavg(t *testing.T) {
	l1, l5, l15 := parseLoadavg("3.18 2.50 2.10 1/123 4567")
	if l1 != 3.18 || l5 != 2.50 || l15 != 2.10 {
		t.Fatalf("负载解析错误：%v %v %v", l1, l5, l15)
	}
}

func TestParseNetDev(t *testing.T) {
	text := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000 10 0 0 0 0 0 0 1000 10 0 0 0 0 0 0
  eth0: 5000 20 0 0 0 0 0 0 3000 15 0 0 0 0 0 0
`
	got := parseNetDev(text)
	if got["eth0"].rx != 5000 || got["eth0"].tx != 3000 {
		t.Fatalf("eth0 解析错误：%+v", got["eth0"])
	}
	if got["lo"].rx != 1000 || got["lo"].tx != 1000 {
		t.Fatalf("lo 解析错误：%+v", got["lo"])
	}
}

func TestParseDefaultRoute(t *testing.T) {
	text := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	0100000A	0003	0	0	100	00000000	0	0	0
eth0	0000000A	00000000	0001	0	0	100	0000FFFF	0	0	0
`
	if got := parseDefaultRoute(text); got != "eth0" {
		t.Fatalf("默认网卡 = %q，期望 eth0", got)
	}
}

func TestParseMountsFiltersPseudoFS(t *testing.T) {
	text := `/dev/sda1 / ext4 rw,relatime 0 0
proc /proc proc rw,nosuid 0 0
/dev/sda2 /data xfs rw,relatime 0 0
/dev/sda2 /data xfs rw,relatime 0 0
`
	got := parseMounts(text)
	if len(got) != 2 {
		t.Fatalf("挂载点数量 = %d，期望 2：%+v", len(got), got)
	}
	if got[0].mount != "/" || got[0].fs != "ext4" {
		t.Fatalf("第一个挂载点错误：%+v", got[0])
	}
	if got[1].mount != "/data" || got[1].fs != "xfs" {
		t.Fatalf("第二个挂载点错误：%+v", got[1])
	}
}

func TestParseProcStatLine(t *testing.T) {
	text := "1234 (my proc) S 1 1234 1234 0 -1 4194560 100 0 0 0 12 34 0 0 20 0 1 0 12345 1000000 500 18446744073709551615 1 1 0 0 0 0 0 0 0 0 0 0 17 3 0 0 0 0 0\n"
	line, ok := parseProcStatLine(text)
	if !ok {
		t.Fatal("parseProcStatLine 返回失败")
	}
	if line.comm != "my proc" {
		t.Fatalf("comm = %q，期望 my proc", line.comm)
	}
	if line.utime != 12 || line.stime != 34 {
		t.Fatalf("utime/stime = %d/%d，期望 12/34", line.utime, line.stime)
	}
	if line.rss != 500 {
		t.Fatalf("rss = %d，期望 500", line.rss)
	}
}

func TestParseProcStatLineShort(t *testing.T) {
	line, ok := parseProcStatLine("42 (short) S 1")
	if !ok || line.comm != "short" {
		t.Fatalf("短行应保留 comm：%+v ok=%v", line, ok)
	}
	if _, ok := parseProcStatLine("garbage"); ok {
		t.Fatal("无括号输入不应解析成功")
	}
}

func TestParseProcStatus(t *testing.T) {
	text := "Name:\tsvc\nState:\tS (sleeping)\nUid:\t1000\t1000\t1000\t1000\nVmRSS:\t2048 kB\n"
	name, uid, rss := parseProcStatus(text)
	if name != "svc" || uid != "1000" || rss != 2048 {
		t.Fatalf("解析结果不符：%q %q %d", name, uid, rss)
	}
}

func TestParsePasswd(t *testing.T) {
	text := "root:x:0:0:root:/root:/bin/bash\nsvc:x:1000:1000::/home/svc:/bin/sh\n"
	got := parsePasswd(text)
	if got["0"] != "root" || got["1000"] != "svc" {
		t.Fatalf("passwd 解析错误：%+v", got)
	}
}

func TestParseOSRelease(t *testing.T) {
	text := "NAME=\"Ubuntu\"\nVERSION=\"22.04 LTS (Jammy)\"\nPRETTY_NAME=\"Ubuntu 22.04.5 LTS\"\n"
	if got := parseOSRelease(text); got != "Ubuntu 22.04.5 LTS" {
		t.Fatalf("系统名 = %q", got)
	}
	if got := parseOSRelease("NAME=\"Debian\"\nVERSION=\"12\"\n"); got != "Debian 12" {
		t.Fatalf("回退系统名 = %q", got)
	}
}

func TestParseUptimeRoundTrip(t *testing.T) {
	sec := parseUptime("123456.78 9999.00\n")
	if int64(sec) != 123456 {
		t.Fatalf("uptime = %v", sec)
	}
	formatted := formatUptime(sec)
	if formatted != "1d 10:17:36" {
		t.Fatalf("格式化结果 = %q", formatted)
	}
	if got := parseUptimeString(formatted); got != 123456 {
		t.Fatalf("还原秒数 = %d，期望 123456", got)
	}
}

func TestParseCPUInfo(t *testing.T) {
	text := "processor\t: 0\nmodel name\t: Intel Xeon\n\nprocessor\t: 1\nmodel name\t: Intel Xeon\n"
	model, logical := parseCPUInfo(text)
	if model != "Intel Xeon" || logical != 2 {
		t.Fatalf("cpuinfo 解析错误：%q %d", model, logical)
	}
}
