package builder

import (
	"strings"
	"testing"
)

func stagerTestBuilder(data []string) *Builder {
	return &Builder{
		BeaconsDir:     "./beacons",
		Protocol:       "http",
		Control:        []string{"/c2/a0", "/c2/a1", "/c2/a2", "/c2/a3", "/c2/a4", "/c2/a5"},
		Data:           data,
		ResourceServer: "1.2.3.4",
		ResourcePort:   "27003",
	}
}

func TestStagerSourceEmbedsStageRoute(t *testing.T) {
	b := stagerTestBuilder([]string{
		"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6",
	})
	code, err := b.stagerSource()
	if err != nil {
		t.Fatalf("生成 stager 源码失败：%v", err)
	}
	if strings.Contains(code, "ROUTESTRING") {
		t.Fatal("ROUTESTRING 占位符未被替换")
	}
	if !strings.Contains(code, `"/api/v1/c2/r5"`) {
		t.Fatalf("源码未嵌入 RAPI[5] 路由：%s", code[:200])
	}
	if !strings.Contains(code, "1.2.3.4") || !strings.Contains(code, "27003") {
		t.Fatal("源码未嵌入数据面地址/端口")
	}
	// 分段协议的关键字必须在源码里；固定免凭据路径必须彻底消失。
	for _, want := range []string{"X-Stage-Total", "X-Stage-CRC32", "crc32_update"} {
		if !strings.Contains(code, want) {
			t.Fatalf("源码缺少 %q", want)
		}
	}
	for _, banned := range []string{"ROUTESTRING", "/api/v1/getcode", "LEGACY_PATH", "extract_data_field"} {
		if strings.Contains(code, banned) {
			t.Fatalf("源码仍包含已删除的固定拉取路径 %q", banned)
		}
	}
}

func TestStagerSourceRejectsShortRoutes(t *testing.T) {
	b := stagerTestBuilder([]string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4"})
	if _, err := b.stagerSource(); err == nil {
		t.Fatal("数据面路由不足时应报错")
	} else if !strings.Contains(err.Error(), "数据面路由不足") {
		t.Fatalf("错误信息不明确：%v", err)
	}
}
