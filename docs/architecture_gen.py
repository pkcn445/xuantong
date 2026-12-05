#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""生成玄同(Xuantong)平台架构总览 SVG（纯标准库，无外部依赖）。"""

import sys

W, H = 1820, 1460

C = {
    "bg":      "#080b11",
    "panel":   "#111823",
    "panel2":  "#16202d",
    "panel3":  "#1c2836",
    "hover":   "#1b2634",
    "border":  "#1e2a3a",
    "borderl": "#27364a",
    "borders": "#35485f",
    "text":    "#e6ecf5",
    "text2":   "#93a3b8",
    "text3":   "#5f6f85",
    "primary": "#12d89a",
    "info":    "#38bdf8",
    "warn":    "#f5a524",
    "danger":  "#f2555a",
    "purple":  "#a78bfa",
    "sdk":     "#a9b8cc",
}

FONT = ("Noto Sans CJK SC,Source Han Sans SC,Microsoft YaHei,PingFang SC,"
        "WenQuanYi Micro Hei,sans-serif")
MONO = "JetBrains Mono,DejaVu Sans Mono,Consolas,monospace"

PARTS = []
WARN = []

def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")

def est_w(s, fs):
    w = 0.0
    for ch in str(s):
        o = ord(ch)
        if 0x1100 <= o <= 0x115F or 0x2E80 <= o <= 0xA4CF or 0xAC00 <= o <= 0xD7A3 \
           or 0xF900 <= o <= 0xFAFF or 0xFE30 <= o <= 0xFE6F or 0xFF00 <= o <= 0xFF60 \
           or 0xFFE0 <= o <= 0xFFE6:
            w += fs
        else:
            w += fs * 0.55
    return w

def check(s, fs, maxw, where):
    if est_w(s, fs) > maxw:
        WARN.append("%-22s %5.0fpx > %4.0fpx  %s" % (where, est_w(s, fs), maxw, s))

def text(x, y, s, fs=11.5, fill=None, anchor="start", weight=None, mono=False,
         halo=False, opacity=None):
    fill = fill or C["text"]
    a = ['x="%g"' % x, 'y="%g"' % y, 'font-size="%g"' % fs, 'fill="%s"' % fill,
         'text-anchor="%s"' % anchor, 'font-family="%s"' % (MONO if mono else FONT)]
    if weight:
        a.append('font-weight="%s"' % weight)
    if halo:
        a.append('stroke="%s" stroke-width="3.5" paint-order="stroke" stroke-linejoin="round"' % C["bg"])
    if opacity is not None:
        a.append('opacity="%g"' % opacity)
    PARTS.append("<text %s>%s</text>" % (" ".join(a), esc(s)))

def rect(x, y, w, h, fill, stroke=None, rx=10, sw=1.0, opacity=None, dash=None):
    a = ['x="%g"' % x, 'y="%g"' % y, 'width="%g"' % w, 'height="%g"' % h,
         'rx="%g"' % rx, 'fill="%s"' % fill]
    if stroke:
        a.append('stroke="%s"' % stroke)
        a.append('stroke-width="%g"' % sw)
    if dash:
        a.append('stroke-dasharray="%s"' % dash)
    if opacity is not None:
        a.append('opacity="%g"' % opacity)
    PARTS.append("<rect %s/>" % " ".join(a))

def line(x1, y1, x2, y2, stroke, sw=1.0, dash=None, opacity=None):
    a = ['x1="%g"' % x1, 'y1="%g"' % y1, 'x2="%g"' % x2, 'y2="%g"' % y2,
         'stroke="%s"' % stroke, 'stroke-width="%g"' % sw]
    if dash:
        a.append('stroke-dasharray="%s"' % dash)
    if opacity is not None:
        a.append('opacity="%g"' % opacity)
    PARTS.append("<line %s/>" % " ".join(a))

def path(pts, stroke, sw=1.7, dash=None, marker=None):
    d = "M %g %g " % (pts[0][0], pts[0][1])
    for p in pts[1:]:
        d += "L %g %g " % (p[0], p[1])
    a = ['d="%s"' % d, 'fill="none"', 'stroke="%s"' % stroke, 'stroke-width="%g"' % sw,
         'stroke-linecap="round"', 'stroke-linejoin="round"']
    if dash:
        a.append('stroke-dasharray="%s"' % dash)
    if marker:
        a.append('marker-end="url(#%s)"' % marker)
    PARTS.append("<path %s/>" % " ".join(a))

