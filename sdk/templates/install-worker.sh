#!/bin/sh
# xt-package/1 标准安装脚本：在目标 Linux 机器上安装一个 worker 节点。
#
# 本文件随 SDK 分发，与平台主仓 build/scripts/install-worker.sh 同契约；
# 事实来源为主仓，SDK 发布时同步。
#
# 由运维在目标机上手工执行：
#   sudo XT_INSTALL_DIR=/opt/xuantong/fileworker ./install.sh
#
# 契约（详见 docs/worker-package.md）：
#   入参（环境变量，全部可选）：
#     XT_INSTALL_DIR        安装目录，缺省 /opt/xuantong/<包内清单的 name>
#     XT_NAME               节点名，缺省用清单里的 name
#     XT_RPC_LISTEN         gRPC 监听地址，缺省用包内 config.json / 内置缺省
#     XT_RPC_ADDR           master 拨号本节点的地址，缺省留空（取 rpc_listen）
#     XT_LISTEN_API         操作员面监听地址（文件节点）
#     XT_LISTEN_BEACON      数据面监听地址（文件节点）
#     XT_PUBLIC_ADDR        对外地址 IP[:端口]；不给则按目标机默认路由地址推导
#     XT_NO_AUTO_PUBLIC_ADDR 设为 1 关闭对外地址自动推导
#     XT_SKIP_MINGW         设为 1 不尝试 apt 安装 mingw（监听器节点）
#     XT_SKIP_TOOLCHAIN     设为 1 不处理包内 tools/ 编译工具链（监听器节点）
#     XT_PACKAGE_ROOT       安装包根目录（当前工作目录）
#   产出：
#     $XT_INSTALL_DIR/deploy-result.json   部署结果（xt-deploy/1，0600）
#     标准输出末行                        同一份 JSON（供 master 兜底解析）
#
# 包内可携带的素材（有就处理，没有就跳过）：
#   config.json   节点初始配置：目标机没有既有配置时落盘为 config.json（0600），
#                 另存一份 config.json.template 供运维对照；**升级不覆盖**既有配置
#   beacons/      后门源码模板树（监听器节点）
#   tools/        编译工具链（监听器节点）：go.tar.gz 解开为 tools/go，
#                 garble/upx/Mangle 直接可用；builder.* 写成安装目录内的绝对路径，
#                 服务环境补 GOROOT 与 PATH
#
# 幂等：重复执行即升级——停旧进程、换二进制与素材、**保留配置/接入密钥/数据**，
# 节点身份（16 位接入密钥）不变。
#
# 本脚本用 POSIX sh（不依赖 bash），locale 固定 C，避免目标机环境差异。
set -eu
LC_ALL=C
export LC_ALL
umask 077

PACKAGE_ROOT="${XT_PACKAGE_ROOT:-$(pwd)}"

# 可选入参统一给缺省值：set -u 下未传即报 unbound variable 会让脚本直接退出。
XT_INSTALL_DIR="${XT_INSTALL_DIR:-}"
XT_NAME="${XT_NAME:-}"
XT_RPC_LISTEN="${XT_RPC_LISTEN:-}"
XT_RPC_ADDR="${XT_RPC_ADDR:-}"
# 同机装第二个同类节点时，三个监听端口都得换（缺省值会被先装的实例占住）
XT_LISTEN_API="${XT_LISTEN_API:-}"
XT_LISTEN_BEACON="${XT_LISTEN_BEACON:-}"

STARTED_AT="$(date +%s)"

# 安装期收集的警告：进部署结果，让操作员在控制台上直接看到降级原因。
WARNINGS=""
_warn() {
    WARNINGS="${WARNINGS}${WARNINGS:+；}$1"
    echo "警告：$1" >&2
}
_note() { echo "$1"; }

# ---------- 结果输出 ----------

# json_escape 把任意字符串转义成可安全放进 JSON 字符串字面量的形态。
#
# 安装目录、节点名与警告文本都由操作员输入或来自目标机路径，含引号/反斜杠时
# 不转义会让整份结果 JSON 解析失败，master 只能退回「结果未知」。
json_escape() {
    printf '%s' "$1" | tr -d '\n\r' | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g'
}

