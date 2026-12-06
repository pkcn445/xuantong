#!/bin/bash
# 裸机发版打包：产出**单文件交付包**（内含完整交付目录）。
#
#   package.sh                          # 交付包 build/dist/xuantong_release_v1.0.0.zip
#   package.sh master http              # 只出这两个节点的 zip（调试用）
#   package.sh --version v1.2.0         # 指定交付版本（目录名、单文件包名与包内清单都用它）
#   package.sh -n master -o /tmp/rel    # 自定义输出根目录
#
# 交付包内容（解压得到同名目录）：
#   xuantong_release_<版本>/
#   ├── master.zip               二进制 + config.json + 单元 + 单元安装器 + README.md
#   ├── http_bind_worker.zip     标准安装包 + beacons/ + tools/（编译工具链）
#   ├── fileworker.zip           标准安装包
#   ├── pty_worker.zip
#   ├── nc_worker.zip
#   ├── proxy_worker.zip
#   ├── SDK.zip                  sdk/ 源码套件（含 vendor/，可离线构建）
#   ├── dsh-xuantong-<版本>.zip  DSH 插件安装包（解压即用，含 INSTALL.md）
#   ├── README.md                交付说明（逐个包的作用、部署顺序、校验方式）
#   └── SHA256SUMS.txt           逐包校验和
#
# 最终交付物是一个压缩包：<输出根目录>/xuantong_release_<版本>.zip；构建机上的
# 未压缩交付目录会保留在 <输出根目录>/xuantong_release_<版本>/ 便于检查。
# DSH 插件只交付 zip 一种形态（npm tgz 仅存在于插件源码目录的本地 dist/，不随发版）。
#
# worker 包是 xt-package/1 标准安装包（包根：package.json + install.sh +
# config.json + 二进制 + systemd 单元 + 单元安装器），传到目标机后跑 install.sh
# 即可安装；master 包与 SDK 包不带 install.sh。
#
# 每个包都带该节点的 systemd 单元模板（deploy/systemd/<二进制>.service）与单元
# 安装器（install-systemd.sh）：节点服务由 systemd 托管，单元内容在目标机上
# 由安装器渲染生成。
#
# 包内 config.json 是**初始配置模板**：密钥字段留空，节点身份由目标机
# 安装时生成。打包结束前会断言这一点（见 assert_config_has_no_secrets）。
#
# 依赖 backend 已产出；单独执行本脚本前先跑那一步。zip 用宿主机 `zip`
# 命令或 `python3`（都没有时报错并提示安装）。
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$DIR/../.." && pwd)"
# shellcheck source=common.sh
source "$DIR/common.sh"
cd "$ROOT"

BIN=build/dist/bin
STAGE=build/dist/package-stage
RELEASE_STAGE=build/release
OUTPUT=""
VERSION="${XT_RELEASE_VERSION:-v1.0.0}"
WITH_SDK=""
WITH_DSH_PLUGIN=""
DSH_PLUGIN_DIR="dsh-plugin-xuantong"
DSH_PLUGIN_FILES=""
DSH_PLUGIN_ROW=""
DSH_PLUGIN_SECTION=""
DSH_PLUGIN_VERSION_LINE=""
ZIP_TOOL=""

usage() {
    cat <<'EOF'
用法: package.sh [选项] [节点...]

把选中的节点组装成发版产物：缺省产出单文件交付包
`xuantong_release_<版本>.zip`（解压得到同名交付目录，内含 README.md 与逐包校验和）。

选项：
  -n, --nodes LIST   指定节点列表（逗号或空格分隔）
  -a, --all          全部节点（缺省）
      --version V    交付版本，缺省 v1.0.0（也可用 XT_RELEASE_VERSION）
      --no-sdk       交付目录里不打 SDK.zip
      --with-sdk     交付目录里强制打 SDK.zip（部分节点交付时也打）
      --no-dsh-plugin       交付目录里不打 DSH 插件包（默认打）
      --with-dsh-plugin     强制打 DSH 插件包（默认已打，显式声明用）
  -o, --output PATH  输出根目录（缺省 build/dist）
  -h, --help         显示本帮助

示例：
  package.sh                              # build/dist/xuantong_release_v1.0.0.zip
  package.sh -n master,http               # 只打 master.zip 与 http_bind_worker.zip
  package.sh --version v1.2.0             # 交付包名与清单版本都改成 v1.2.0

EOF
    xt_nodes_usage
}