def edge(pts, color, dash=None, sw=1.7, marker="arr-p"):
    path(pts, color, sw=sw, dash=dash, marker=marker)

def panel(x, y, w, h, accent=None, fill=None, rx=10):
    rect(x, y, w, h, fill or C["panel"], C["borderl"], rx=rx, sw=1.1)
    if accent:
        rect(x, y + 14, 3, h - 28, accent, None, rx=1.5)

def heading(x, y, s, accent, fs=13.5):
    rect(x, y - 9, 8, 8, accent, None, rx=2)
    text(x + 15, y, s, fs, C["text"], weight="600")

def bullets(x, y, lines, fs=11.5, color=None, lh=16.5, gap=1.0):
    color = color or C["text2"]
    for i, s in enumerate(lines):
        yy = y + i * (lh + gap)
        text(x, yy, "·", fs, C["text3"])
        text(x + 9, yy, s, fs, color)
    return y + len(lines) * (lh + gap)

def chip(x, y, w, h, label, sub, color):
    rect(x, y, w, h, C["panel3"], color, rx=8, sw=1.0)
    text(x + w / 2, y + 20, label, 12.5, color, anchor="middle", weight="600")
    text(x + w / 2, y + 37, sub, 10.5, C["text2"], anchor="middle")


# ---------------------------------------------------------------- 画布 & 标记
PARTS.append('<rect x="0" y="0" width="%d" height="%d" fill="%s"/>' % (W, H, C["bg"]))
for name, col in (("p", C["primary"]), ("i", C["info"]), ("w", C["warn"]),
                  ("u", C["purple"]), ("g", C["text3"])):
    PARTS.append(
        '<marker id="arr-%s" viewBox="0 0 10 10" refX="9.2" refY="5" '
        'markerWidth="6.5" markerHeight="6.5" orient="auto-start-reverse">'
        '<path d="M0.6,0.8 L9.4,5 L0.6,9.2 L2.4,5 Z" fill="%s"/></marker>' % (name, col))

# ---------------------------------------------------------------- 标题
text(40, 48, "玄同 Xuantong · 平台架构总览", 30, C["text"], weight="700")
text(40, 78, "六进程 master / worker + 协议中立节点 SDK · 控制面 · 后门数据面 · 操作员数据面 三平面分离 · 字节流不经 master",
     13.5, C["text2"])