# write_result 写部署结果文件并在标准输出末行回显同一份 JSON。
# status: success / failed；step: preflight / material / init / service / result
write_result() {
    _status="$1"; _step="$2"; _message="$3"
    _service="${SERVICE_MODE:-}"; _config="${CONFIG_PATH:-}"; _binary="${BINARY:-}"
    _rpc_listen="${RPC_LISTEN:-}"; _access="${ACCESS_KEY:-}"
    _name="${NODE_NAME:-}"; _kind="${KIND:-}"
    # preflight 阶段失败时 INSTALL_DIR/RESULT_FILE 可能还没赋值；用默认值兜底，
    # 保证结果 JSON 仍能打到标准输出末行，master 能从输出兜底解析。
    _install_dir="${INSTALL_DIR:-}"
    _result_file="${RESULT_FILE:-}"

    _json=$(printf '{"schema":"xt-deploy/1","status":"%s","step":"%s","message":"%s","kind":"%s","name":"%s","binary":"%s","install_dir":"%s","config_path":"%s","access_key":"%s","rpc_listen":"%s","service":"%s","started_at":%s,"finished_at":%s}' \
        "$_status" "$_step" "$(json_escape "$_message")" "$_kind" "$(json_escape "$_name")" \
        "$(json_escape "$_binary")" "$(json_escape "$_install_dir")" "$(json_escape "$_config")" \
        "$_access" "$_rpc_listen" "$(json_escape "$_service")" "$STARTED_AT" "$(date +%s)")
    if [ -n "$_install_dir" ]; then
        mkdir -p "$_install_dir" 2>/dev/null || true
    fi
    if [ -n "$_result_file" ]; then
        printf '%s\n' "$_json" > "$_result_file" 2>/dev/null || true
        chmod 600 "$_result_file" 2>/dev/null || true
    fi
    # 末行回显同一份 JSON：master 读不到结果文件时从输出兜底解析。
    printf '%s\n' "$_json"
}

fail() {
    write_result failed "$1" "$2"
    exit 1
}

# succeed 把累积的警告并进结果 message（控制台的部署结果里直接可见）。
succeed() {
    _msg="部署完成"
    if [ -n "$WARNINGS" ]; then
        _msg="部署完成（部分能力降级：$WARNINGS）"
    fi
    write_result success service "$_msg"
    exit 0
}

# ---------- 读取清单 ----------

MANIFEST="$PACKAGE_ROOT/package.json"
[ -f "$MANIFEST" ] || fail preflight "安装包内找不到 package.json"

# 用 sed 取清单字段（目标机不保证有 jq/python）：取值形如 "key": "value" 或 "key": ["a","b"]
mf_str() {
    sed -n "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p" "$MANIFEST" | head -1
}
mf_list() {
    sed -n "s/.*\"$1\"[[:space:]]*:[[:space:]]*\[\([^]]*\)\].*/\1/p" "$MANIFEST" | head -1 | tr -d '"' | tr ',' ' '
}

KIND="$(mf_str kind)"
NODE_NAME="${XT_NAME:-$(mf_str name)}"
BINARY="$(mf_str binary)"
[ -n "$BINARY" ] || fail preflight "安装包清单缺少 binary 字段"
# 二进制文件名与所在子目录（清单里是包内相对路径，落盘后保持同样的结构）
BIN_FILE="$(basename "$BINARY")"
BIN_SUBDIR="$(dirname "$BINARY")"
if [ "$BIN_SUBDIR" = "." ]; then BIN_SUBDIR=""; fi

# 安装目录缺省按节点名隔离：同机装多个节点时天然不会互相覆盖。
if [ -z "$XT_INSTALL_DIR" ]; then
    XT_INSTALL_DIR="/opt/xuantong/${NODE_NAME:-worker}"
fi

# 各节点类型的缺省 gRPC 端口（端口占用预检用）
case "$KIND" in
    listener) DEFAULT_RPC_LISTEN=":7910" ;;
    file) DEFAULT_RPC_LISTEN=":7920" ;;
    pty) DEFAULT_RPC_LISTEN=":7930" ;;
    nc) DEFAULT_RPC_LISTEN=":7940" ;;
    proxy) DEFAULT_RPC_LISTEN=":7950" ;;
    *) DEFAULT_RPC_LISTEN="" ;;
esac
# 运行期变量（结果文件要用；早期失败时可能还没填上，故全部给空串缺省）
RPC_LISTEN="${XT_RPC_LISTEN:-}"
ACCESS_KEY=""
SERVICE_MODE=""
CONFIG_PATH=""

# 应用目录就是安装目录本身：二进制、配置、key.txt、数据目录都在它下面，
# 不再套一层 xuantong/——避免与机器上已有的同名目录撞车。
INSTALL_DIR="$XT_INSTALL_DIR"
RESULT_FILE="$INSTALL_DIR/deploy-result.json"
LOG_DIR="$INSTALL_DIR/logs"
INSTALL_LOG="$LOG_DIR/install.log"

# ---------- 预检：系统与架构 ----------

[ "$(uname -s)" = "Linux" ] || fail preflight "目标机不是 Linux"

