package model

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// TestMcpDangerPatternAddDeleteRoundTrip 断言按条增删的往返：追加后出现在
// 清单末尾，删除后消失，且两者都不动服务开关与审批有效期。
func TestMcpDangerPatternAddDeleteRoundTrip(t *testing.T) {
	setupMcpDB(t)
	if err := SaveMcpSetting(true, 900, nil, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	pattern := `mysqldump\s+--all-databases`
	if _, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		return append(current, pattern), nil
	}, "admin"); err != nil {
		t.Fatalf("追加模式失败：%v", err)
	}
	list, err := DangerPatternList()
	if err != nil {
		t.Fatalf("读取清单失败：%v", err)
	}
	if len(list) != 1 || list[0] != pattern {
		t.Fatalf("追加后清单不正确：%v", list)
	}
	setting := GetMcpSetting()
	if !setting.Enabled || setting.ApprovalTtlSeconds != 900 {
		t.Fatalf("追加模式改动了服务配置：%+v", setting)
	}

	if _, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		out := make([]string, 0, len(current))
		for _, item := range current {
			if item != pattern {
				out = append(out, item)
			}
		}
		return out, nil
	}, "admin"); err != nil {
		t.Fatalf("删除模式失败：%v", err)
	}
	list, _ = DangerPatternList()
	if len(list) != 0 {
		t.Fatalf("删除后清单仍有内容：%v", list)
	}
}

// TestMcpDangerPatternDuplicateAndMissing 断言重复追加与删除不存在的模式
// 都返回哨兵错误，且清单不变。
func TestMcpDangerPatternDuplicateAndMissing(t *testing.T) {
	setupMcpDB(t)
	pattern := `shutdown`
	if _, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		return append(current, pattern), nil
	}, "admin"); err != nil {
		t.Fatalf("追加模式失败：%v", err)
	}
	_, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		return nil, ErrMcpDangerPatternDuplicate
	}, "admin")
	if !errors.Is(err, ErrMcpDangerPatternDuplicate) {
		t.Fatalf("重复追加应返回 %v，实际 %v", ErrMcpDangerPatternDuplicate, err)
	}
	_, err = UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		return nil, ErrMcpDangerPatternNotFound
	}, "admin")
	if !errors.Is(err, ErrMcpDangerPatternNotFound) {
		t.Fatalf("删除不存在应返回 %v，实际 %v", ErrMcpDangerPatternNotFound, err)
	}
	list, _ := DangerPatternList()
	if len(list) != 1 || list[0] != pattern {
		t.Fatalf("失败的变更改动了清单：%v", list)
	}
}

// TestMcpDangerPatternCorruptListFailsClosed 断言清单损坏时按条变更
// fail-closed，而整表替换是修复通道。
func TestMcpDangerPatternCorruptListFailsClosed(t *testing.T) {
	setupMcpDB(t)
	// 先让配置行落库，再把坏值写进去（模拟历史脏数据）。
	if err := SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	if err := DB.Model(&McpSetting{}).Where("id = ?", 1).Update("danger_patterns", "not-json").Error; err != nil {
		t.Fatalf("写入坏清单失败：%v", err)
	}
	_, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		return append(current, "x"), nil
	}, "admin")
	if !errors.Is(err, ErrMcpDangerPatternsCorrupt) {
		t.Fatalf("坏清单应 fail-closed，实际 %v", err)
	}
	// 整表替换不读既有内容，能修复。
	if _, err := ReplaceMcpDangerPatterns([]string{"shutdown"}, "admin"); err != nil {
		t.Fatalf("整表替换修复失败：%v", err)
	}
	list, err := DangerPatternList()
	if err != nil {
		t.Fatalf("修复后读取失败：%v", err)
	}
	if len(list) != 1 || list[0] != "shutdown" {
		t.Fatalf("修复后清单不正确：%v", list)
	}
}