lx, ly = 980, 32
text(lx, ly, "图例", 12, C["text3"], weight="600")
leg = [
    (C["primary"], None, "控制面：master → worker（gRPC 明文 · 按需拨号）"),
    (C["info"],    None, "后门数据面：beacon → 节点（回连）"),
    (C["warn"],    "5 4", "操作员数据面：客户端 → 节点（一次性凭证直连）"),
    (C["purple"],  "5 4", "AI 终端中转（唯一例外：字节流经 master）"),
    (C["sdk"],     "6 5", "节点 SDK 层（开发期装配 · 第三方接入）"),
]
for i, (col, dash, label) in enumerate(leg):
    yy = ly + 24 + (i // 2) * 26
    xx = lx + (i % 2) * 420
    line(xx, yy - 4, xx + 34, yy - 4, col, 2.0, dash=dash)
    if i < 4:
        PARTS.append('<path d="M %g %g L %g %g L %g %g Z" fill="%s"/>'
                     % (xx + 34, yy - 9, xx + 44, yy - 4, xx + 34, yy + 1, col))
    text(xx + 52, yy, label, 11, C["text2"])
    check(label, 11, 360, "legend")

# ---------------------------------------------------------------- 分栏
COLS = [(40, 290), (360, 760), (900, 1340), (1470, 1790)]
NAMES = ["客户端 / 外部接入", "控制面 · master", "节点层 · worker × 5 类（协议中立）", "被控端"]
for i, ((x, w), name) in enumerate(zip(COLS, NAMES)):
    if i:
        sep = (COLS[i - 1][1] + x) / 2.0
        line(sep, 112, sep, 1080, C["border"], 1.0, dash="3 7")
    text(x, 132, name, 12.5, C["text3"], weight="600")
line(40, 146, 1790, 146, C["border"], 1.0)

# ---------------------------------------------------------------- C1 客户端
C1 = [
    (170, 140, "操作员浏览器", C["primary"], "Vue 3.5 + Vite 暗色控制台",
     ["10 个一级模块（按权限点过滤）", "会话令牌 + 实时角色解析",
      "响应式断点 <992px / <1280px"]),
    (340, 165, "AI 客户端 · MCP", C["purple"], "Streamable HTTP · JSON-RPC 2.0",
     ["16 位 key → 绑定创建者账号", "96 个工具 · safe / normal / dangerous",
      "危险操作落审批，操作员放行", "AI 不能自批自己发起的危险操作"]),
    (535, 115, "外部转发客户端", C["warn"], "直连代理节点的转发端口",
     ["流量经加密数据 WS 入隧道，不经 master"]),
    (680, 125, "仅 curl 的目标机", C["warn"], "无后门、只有 curl",
     ["16 位一次性 curl key", "直推文件到 :27003 · 落 sync 桶"]),
    (820, 130, "控制台加密策略", C["text3"], "ssl.enabled 缺省 false",
     ["控制台默认明文 HTTP", "浏览器直连的数据面同为明文 ws/http",
      "开 https 会成混合内容被浏览器拦截", "显式开启才生成/复用自签证书"]),
]
for y, h, title, acc, sub, lines in C1:
    panel(40, y, 250, h, acc)
    text(60, y + 28, title, 14.5, C["text"], weight="600")
    check(title, 14.5, 210, "C1 title")
    text(60, y + 47, sub, 11, C["text3"])
    check(sub, 11, 210, "C1 sub")
    bullets(60, y + 68, lines)

# ---------------------------------------------------------------- C2 master
panel(360, 150, 400, 780, C["primary"])
text(382, 180, "master · 控制台与编排中枢", 16.5, C["text"], weight="700")
text(382, 201, ":8080 控制台 API + /mcp（不监听进程间 gRPC）", 11.5, C["primary"], mono=True)
text(382, 218, "唯一持有用户库与会话存储；五类 worker 无会话存储", 11, C["text3"])

sections = [
    ("鉴权 · 权限模型", C["primary"], [
        "内置会话存储：AES-128-CBC 封装 {User,Role,Sign}",
        "23 权限点 / 10 模块 · view | op | danger | manage",
        "每次请求按当前角色实时解析 · fail-closed",
        "PermGuard 中间件 + 启动期 AuditPermRoutes 自检",
    ]),
    ("节点台账 registry", C["primary"], [
        "worker 表：探活发现类别 / 端点 / 规范标识",
        "类别 kind 五类 · 协议身份由 spec 承载（http/v1 / tcp/v1 …）",
        "按需拨号 · 用完即关 · 不缓存连接 · 无心跳",
        "失败回写 last_error（可选能力探测不污染离线原因）",
        "能力清单自述优先：合法自述即以自述为准（漏声明 = 不支持）",
    ]),
    ("凭证铸发（只发凭证，不过字节流）", C["warn"], [
        "GrantTransfer — 后门侧一次性 token（TTL 600s）",
        "GrantOperatorAccess — 操作员直传临时凭证",
        "CreateOperatorSession — pty / nc 终端双侧凭证",
        "CreateForward — 16 位转发 key",
    ]),
    ("MCP 接入面", C["purple"], [
        "96 工具 = 控制台路由 + 节点自述能力清单",
        "capability_json（xt-caps/v1，additive 字段）",
        "审批 mcp_approval · 统计 mcp_call_stat",
    ]),
    ("AI 终端中转 termrelay", C["purple"], [
        "open / exec / read / close / list",
        "master 持凭证直连 :27004 / :27005（字节流经 master）",
    ]),
    ("审计 · 监控", C["info"], [
        "user_opt_log 秒级 · 操作人 + 来源 IP",
        "口令 / 密钥 / token / 会话凭证绝不入日志",
        "/proc 采样 5s 刷新 · 7 日趋势",
    ]),
    ("协议基座 pkg/rpc", C["text2"], [
        "进程间 gRPC 明文传输 · 无进程间证书与 CA",
        "唯一凭据：每节点自己的 16 位 access_key（Bearer）",
        "令牌即节点身份 · 通道不提供对端身份保证",
    ]),
]
yy = 250
for name, acc, lines in sections:
    heading(382, yy, name, acc)
    check(name, 13.5, 350, "master section")
    yy = bullets(392, yy + 20, lines) + 14

panel(360, 960, 400, 110, C["text3"])
text(382, 986, "master.db · SQLite（WAL）", 13, C["text"], weight="600")
bullets(382, 1007, [
    "userinfo / userrole · worker 台账",
    "user_opt_log · mcp_key / mcp_approval / mcp_call_stat",
], fs=11, lh=15.5)

# ---------------------------------------------------------------- C3 worker
WORKERS = [
    (150, 225, "http_bind_worker · 监听器节点（内置 HTTP 实现）", ":27001 后门控制面      :7910 gRPC", [
        "类别 kind=listener · 协议身份 spec 自声明（内置 http/v1）",
        "后门控制面 6 路由 API[0..5]：上线 / 心跳取任务 /",
        "　结果回报 / 进程回报 / 预留 / 目录回报",
        "自治热路径：心跳、取任务、回结果全在进程内，零 RPC",
        "载荷编译：Go / garble / UPX / Mangle（工具链在本机）",
        "流量塑形：本机 profile 段自编 · 改配置重启生效",
        "　（启动比对 wire_break：对称字段变更 → 存量载荷失联）",
        "本库：c2_hostinfo / c2_hostfile / c2_task_log",
    ]),
    (390, 130, "pty_worker · 终端节点", ":27004 终端 WS      :7930 gRPC", [
        "浏览器 ↔ 被控端 两条 WS 对接成双向管道",
        "字节流不经 master · 会话凭证单次使用 TTL 10min",
        "0xB3 由 master 编排：CreateSession → 下发 → 回凭证",
    ]),
    (550, 200, "fileworker · 文件管理节点", ":27002 操作员面      :27003 后门数据面      :7920 gRPC", [
        "六桶对象存储：temp / sync / file / plugin / trojan / shellcode",
        "后门数据面 7 路由 RAPI[0..6] · AES-128-CBC v2 随机 IV",
        "操作员直传：临时凭证直连 /api/v1/object（GET 下载 / POST 上传）",
        "curl 临时上传端点：16 位一次性 key → 落 sync 桶",
        "会话密钥通道：凭据握手换取一次性会话密钥（文件节点铸发）",
        "本库：file_sync / file_store / plugin / trojan",
    ]),
    (780, 130, "nc_worker · NC 节点", ":4444 裸 TCP 反弹（多端口）    :27005 终端 WS    :7940 gRPC", [
        "接管裸 TCP 反弹 shell，不经后门任务链",
        "连接级主机记录 + 离线历史 + 备注",
        "操作员终端单次凭证 · 单主机单占用 · 字节流不经 master",
    ]),
    (940, 130, "proxy_worker · 代理节点", ":27006 控制 / 数据隧道    :7950 gRPC    转发端口 30000-30099", [
        "按操作员指定端口绑定监听器 · 铸发 16 位转发 key",
        "后门凭 0xB5 建控制隧道 · 外部客户端流量经加密数据 WS 入目标",
    ]),
]
for y, h, title, sub, lines in WORKERS:
    panel(900, y, 440, h, C["primary"])
    text(922, y + 28, title, 14.5, C["text"], weight="600")
    check(title, 14.5, 400, "worker title")
    text(922, y + 47, sub, 10.5, C["primary"], mono=True)
    check(sub, 10.5, 400, "worker sub")
    bullets(922, y + 70, lines)

# ---------------------------------------------------------------- C4 被控端
panel(1470, 150, 320, 640, C["info"])
text(1492, 178, "受控主机 · beacon", 14.5, C["text"], weight="600")
text(1492, 197, "profile 驱动 · AES-256-GCM 密封", 11, C["info"])

def conn(y, s):
    text(1492, y, s, 12, C["info"], weight="600")
    check(s, 12, 276, "beacon conn")

conn(224, "① 控制面回连  :27001")
text(1492, 242, "6 路由 · URI 后缀池伪装 · 心跳 GET 化", 10.5, C["text3"])
bullets(1492, 278, [
    "上线：RSA-OAEP 两阶段握手 → 会话密钥",
    "载荷身份：payload_salt + HMAC 证明校验",
    "任务类型 0x001 / 0xA1 / 0xA5 / 0xB5 …",
    "0xA2 进程 v2 回报 · 0xAA 终止进程",
    "0xA3 进程克隆 · 0xB4 注入 Shellcode",
    "0xA8 加载插件 · 0xA9 压缩 · 0xB0 改名",
    "存活判定 clamp(sleep+jitter+60, 120s, 1800s)",
])
conn(455, "② 终端通道  :27004（0xB3）")
text(1492, 473, "后门直连终端节点 WebSocket；字节流不经 master", 10.5, C["text3"])
bullets(1492, 511, [
    "运行编译产物：trojan / shellcode / stager / loader",
    "载荷与路由为编译期常量 → 改路由即失联",
    "编译产物由 http_bind_worker 产出并部署",
    "shellcode 走独立 BeaconSalt → 注入实例可独立上线",
])
conn(645, "③ 数据面回连  :27003")
text(1492, 663, "7 路由 · AES-128-CBC v2 随机 IV · 临时凭据", 10.5, C["text3"])
bullets(1492, 701, [
    "0xA5 投递文件 · 0xA6 回传文件 · 0xA8 加载插件",
    "0xA3 / 0xB4 拉取 shellcode：凭据 + sha256 校验",
    "凭据握手换一次性会话密钥 · 凭据不出明文通道",
])
conn(770, "④ 转发隧道  :27006（0xB5）")

panel(1470, 810, 320, 130, C["info"])
text(1492, 838, "NC 反弹主机", 14.5, C["text"], weight="600")
text(1492, 857, "裸 TCP 直连 · 不经后门任务链", 11, C["text3"])
bullets(1492, 881, [
    "反弹 IP:端口 / 监听端口 / 上线时间",
    "终端凭证单次使用 · 单主机单占用",
])

# ---------------------------------------------------------------- 连线
edge([(290, 240), (360, 240)], C["primary"], marker="arr-p")
text(325, 228, "控制台 API", 10.5, C["primary"], anchor="middle", halo=True)
text(325, 258, ":8080", 10, C["text3"], anchor="middle", halo=True)

edge([(290, 400), (360, 400)], C["purple"], marker="arr-u")
text(325, 388, "MCP", 10.5, C["purple"], anchor="middle", halo=True)
text(325, 418, ":8080/mcp", 10, C["text3"], anchor="middle", halo=True)

for y, port in ((250, ":7910"), (450, ":7930"), (640, ":7920"),
                (840, ":7940"), (1000, ":7950")):
    edge([(760, y), (900, y)], C["primary"], marker="arr-p")
    text(830, y - 8, port, 11, C["primary"], anchor="middle", mono=True, halo=True)
text(830, 214, "gRPC 明文", 11.5, C["primary"], anchor="middle", weight="600", halo=True)
text(830, 229, "按需拨号 · 用完即关", 10, C["text3"], anchor="middle", halo=True)

for y, port, label in ((224, ":27001", "控制面"), (455, ":27004", "0xB3"),
                        (645, ":27003", "数据面")):
    edge([(1470, y), (1340, y)], C["info"], marker="arr-i")
    text(1405, y - 8, port, 11, C["info"], anchor="middle", mono=True, halo=True)
    text(1405, y + 18, label, 9.5, C["text3"], anchor="middle", halo=True)

# :27006 转发隧道（自 beacon 折向下行至 proxy_worker）
edge([(1470, 770), (1452, 770), (1452, 1000), (1340, 1000)], C["info"], marker="arr-i")
text(1400, 752, ":27006", 11, C["info"], anchor="middle", mono=True, halo=True)
text(1400, 780, "0xB5", 9.5, C["text3"], anchor="middle", halo=True)

edge([(1470, 855), (1340, 855)], C["info"], marker="arr-i")
text(1405, 847, ":4444", 11, C["info"], anchor="middle", mono=True, halo=True)
text(1405, 873, "裸 TCP", 9.5, C["text3"], anchor="middle", halo=True)

# 编译产物部署
edge([(1340, 320), (1470, 320)], C["text3"], dash="4 4", sw=1.3, marker="arr-g")
text(1405, 312, "部署编译产物", 9.5, C["text3"], anchor="middle", halo=True)

# AI 终端中转
edge([(760, 600), (900, 462)], C["purple"], dash="5 4", sw=1.4, marker="arr-u")
text(806, 516, "AI 中转", 9.5, C["purple"], anchor="middle", halo=True)

# 操作员数据面下行
edge([(290, 805), (298, 805), (298, 1090)], C["warn"], dash="5 4", sw=1.4, marker="arr-w")
text(304, 1086, "一次性凭证直连 ↓", 10.5, C["warn"], halo=True)

# ---------------------------------------------------------------- 底部通道带
panel(40, 1100, 1750, 150, C["warn"], fill=C["panel2"])
text(62, 1126, "操作员数据面 —— 浏览器 / 外部客户端 凭一次性凭证直连节点，字节流不经 master（master 只铸发凭证）",
     13, C["warn"], weight="600")
for x, w, label, sub in [
        (62, 300, ":27004", "超级终端 WS（操作员侧 token）"),
        (376, 320, ":27002 / :27003", "文件直传（临时凭证 · PUSH / PULL）"),
        (710, 300, ":27005", "NC 终端 WS（单次占用）"),
        (1024, 300, ":27006", "转发端口（16 位转发 key）"),
        (1338, 300, "curl key", "一次性上传凭证 → :27003")]:
    chip(x, 1145, w, 46, label, sub, C["warn"])
text(1772, 1222, "例外：AI 终端中转的字节流经 master（紫色虚线）", 11, C["purple"],
     anchor="end", halo=True)
text(62, 1222, "凭证本体只在创建响应回显一次；不入日志、不入审批记录、不入工具结果",
     11, C["text3"])

# ---------------------------------------------------------------- SDK 层（开发期装配）
rect(40, 1270, 1750, 138, C["panel2"], C["sdk"], rx=10, sw=1.1, dash="6 5")
line(62, 1292, 96, 1292, C["sdk"], 2.0, dash="5 4")
text(106, 1296, "节点 SDK 层 —— 第三方节点接入（开发期装配层 · 不参与运行时数据流）",
     13, C["text"], weight="600")
for x, w, label, sub in [
        (62, 300, "sdk/listenerworker", "协议中立 · spec 自声明"),
        (376, 300, "sdk/ptyworker", "终端节点 · kind 固定"),
        (690, 300, "sdk/fileworker", "文件节点 · 六桶 + 数据面"),
        (1004, 300, "sdk/ncworker", "NC 节点 · 裸 TCP 反弹"),
        (1318, 300, "sdk/proxyworker", "代理节点 · 端口转发")]:
    chip(x, 1318, w, 46, label, sub, C["sdk"])
bullets(62, 1384, [
    "使用者只实现业务接口；kind/spec 身份声明、meta_json、capability_json、接入密钥、单令牌明文鉴权与启动横幅由 SDK 承担",
    "SDK 只覆盖 master 的 RPC 控制面：终端 WS / 裸 TCP 反弹 / 文件直传 / 代理隧道与后门侧交互由实现者自备",
], fs=11, lh=15.5)
text(1772, 1384, "→ 装配出的第三方节点同样是台账里的一类节点（kind 固定 · spec 自声明）",
     10.5, C["text3"], anchor="end")

text(40, 1432, "规范来源：docs/rpc-spec.md · openspec/specs/*/spec.md · CLAUDE.md · sdk/proto/*.proto · sdk/*",
     11, C["text3"])

svg = ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" '
       'font-family="%s">' % (W, H, W, H, FONT))
svg += "\n".join(PARTS) + "\n</svg>\n"

out = sys.argv[1] if len(sys.argv) > 1 else "/tmp/architecture.svg"
with open(out, "w", encoding="utf-8") as f:
    f.write(svg)

print("written:", out, len(svg), "bytes")
print("\n".join("  " + w for w in WARN) if WARN else "文本宽度检查：全部通过")
