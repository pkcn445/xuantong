#!/bin/sh
# master 容器入口：准备数据目录、首启引导配置并启动 master。
#
# 数据目录 /data 由 compose 挂卷持久化（master.db、console-certs、config.json 都落在这里），
# 配置里的 db / cert_dir 是相对路径，所以以 /data 为工作目录启动。
# 控制台前端已内嵌进 master 二进制，镜像与数据卷里都不再放前端产物。
# 登录会话由 master 进程内置的内存会话存储保存，不需要任何外部会话中间件。
#
# 配置来源：/data/config.json（数据卷内），**不是**镜像里的配置模板。
# 首启时若该文件不存在，先生成一份——其中的 session_key / secure_key 是随机值，
# 每份部署各不相同，且随数据卷持久化（删卷即重置，等价于重置节点身份）。
# 绝不传 --force：--force 会先备份再重写并轮换密钥，secure_key 一变，
# 台账里已加密的接入密钥就再也解不开，所有节点都要重新添加。
set -e

# 旧版本把前端产物放在 /data/build/dist（指向镜像内产物的软链）。
# 前端现在内嵌在二进制里，这个软链没有用了，顺手清掉存量部署里的遗留。
rm -rf /data/build/dist

cd /data

MASTER_BIN=/APP/xuantong/xuantong-master
MASTER_CONFIG=/data/config.json

if [ ! -f "$MASTER_CONFIG" ]; then
    # 引导参数全部交给 master 自己在 --init 时写进 JSON：
    # master 镜像里没有 jq/python，用 sed 改 JSON 是拿"看起来对"换"下次就坏"。
    #   --public-host      控制台对外主机名，写进自签证书的名称条目
    #   --console-cert-dir 控制台证书目录，落在数据卷上，容器重建不丢
    # 生成的控制台默认明文（ssl.enabled=false）：控制台走 https 会让浏览器直连的
    # 终端与文件直传变成混合内容并被拦截。运维要加密就把 config.json 里的
    # ssl.enabled 改成 true——证书目录已经落在数据卷上，不换证书。
    # 子 shell 里用 set -- 组装参数，避免污染本脚本的位置参数。
    if ! (
        set -- --init --config "$MASTER_CONFIG"
        if [ -n "${XT_PUBLIC_HOST:-}" ]; then
            set -- "$@" --public-host "$XT_PUBLIC_HOST"
        fi
        set -- "$@" --console-cert-dir /data/console-certs
        exec "$MASTER_BIN" "$@"
    ) >/tmp/master-init.log 2>&1; then
        # 引导失败：原样转发 stderr 并以非 0 退出容器，不要带着半成品配置继续。
        cat /tmp/master-init.log >&2
        echo "master 配置引导失败，容器退出" >&2
        exit 1
    fi
    # 只转发不含令牌的行（令牌本身也不该进日志）。
    grep -v -i 'token' /tmp/master-init.log >&2 || true
    rm -f /tmp/master-init.log
    echo "master 配置已生成：$MASTER_CONFIG" >&2
fi

exec "$MASTER_BIN" --config "$MASTER_CONFIG" "$@"
