package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// collectResults 取出待发队列里的全部结果。
//
// 没有会话时结果发不出去，全部留在待发队列里，所以队列就是这次任务的完整回执。
func collectResults() []TaskRst {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	return append([]TaskRst(nil), pendingResults...)
}

// TestRenameFailureReportsError 验证重命名失败只回报错误，不再追加一条「重命名成功」。
//
// 结果按令牌回写同一行、后一条覆盖前一条：失败之后再补一条成功，
// 操作员在主机执行日志里看到的就是假的成功，文件其实没改名。
func TestRenameFailureReportsError(t *testing.T) {
	resetPending()
	dir := t.TempDir()
	missing := filepath.Join(dir, "not-exist.txt")

	Rename("beacon", "0xB0", 1001, missing+","+filepath.Join(dir, "renamed.txt"))

	results := collectResults()
	if len(results) != 1 {
		t.Fatalf("重命名失败应只回报一条结果，实际 %d 条：%v", len(results), results)
	}
	if results[0].Time != 1001 {
		t.Fatalf("失败结果应带原任务令牌: %d != 1001", results[0].Time)
	}
	if strings.Contains(results[0].Result, "重命名成功") {
		t.Fatalf("失败时不得回报成功: %s", results[0].Result)
	}
}

// TestMakeDirExistingPathReportsExists 验证目录已存在时回报「已经存在」。
//
// 旧实现的判断方向是反的：路径存在时反而落到 os.Mkdir，回报一句
// mkdir xxx: file exists 的原始错误，「已经存在」只在 stat 因别的原因失败时才出现。
func TestMakeDirExistingPathReportsExists(t *testing.T) {
	resetPending()
	dir := t.TempDir()

	MakeDir("beacon", "0xB1", 1002, dir)

	results := collectResults()
	if len(results) != 1 {
		t.Fatalf("目录已存在应只回报一条结果，实际 %d 条：%v", len(results), results)
	}
	if results[0].Time != 1002 {
		t.Fatalf("结果应带原任务令牌: %d != 1002", results[0].Time)
	}
	if !strings.Contains(results[0].Result, "已经存在") {
		t.Fatalf("目录已存在应回报「已经存在」，实际：%s", results[0].Result)
	}
}

// TestMakeDirCreatesDirectory 验证目录不存在时正常创建并回报成功。
func TestMakeDirCreatesDirectory(t *testing.T) {
	resetPending()
	target := filepath.Join(t.TempDir(), "new-dir")

	MakeDir("beacon", "0xB1", 1003, target)

	results := collectResults()
	if len(results) != 1 {
		t.Fatalf("创建目录应只回报一条结果，实际 %d 条：%v", len(results), results)
	}
	if !strings.Contains(results[0].Result, "创建目录成功") {
		t.Fatalf("创建目录应回报成功，实际：%s", results[0].Result)
	}
	if fi, err := os.Stat(target); err != nil || !fi.IsDir() {
		t.Fatalf("目录未真正创建: %v", err)
	}
}

// TestTargetDirWritableAcceptsReadOnlyAttribute 验证 Windows 目录的「只读」属性不被当成不可写。
//
// Desktop / Documents 等系统目录默认带只读属性，Go 的 os.Stat 会把它映射成 0555；
// 该属性只表示资源管理器定制，不是写权限。修复前 0xA5 投递到这类目录会直接回
// 「目标目录无法访问」，一个字节都不传输。
func TestTargetDirWritableAcceptsReadOnlyAttribute(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatalf("设置只读属性失败：%v", err)
	}
	defer os.Chmod(dir, 0777)
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat 目录失败：%v", err)
	}
	if fi.Mode().Perm()&0200 != 0 {
		t.Skip("当前平台未把只读属性映射为去掉写位（非 Windows）")
	}
	if !targetDirWritable(fi.Mode()) {
		t.Fatalf("带只读属性的可写目录应判为可写，实际被拒：%v", fi.Mode())
	}
}