// TestMcpDangerPatternEntriesLenient 断言单条非法正则不会让整份清单读不出来。
func TestMcpDangerPatternEntriesLenient(t *testing.T) {
	setupMcpDB(t)
	if _, err := ReplaceMcpDangerPatterns([]string{"shutdown", "([unclosed", "ok"}, "admin"); err == nil {
		t.Fatal("非法正则应被整表替换拒绝")
	}
	// 先让配置行落库，再直接写坏条目（绕过校验），模拟历史存量。
	if err := SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	if err := DB.Model(&McpSetting{}).Where("id = ?", 1).
		Update("danger_patterns", `["shutdown","([unclosed"]`).Error; err != nil {
		t.Fatalf("写入清单失败：%v", err)
	}
	entries, err := DangerPatternEntries()
	if err != nil {
		t.Fatalf("读取清单条目失败：%v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("条目数应为 2，实际 %d", len(entries))
	}
	if !entries[0].Valid || entries[0].Pattern != "shutdown" {
		t.Fatalf("合法条目判定错误：%+v", entries[0])
	}
	if entries[1].Valid || entries[1].Error == "" {
		t.Fatalf("非法条目应标出错误：%+v", entries[1])
	}
}

// TestMcpDangerPatternRowNotExistYet 断言单行配置尚未落库时按条追加会建行。
func TestMcpDangerPatternRowNotExistYet(t *testing.T) {
	setupMcpDB(t)
	var count int64
	if err := DB.Model(&McpSetting{}).Count(&count).Error; err != nil {
		t.Fatalf("统计失败：%v", err)
	}
	if count != 0 {
		t.Fatalf("测试库应还没有配置行，实际 %d 行", count)
	}
	if _, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
		return append(current, "shutdown"), nil
	}, "admin"); err != nil {
		t.Fatalf("追加模式失败：%v", err)
	}
	setting := GetMcpSetting()
	if setting.Enabled {
		t.Fatal("新建的配置行不应默认开启服务")
	}
	if setting.ApprovalTtlSeconds != DefaultMcpApprovalTTLSeconds {
		t.Fatalf("新建的配置行 TTL 应为缺省值，实际 %d", setting.ApprovalTtlSeconds)
	}
	list, _ := DangerPatternList()
	if len(list) != 1 || list[0] != "shutdown" {
		t.Fatalf("追加后清单不正确：%v", list)
	}
}

// TestMcpDangerPatternConcurrentAddNoLostUpdate 断言并发按条追加不丢更新：
// 8 个 goroutine 各加一条，最终 8 条都在。
//
// 这是整表替换语义的回归测试：老实现由调用方提交整份清单，后写的会覆盖
// 先写的，最终只剩一条。
func TestMcpDangerPatternConcurrentAddNoLostUpdate(t *testing.T) {
	setupMcpDB(t)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pattern := fmt.Sprintf(`pattern-%d`, i)
			_, err := UpdateMcpDangerPatterns(func(current []string) ([]string, error) {
				return append(current, pattern), nil
			}, "admin")
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发追加失败：%v", err)
	}
	list, err := DangerPatternList()
	if err != nil {
		t.Fatalf("读取清单失败：%v", err)
	}
	if len(list) != workers {
		t.Fatalf("并发追加丢了更新：期望 %d 条，实际 %d 条（%v）", workers, len(list), list)
	}
}

// TestSaveMcpSettingDoesNotTouchPatternsWhenNil 断言不传清单时不清空既有
// 清单：部分更新不许顺手清掉操作员配的规则。
func TestSaveMcpSettingDoesNotTouchPatternsWhenNil(t *testing.T) {
	setupMcpDB(t)
	pattern := `mysqldump\s+--all-databases`
	if err := SaveMcpSetting(true, 600, &[]string{pattern}, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	if err := SaveMcpSetting(true, 900, nil, "operator"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	list, err := DangerPatternList()
	if err != nil {
		t.Fatalf("读取清单失败：%v", err)
	}
	if len(list) != 1 || list[0] != pattern {
		t.Fatalf("部分更新清空了清单：%v", list)
	}
	setting := GetMcpSetting()
	if setting.ApprovalTtlSeconds != 900 || setting.UpdatedBy != "operator" {
		t.Fatalf("部分更新未生效：%+v", setting)
	}
}

// TestSaveMcpSettingRejectsInvalidPatterns 断言非法清单不落库，既有清单不变。
func TestSaveMcpSettingRejectsInvalidPatterns(t *testing.T) {
	setupMcpDB(t)
	good := []string{"shutdown"}
	if err := SaveMcpSetting(true, 600, &good, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	bad := []string{"([unclosed"}
	if err := SaveMcpSetting(true, 600, &bad, "admin"); err == nil {
		t.Fatal("非法清单应被拒绝")
	} else if !strings.Contains(err.Error(), "合法正则") {
		t.Fatalf("错误信息应说明正则非法，实际 %v", err)
	}
	list, _ := DangerPatternList()
	if len(list) != 1 || list[0] != "shutdown" {
		t.Fatalf("被拒的保存改动了清单：%v", list)
	}
}