while [ $# -gt 0 ]; do
    case "$1" in
        -n|--nodes)  [ $# -ge 2 ] || xt_die "$1 需要一个参数"; xt_add_nodes "$2"; shift 2 ;;
        --nodes=*)   xt_add_nodes "${1#*=}"; shift ;;
        -a|--all)    xt_add_nodes all; shift ;;
        --version)   [ $# -ge 2 ] || xt_die "$1 需要一个参数"; VERSION="$2"; shift 2 ;;
        --version=*) VERSION="${1#*=}"; shift ;;
        --with-sdk)  WITH_SDK=1; shift ;;
        --no-sdk)    WITH_SDK=0; shift ;;
        --with-dsh-plugin) WITH_DSH_PLUGIN=1; shift ;;
        --no-dsh-plugin)   WITH_DSH_PLUGIN=0; shift ;;
        -o|--output) [ $# -ge 2 ] || xt_die "$1 需要一个参数"; OUTPUT="$2"; shift 2 ;;
        --output=*)  OUTPUT="${1#*=}"; shift ;;
        -h|--help)   usage; exit 0 ;;
        --)          shift; [ $# -eq 0 ] || xt_add_nodes "$@"; break ;;
        -*)          xt_die "未知参数：$1（-h 查看用法）" ;;
        *)           xt_add_nodes "$1"; shift ;;
    esac
done

xt_finish_nodes

# release_config_template 返回节点的初始配置模板路径。
#
# master 的模板复用仓库里那份占位模板（`Config/config.json.example`），
# 不再另存一份——两份早晚会漂移；worker 的模板在 build/release/configs/。
# 定义在打包前检查之前：检查阶段就要用到它。
release_config_template() {
    case "$1" in
        master) printf '%s\n' "Config/config.json.example" ;;
        *)      printf '%s\n' "$RELEASE_STAGE/configs/$(xt_node_dir "$1").json" ;;
    esac
}

# ---------------------------------------------------------------- #
# 打包前检查
# ---------------------------------------------------------------- #
for node in $XT_SELECTED_NODES; do
    bin="$(xt_node_bin "$node")"
    [ -f "$BIN/$bin" ] || xt_die "缺少 $BIN/$bin；先跑 ./build.sh backend $node"
done

for node in $XT_SELECTED_NODES; do
    [ -f "$(release_config_template "$node")" ] \
        || xt_die "缺少节点配置模板 $(release_config_template "$node")"
    # 每个节点的 systemd 单元模板与单元安装器随包分发：单元内容在目标机上由
    # 安装器渲染生成，仓库里这份是唯一来源。
    [ -f "deploy/systemd/$(xt_node_bin "$node").service" ] \
        || xt_die "缺少节点单元模板 deploy/systemd/$(xt_node_bin "$node").service"
done
[ -f deploy/install-systemd.sh ] || xt_die "缺少单元安装器 deploy/install-systemd.sh"
[ -f "$RELEASE_STAGE/README-release.md" ] || xt_die "缺少交付说明模板 $RELEASE_STAGE/README-release.md"
[ -f "$RELEASE_STAGE/master-README.md" ] || xt_die "缺少 master 部署指南模板 $RELEASE_STAGE/master-README.md"
if xt_node_selected master; then
    [ -f Config/config.json.example ] || xt_die "缺少 master 配置模板 Config/config.json.example"
fi
if xt_node_selected http; then
    [ -d internal/httpworker/builder/beacons ] \
        || xt_die "缺少后门源码模板目录 internal/httpworker/builder/beacons"
    for tool in go.tar.gz garble upx Mangle; do
        [ -f "build/tools/$tool" ] || xt_die "缺少编译工具链 build/tools/$tool（监听器节点的包必须自带）"
    done
