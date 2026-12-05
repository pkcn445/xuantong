#!/usr/bin/env bash
# 编译 hostinfo ELF 插件并打成玄同插件包。
#
# 产物：
#   dist/stage/hostinfo/main   静态链接的 Linux 可执行文件
#   dist/hostinfo.zip          插件包（单一顶层目录 hostinfo/，含 config.json 与 main）
#
# 优先静态链接，避免目标机 glibc/musl 版本不匹配；动态链接或 PIE 也能经
# /proc/self/fd 执行，但要求目标机的动态加载器与库版本匹配。
set -euo pipefail
cd "$(dirname "$0")"

SDK_ROOT="$(cd ../../.. && pwd)"
OUT="dist"
STAGE="$OUT/stage/hostinfo"
GOARCH="${GOARCH:-amd64}"

rm -rf "$OUT"
mkdir -p "$STAGE"

CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" \
    go build -trimpath -ldflags "-s -w" -o "$STAGE/main" .

cp config.json "$STAGE/config.json"

HERE="$(pwd)"
(cd "$SDK_ROOT" && go run ./cmd/pluginbuild build -src "$HERE/$STAGE" -out "$HERE/$OUT/hostinfo.zip")

echo "== 产物信息 =="
file "$STAGE/main"
unzip -l "$OUT/hostinfo.zip"
echo "插件包: $(pwd)/$OUT/hostinfo.zip"
