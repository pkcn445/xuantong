#!/bin/bash
# 前端构建：web-client（Vite + Vue 3.5）生产包 -> internal/master/webui/dist
#
# internal/master/webui/dist 是 master 二进制内嵌前端资源的来源
# （见 internal/master/webui/webui.go 的 go:embed）：编译 master 时产物被
# 打进二进制，控制台只依赖单个可执行文件，发版包不再带前端目录。
#
# 因此本步骤必须排在编译 master 之前（release 链路的顺序：frontend -> backend）。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

EMBED_DIR=internal/master/webui/dist

case "${1:-}" in
    -h|--help)
        cat <<'EOF'
用法: frontend.sh

构建 web-client（Vite + Vue 3.5）生产包并同步到 internal/master/webui/dist
（编译 master 时由 go:embed 内嵌进二进制）。
无参数；只有 release 选择包含 master 时才需要前端产物。
EOF
        exit 0
        ;;
    "") ;;
    *) echo "未知参数：$1（-h 查看用法）" >&2; exit 2 ;;
esac

echo "== 构建前端 =="
cd web-client
npm run build
cd "$ROOT"

if [ ! -f web-client/dist/index.html ]; then
    echo "错误：web-client/dist 里没有 index.html，前端构建失败" >&2
    exit 1
fi

# 清掉上一次的前端产物再同步：内嵌目录里残留旧 chunk 不会报错，
# 但会让二进制白白多带一份没人引用的旧资源。
mkdir -p "$EMBED_DIR"
find "$EMBED_DIR" -mindepth 1 ! -name '.gitkeep' -delete
cp -r web-client/dist/. "$EMBED_DIR/"

if [ ! -f "$EMBED_DIR/index.html" ]; then
    echo "错误：$EMBED_DIR 里没有 index.html，同步失败" >&2
    exit 1
fi
echo "== 前端产物已同步到 $EMBED_DIR（编译 master 时内嵌进二进制） =="