# 架构对照清单（amd64/arm64 与 uname -m 的对应）
_m_arch="$(uname -m)"
case "$_m_arch" in
    x86_64|amd64) MACHINE_ARCH=amd64 ;;
    aarch64|arm64) MACHINE_ARCH=arm64 ;;
    armv7l|armv7) MACHINE_ARCH=arm ;;
    *) MACHINE_ARCH="$_m_arch" ;;
esac
SUPPORTED="$(mf_list arch)"
if [ -n "$SUPPORTED" ]; then
    _ok=0
    for _a in $SUPPORTED; do
        if [ "$_a" = "$MACHINE_ARCH" ]; then _ok=1; fi
    done
    [ "$_ok" = "1" ] || fail preflight "目标机架构为 $_m_arch（$MACHINE_ARCH），安装包只支持：$SUPPORTED"
fi

# 安装目录可写性
mkdir -p "$INSTALL_DIR" 2>/dev/null || fail preflight "无法创建安装目录 $INSTALL_DIR"
[ -w "$INSTALL_DIR" ] || fail preflight "安装目录不可写：$INSTALL_DIR"

# 磁盘空间预检：包体两倍余量；带 Go 工具链的包装完还要摊开约 300 MB，
# 额外留 1 GB，否则装到一半 tar 解压失败比直接拒绝更难排查。
_pkg_size=$(du -sk "$PACKAGE_ROOT" 2>/dev/null | awk '{print $1}')
[ -n "$_pkg_size" ] || _pkg_size=1024
_need_kb=$((_pkg_size * 2))
if [ -f "$PACKAGE_ROOT/tools/go.tar.gz" ]; then
    _need_kb=$((_need_kb + 1024 * 1024))
fi
_avail=$(df -Pk "$INSTALL_DIR" 2>/dev/null | tail -1 | awk '{print $4}')
if [ -n "$_avail" ] && [ "$_avail" -lt "$_need_kb" ]; then
    fail preflight "安装目录可用空间不足（需要约 $_need_kb KB，可用 ${_avail:-0} KB）"
fi

mkdir -p "$LOG_DIR" 2>/dev/null || fail material "无法创建日志目录 $LOG_DIR"

# ---------- 默认路由地址（对外地址自动推导用） ----------

# public_ip 返回本机对外可达地址：优先用默认路由的源地址（多网卡/容器网桥
# 存在时 hostname -I 的第一个地址经常不是外部客户端会访问的那个）。
public_ip() {
    _ip=""
    if command -v ip >/dev/null 2>&1; then
        _ip="$(ip route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)"
    fi
    if [ -z "$_ip" ] && command -v hostname >/dev/null 2>&1; then
        _ip="$(hostname -I 2>/dev/null | tr ' ' '\n' | grep -v '^127\.' | grep -v '^$' | head -1)"
    fi
    printf '%s' "$_ip"
}

# port_of 从监听地址里取出端口部分（形如 ":7920" / "0.0.0.0:7920"）。
port_of() {
    printf '%s' "${1##*:}"
}

# config_str 读配置里某个字符串字段的当前值（配置由 Go 落盘，一行一个字段）。
config_str() {
    sed -n "s/.*\"$2\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p" "$1" 2>/dev/null | head -1
}

# ---------- 服务化前置校验 ----------

# systemd 是玄同节点唯一的服务托管方式：目标机没有 systemd、或安装身份不是
# root（写 /etc/systemd/system 需要 root）时一律失败，不回退到自管进程或
# 看护循环——自管循环按进程名匹配会误判、多实例会互相打架，且没有开机自启。
#
# 这些是「装不装得上」的前置条件，放在动手落盘之前判定：明知装不成就不该在
# 目标机上留下半个安装目录。
if [ ! -d /run/systemd/system ] || ! command -v systemctl >/dev/null 2>&1; then
    fail preflight "目标机没有 systemd：玄同节点的服务托管只有 systemd 一条路径。请在有 systemd 的机器上安装。"
fi
if [ "$(id -u)" != "0" ]; then
    fail preflight "需要 root 才能安装 systemd 单元（写 /etc/systemd/system 需要 root 权限）。请用 root 账号重新部署，或手工以 root 运行包内 install.sh。"
fi

# 单元模板与单元安装器随包分发：模板文件名与包内二进制同名。
UNIT_TEMPLATE_SRC="$PACKAGE_ROOT/$BIN_FILE.service"
[ -f "$UNIT_TEMPLATE_SRC" ] || fail preflight "安装包内缺少 systemd 单元模板 $BIN_FILE.service"
[ -f "$PACKAGE_ROOT/install-systemd.sh" ] || fail preflight "安装包内缺少单元安装器 install-systemd.sh"

# ---------- 停旧进程（升级路径） ----------

