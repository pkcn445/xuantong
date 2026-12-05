#!/bin/bash
# 裸机发版：按节点选择执行 frontend（仅含 master 时）+ backend + package。
#
#   release.sh                       # 全量交付目录 build/dist/xuantong_release_v1.0.0/
#   release.sh master http           # 只发 master + http_bind_worker
#   release.sh --version v1.2.0      # 指定交付版本
#   release.sh master -o /tmp/rel -j 4
#
# 节点选择、-o/--version/--jobs/--trimpath 的语义与
# backend.sh / package.sh 一致。
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$DIR/../.." && pwd)"
# shellcheck source=common.sh
source "$DIR/common.sh"
cd "$ROOT"

JOBS="${XT_JOBS:-1}"
TRIMPATH=0
PACKAGE_ARGS=()

usage() {
    cat <<'EOF'
用法: release.sh [选项] [节点...]

按节点选择执行「前端（含 master 时）+ 后端编译 + 打包」。

选项：
  -n, --nodes LIST   指定节点列表（逗号或空格分隔）
  -a, --all          全部节点（默认）
  -j, --jobs N       后端并行编译数（默认 1）
      --trimpath     去掉构建路径信息
      --version V    交付版本，缺省 v1.0.0（也可用 XT_RELEASE_VERSION）
      --no-sdk       交付目录里不打 SDK.zip
      --with-sdk     交付目录里强制打 SDK.zip
      --no-dsh-plugin       交付目录里不打 DSH 插件包
      --with-dsh-plugin     强制打 DSH 插件包（默认已打）
  -o, --output PATH  交付目录：输出根目录
  -h, --help         显示本帮助

示例：
  release.sh                        # 全量交付目录
  release.sh master http            # 只发 master + 监听器节点
  release.sh --version v1.2.0       # 自定义交付版本
  XT_NODES=file release.sh          # 用环境变量给默认选择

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
        --version)   [ $# -ge 2 ] || xt_die "$1 需要一个参数"; PACKAGE_ARGS+=(--version "$2"); shift 2 ;;
        --version=*) PACKAGE_ARGS+=("--version=${1#*=}"); shift ;;
        --with-sdk)  PACKAGE_ARGS+=(--with-sdk); shift ;;
        --no-sdk)    PACKAGE_ARGS+=(--no-sdk); shift ;;
        --with-dsh-plugin) PACKAGE_ARGS+=(--with-dsh-plugin); shift ;;
        --no-dsh-plugin)   PACKAGE_ARGS+=(--no-dsh-plugin); shift ;;
        -o|--output) [ $# -ge 2 ] || xt_die "$1 需要一个参数"; PACKAGE_ARGS+=(--output "$2"); shift 2 ;;
        --output=*)  PACKAGE_ARGS+=("--output=${1#*=}"); shift ;;
        -h|--help)   usage; exit 0 ;;
        --)          shift; [ $# -eq 0 ] || xt_add_nodes "$@"; break ;;
        -*)          xt_die "未知参数：$1（-h 查看用法）" ;;
        *)           xt_add_nodes "$1"; shift ;;
    esac
done

xt_finish_nodes

BACKEND_ARGS=(--nodes "$XT_SELECTED_NODES" --jobs "$JOBS")
if [ "$TRIMPATH" = 1 ]; then
    BACKEND_ARGS+=(--trimpath)
fi

if xt_node_selected master; then
    xt_info "选择包含 master，先构建前端"
    "$DIR/frontend.sh"
else
    xt_info "选择不含 master，跳过前端构建"
fi

"$DIR/backend.sh" "${BACKEND_ARGS[@]}"
"$DIR/package.sh" --nodes "$XT_SELECTED_NODES" ${PACKAGE_ARGS[@]+"${PACKAGE_ARGS[@]}"}
