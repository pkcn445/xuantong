// Package webui 把控制台前端资源内嵌进 master 二进制。
//
// 前端产物由 Vite 构建到 web-client/dist，构建脚本（build/scripts/frontend.sh）
// 再同步到本包的 dist/ 目录，编译 master 时由 go:embed 打进二进制。
// 控制台因此只依赖一个可执行文件：发版包不必再带一份前端目录，也不会出现
// "二进制与磁盘上的前端产物版本错位"。
package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

// dist 是前端构建产物目录：构建脚本把 web-client/dist 同步到这里，
// 编译 master 时被 embed 打进二进制。仓库里只保留一个占位文件，
// 保证不构建前端也能编译出 master（那种二进制会显示提示页）。
//
//go:embed all:dist
var embedded embed.FS

// Assets 返回内嵌的前端资源。
//
// ok=false 表示二进制里没有前端产物（编译 master 之前没构建前端）。
// 调用方应据此给运维明确提示，而不是让控制台变成一片 404。
func Assets() (http.FileSystem, bool) {
	return AssetsFrom(embedded, "dist")
}

// AssetsFrom 从给定文件系统的子目录里取前端资源。
//
// 与 Assets 走同一套语义（index.html 存在才算有产物、目录语义对齐 http.Dir），
// 只是资源来源不同：测试用它拿临时目录当产物源，核对内嵌前后的行为一致。
func AssetsFrom(root fs.FS, dir string) (http.FileSystem, bool) {
	sub, err := fs.Sub(root, dir)
	if err != nil {
		return nil, false
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil, false
	}
	return assetsFS{http.FS(sub)}, true
}

// assetsFS 让内嵌文件系统与 http.Dir 的行为一致。
//
// http.Dir.Open("") 会打开根目录（gin 的静态路由对 "/<console_path>" 会传空
// 路径，靠它做 301 跳转到带斜杠的首页）；fs.FS 不接受空路径
// （fs.ValidPath 拒绝），不对齐会让控制台首页 404。
type assetsFS struct {
	fs http.FileSystem
}

func (a assetsFS) Open(name string) (http.File, error) {
	if name == "" {
		name = "/"
	}
	return a.fs.Open(name)
}

// NotBuiltPage 是"二进制里没有前端产物"时控制台显示的提示页。
//
// 这种情况只出现在直接 `go build ./cmd/master`、且编译前没构建前端时；
// 正式发版链路（build.sh frontend → backend）不会出现。
const NotBuiltPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>玄同控制台 - 前端资源未内嵌</title>
<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
background:#0d1117;color:#c9d1d9;font-family:system-ui,-apple-system,"Segoe UI",sans-serif}
.card{max-width:640px;padding:32px 40px;border:1px solid #30363d;border-radius:10px;background:#161b22}
h1{margin:0 0 16px;font-size:20px;color:#f0f6fc}
p{margin:8px 0;line-height:1.7}
code{padding:2px 6px;border-radius:4px;background:#21262d;color:#7ee787;
font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13px}
</style>
</head>
<body>
<div class="card">
<h1>控制台前端资源未内嵌</h1>
<p>当前 master 二进制里没有编译期嵌入的前端产物，控制台界面不可用。</p>
<p>先构建前端，再重新编译 master：</p>
<p><code>./build.sh frontend</code> 然后 <code>./build.sh backend master</code></p>
</div>
</body>
</html>
`