fi
if [ -z "$WITH_SDK" ]; then
    # 全量交付才默认带 SDK；只发部分节点时按需显式 --with-sdk。
    if [ "$XT_SELECTED_NODES" = "$XT_ALL_NODES" ]; then WITH_SDK=1; else WITH_SDK=0; fi
fi
if [ "$WITH_SDK" = 1 ]; then
    [ -f sdk/go.mod ] || xt_die "缺少 SDK 模块 sdk/go.mod（--no-sdk 可跳过）"
fi
# DSH 插件默认随任何一次交付一起发（与节点选择无关）：它是平台的 AI 作战编排入口，
# 客户拿到平台包后可直接安装到 DSH；--no-dsh-plugin 可跳过。
if [ -z "$WITH_DSH_PLUGIN" ]; then WITH_DSH_PLUGIN=1; fi
if [ "$WITH_DSH_PLUGIN" = 1 ]; then
    [ -f "$DSH_PLUGIN_DIR/package.json" ] \
        || xt_die "缺少 DSH 插件目录 $DSH_PLUGIN_DIR（--no-dsh-plugin 可跳过）"
fi

# ---------------------------------------------------------------- #
# 公共助手
# ---------------------------------------------------------------- #

# 台账类别：打包短名 -> 台账 kind（master 台账按 kind 路由，填错会注册错位）
xt_node_kind() {
    case "$1" in
        http)   echo listener ;;
        pty)    echo pty ;;
        file)   echo file ;;
        nc)     echo nc ;;
        proxy)  echo proxy ;;
        master) echo master ;;
        *) return 1 ;;
    esac
}

# 目标架构（与 uname -m 对应；XT_PACKAGE_ARCH 可覆盖）
xt_package_arch() {
    if [ -n "${XT_PACKAGE_ARCH:-}" ]; then
        printf '%s\n' "$XT_PACKAGE_ARCH"
        return
    fi
    case "$(uname -m)" in
        x86_64|amd64) echo amd64 ;;
        aarch64|arm64) echo arm64 ;;
        armv7l|armv7) echo arm ;;
        *) echo "$(uname -m)" ;;
    esac
}

# 构建提交与日期（写进交付说明，便于客户核对拿到的是哪一次构建）
xt_git_commit() {
    # 源码归档（没有 .git）或 CI 需要可复现的提交号时，用 XT_GIT_COMMIT 显式注入。
    if [ -n "${XT_GIT_COMMIT:-}" ]; then
        printf '%s\n' "$XT_GIT_COMMIT"
        return
    fi
    if command -v git >/dev/null 2>&1; then
        git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo dev
    else
        echo dev
    fi
}

# strip_crlf 把脚本的行尾 CR 去掉。
#
# 不要用 `sed 's/\r$//'`：sed 正则里的 \r 是普通字符 r，会把行尾的 r
# 一起删掉（`xuantong-master` 变成 `xuantong-maste`，start.sh 于是找不到
# 任何二进制）。这里只用 bash 内建处理 CR，不依赖 sed/tr 的转义方言。
strip_crlf() {
    local f="$1" tmp="$1.lf" line
    while IFS= read -r line || [ -n "$line" ]; do
        printf '%s\n' "${line%$'\r'}"
    done < "$f" > "$tmp"
    mv "$tmp" "$f"
}

# render_template 把模板里的占位符替换成这次交付的实际值。
#
# 占位符：{{VERSION}} / {{BUILD_DATE}} / {{GIT_COMMIT}} / {{DELIVERED}} /
# {{DSH_PLUGIN_ROW}} / {{DSH_PLUGIN_SECTION}}（后两者在 --no-dsh-plugin 时为空）。
# 用纯 bash 替换而不是 sed：DSH 插件小节是多行文本，sed 的 s 命令放不下换行；
# 也避免了值里出现 sed 分隔符（|）时被误解。
render_template() {
    local src="$1" dst="$2" delivered="$3" line
    local build_date commit
    build_date="$(date +%Y-%m-%d)"
    commit="$(xt_git_commit)"
    : > "$dst"
    while IFS= read -r line || [ -n "$line" ]; do
        # 替换值一律加双引号：bash 5.2+ 的 patsub_replacement 默认把替换串里的
        # 未引用 & 当成「匹配到的原文」，DSH 插件小节里的 “ATT&CK” 会被破坏。
        line="${line//'{{VERSION}}'/"$VERSION"}"
        line="${line//'{{BUILD_DATE}}'/"$build_date"}"
        line="${line//'{{GIT_COMMIT}}'/"$commit"}"
        line="${line//'{{DELIVERED}}'/"$delivered"}"
        line="${line//'{{DSH_PLUGIN_ROW}}'/"$DSH_PLUGIN_ROW"}"
        line="${line//'{{DSH_PLUGIN_SECTION}}'/"$DSH_PLUGIN_SECTION"}"
        line="${line//'{{DSH_PLUGIN_VERSION_LINE}}'/"$DSH_PLUGIN_VERSION_LINE"}"
        printf '%s\n' "$line" >> "$dst"
    done < "$src"
}

