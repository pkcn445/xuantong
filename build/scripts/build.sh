#!/bin/bash
# 玄同构建总入口。所有命令都支持按节点选择（master/http/pty/file/nc/proxy，缺省全部）。
#
# Docker Compose（默认，推荐）——六个节点各一个 ubuntu:22.04 容器，
# 前端与 Go 二进制都在容器内编译，宿主机只需要 Docker：
#   ./build.sh                      构建六个节点镜像（= docker build）
#   ./build.sh docker master http   只构建 master 与 http_bind_worker 镜像
#   ./build.sh up [节点...]         构建并后台启动（--no-build 跳过重建）
#   ./build.sh up master http       只启动 master 与 http_bind_worker
#   ./build.sh stop|restart|ps [节点...]
#   ./build.sh down                 停止并移除容器（保留数据卷）
#   ./build.sh logs [节点...]       跟随日志
#
# 裸机发版包（没有 Docker 的环境）：
#   ./build.sh release [节点...]    前端（含 master 时）+ 后端 + 交付目录
#                                   -> build/dist/xuantong_release_v1.0.0/
#   ./build.sh release --version v1.2.0   指定交付版本
#   ./build.sh release pty          只发终端节点（自动跳过前端构建）
#   ./build.sh frontend             只构建前端（web-client -> internal/master/webui/dist，编译 master 时内嵌）
#   ./build.sh backend [节点...]    只编译后端二进制（-> build/dist/bin/）
#   ./build.sh package [节点...]    只打包（需先有对应产物）
#
# 其它：
#   ./build.sh nodes                列出节点短名、别名、二进制与 compose 服务
#   ./build.sh clean                清理构建产物（clean --all 连工具链一起清）
#
# 构建素材：build/tools/（go.tar.gz、upx、garble、Mangle）
#           build/docker/（多阶段 Dockerfile、compose、master 入口脚本）
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "$DIR/common.sh"

usage() {
    cat <<'EOF'
用法: build.sh [命令] [参数...]

命令：
  docker [节点...]              构建节点镜像（默认全部）
  up [节点...] [--no-build]     构建并后台启动选中节点
  stop|restart|ps [节点...]     停止 / 重启 / 查看选中节点
  down                          停止并移除全部容器（保留数据卷）
  logs [节点...] [--tail N]     跟随选中节点日志
  release [节点...]             frontend + backend + package（无 Docker 环境）
  frontend                      只构建前端
  backend [节点...] [-j N]      只编译后端二进制
  package [节点...]             只打包（缺省出交付目录）
  nodes | list                  列出节点与别名
  clean [--all]                 清理构建产物（--all 连工具链）

通用节点选择：
  -n, --nodes LIST   逗号或空格分隔：master,http,pty,file,nc,proxy（或 all）
  -a, --all          全部节点（缺省即全部）
  位置参数           直接写节点名：`./build.sh backend master http`
  XT_NODES=master,http ./build.sh release   环境变量给默认选择

打包相关：
  缺省              交付目录 build/dist/xuantong_release_<版本>/（每节点一个 zip + SDK.zip）
  --version V       交付版本（缺省 v1.0.0，也可用 XT_RELEASE_VERSION）
  --no-sdk          交付目录里不打 SDK.zip（--with-sdk 可强制打）
  -o, --output PATH 交付目录：输出根目录
  -j, --jobs N      后端并行编译数
  --trimpath        去掉构建路径信息（与 Docker 构建一致）

示例：
  ./build.sh nodes
  ./build.sh backend master http
  ./build.sh release                     # 全量交付目录
  ./build.sh release --version v1.2.0    # 自定义版本
  ./build.sh package -n master,http -o /tmp/rel
  ./build.sh up master http --no-build
  XT_PUBLIC_HOST=192.168.1.10 ./build.sh up

EOF
    xt_nodes_table
}

cmd="${1:-docker}"
if [ $# -gt 0 ]; then shift; fi

case "$cmd" in
    # Docker Compose：编译 + 镜像 + 运行
    docker|all)       exec "$DIR/docker.sh" build "$@" ;;
    up|down|ps|logs|stop|restart)
                      exec "$DIR/docker.sh" "$cmd" "$@" ;;

    # 裸机发版包
    release)          exec "$DIR/release.sh" "$@" ;;
    frontend)         exec "$DIR/frontend.sh" "$@" ;;
    backend)          exec "$DIR/backend.sh" "$@" ;;
    package)          exec "$DIR/package.sh" "$@" ;;

    nodes|list)       xt_nodes_table ;;
    clean)            exec "$DIR/clean.sh" "$@" ;;
    -h|--help|help)   usage ;;
    *)
        usage >&2
        exit 2
        ;;
esac
