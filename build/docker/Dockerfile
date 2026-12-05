# 玄同六节点镜像：一条多阶段 Dockerfile，按 target 产出六个运行时镜像。
# 需要 BuildKit（docker compose build 默认启用）；RUN --mount 用于复用编译缓存。
#
#   master            控制台 API + WebUI + 内置会话存储
#   http_bind_worker  后门回连监听 + 主机/任务自治 + 后门编译工具链
#   pty_worker        超级终端会话中继
#   fileworker        对象存储与文件直传
#   nc_worker         nc 监听器（多端口裸 TCP 接管 + 操作员终端数据面）
#   proxy_worker      端口转发代理节点（固定目标转发 + 加密隧道）
#
# 所有运行时镜像都基于 ubuntu:22.04；编译阶段也复用同一基础镜像，
# 宿主机不需要安装 Go / Node —— 一条 `docker compose build` 出齐六个镜像。
#
# 构建上下文是仓库根目录（build/docker/docker-compose.yml 已设置 context: ../..），
# 因此下面的 COPY/ADD 路径都相对仓库根。

ARG UBUNTU_IMAGE=hub.atomgit.com/amd64/ubuntu:22.04

# ---------------------------------------------------------------- #
# 前端构建：web-client -> /src/dist（Vite 生产包）
#
# Node 从国内镜像下载固定版本，避免依赖宿主机 Node，也避免
# ubuntu:22.04 apt 里 Node 12 版本过低（Vite 5 要求 Node 18+）。
# ---------------------------------------------------------------- #
FROM ${UBUNTU_IMAGE} AS frontend-builder
ARG NODE_VERSION=22.23.3
ARG NODE_DIST_MIRROR=https://npmmirror.com/mirrors/node
ARG NPM_REGISTRY=https://registry.npmmirror.com
ENV DEBIAN_FRONTEND=noninteractive \
    NODE_OPTIONS=--max-old-space-size=4096
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
 && rm -rf /var/lib/apt/lists/* \
 && curl -fsSL "${NODE_DIST_MIRROR}/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-x64.tar.xz" \
        -o /tmp/node.tar.xz \
 && tar -xJf /tmp/node.tar.xz -C /usr/local --strip-components=1 \
 && rm -f /tmp/node.tar.xz \
 && node -v && npm -v
WORKDIR /src
COPY web-client/package.json web-client/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --registry="${NPM_REGISTRY}" --no-audit --no-fund
COPY web-client/ ./
RUN npm run build

# ---------------------------------------------------------------- #
# 后端构建：六个 Go 二进制 -> /out
#
# 使用 build/tools/go.tar.gz（入库的固定版本）而不是 apt 的 Go 1.18；
# gorm 的 sqlite 驱动依赖 cgo，构建阶段必须带 gcc。
# ---------------------------------------------------------------- #
FROM ${UBUNTU_IMAGE} AS go-builder
ARG GOPROXY=https://goproxy.cn,direct
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates gcc libc6-dev \
 && rm -rf /var/lib/apt/lists/*
ADD build/tools/go.tar.gz /usr/local/
ENV GOROOT=/usr/local/go \
    GOPATH=/root/go \
    GOBIN=/root/go/bin \
    GO111MODULE=on \
    GOPROXY=${GOPROXY} \
    CGO_ENABLED=1 \
    PATH=/usr/local/go/bin:/root/go/bin:$PATH
WORKDIR /src
COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
# 前端产物内嵌进 master 二进制：放进 webui 包的 dist 目录后，
# go:embed 会在编译 master 时把它打进可执行文件（见 internal/master/webui）。
# 控制台因此只依赖二进制本身，镜像与发版包都不再单独携带前端目录。
COPY --from=frontend-builder /src/dist ./internal/master/webui/dist
RUN --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out \
 && go build -mod=vendor -trimpath -o /out/xuantong-master          ./cmd/master \
 && go build -mod=vendor -trimpath -o /out/xuantong-http-bind-worker ./cmd/http_bind_worker \
 && go build -mod=vendor -trimpath -o /out/xuantong-pty-worker      ./cmd/pty_worker \
 && go build -mod=vendor -trimpath -o /out/xuantong-fileworker     ./cmd/fileworker \
 && go build -mod=vendor -trimpath -o /out/xuantong-nc-worker      ./cmd/nc_worker \
 && go build -mod=vendor -trimpath -o /out/xuantong-proxy-worker   ./cmd/proxy_worker

# ---------------------------------------------------------------- #
# 运行时公共底座：只带 ca-certificates 与时区
# ---------------------------------------------------------------- #
FROM ${UBUNTU_IMAGE} AS runtime-base
ENV DEBIAN_FRONTEND=noninteractive \
    TZ=Asia/Shanghai
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /APP/xuantong

# 非 root 运行用户。
#
# 容器默认以 root 运行，容器内一旦被拿下（逃逸或进程被利用），攻击者
# 立刻拿到宿主卷的完全控制——数据卷里有节点接入密钥、植入体产物与从受害机
# 回传的文件。固定 UID 的非 root 用户把这一层削掉。
#
# UID 固定为 10001：容器里是同一个数字，跨节点一致，便于运维在宿主机上
# 对卷做属主核对（数据卷由 root 创建时需要 chown 到这个 UID）。
RUN groupadd --gid 10001 xt \
 && useradd --uid 10001 --gid 10001 --create-home --shell /usr/sbin/nologin xt
# 数据目录预先建好并交给 xt：compose 的命名卷在首次创建时会继承镜像里
# 该路径的属主，因此新建的卷天然对 xt 可写。
RUN mkdir -p /data && chown xt:xt /data

# ---------------------------------------------------------------- #
# master：控制台 API + 前端 + 内置会话存储
#
# 数据目录 /data 由 compose 挂卷：master.db、证书都落在这里。
# 控制台前端已内嵌进 master 二进制（见上面的 go-builder 阶段），
# 镜像里不再单独放前端产物。
# ---------------------------------------------------------------- #
FROM runtime-base AS master
COPY --from=go-builder /out/xuantong-master /APP/xuantong/
# 不再把仓库里的 Config/config.json.example 打进镜像：那份模板的密钥是空的，
# 真实配置由容器首启时 entrypoint-master.sh 在 /data（数据卷）里生成一份含随机密钥的。
COPY build/docker/entrypoint-master.sh /APP/xuantong/entrypoint-master.sh
RUN chmod +x /APP/xuantong/entrypoint-master.sh  && chown -R xt:xt /APP/xuantong
EXPOSE 8080
USER xt
ENTRYPOINT ["/APP/xuantong/entrypoint-master.sh"]

# ---------------------------------------------------------------- #
# http_bind_worker：后门回连 + 编译工具链
#
# 本节点在运行期编译植入物，所以 Go / garble / upx / Mangle / mingw
# 必须留在运行时镜像里；beacons 模板树也一并带上。
# ---------------------------------------------------------------- #
FROM runtime-base AS http_bind_worker
RUN apt-get update \
 && apt-get install -y --no-install-recommends gcc git libc6-dev mingw-w64 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=go-builder /usr/local/go /usr/local/go
COPY build/tools/upx    /usr/local/bin/upx
COPY build/tools/garble /usr/local/bin/garble
COPY build/tools/Mangle /usr/local/bin/Mangle
RUN chmod +x /usr/local/bin/upx /usr/local/bin/garble /usr/local/bin/Mangle
# Go 的 GOPATH/GOBIN 原本在 /root/go——非 root 用户读不到。改到 xt 的家目录
# 并把属主交给 xt：编译后门要在运行期写 GOCACHE 与 GOPATH，这些路径必须可写。
ENV GOROOT=/usr/local/go \
    GOPATH=/home/xt/go \
    GOBIN=/home/xt/go/bin \
    GO111MODULE=on \
    GOPROXY=https://goproxy.cn,direct \
    PATH=/usr/local/go/bin:/home/xt/go/bin:$PATH
COPY --from=go-builder /out/xuantong-http-bind-worker /APP/xuantong/
COPY internal/httpworker/builder/beacons /APP/xuantong/beacons
RUN rm -rf /APP/xuantong/beacons/temp /APP/xuantong/beacons/out \
 && mkdir -p /APP/xuantong/beacons/temp /APP/xuantong/beacons/out \
 && chown -R xt:xt /APP/xuantong /home/xt
WORKDIR /data
EXPOSE 27001 7910
USER xt
ENTRYPOINT ["/APP/xuantong/xuantong-http-bind-worker"]

# ---------------------------------------------------------------- #
# pty_worker：超级终端会话中继（纯内存，无持久数据）
# ---------------------------------------------------------------- #
FROM runtime-base AS pty_worker
COPY --from=go-builder /out/xuantong-pty-worker /APP/xuantong/
RUN chown -R xt:xt /APP/xuantong
WORKDIR /data
EXPOSE 27004 7930
USER xt
ENTRYPOINT ["/APP/xuantong/xuantong-pty-worker"]

# ---------------------------------------------------------------- #
# fileworker：对象存储 + 操作员面 + 被控端数据面
# ---------------------------------------------------------------- #
FROM runtime-base AS fileworker
COPY --from=go-builder /out/xuantong-fileworker /APP/xuantong/
RUN chown -R xt:xt /APP/xuantong
WORKDIR /data
EXPOSE 27002 27003 7920
USER xt
ENTRYPOINT ["/APP/xuantong/xuantong-fileworker"]

# ---------------------------------------------------------------- #
# nc_worker：nc 监听器节点（多端口裸 TCP 接管 + 操作员终端数据面）
#
# 默认只暴露 4444 一个反弹端口；配置多个 shell_ports 时，
# 需要同时在 compose 增加对应端口映射。
# ---------------------------------------------------------------- #
FROM runtime-base AS nc_worker
COPY --from=go-builder /out/xuantong-nc-worker /APP/xuantong/
RUN chown -R xt:xt /APP/xuantong
WORKDIR /data
EXPOSE 4444 27005 7940
USER xt
ENTRYPOINT ["/APP/xuantong/xuantong-nc-worker"]

# ---------------------------------------------------------------- #
# proxy_worker：端口转发代理节点（控制/数据隧道 + 多条转发监听器）
#
# 控制/数据 WS 走 27006，gRPC 走 7950；转发监听端口由操作员创建时指定，
# compose 默认发布 30000-30099 区间，worker 通过 --port-min/--port-max 收敛。
# ---------------------------------------------------------------- #
FROM runtime-base AS proxy_worker
COPY --from=go-builder /out/xuantong-proxy-worker /APP/xuantong/
RUN chown -R xt:xt /APP/xuantong
WORKDIR /data
EXPOSE 7950 27006 30000-30099
USER xt
ENTRYPOINT ["/APP/xuantong/xuantong-proxy-worker"]