# detect_zip_tool 选择一个可用的 zip 打包方式。
#
# 目标机不需要 zip（安装器会转成 tar.gz），但**构建宿主机**需要能产 zip：
# 优先 zip 命令，其次 python3 的 zipfile 模块，都没有就给出安装提示。
detect_zip_tool() {
    if command -v zip >/dev/null 2>&1; then
        ZIP_TOOL=zip
        return
    fi
    if command -v python3 >/dev/null 2>&1 && python3 -c 'import zipfile' >/dev/null 2>&1; then
        ZIP_TOOL=python3
        return
    fi
    xt_die "未找到 zip 打包工具：请安装 zip（apt install zip）或 python3"
}

# create_zip 把源目录**内容**打成一个 zip（条目相对源目录，不带顶层壳）。
create_zip() {
    local out="$1" srcdir="$2"
    mkdir -p "$(dirname "$out")"
    rm -f "$out"
    case "$ZIP_TOOL" in
        zip)     ( cd "$srcdir" && zip -qr -X "$out" . ) ;;
        python3) ( cd "$srcdir" && python3 -m zipfile -c "$out" . ) ;;
        *)       xt_die "内部错误：未选择 zip 工具" ;;
    esac
    [ -s "$out" ] || xt_die "zip 打包失败：$out"
}

# create_tree_zip 把目录**连同顶层目录名**打成 zip（单文件交付包形态）。
#
# 解压后得到 `xuantong_release_<版本>/` 整个交付目录，而不是把几十个包散落到
# 当前目录：避免用户误把单个节点包当成完整交付、或漏看 README.md。
create_tree_zip() {
    local out="$1" srcdir="$2"
    local parent base
    parent="$(cd "$(dirname "$srcdir")" && pwd)"
    base="$(basename "$srcdir")"
    mkdir -p "$(dirname "$out")"
    rm -f "$out"
    case "$ZIP_TOOL" in
        zip)
            ( cd "$parent" && zip -qr -X "$out" "$base" )
            ;;
        python3)
            ( cd "$parent" && python3 - "$out" "$base" <<'PY'
import os
import sys
import zipfile

out, base = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(out, 'w', zipfile.ZIP_DEFLATED) as zf:
    for root, dirs, files in os.walk(base):
        dirs.sort()
        files.sort()
        for name in files:
            path = os.path.join(root, name)
            zf.write(path, path)
PY
            )
            ;;
        *)
            xt_die "内部错误：未选择 zip 工具"
            ;;
    esac
    [ -s "$out" ] || xt_die "zip 打包失败：$out"
}

# assert_elf 拦住非 Linux 产物：目标机是 Linux，PE 二进制装上去只会
# "Exec format error"。在 Windows 上打包时这一步会先失败。
assert_elf() {
    local bin="$1" what="$2"
    if ! head -c 4 "$bin" | grep -q 'ELF'; then
        xt_die "$what 的二进制不是 ELF（当前平台编译的产物无法安装到 Linux 目标机）；请用 Linux 环境或交叉编译（GOOS=linux）后再打包"
    fi
}