UNIT_NAME="xuantong-${NODE_NAME:-worker}"
[ -n "$NODE_NAME" ] || UNIT_NAME="xuantong-worker"

# 已有 systemd 单元指向别的目录时拒绝：避免误覆盖他人服务。
if [ -f "/etc/systemd/system/$UNIT_NAME.service" ]; then
    _old_exec=$(sed -n 's/^ExecStart=//p' "/etc/systemd/system/$UNIT_NAME.service" | head -1)
    case "$_old_exec" in
        "$INSTALL_DIR"/*|"$INSTALL_DIR") : ;;
        *) fail preflight "已存在系统单元 $UNIT_NAME.service 指向其它目录（$_old_exec），为防误覆盖已中止" ;;
    esac
fi

# 停服（先 systemd 后进程匹配；两种都失败不算错——本来就没在跑）。
#
# 必须在端口占用预检之前停：升级时旧进程正占着同一个 gRPC 端口，
# 先查端口会把「自己的旧实例」误判成端口冲突，让升级永远失败。
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl stop "$UNIT_NAME.service" >/dev/null 2>&1 || true
fi
pkill -f "$INSTALL_DIR/" >/dev/null 2>&1 || true
sleep 1

# ---------- 端口占用预检 ----------
#
# 目标机的监听端口若已被别的进程占用，服务起不来（systemd 会陷入重启循环），
# 而单元状态在重启期间显示 "activating"——只看状态会误判成就绪。这里在落盘前
# 先把占用查出来，直接给出可读原因。
_listen_port() {
    printf '%s' "${1##*:}"
}
_port_busy() {
    _p="$1"
    [ -n "$_p" ] || return 1
    if [ "$_p" = "0" ]; then return 1; fi
    if command -v ss >/dev/null 2>&1; then
        ss -lnt 2>/dev/null | grep -E "[:.]${_p}[[:space:]]" | head -1
    elif command -v netstat >/dev/null 2>&1; then
        netstat -lnt 2>/dev/null | grep -E "[:.]${_p}[[:space:]]" | head -1
    fi
}
_check_port() {
    _p="$(_listen_port "$1")"
    _busy="$(_port_busy "$_p")"
    if [ -n "$_busy" ]; then
        fail preflight "目标机端口 $_p 已被占用（$(_busy | tr -s ' ' | cut -c1-70)）：请换一个端口或先停掉占用它的服务"
    fi
}
_check_port "${XT_RPC_LISTEN:-$DEFAULT_RPC_LISTEN}"
if [ -n "$XT_LISTEN_API" ]; then _check_port "$XT_LISTEN_API"; fi
if [ -n "$XT_LISTEN_BEACON" ]; then _check_port "$XT_LISTEN_BEACON"; fi

# ---------- 落盘素材 ----------

# 复制二进制与素材（保留既有配置、接入密钥与数据目录）
#
# 目录必须用合并式复制（cp -a src/. dst/）：目标目录已存在时，
# `cp -a src dst/` 会把源目录**嵌套**成 dst/src/（升级场景必然命中）。
#
# 手工安装常常是「解包到安装目录再执行 ./install.sh」，此时包根与安装目录
# 是同一个目录：源与目标相同的条目必须跳过，否则 cp 会报「拷进自己」。
_abs_path() {
    ( cd "$(dirname "$1")" 2>/dev/null && printf '%s/%s\n' "$(pwd -P)" "$(basename "$1")" )
}
for _item in "$PACKAGE_ROOT"/* "$PACKAGE_ROOT"/.[!.]*; do
    [ -e "$_item" ] || continue
    _base=$(basename "$_item")
    case "$_base" in
        package.json|install.sh) continue ;;
        # 配置与身份不覆盖：升级要保留接入密钥与既有配置
        *.json|key.txt) continue ;;
        # 安装脚本自身的运行期产物（解包到安装目录时就地安装会撞上）
        logs|monitor.sh|deploy-result.json) continue ;;
        *.db|*.db-wal|*.db-shm) continue ;;
    esac
    if [ "$(_abs_path "$_item")" = "$(_abs_path "$INSTALL_DIR/$_base")" ]; then
        continue
    fi
    if [ -d "$_item" ]; then
        mkdir -p "$INSTALL_DIR/$_base" 2>/dev/null || fail material "创建目录 $_base 失败"
        cp -a "$_item/." "$INSTALL_DIR/$_base/" 2>/dev/null || fail material "复制素材 $_base 失败"
    else
        cp -a "$_item" "$INSTALL_DIR/" 2>/dev/null || fail material "复制素材 $_base 失败"
    fi
done

# 安装脚本自身也留一份（便于目标机运维复查）
cp -a "$PACKAGE_ROOT/install.sh" "$INSTALL_DIR/install.sh" 2>/dev/null || true
chmod 0755 "$INSTALL_DIR/install.sh" 2>/dev/null || true

# 单元安装器同样留一份在安装目录：包根可能是临时目录（装完即删），
# 渲染单元时必须从安装目录读模板与安装器。
cp -a "$PACKAGE_ROOT/install-systemd.sh" "$INSTALL_DIR/install-systemd.sh" 2>/dev/null || true
chmod 0755 "$INSTALL_DIR/install-systemd.sh" 2>/dev/null || true

# 二进制落盘位置：保持清单里的相对结构（清单写 pty_worker/xxx 就落 pty_worker/xxx）
BIN_PATH="$INSTALL_DIR/$BIN_SUBDIR/$BIN_FILE"
[ -f "$BIN_PATH" ] || fail material "安装包内找不到二进制 $BINARY"

# 补执行位：包可能是在 Windows 上打包的（Windows 不保存执行位，归档里记成 644），
# 目标机上补上才能执行。
chmod 0755 "$BIN_PATH" 2>/dev/null || true
[ -x "$BIN_PATH" ] || fail material "二进制没有执行权限（无法在目标机执行）：$BIN_PATH"

# 二进制的工作目录：进入它所在子目录（清单写 pty_worker/xxx 就进 pty_worker/）
BIN_WORKDIR="$INSTALL_DIR/$BIN_SUBDIR"
[ -d "$BIN_WORKDIR" ] || BIN_WORKDIR="$INSTALL_DIR"

# ---------- 编译工具链（监听器节点包内自带） ----------

TOOLCHAIN=""
if [ "${XT_SKIP_TOOLCHAIN:-0}" != "1" ] && [ -d "$INSTALL_DIR/tools" ]; then
    # 归档里的权限位可能在打包/传输中丢失，工具链必须可执行。
    chmod 0755 "$INSTALL_DIR/tools/garble" "$INSTALL_DIR/tools/upx" "$INSTALL_DIR/tools/Mangle" 2>/dev/null || true
    if [ -f "$INSTALL_DIR/tools/go.tar.gz" ]; then
        _note "展开 Go 工具链：$INSTALL_DIR/tools/go"
        # 升级时整份替换，避免新旧版本文件混在一起。
        rm -rf "$INSTALL_DIR/tools/go"
        if tar -xzf "$INSTALL_DIR/tools/go.tar.gz" -C "$INSTALL_DIR/tools" >>"$INSTALL_LOG" 2>&1; then
            rm -f "$INSTALL_DIR/tools/go.tar.gz"
            chmod -R 0755 "$INSTALL_DIR/tools/go/bin" 2>/dev/null || true
        else
            _warn "解压 Go 工具链失败（$INSTALL_DIR/tools/go.tar.gz）：后门编译能力不可用"
        fi
    fi
    if [ -x "$INSTALL_DIR/tools/go/bin/go" ]; then
        # 工具链装在非默认路径，GOROOT 必须显式给（go 发行版把 /usr/local/go 编死在二进制里）。
        # tools/bin/go 供 garble 这类「从 PATH 找 go」的子进程使用。
        mkdir -p "$INSTALL_DIR/tools/bin"
        ln -sf ../go/bin/go "$INSTALL_DIR/tools/bin/go" 2>/dev/null || true
        # GOCACHE/GOPATH 必须显式落盘：systemd 单元没有 HOME，
        # go 找不到默认构建缓存时会直接拒绝编译（报 GOCACHE is not defined）。
        mkdir -p "$INSTALL_DIR/tools/gocache" "$INSTALL_DIR/tools/gopath"
        chmod 0700 "$INSTALL_DIR/tools/gocache" "$INSTALL_DIR/tools/gopath" 2>/dev/null || true
        if "$INSTALL_DIR/tools/go/bin/go" version >>"$INSTALL_LOG" 2>&1; then
            TOOLCHAIN="$INSTALL_DIR/tools"
            _note "Go 工具链就绪：$("$INSTALL_DIR/tools/go/bin/go" version 2>/dev/null | head -1)"
        else
            _warn "包内 Go 工具链在目标机无法执行（架构或运行库不兼容）：改用系统 Go 或改用镜像部署"
        fi
    fi
fi

# mingw 交叉工具链体积大且依赖目标库，不打进包：缺了就在这里尽力补。
# 只有 stager 需要它，装不上只降级这一种载荷，不阻断安装。
if [ "$KIND" = "listener" ] && [ "${XT_SKIP_MINGW:-0}" != "1" ]; then
    if ! command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1; then
        if [ "$(id -u)" = "0" ] && command -v apt-get >/dev/null 2>&1; then
            _note "安装 mingw-w64（stager 交叉编译用；可用 XT_SKIP_MINGW=1 关闭）"
            _apt_ok=0
            if command -v timeout >/dev/null 2>&1; then
                timeout 300 apt-get update -qq >>"$INSTALL_LOG" 2>&1 || true
                timeout 300 apt-get install -y --no-install-recommends mingw-w64 >>"$INSTALL_LOG" 2>&1 && _apt_ok=1 || true
            else
                apt-get update -qq >>"$INSTALL_LOG" 2>&1 || true
                apt-get install -y --no-install-recommends mingw-w64 >>"$INSTALL_LOG" 2>&1 && _apt_ok=1 || true
            fi
            if [ "$_apt_ok" = "1" ]; then
                _note "mingw-w64 已安装"
            else
                _warn "mingw-w64 安装失败：stager 生成不可用（其余载荷不受影响，可自行安装后重启节点）"
            fi
        else
            _warn "未安装 mingw-w64：stager 生成不可用（非 root 或无 apt-get，可自行安装）"
        fi
    fi
fi

# ---------- 引导配置与接入密钥 ----------

# 配置、key.txt 与二进制同处一目录：worker 的工作目录就是这里，
# fileworker 的 data/ 存储根（相对 CWD）也随之落在同一层。
#
# 配置文件名统一是 config.json：六个节点同名，目录彼此独立所以不会撞。
# 存量部署里按旧名（<二进制名>.json）放着的配置会被自动认领。
CONFIG_NAME="config.json"
CONFIG_PATH="$INSTALL_DIR/$BIN_SUBDIR/$CONFIG_NAME"

# 存量部署的配置按旧名（<二进制名>.json）放着：先认领它。
# 绝不能让 --init 生成一份空配置——那会丢掉路由与接入密钥，
# 已编译的后门会集体失联、节点身份变更（前端要重新录入密钥）。
# 旧文件原地保留：换回旧版本二进制时它读的还是旧文件名。
LEGACY_CONFIG_PATH="$INSTALL_DIR/$BIN_SUBDIR/$(basename "$BINARY").json"
if [ ! -f "$CONFIG_PATH" ] && [ -f "$LEGACY_CONFIG_PATH" ]; then
    cp "$LEGACY_CONFIG_PATH" "$CONFIG_PATH" 2>/dev/null \
        || fail init "认领旧配置失败（检查 $LEGACY_CONFIG_PATH 是否可读）"
    chmod 0600 "$CONFIG_PATH" 2>/dev/null || true
    echo "已认领旧配置：$LEGACY_CONFIG_PATH → $CONFIG_PATH" >&2
fi

# 包内 config.json 是该节点的**初始配置**：只在目标机完全没有既有配置时落盘。
# 升级时保留目标机上的配置（节点身份、控制面路由、接入密钥都不变）。
TEMPLATE_PATH="$PACKAGE_ROOT/config.json"
if [ -f "$TEMPLATE_PATH" ]; then
    # 模板另存一份，方便运维对照包里的缺省值与目标机上的实际值。
    cp "$TEMPLATE_PATH" "$INSTALL_DIR/config.json.template" 2>/dev/null || true
    chmod 0600 "$INSTALL_DIR/config.json.template" 2>/dev/null || true
    if [ ! -f "$CONFIG_PATH" ]; then
        cp "$TEMPLATE_PATH" "$CONFIG_PATH" 2>/dev/null || fail init "落盘包内 config.json 失败（检查 $CONFIG_PATH 是否可写）"
        chmod 0600 "$CONFIG_PATH" 2>/dev/null || true
        _note "已按包内 config.json 落盘初始配置：$CONFIG_PATH"
    fi
fi

cd "$BIN_WORKDIR" || fail init "无法进入应用目录 $BIN_WORKDIR"

# --init 是幂等引导：生成/补齐配置与 key.txt 后退出，不监听、不建库。
# 已有配置只补缺，key.txt 保持不变——升级不换身份。
#
# 注意：set -e 下不能用 `[ ... ] && cmd` 拼条件（条件为假会让整条命令返回非零
# 从而退出脚本），一律用 if。
#
# 部署期要注入的单值走通用覆盖参数 --set <JSON路径>=<值>；单项覆盖参数
# （--name/--rpc-listen/--rpc-addr/--listen-api/--listen-beacon）已移除。
run_init() {
    "./$BIN_FILE" --init --config "$CONFIG_PATH" "$@" >>"$INSTALL_LOG" 2>&1 \
        || fail init "初始化配置与接入密钥失败（详见 $INSTALL_LOG）"
}

set -- 
if [ -n "$NODE_NAME" ]; then set -- "$@" --set "name=$NODE_NAME"; fi
if [ -n "$XT_RPC_LISTEN" ]; then set -- "$@" --set "rpc_listen=$XT_RPC_LISTEN"; fi
if [ -n "$XT_RPC_ADDR" ]; then set -- "$@" --set "rpc_addr=$XT_RPC_ADDR"; fi
if [ -n "$XT_LISTEN_API" ]; then set -- "$@" --set "listen_api=$XT_LISTEN_API"; fi
if [ -n "$XT_LISTEN_BEACON" ]; then set -- "$@" --set "listen_beacon=$XT_LISTEN_BEACON"; fi
# 工具链路径只注入给「配置里有 builder 段」的节点（监听器节点），
# 其余节点没有这些字段，硬塞会让 --set 报错。
if [ -n "$TOOLCHAIN" ] && grep -q '"builder"[[:space:]]*:' "$CONFIG_PATH" 2>/dev/null; then
    set -- "$@" --set "builder.go=$TOOLCHAIN/go/bin/go"
    if [ -x "$TOOLCHAIN/garble" ]; then set -- "$@" --set "builder.garble=$TOOLCHAIN/garble"; fi
    if [ -x "$TOOLCHAIN/upx" ]; then set -- "$@" --set "builder.upx=$TOOLCHAIN/upx"; fi
    if [ -x "$TOOLCHAIN/Mangle" ]; then set -- "$@" --set "builder.mangle=$TOOLCHAIN/Mangle"; fi
    if [ -d "$INSTALL_DIR/beacons" ]; then set -- "$@" --set "builder.beacons_dir=$INSTALL_DIR/beacons"; fi
fi
run_init "$@"

# ---------- 对外地址 ----------
#
# public_addr 是「安装时才知道」的字段：包内模板留空，安装脚本也不采集它。
# 这里按目标机默认路由地址 + 本节点监听端口推导，让装完的节点开箱可拨号。
# 显式给值时不推导，已有非空值也不覆盖（升级不破坏运维的手工配置）。
if [ "${XT_NO_AUTO_PUBLIC_ADDR:-0}" != "1" ] || [ -n "${XT_PUBLIC_ADDR:-}" ]; then
    PUBLIC_IP=""
    if [ -z "${XT_PUBLIC_ADDR:-}" ]; then
        PUBLIC_IP="$(public_ip)"
        if [ -z "$PUBLIC_IP" ]; then
            _warn "无法确定本机对外地址：public_addr 留空，请在 config.json 里手填后重启"
        fi
    fi
    set --
    case "$KIND" in
        file)
            # 文件节点有两个对外地址：操作员面与数据面，端口各自独立。
            _pub_host="${XT_PUBLIC_ADDR:-}"
            _pub_host="${_pub_host%%:*}"
            if [ -z "${XT_PUBLIC_ADDR:-}" ]; then _pub_host="$PUBLIC_IP"; fi
            for _pair in "public_addr_api:listen_api" "public_addr_beacon:listen_beacon"; do
                _field="${_pair%%:*}"
                _listen_field="${_pair##*:}"
                _cur="$(config_str "$CONFIG_PATH" "$_field")"
                if [ -z "$_cur" ] && [ -n "$_pub_host" ]; then
                    _lp="$(port_of "$(config_str "$CONFIG_PATH" "$_listen_field")")"
                    if [ -n "$_lp" ]; then
                        set -- "$@" --set "$_field=$_pub_host:$_lp"
                        _note "对外地址：$_field=$_pub_host:$_lp"
                    fi
                fi
            done
            ;;
        *)
            _cur="$(config_str "$CONFIG_PATH" "public_addr")"
            if [ -z "$_cur" ]; then
                if [ -n "${XT_PUBLIC_ADDR:-}" ]; then
                    set -- "$@" --set "public_addr=$XT_PUBLIC_ADDR"
                    _note "对外地址：public_addr=$XT_PUBLIC_ADDR"
                elif [ -n "$PUBLIC_IP" ]; then
                    _lp="$(port_of "$(config_str "$CONFIG_PATH" "listen")")"
                    if [ -n "$_lp" ]; then
                        set -- "$@" --set "public_addr=$PUBLIC_IP:$_lp"
                        _note "对外地址：public_addr=$PUBLIC_IP:$_lp"
                    fi
                fi
            fi
            ;;
    esac
    if [ $# -gt 0 ]; then run_init "$@"; fi
fi

# ---------- 服务化 ----------

# 单元模板与单元安装器随包分发，但包根可能是临时目录（装完即删），
# 所以先落到安装目录，再从安装目录读模板渲染。模板文件名与包内二进制同名。
UNIT_TEMPLATE="$INSTALL_DIR/$BIN_FILE.service"
[ -f "$UNIT_TEMPLATE" ] || fail service "安装目录里缺少 systemd 单元模板 $BIN_FILE.service"
[ -f "$INSTALL_DIR/install-systemd.sh" ] || fail service "安装目录里缺少单元安装器 install-systemd.sh"

# 旧版本安装器在无 systemd 环境留下的看护脚本：留着它就会在单元之外再拉起一份
# 进程。升级时清掉。
rm -f "$INSTALL_DIR/monitor.sh" 2>/dev/null || true

# 编译工具链装在安装目录里，服务环境必须带 GOROOT / GOPATH / GOCACHE 与 PATH：
# go 发行版把 GOROOT 编死为 /usr/local/go，装在别处会被 go 自己判成损坏；
# garble 又从 PATH 里找 go；systemd 单元没有 HOME，不显式给 GOCACHE 时
# go build 会以「GOCACHE is not defined」直接失败。这几项由单元安装器写进单元。
_install_service() {
    if [ -n "$TOOLCHAIN" ]; then
        set -- "$@" --toolchain "$TOOLCHAIN"
    fi
    sh "$INSTALL_DIR/install-systemd.sh" "$@"
}

SERVICE_MODE="systemd:$UNIT_NAME.service"
if ! _install_service \
        --unit "$UNIT_TEMPLATE" \
        --name "$UNIT_NAME" \
        --dir "$BIN_WORKDIR" \
        --bin "$BIN_PATH" \
        --config "$CONFIG_PATH" \
        --log "$LOG_DIR/worker.log" >>"$INSTALL_LOG" 2>&1; then
    fail service "安装 systemd 单元 $UNIT_NAME.service 失败（详见 $INSTALL_LOG）"
fi
_note "已安装 systemd 单元：$UNIT_NAME.service（工作目录 $BIN_WORKDIR）"

# 端口是否已在监听。systemd 显示 active 只说明进程活着——gRPC 端口可能
# 还没开始监听（master 的自动登记会立刻拨号，监听未就绪就会失败）。
_port_listening() {
    _pl="$(_listen_port "$1")"
    [ -n "$_pl" ] || return 1
    if command -v ss >/dev/null 2>&1; then
        ss -lnt 2>/dev/null | grep -qE "[:.]${_pl}[[:space:]]"
    elif command -v netstat >/dev/null 2>&1; then
        netstat -lnt 2>/dev/null | grep -qE "[:.]${_pl}[[:space:]]"
    else
        return 0
    fi
}

# ---------- 就绪等待 ----------

# 就绪判定要「恰好 active」：systemd 在重启循环里的状态是 activating，
# 而 systemctl is-active 对 activating 也返回退出码 0——只看退出码会把
# 反复起不来的服务误判成就绪。这里比对输出文本，并二次确认状态稳定。
_wait_ready() {
    _n=0
    while [ "$_n" -lt 30 ]; do
        _st="$(systemctl is-active "$UNIT_NAME.service" 2>/dev/null || true)"
        if [ "$_st" = "active" ] && _port_listening "${XT_RPC_LISTEN:-$DEFAULT_RPC_LISTEN}"; then
            sleep 3
            _st2="$(systemctl is-active "$UNIT_NAME.service" 2>/dev/null || true)"
            if [ "$_st2" = "active" ] && _port_listening "${XT_RPC_LISTEN:-$DEFAULT_RPC_LISTEN}"; then
                return 0
            fi
        fi
        sleep 1
        _n=$((_n + 1))
    done
    return 1
}

if ! _wait_ready; then
    # 失败时把单元停掉，别留下无限重启的僵尸单元。
    systemctl stop "$UNIT_NAME.service" >/dev/null 2>&1 || true
    systemctl disable "$UNIT_NAME.service" >/dev/null 2>&1 || true
    fail service "服务启动后未就绪（检查 $LOG_DIR/worker.log 或 systemctl status $UNIT_NAME.service）"
fi

# ---------- 回读接入密钥与监听端口 ----------

# 接入密钥在**配置同目录**（worker 的 key.txt 规则：与配置文件同目录），
# 即二进制所在目录——不是安装目录根。
if [ -f "$BIN_WORKDIR/key.txt" ]; then
    ACCESS_KEY=$(tr -d ' \t\r\n' < "$BIN_WORKDIR/key.txt")
fi

# 监听端口优先用入参；没有就从配置里读。
if [ -z "$RPC_LISTEN" ] && [ -f "$CONFIG_PATH" ]; then
    RPC_LISTEN=$(sed -n 's/.*"rpc_listen"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$CONFIG_PATH" | head -1)
fi

succeed
