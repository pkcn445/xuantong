package webui

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureFrontend 造一份与前端构建产物同形的前端目录。
func fixtureFrontend(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>console</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestAssetsEmbeddedOrAbsent 内嵌资源的有无取决于编译前有没有构建前端，
// 两种情况都必须有确定行为：有产物时能取到首页，没产物时明确报告未内嵌。
func TestAssetsEmbeddedOrAbsent(t *testing.T) {
	fsys, ok := Assets()
	if !ok {
		if _, err := embeddedIndex(); err == nil {
			t.Fatal("内嵌目录里存在 index.html，Assets 应报告已内嵌")
		}
		return
	}
	f, err := fsys.Open("/index.html")
	if err != nil {
		t.Fatalf("打开内嵌 index.html 失败：%v", err)
	}
	defer f.Close()
	body, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("读取内嵌 index.html 失败：%v", err)
	}
	if len(body) == 0 {
		t.Fatal("内嵌 index.html 是空文件")
	}
}

// TestAssetsFromWithIndex 有 index.html 才算前端产物：少了它，控制台只有一个
// 空壳，必须让调用方知道。
func TestAssetsFromWithIndex(t *testing.T) {
	dir := fixtureFrontend(t)
	fsys, ok := AssetsFrom(os.DirFS(dir), ".")
	if !ok {
		t.Fatal("有 index.html 时应报告已内嵌")
	}
	f, err := fsys.Open("/index.html")
	if err != nil {
		t.Fatalf("打开 index.html 失败：%v", err)
	}
	defer f.Close()
	body, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("读取 index.html 失败：%v", err)
	}
	if !strings.Contains(string(body), "console") {
		t.Fatalf("读到的不是 index.html 的内容：%q", body)
	}
}

// TestAssetsFromWithoutIndex 目录里没有 index.html 时不算前端产物。
func TestAssetsFromWithoutIndex(t *testing.T) {
	dir := t.TempDir()
	if _, ok := AssetsFrom(os.DirFS(dir), "."); ok {
		t.Fatal("没有 index.html 时不应报告已内嵌")
	}
}

// TestAssetsEmptyNameOpensRoot gin 的静态路由对 "/<console_path>" 会传空路径，
// 内嵌文件系统必须像 http.Dir 那样把空路径解析成根目录，否则控制台首页 404。
func TestAssetsEmptyNameOpensRoot(t *testing.T) {
	fsys, ok := AssetsFrom(os.DirFS(fixtureFrontend(t)), ".")
	if !ok {
		t.Fatal("临时目录里的前端产物应能作为资源源")
	}
	f, err := fsys.Open("")
	if err != nil {
		t.Fatalf("空路径应能打开根目录：%v", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatalf("读取根目录属性失败：%v", err)
	}
	if !st.IsDir() {
		t.Fatal("空路径应解析到根目录")
	}
}

// TestAssetsRejectsTraversal 路径穿越必须被拒绝：资源文件系统只接受合法的
// fs 路径，控制台不能被用来读二进制里的其它文件。
func TestAssetsRejectsTraversal(t *testing.T) {
	fsys, ok := AssetsFrom(os.DirFS(fixtureFrontend(t)), ".")
	if !ok {
		t.Fatal("临时目录里的前端产物应能作为资源源")
	}
	for _, name := range []string{"/../master.json", "/assets/../../go.mod", "/./../../etc/passwd"} {
		if f, err := fsys.Open(name); err == nil {
			f.Close()
			t.Fatalf("路径 %q 应被拒绝", name)
		}
	}
}

// TestNotBuiltPageHasReason 提示页要写清原因与补救办法，不能只是一张白页。
func TestNotBuiltPageHasReason(t *testing.T) {
	if !strings.Contains(NotBuiltPage, "前端资源未内嵌") {
		t.Fatal("提示页应说明前端资源未内嵌")
	}
	if !strings.Contains(NotBuiltPage, "./build.sh frontend") {
		t.Fatal("提示页应给出补救命令")
	}
}

// embeddedIndex 直接查内嵌目录里有没有 index.html（不经 Assets，便于区分
// "没内嵌" 与 "内嵌了但打不开"）。
func embeddedIndex() (fs.File, error) {
	return embedded.Open("dist/index.html")
}
