package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
)

func TestBuildOverview(t *testing.T) {
	got := buildOverview(overviewInput{
		Workers: []model.Worker{
			{Kind: registry.KindListener, LastError: ""},
			{Kind: registry.KindPty, LastError: "节点不可达"},
			{Kind: registry.KindFile, LastError: ""},
		},
		Hosts: []aggregatedHost{
			{Worker: "http-a", OS: "windows", Online: true},
			{Worker: "http-a", OS: "Linux", Online: false},
			{Worker: "http-a", OS: "", Online: true},
		},
		Unavailable: []string{"http-b"},
		TaskTotal:   12,
		TaskToday:   4,
		Builds:      3,
		Trend: trendData{
			Days: []string{"10/29"}, HostsUp: []interface{}{2},
			CmdCount: []interface{}{int64(4)},
		},
		UpdatedAt: 123,
	})

	if got.Stat.Worker.Total != 3 || got.Stat.Worker.Online != 2 || got.Stat.Worker.Offline != 1 {
		t.Fatalf("节点统计错误：%+v", got.Stat.Worker)
	}
	if got.Stat.Worker.ByKind[registry.KindListener] != 1 ||
		got.Stat.Worker.ByKind[registry.KindPty] != 1 ||
		got.Stat.Worker.ByKind[registry.KindFile] != 1 {
		t.Fatalf("节点类型统计错误：%+v", got.Stat.Worker.ByKind)
	}
	if got.Stat.Host.Total != 3 || got.Stat.Host.Online != 2 || got.Stat.Host.Offline != 1 {
		t.Fatalf("主机统计错误：%+v", got.Stat.Host)
	}
	if got.Stat.Session != 2 {
		t.Fatalf("活跃会话 = %d，期望 2", got.Stat.Session)
	}
	if got.Stat.Command.Total != 12 || got.Stat.Command.Today != 4 {
		t.Fatalf("任务统计错误：%+v", got.Stat.Command)
	}
	if got.Stat.Build != 3 {
		t.Fatalf("样本数 = %d，期望 3", got.Stat.Build)
	}
	if got.OSDist["Windows"] != 1 || got.OSDist["Linux"] != 1 || got.OSDist["Other"] != 1 {
		t.Fatalf("OS 分布错误：%+v", got.OSDist)
	}
	if len(got.Unavailable) != 1 || got.Unavailable[0] != "http-b" {
		t.Fatalf("不可达节点错误：%+v", got.Unavailable)
	}
	if got.UpdatedAt != 123 {
		t.Fatalf("更新时间 = %d", got.UpdatedAt)
	}
}

func TestBuildOverviewEmptyUnavailable(t *testing.T) {
	got := buildOverview(overviewInput{})
	if got.Unavailable == nil {
		t.Fatal("不可达节点列表应为空数组而不是 null")
	}
	if got.Stat.Worker.ByKind[registry.KindListener] != 0 {
		t.Fatalf("空输入应初始化三类节点计数：%+v", got.Stat.Worker.ByKind)
	}
}

func TestBuildTrendFillsGapsWithNil(t *testing.T) {
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.Local)
	tasks := map[string]int64{"2026-10-29": 5, "2026-10-27": 2}
	daily := map[string]model.DashboardDaily{
		"2026-10-29": {HostsOnline: 7},
		"2026-10-27": {HostsOnline: 3},
	}
	td := buildTrend(tasks, daily, now)
	if len(td.Days) != 7 || len(td.HostsUp) != 7 || len(td.CmdCount) != 7 {
		t.Fatalf("趋势长度错误：%d/%d/%d", len(td.Days), len(td.HostsUp), len(td.CmdCount))
	}
	if td.Days[6] != "10/29" || td.Days[0] != "10/23" {
		t.Fatalf("日期区间错误：%v", td.Days)
	}
	if td.CmdCount[6] != int64(5) || td.HostsUp[6] != 7 {
		t.Fatalf("今日趋势错误：%v %v", td.CmdCount[6], td.HostsUp[6])
	}
	if td.CmdCount[4] != int64(2) || td.HostsUp[4] != 3 {
		t.Fatalf("10/27 趋势错误：%v %v", td.CmdCount[4], td.HostsUp[4])
	}
	if td.CmdCount[5] != nil || td.HostsUp[5] != nil {
		t.Fatalf("缺失日期应为 null：%v %v", td.CmdCount[5], td.HostsUp[5])
	}
	if td.CmdCount[0] != nil || td.HostsUp[0] != nil {
		t.Fatalf("最早日期应为 null：%v %v", td.CmdCount[0], td.HostsUp[0])
	}
}

func TestOSBucket(t *testing.T) {
	cases := map[string]string{
		"windows": "Windows", "Windows 10": "Windows", "win32": "Windows",
		"linux": "Linux", "Ubuntu": "Linux", "": "Other", "darwin": "Other",
	}
	for input, want := range cases {
		if got := osBucket(input); got != want {
			t.Fatalf("osBucket(%q) = %q，期望 %q", input, got, want)
		}
	}
}

func TestLast7Dates(t *testing.T) {
	now := time.Date(2026, 10, 29, 0, 0, 0, 0, time.Local)
	dates := last7Dates(now)
	if len(dates) != 7 || dates[0] != "2026-10-23" || dates[6] != "2026-10-29" {
		t.Fatalf("日期列表错误：%v", dates)
	}
}

func TestCountOnline(t *testing.T) {
	hosts := []aggregatedHost{{Online: true}, {Online: false}, {Online: true}}
	if got := countOnline(hosts); got != 2 {
		t.Fatalf("在线主机数 = %d，期望 2", got)
	}
}

func TestSysInfoHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/sysinfo", nil)
	h.SysInfo(c)

	var resp struct {
		Code int `json:"code"`
		Data struct {
			Available bool `json:"available"`
			CPU       struct {
				Cores int `json:"cores"`
			} `json:"cpu"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	if resp.Code != 200 {
		t.Fatalf("业务码 = %d，期望 200", resp.Code)
	}
	// 非 Linux 平台 Available 为 false 是预期；Linux 上应返回 CPU 核数。
	if resp.Data.Available && resp.Data.CPU.Cores <= 0 {
		t.Fatalf("资源可用时 CPU 核数应大于 0：%+v", resp.Data)
	}
}
