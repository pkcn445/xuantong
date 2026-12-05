#!/bin/bash
# 构建脚本共享函数（由 build/scripts/*.sh source，不单独执行）。
#
# 节点统一用六个短名：master / http / pty / file / nc / proxy；别名登记在 xt_node_canon。
# 解析结果放在 XT_SELECTED_NODES（按 master http pty file nc proxy 固定顺序去重），
# 调用方用 xt_node_selected <节点> 判断某个节点是否在本次选择里。
#
# 也可用环境变量给默认选择：XT_NODES=master,http；命令行参数优先。
# shellcheck shell=bash

XT_ALL_NODES="master http pty file nc proxy"
XT_SELECTED_NODES="${XT_SELECTED_NODES:-}"

if [ -t 1 ]; then
    _xt_c_info=$'\033[36m'
    _xt_c_warn=$'\033[33m'
    _xt_c_err=$'\033[31m'
    _xt_c_rst=$'\033[0m'
else
    _xt_c_info=
    _xt_c_warn=
    _xt_c_err=
    _xt_c_rst=
fi

xt_info() { printf '%s==%s %s\n' "$_xt_c_info" "$_xt_c_rst" "$*"; }
xt_warn() { printf '%s!!%s %s\n' "$_xt_c_warn" "$_xt_c_rst" "$*" >&2; }
xt_die() { printf '%s错误：%s%s\n' "$_xt_c_err" "$*" "$_xt_c_rst" >&2; exit 1; }

# 别名 -> 短名；未知返回 1
xt_node_canon() {
    case "${1,,}" in
        master|xt-master|console) echo master ;;
        http|http_bind_worker|http-bind-worker|httpworker|listener) echo http ;;
        pty|pty_worker|pty-worker|ptyworker|terminal) echo pty ;;
        file|fileworker|file_worker|file-worker|storage) echo file ;;
        nc|nc_worker|nc-worker|ncworker|netcat) echo nc ;;
        proxy|proxy_worker|proxy-worker|proxyworker|forward|portforward) echo proxy ;;
        all) echo all ;;
        *) return 1 ;;
    esac
}

xt_node_bin() {
    case "$1" in
        master) echo xuantong-master ;;
        http)   echo xuantong-http-bind-worker ;;
        pty)    echo xuantong-pty-worker ;;
        file)   echo xuantong-fileworker ;;
        nc)     echo xuantong-nc-worker ;;
        proxy)  echo xuantong-proxy-worker ;;
        *) return 1 ;;
    esac
}

# xt_node_dir 返回节点在运行布局里的目录名。
#
# 每个进程一个目录：目录里是该进程的二进制、config.json、库与日志。
# 六个进程的配置同名（config.json），目录彼此独立所以不会撞。
xt_node_dir() {
    case "$1" in
        master) echo master ;;
        http)   echo http_bind_worker ;;
        pty)    echo pty_worker ;;
        file)   echo fileworker ;;
        nc)     echo nc_worker ;;
        proxy)  echo proxy_worker ;;
        *) return 1 ;;
    esac
}

xt_node_cmd() {
    case "$1" in
        master) echo ./cmd/master ;;
        http)   echo ./cmd/http_bind_worker ;;
        pty)    echo ./cmd/pty_worker ;;
        file)   echo ./cmd/fileworker ;;
        nc)     echo ./cmd/nc_worker ;;
        proxy)  echo ./cmd/proxy_worker ;;
        *) return 1 ;;
    esac
}

xt_node_service() {
    case "$1" in
        master) echo master ;;
        http)   echo http_bind_worker ;;
        pty)    echo pty_worker ;;
        file)   echo fileworker ;;
        nc)     echo nc_worker ;;
        proxy)  echo proxy_worker ;;
        *) return 1 ;;
    esac
}

xt_node_desc() {
    case "$1" in
        master) echo "控制台 API + WebUI（内置会话存储与用户库）" ;;
        http)   echo "监听器节点 + 后门编译（回连/主机与任务自治）" ;;
        pty)    echo "终端节点（超级终端会话中继）" ;;
        file)   echo "文件节点（六桶对象存储与文件直传）" ;;
        nc)     echo "NC 监听器节点（多端口接管裸 TCP 反弹 shell）" ;;
        proxy)  echo "端口转发代理节点（固定目标转发与加密隧道）" ;;
        *) return 1 ;;
    esac
}

# 追加节点选择。参数可以是逗号/空格分隔的字符串，也可以是多个参数。
xt_add_nodes() {
    local raw n canon
    for raw in "$@"; do
        raw="${raw//,/ }"
        for n in $raw; do
            [ -n "$n" ] || continue
            canon="$(xt_node_canon "$n")" \
                || xt_die "未知节点 \"$n\"；可用：$XT_ALL_NODES（或 all，别名见 ./build.sh nodes）"
            if [ "$canon" = all ]; then
                for n in $XT_ALL_NODES; do
                    XT_SELECTED_NODES="$XT_SELECTED_NODES $n"
                done
            else
                XT_SELECTED_NODES="$XT_SELECTED_NODES $canon"
            fi
        done
    done
}

# 收尾：未显式选择时用 XT_NODES 环境变量或全部节点；去重并按固定顺序排列。
xt_finish_nodes() {
    if [ -z "${XT_SELECTED_NODES// /}" ]; then
        if [ -n "${XT_NODES:-}" ]; then
            xt_add_nodes "$XT_NODES"
        else
            xt_add_nodes all
        fi
    fi
    local out="" n
    for n in $XT_ALL_NODES; do
        case " $XT_SELECTED_NODES " in
            *" $n "*) out="$out $n" ;;
        esac
    done
    XT_SELECTED_NODES="${out# }"
}

xt_node_selected() {
    case " $XT_SELECTED_NODES " in
        *" $1 "*) return 0 ;;
        *) return 1 ;;
    esac
}

# 按给定分隔符拼接当前选择，如 xt_nodes_join ,
xt_nodes_join() {
    local sep="$1" out="" n
    for n in $XT_SELECTED_NODES; do
        out="${out:+$out$sep}$n"
    done
    printf '%s\n' "$out"
}

xt_nodes_table() {
    local n
    for n in $XT_ALL_NODES; do
        printf '  %-6s %s\n' "$n" "$(xt_node_desc "$n")"
        printf '         %-26s %-22s compose: %s\n' \
            "$(xt_node_bin "$n")" "$(xt_node_cmd "$n")" "$(xt_node_service "$n")"
    done
}

# 各脚本帮助文本里的“节点选择”公共段落
xt_nodes_usage() {
    cat <<'EOF'
节点选择（可混用；未指定时默认六个节点全部）：
  -n, --nodes LIST   逗号或空格分隔：master,http,pty,file,nc,proxy（也可写 all）
  -a, --all          全部节点
  位置参数           直接写节点名，如 `backend master http`
  环境变量           XT_NODES=master,http（命令行参数优先）

常用别名：http_bind_worker / http-bind-worker / listener => http
          pty_worker / pty-worker / terminal      => pty
          fileworker / file-worker / storage      => file
          nc_worker / nc-worker / netcat          => nc
          proxy_worker / proxy-worker / forward   => proxy

EOF
    xt_nodes_table
}
