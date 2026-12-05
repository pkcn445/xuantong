#!/bin/bash
# 清理宿主机构建产物（裸机发版包相关）。默认只清产物，保留 build/tools/ 里的
# 工具链（go.tar.gz 等是入库素材）；加 --all 连工具链一起清。
#
# 注意：Docker 镜像与数据卷不在这里清理，需要时手动执行
#   docker compose -f build/docker/docker-compose.yml down --rmi local -v
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

CLEAN_TOOLS=0
case "${1:-}" in
    "") ;;
    --all) CLEAN_TOOLS=1 ;;
    -h|--help)
        cat <<'EOF'
用法: clean.sh [--all]

清理宿主机构建产物（bin/APP/package-stage/nodes、APP*.tar.gz、
内嵌的前端产物与 Vite 自身的 web-client/dist）。
默认保留 build/tools/ 里的工具链；--all 连工具链一起清。
Docker 镜像与数据卷不在这里清理，需要时手动执行：
  docker compose -f build/docker/docker-compose.yml down --rmi local -v
EOF
        exit 0
        ;;
    *) echo "未知参数：$1（-h 查看用法）" >&2; exit 2 ;;
esac

echo "== 清理构建产物 =="
rm -rf build/dist/bin build/dist/APP \
       build/dist/package-stage build/dist/nodes
rm -rf build/dist/xuantong_release_*
# 内嵌进 master 二进制的前端产物：清干净但保留 .gitkeep 占位，
# 否则 internal/master/webui 包会因为 embed 模式匹配不到文件而编译失败。
find internal/master/webui/dist -mindepth 1 ! -name '.gitkeep' -delete 2>/dev/null || true
# 旧版把 Dockerfile/compose/工具链铺在 build/dist 当构建上下文，一并清掉
rm -f build/dist/config.json build/dist/master.json build/dist/docker-compose.yml \
      build/dist/Dockerfile.master build/dist/Dockerfile.http_bind_worker \
      build/dist/Dockerfile.pty_worker build/dist/Dockerfile.fileworker \
      build/dist/Dockerfile.c2worker build/dist/Dockerfile.websocket_bind_worker \
      build/dist/upx build/dist/garble build/dist/Mangle build/dist/go.tar.gz
# Vite 自身的产物（内嵌目录里的拷贝上面已清）
rm -rf web-client/dist

if [ "$CLEAN_TOOLS" = 1 ]; then
    echo "== 清理工具链（--all）=="
    rm -f build/tools/upx build/tools/garble build/tools/Mangle build/tools/go.tar.gz
    rmdir build/tools 2>/dev/null || true
fi

echo "清理完成"
