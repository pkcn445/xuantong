#!/bin/bash
# 后端编译：按节点选择编译 Go 二进制，产物统一落 build/dist/bin/。
#
#   backend.sh                        # 五个节点全编（默认）
#   backend.sh master http            # 只编 master 与 http_bind_worker
#   backend.sh -n pty,file -j 2       # 只编 pty/file，两个并行
#   XT_NODES=master backend.sh        # 用环境变量给默认选择
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$DIR/../.." && pwd)"
# shellcheck source=common.sh
source "$DIR/common.sh"
cd "$ROOT"

BIN=build/dist/bin
JOBS="${XT_JOBS:-1}"
TRIMPATH=0

usage() {
    cat <<'EOF'
用法: backend.sh [选项] [节点...]

编译后端 Go 二进制到 build/dist/bin/（默认五个节点全编）。

选项：
  -n, --nodes LIST   指定节点列表（逗号或空格分隔）
  -a, --all          全部节点
  -j, --jobs N       并行编译数（默认 1；可用 XT_JOBS 环境变量设默认值）
      --trimpath     去掉构建路径信息（与 Docker 镜像构建一致）
  -h, --help         显示本帮助

EOF
    xt_nodes_usage
}

while [ $# -gt 0 ]; do
    case "$1" in
        -n|--nodes)  [ $# -ge 2 ] || xt_die "$1 需要一个参数"; xt_add_nodes "$2"; shift 2 ;;
        --nodes=*)   xt_add_nodes "${1#*=}"; shift ;;
        -a|--all)    xt_add_nodes all; shift ;;
        -j|--jobs)   [ $# -ge 2 ] || xt_die "$1 需要一个参数"; JOBS="$2"; shift 2 ;;
        --jobs=*)    JOBS="${1#*=}"; shift ;;
        --trimpath)  TRIMPATH=1; shift ;;
        -h|--help)   usage; exit 0 ;;
        --)          shift; [ $# -eq 0 ] || xt_add_nodes "$@"; break ;;
        -*)          xt_die "未知参数：$1（-h 查看用法）" ;;
        *)           xt_add_nodes "$1"; shift ;;
    esac
done

xt_finish_nodes

case "$JOBS" in
    ''|*[!0-9]*) xt_die "--jobs 需要正整数，当前：$JOBS" ;;
esac
[ "$JOBS" -ge 1 ] || xt_die "--jobs 需要正整数，当前：$JOBS"
command -v go >/dev/null 2>&1 || xt_die "未找到 go 命令，请先安装 Go（或 mise install）"

mkdir -p "$BIN"

# master 的前端资源是编译期内嵌的（internal/master/webui）：没构建前端就编译
# master，得到的二进制控制台只有一个提示页——发版时才发现就是事故。
if xt_node_selected master && [ ! -f internal/master/webui/dist/index.html ]; then
    xt_die "master 需要内嵌前端资源，但 internal/master/webui/dist 里没有 index.html；先跑 ./build.sh frontend"
fi

BUILD_FLAGS=(-mod=vendor)
if [ "$TRIMPATH" = 1 ]; then
    BUILD_FLAGS+=(-trimpath)
fi

build_node() {
    local node="$1" bin cmd
    bin="$(xt_node_bin "$node")"
    cmd="$(xt_node_cmd "$node")"
    printf '  %-6s %-22s -> %s/%s\n' "$node" "$cmd" "$BIN" "$bin"
    go build "${BUILD_FLAGS[@]}" -o "$BIN/$bin" "$cmd"
}

xt_info "编译节点：$XT_SELECTED_NODES（jobs=$JOBS）"

node_count=0
for _ in $XT_SELECTED_NODES; do node_count=$((node_count + 1)); done

if [ "$JOBS" -le 1 ] || [ "$node_count" -le 1 ]; then
    for node in $XT_SELECTED_NODES; do
        build_node "$node"
    done
else
    pids=()
    failed=0
    for node in $XT_SELECTED_NODES; do
        build_node "$node" &
        pids+=($!)
    done
    for pid in "${pids[@]}"; do
        wait "$pid" || failed=1
    done
    if [ "$failed" != 0 ]; then
        xt_die "有节点编译失败（并行输出可能交错，单独重跑对应节点查看详情）"
    fi
fi

echo
for node in $XT_SELECTED_NODES; do
    ls -lh "$BIN/$(xt_node_bin "$node")" | sed 's/^/  /'
done
xt_info "编译完成：$(xt_nodes_join , )"