# write_installer 在包根写 install.sh 与 package.json（worker 包）。
#
# 包根即安装根：清单里的 binary 就是包根下的文件名，install.sh 落盘后
# 目录结构与包内一致。
write_installer() {
    local appdir="$1" node="$2"
    local kind name version arch bin desc sha

    kind="$(xt_node_kind "$node")" || xt_die "节点 $node 没有对应的台账类别"
    name="xuantong-$node"
    version="$VERSION"
    arch="$(xt_package_arch)"
    bin="$(xt_node_bin "$node")"
    desc="$(xt_node_desc "$node")"
    sha="$(sha256sum "$appdir/$bin" | awk '{print $1}')"

    assert_elf "$appdir/$bin" "节点 $node"

    # 强制 LF 行尾：目标机的 /bin/sh（dash）不认 CRLF，会在 set -eu 这类
    # 行上报 "Illegal option"。Windows 上编辑的脚本常带 CRLF。
    cp "$DIR/install-worker.sh" "$appdir/install.sh"
    strip_crlf "$appdir/install.sh"
    chmod 0755 "$appdir/install.sh"

    cat > "$appdir/package.json" <<EOF
{
  "schema": "xt-package/1",
  "kind": "$kind",
  "name": "$name",
  "version": "$version",
  "os": ["linux"],
  "arch": ["$arch"],
  "binary": "$bin",
  "binary_sha256": "$sha",
  "description": "$desc"
}
EOF
    xt_info "注入标准安装包：$appdir/package.json（$kind / $version / $arch）"
}

# assert_no_runtime_secrets 拦住误打进包里的运行时密钥与数据文件。
#
# 发版包会分发给多个部署：只要有一份带密钥的配置混进来，所有部署
# 就又回到“共享同一把密钥”的老问题。库文件、引导口令同样不该随包走。
assert_no_runtime_secrets() {
    local appdir="$1" hit
    hit="$(find "$appdir" -type f \( -name 'config.json.bak' \
        -o -name 'master.json' -o -name 'master.json.bak' \
        -o -name 'http_bind_worker.json' -o -name 'pty_worker.json' \
        -o -name 'fileworker.json' -o -name 'nc_worker.json' -o -name 'proxy_worker.json' \
        -o -name 'admin_bootstrap.txt' -o -name '*.db' -o -name '*.db-wal' \
        -o -name '*.db-shm' -o -name 'key.txt' \) -print -quit)"
    [ -z "$hit" ] || xt_die "发版包里出现运行时密钥/数据文件：$hit（节点配置应由目标机首启生成）"
}

# assert_config_has_no_secrets 断言包内 config.json 是不含密钥的模板。
#
# 包里的 config.json 会被落盘成目标机的运行配置，所以它**必须**是模板：
# 六个密钥字段全部为空字符串。这条断言是「包内不带可用密钥」的最后一道闸。
assert_config_has_no_secrets() {
    local appdir="$1" cfg="$appdir/config.json"
    [ -f "$cfg" ] || xt_die "包内缺少 config.json：$appdir"
    if grep -Eq '"(session_key|secure_key|access_key|payload_secret|local_key)"[[:space:]]*:[[:space:]]*"[^"]+"' "$cfg"; then
        xt_die "包内 config.json 含非空密钥字段：$cfg（包内配置必须是无密钥模板）"
    fi
}

# verify_config_template 用**这一版二进制**跑一遍模板（--init），确认模板
# 能被接受、关键字段真的落盘。
#
# 这一步挡的是「字段名写错」：encoding/json 会静默忽略未知字段，模板拼错了
# 也能通过打包，直到部署完才发现配置没生效。master 模板另外断言空密钥被补齐。
verify_config_template() {
    local node="$1" tmpl="$2" bin work
    bin="$(xt_node_bin "$node")"
    work="$STAGE/verify-$node"
    rm -rf "$work"
    mkdir -p "$work"
    cp "$BIN/$bin" "$work/"
    cp "$tmpl" "$work/config.json"
    chmod 0600 "$work/config.json"
    if ! ( cd "$work" && "./$bin" --init -c config.json > init.log 2>&1 ); then
        xt_err_tail "$work/init.log"
        xt_die "配置模板 $tmpl 无法被 $bin --init 接受（见上方输出）"
    fi
    if [ "$node" = master ]; then
        if ! grep -Eq '"session_key"[[:space:]]*:[[:space:]]*"[^"]{16}"' "$work/config.json" \
            || ! grep -Eq '"secure_key"[[:space:]]*:[[:space:]]*"[^"]{16}"' "$work/config.json"; then
            xt_err_tail "$work/config.json"
            xt_die "master 模板的空密钥没有被 --init 补齐：$tmpl"
        fi
    fi
    if [ "$node" = http ]; then
        # 监听器模板必须真的写出 builder 段与随机路由（否则编译能力无从配置）。
        if ! grep -q '"builder"' "$work/config.json" || ! grep -q '"routes"' "$work/config.json"; then
            xt_err_tail "$work/config.json"
            xt_die "监听器模板的 builder/routes 段没有被 --init 写出：$tmpl"
        fi
    fi
    rm -rf "$work"
}

