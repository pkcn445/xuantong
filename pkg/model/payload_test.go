package model

import "testing"

func TestPayloadArtifactLatest(t *testing.T) {
	setupStatDB(t)

	old := NewPayloadArtifact("listener-a", "file-a", "windows", "windows", "shellcode.hex", 100, "old", "admin", 100)
	if err := DB.Create(old).Error; err != nil {
		t.Fatalf("写入旧产物失败：%v", err)
	}
	latest := NewPayloadArtifact("listener-a", "file-b", "windows", "windows", "shellcode.hex", 200, "new", "admin", 200)
	if err := DB.Create(latest).Error; err != nil {
		t.Fatalf("写入新产物失败：%v", err)
	}
	// 其他 kind 与监听器不应干扰最新 windows 解析。
	if err := DB.Create(NewPayloadArtifact("listener-a", "file-b", "stager", "stager", "shellcode.hex", 50, "s", "admin", 300)).Error; err != nil {
		t.Fatalf("写入 stager 记录失败：%v", err)
	}
	if err := DB.Create(NewPayloadArtifact("listener-b", "file-a", "windows", "windows", "shellcode.hex", 300, "other", "admin", 400)).Error; err != nil {
		t.Fatalf("写入其他监听器记录失败：%v", err)
	}

	got, err := LatestPayloadArtifact("listener-a", "windows")
	if err != nil {
		t.Fatalf("读取最新产物失败：%v", err)
	}
	if got.Id != latest.Id {
		t.Fatalf("最新产物 = %s，期望 %s", got.Id, latest.Id)
	}
	if _, err := LatestPayloadArtifact("listener-z", "windows"); err == nil {
		t.Fatal("不存在的监听器应返回错误")
	}
}

func TestAuditActionInjectShellcodeLabel(t *testing.T) {
	if got := AuditActionLabel(AuditActionInjectShellcode); got != "注入 Shellcode" {
		t.Fatalf("标签 = %q", got)
	}
}
