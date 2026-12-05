#!/usr/bin/env bash
# 编译 hostinfo BOF 并打成玄同插件包。
#
# 产物：
#   dist/stage/hostinfo/main.o   x86-64 COFF 对象
#   dist/hostinfo.zip            插件包（单一顶层目录 hostinfo/，含 config.json 与 main.o）
#
# 打包用玄同插件 SDK 的 pluginbuild，它会校验 config.json 与 COFF 载荷。
set -euo pipefail
cd "$(dirname "$0")"

SDK_ROOT="$(cd ../../.. && pwd)"
CC="${CC:-x86_64-w64-mingw32-gcc}"
OUT="dist"
STAGE="$OUT/stage/hostinfo"

if ! command -v "$CC" >/dev/null 2>&1; then
    echo "找不到 $CC，请先安装 mingw-w64 交叉工具链" >&2
    exit 1
fi

rm -rf "$OUT"
mkdir -p "$STAGE"

"$CC" -c -O2 \
    -fno-stack-protector \
    -fno-asynchronous-unwind-tables -fno-unwind-tables \
    -mno-stack-arg-probe \
    -I "$SDK_ROOT/pluginsdk/include" \
    hostinfo.c -o "$STAGE/main.o"

cp config.json "$STAGE/config.json"

HERE="$(pwd)"
echo "== bofcheck（入口/Beacon 导入/回调类型）=="
(cd "$SDK_ROOT" && go run ./cmd/bofcheck -src "$HERE/$STAGE")

(cd "$SDK_ROOT" && go run ./cmd/pluginbuild build -src "$HERE/$STAGE" -out "$HERE/$OUT/hostinfo.zip")

echo "== 产物信息 =="
file "$STAGE/main.o"
unzip -l "$OUT/hostinfo.zip"
echo "插件包: $(pwd)/$OUT/hostinfo.zip"
