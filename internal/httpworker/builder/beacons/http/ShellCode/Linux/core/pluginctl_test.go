package core

import (
	"encoding/json"
	"strings"
	"testing"
)

// 运行中插件登记：list 报告编号/类型/阶段，kill 触发终止，已结束的编号幂等。
func TestPluginRegistryListAndKill(t *testing.T) {
	cancelled := false
	r := registerPlugin("elf", "sh", func() bool { cancelled = true; return true })
	defer unregisterPlugin(r.id)

	var doc struct {
		Running []struct {
			ID    uint32 `json:"id"`
			Kind  string `json:"kind"`
			Entry string `json:"entry"`
			Phase string `json:"phase"`
		} `json:"running"`
	}
	raw := pluginListJSON()
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("list 结果不是合法 JSON：%v（%q）", err, raw)
	}
	found := false
	for _, e := range doc.Running {
		if e.ID == r.id && e.Kind == "elf" && e.Entry == "sh" && e.Phase == "running" {
			found = true
		}
	}
	if !found {
		t.Fatalf("list 结果缺少登记条目 #%d：%q", r.id, raw)
	}

	if msg := killPlugin(r.id); !strings.Contains(msg, "终止信号已发出") || !cancelled {
		t.Fatalf("kill 未触发终止：%q（cancelled=%v）", msg, cancelled)
	}
	unregisterPlugin(r.id)
	if msg := killPlugin(r.id); !strings.Contains(msg, "无此插件或已结束") {
		t.Fatalf("已结束编号的 kill 应为幂等文案：%q", msg)
	}
}
