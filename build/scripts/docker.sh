#!/bin/bash
# Docker 构建与运行入口（compose 文件：build/docker/docker-compose.yml）。
#
#   build                 构建选中节点的镜像（缺省全部五个）
#   up                    构建并后台启动选中节点
#   stop / restart       停止 / 重启选中节点（保留容器与数据卷）
#   down                  停止并移除全部容器（保留数据卷）
#   ps                    查看选中节点状态
#   logs                  跟随选中节点日志
#
# 节点选择与裸机脚本一致：master / http / pty / file / nc，缺省全部。
#   build/scripts/docker.sh build master http
#   build/scripts/docker.sh up -n master,http --no-build
#   build/scripts/docker.sh logs http
#
# 对外地址通过 XT_PUBLIC_HOST 传入（默认 127.0.0.1，仅本机调试）：
#   XT_PUBLIC_HOST=192.168.1.10 ./build.sh up
#
# 首次构建会在容器内完成前端 Vite 打包 + Go 二进制编译；
# 宿主机不需要安装 Go / Node，只需要 Docker（BuildKit）。
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$DIR/../.." && pwd)"
# shellcheck source=common.sh
source "$DIR/common.sh"
COMPOSE_FILE="$ROOT/build/docker/docker-compose.yml"

NO_BUILD=0
LOGS_TAIL=200

usage() {
    cat <<'EOF'
用法: docker.sh [命令] [选项] [节点...]

命令：
  build              构建选中节点的镜像（默认全部）
  up                 构建并后台启动选中节点
  stop               停止选中节点（保留容器与数据卷）
  restart            重启选中节点
  down               停止并移除全部容器（保留数据卷）
  ps                 查看选中节点状态
  logs               跟随选中节点日志

选项：
  -n, --nodes LIST   指定节点列表（逗号或空格分隔）
  -a, --all          全部节点（默认）
      --no-build     up 时跳过镜像重建
      --tail N       logs 显示的历史行数（默认 200）
  -h, --help         显示本帮助

示例：
  docker.sh build master http
  docker.sh up -n master,http --no-build
  docker.sh logs pty --tail 50
  XT_PUBLIC_HOST=192.168.1.10 docker.sh up

EOF
    xt_nodes_usage
}

cmd="${1:-build}"
if [ $# -gt 0 ]; then shift; fi

case "$cmd" in
    -h|--help|help) usage; exit 0 ;;
    build|up|stop|restart|down|ps|logs) ;;
    *) xt_die "未知命令：$cmd（-h 查看用法）" ;;
esac

while [ $# -gt 0 ]; do
    case "$1" in
        -n|--nodes)  [ $# -ge 2 ] || xt_die "$1 需要一个参数"; xt_add_nodes "$2"; shift 2 ;;
        --nodes=*)   xt_add_nodes "${1#*=}"; shift ;;
        -a|--all)    xt_add_nodes all; shift ;;
        --no-build)  NO_BUILD=1; shift ;;
        --tail)      [ $# -ge 2 ] || xt_die "$1 需要一个参数"; LOGS_TAIL="$2"; shift 2 ;;
        --tail=*)    LOGS_TAIL="${1#*=}"; shift ;;
        -h|--help)   usage; exit 0 ;;
        --)          shift; [ $# -eq 0 ] || xt_add_nodes "$@"; break ;;
        -*)          xt_die "未知参数：$1（-h 查看用法）" ;;
        *)           xt_add_nodes "$1"; shift ;;
    esac
done

xt_finish_nodes

case "$LOGS_TAIL" in
    ''|*[!0-9]*) xt_die "--tail 需要正整数，当前：$LOGS_TAIL" ;;
esac

SERVICES=()
for node in $XT_SELECTED_NODES; do
    SERVICES+=("$(xt_node_service "$node")")
done

if ! docker info >/dev/null 2>&1; then
    xt_die "无法访问 Docker。请确认 Docker 已启动，且当前用户在 docker 组里（或改用 sudo 执行）。"
fi

compose() {
    docker compose -f "$COMPOSE_FILE" "$@"
}

case "$cmd" in
    build)
        xt_info "构建镜像：$XT_SELECTED_NODES"
        compose build "${SERVICES[@]}"
        ;;
    up)
        if [ "$NO_BUILD" = 1 ]; then
            xt_info "启动节点（不重建镜像）：$XT_SELECTED_NODES"
            compose up -d "${SERVICES[@]}"
        else
            xt_info "构建并启动节点：$XT_SELECTED_NODES"
            compose up -d --build "${SERVICES[@]}"
        fi
        ;;
    stop)
        xt_info "停止节点：$XT_SELECTED_NODES"
        compose stop "${SERVICES[@]}"
        ;;
    restart)
        xt_info "重启节点：$XT_SELECTED_NODES"
        compose restart "${SERVICES[@]}"
        ;;
    ps)
        compose ps "${SERVICES[@]}"
        ;;
    logs)
        compose logs -f --tail="$LOGS_TAIL" "${SERVICES[@]}"
        ;;
    down)
        if [ "$XT_SELECTED_NODES" = "$XT_ALL_NODES" ]; then
            xt_info "停止并移除全部容器（保留数据卷）"
            compose down
        else
            xt_warn "选中了部分节点：按 stop + rm 移除 $XT_SELECTED_NODES（网络与数据卷保留）"
            compose stop "${SERVICES[@]}" || true
            compose rm -f "${SERVICES[@]}"
        fi
        ;;
esac