xt_err_tail() {
    [ -f "$1" ] || return 0
    xt_warn "—— $1 末尾 20 行 ——"
    tail -20 "$1" >&2 || true
}

# ---------------------------------------------------------------- #
# 组装：交付目录（缺省）
# ---------------------------------------------------------------- #

# populate_release_node 组装单个节点的包根（包根即安装根）。
populate_release_node() {
    local appdir="$1" node="$2"
    local bin nodedir cfg

    nodedir="$(xt_node_dir "$node")"
    cfg="$(release_config_template "$node")"
    bin="$(xt_node_bin "$node")"

    rm -rf "$appdir"
    mkdir -p "$appdir"
    cp "$BIN/$bin" "$appdir/"
    chmod 0755 "$appdir/$bin"
    assert_elf "$appdir/$bin" "节点 $node"
    cp "$cfg" "$appdir/config.json"
    # 模板是给人改的：属主可读写即可，进包不需要更宽的权限。
    chmod 0600 "$appdir/config.json"

    # systemd 单元模板 + 单元安装器：节点服务由 systemd 托管，单元内容在目标机
    # 上由安装器渲染生成。模板文件名与包内二进制同名。
    cp "deploy/systemd/$bin.service" "$appdir/$bin.service"
    strip_crlf "$appdir/$bin.service"
    chmod 0644 "$appdir/$bin.service"
    cp deploy/install-systemd.sh "$appdir/install-systemd.sh"
    strip_crlf "$appdir/install-systemd.sh"
    chmod 0755 "$appdir/install-systemd.sh"

    case "$node" in
        master)
            render_template "$RELEASE_STAGE/master-README.md" "$appdir/README.md" ""
            ;;
        http)
            # 后门模板树：编译植入物必需。temp/ 与 out/ 只留空目录——它们是
            # 运行期的编译工作区，不该把宿主机上的历史产物带进交付包。
            cp -r internal/httpworker/builder/beacons "$appdir/beacons"
            rm -rf "$appdir"/beacons/temp/* "$appdir"/beacons/out/* 2>/dev/null || true
            mkdir -p "$appdir/beacons/temp" "$appdir/beacons/out"
            # 编译工具链：Go 以 tar.gz 形态入包（发行版上万文件，摊开会让
            # 安装包文件数超限），安装脚本在目标机上摊开。
            mkdir -p "$appdir/tools"
            cp build/tools/go.tar.gz "$appdir/tools/"
            cp build/tools/garble build/tools/upx build/tools/Mangle "$appdir/tools/"
            chmod 0755 "$appdir/tools/garble" "$appdir/tools/upx" "$appdir/tools/Mangle"
            ;;
    esac

    assert_no_runtime_secrets "$appdir"
    assert_config_has_no_secrets "$appdir"

    # master 与 SDK 不带 install.sh；其余 worker 都是标准安装包。
    if [ "$node" != master ]; then
        write_installer "$appdir" "$node"
    fi
}

# build_sdk_zip 打 SDK 源码套件（含 vendor/，可在仓外离线构建）。
#
# 顶层就是模块根（go.mod 在 zip 根），解包即用；构建产物 dist/ 与本地缓存
# 不入包。
build_sdk_zip() {
    local out="$1" work="$STAGE/sdk"
    rm -rf "$work"
    mkdir -p "$work"
    cp -a sdk/. "$work/"
    rm -rf "$work/dist" "$work/.cache"
    # 运行时垃圾（本地配置、密钥、库）绝不该进交付包。
    find "$work" -type f \( -name '*_sdk.json' -o -name 'key.txt' \
        -o -name '*.db' -o -name '*.db-wal' -o -name '*.db-shm' \) -delete 2>/dev/null || true
    create_zip "$out" "$work"
    rm -rf "$work"
    xt_info "完成：$out（$(du -h "$out" | cut -f1)）"
}

# build_dsh_plugin 把 DSH 插件打包产物放进交付目录。
#
# 默认现场打包（cd dsh-plugin-xuantong && npm run pack）：先校验 playbook 定义、
# 跑插件单测，再出 zip（解压即用，含 INSTALL.md），保证交付的插件与本次源码一致。
# npm pack 顺带产出的 tgz 只留在插件目录本地，不进交付包。构建机没有 node/npm 时
# 回落到插件目录里已构建好的 dist 产物；两者都没有则报错。--no-dsh-plugin 可整体跳过。
build_dsh_plugin() {
    local rel="$1" pkgdir="$ROOT/$DSH_PLUGIN_DIR" ver zip pb_count pack_log

    [ -f "$pkgdir/package.json" ] \
        || xt_die "缺少 DSH 插件目录 $DSH_PLUGIN_DIR（--no-dsh-plugin 可跳过）"

    ver="$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' \
        "$pkgdir/package.json" | head -n 1)"
    [ -n "$ver" ] || xt_die "无法从 $DSH_PLUGIN_DIR/package.json 读取版本"
    pb_count="$(find "$pkgdir/playbooks" -maxdepth 1 -type f -name '*.json' 2>/dev/null | wc -l | tr -d ' ')"
    [ -n "$pb_count" ] || pb_count=0

    if command -v npm >/dev/null 2>&1 && command -v node >/dev/null 2>&1; then
        xt_info "打包 DSH 插件 $DSH_PLUGIN_DIR v$ver（npm run pack）"
        pack_log="$ROOT/build/dist/dsh-plugin-pack.log"
        mkdir -p "$(dirname "$pack_log")"
        if ! ( cd "$pkgdir" && npm run pack >"$pack_log" 2>&1 ); then
            tail -n 40 "$pack_log" >&2 || true
            xt_die "DSH 插件打包失败（日志：$pack_log）；--no-dsh-plugin 可跳过"
        fi
    else
        xt_warn "未找到 npm/node，使用 $DSH_PLUGIN_DIR/dist 里已有的插件产物（版本 $ver）"
    fi

    zip="$pkgdir/dist/dsh-xuantong-$ver.zip"
    [ -f "$zip" ] || xt_die "缺少 DSH 插件安装包 $zip；先跑 cd $DSH_PLUGIN_DIR && npm run pack"

    # 只交付 zip 一种形态：同时给 zip + npm tgz 会让用户不知道该装哪个。
    cp -f "$zip" "$rel/"
    DSH_PLUGIN_FILES="$(basename "$zip")"

    DSH_PLUGIN_ROW="| \`$(basename "$zip")\` | 任意 DSH 宿主机 | DSH Web/Desktop 插件：解压后在 Plugins → Add plugin 选择目录，或 \`plugin_manager install_bundle\` 指向该目录；含 $pb_count 个红队场景编排、3 个 Agent 工具与 3 个技能 |"

    DSH_PLUGIN_SECTION="## DSH 插件（AI 作战编排）

交付目录里的 \`dsh-xuantong-*.zip\` 是玄同的 DSH 插件（v$ver），与本次平台构建同源，也是
**唯一**的插件交付形态（npm tgz 只存在于插件源码目录的本地构建产物里，不随发版，避免误装）。

- **安装**：解压后把目录放到任意位置，在 DSH 的 Plugins 页面选「Add plugin」指向该目录；
  或执行 \`plugin_manager action=install_bundle target=<目录绝对路径>\`。
- **能力**：玄同作战台面板（会话/节点/审批 + 「作战编排」页签）、$pb_count 个红队场景 playbook、
  3 个 Agent 工具（xuantong / xuantong_ops / xuantong_report）、3 个技能，以及按 ATT&CK
  矩阵生成报告的数据包与提示词。
- **前置**：DSH 已运行、能访问 master 的 MCP 端点、在玄同控制台创建 MCP key；在插件面板
  打开「允许 Agent 调用」后，Agent 才能自动执行场景编排。
- 详细安装与使用说明见插件包内的 \`INSTALL.md\` / \`README.md\`。"

    DSH_PLUGIN_VERSION_LINE="- DSH 插件版本见交付目录里插件包内的 \`package.json\`"

    xt_info "完成：DSH 插件产物 $DSH_PLUGIN_FILES"
}

archive_release() {
    local outroot="$1"
    local rel="$outroot/xuantong_release_$VERSION"
    local delivered="" node appdir zipout count=0

    detect_zip_tool
    rm -rf "$STAGE"
    # 交付目录整份重建：上一次构建残留的 zip 会被 sha256sum 一起收进
    # SHA256SUMS.txt，等于把过期的包混进这次交付。
    rm -rf "$rel"
    mkdir -p "$rel"

    for node in $XT_SELECTED_NODES; do
        appdir="$STAGE/$node"
        populate_release_node "$appdir" "$node"
        verify_config_template "$node" "$(release_config_template "$node")"
        zipout="$rel/$(xt_node_dir "$node").zip"
        create_zip "$zipout" "$appdir"
        rm -rf "$appdir"
        delivered="${delivered:+$delivered、}$(basename "$zipout")"
        count=$((count + 1))
        xt_info "完成：$zipout（$(du -h "$zipout" | cut -f1)）"
    done

    if [ "$WITH_SDK" = 1 ]; then
        build_sdk_zip "$rel/SDK.zip"
        delivered="${delivered:+$delivered、}SDK.zip"
    fi

    if [ "$WITH_DSH_PLUGIN" = 1 ]; then
        build_dsh_plugin "$rel"
        delivered="${delivered:+$delivered、}$DSH_PLUGIN_FILES"
    fi

    # 交付说明与校验和：客户拿到目录先看这两份。
    render_template "$RELEASE_STAGE/README-release.md" "$rel/README.md" "$delivered"
    ( cd "$rel" && : > SHA256SUMS.txt &&
      for f in *.zip; do
          if [ -f "$f" ]; then sha256sum "$f" >> SHA256SUMS.txt; fi
      done )

    # 单文件交付包：整个交付目录打成一个 zip（解压即得到 xuantong_release_<版本>/）。
    local bundle="$outroot/xuantong_release_$VERSION.zip"
    create_tree_zip "$bundle" "$rel"

    rm -rf "$STAGE"
    sdk_note=""
    if [ "$WITH_SDK" = 1 ]; then sdk_note=" + SDK.zip"; fi
    dsh_note=""
    if [ "$WITH_DSH_PLUGIN" = 1 ]; then dsh_note=" + DSH 插件包"; fi
    xt_info "打包节点：$XT_SELECTED_NODES（$count 个节点包$sdk_note$dsh_note）"
    xt_info "交付目录：$rel"
    xt_info "单文件交付包：$bundle（$(du -h "$bundle" | cut -f1)）"
    xt_info "校验方式：cd $rel && sha256sum -c SHA256SUMS.txt；交付包本身可用 sha256sum $bundle"
    xt_info "部署说明：$rel/README.md（逐个包的作用与部署顺序；master 细节见 master.zip 内的 README.md）"
}

resolve_path() {
    case "$1" in
        /*) printf '%s\n' "$1" ;;
        *)  printf '%s\n' "$ROOT/$1" ;;
    esac
}

# 输出不能落在打包临时目录里：archive_* 结束时会整目录删除
check_output_path() {
    case "$1" in
        "$ROOT/$STAGE"|"$ROOT/$STAGE"/*)
            xt_die "输出路径不能放在打包临时目录 $STAGE 里：$1" ;;
    esac
}

outroot="$(resolve_path "${OUTPUT:-build/dist}")"
check_output_path "$outroot"
archive_release "$outroot"

echo "Docker 部署请直接运行：./build.sh up"
