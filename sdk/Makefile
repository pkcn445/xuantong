GO ?= go
VERSION := $(strip $(file < VERSION))
CONTRACT := xt-worker-contract/v1

# bof 单独排除（见下方 vet 注释）。用 go list 而不是 grep，Windows 检出也能跑。
VET_PKGS := $(shell $(GO) list -f '{{if ne .ImportPath "xuantong/sdk/bof"}}{{.ImportPath}}{{end}}' ./...)

.PHONY: help fmt fmt-check vet test check spec build workercheck pluginbuild bofcheck menu ai-check dist clean

help:
	@echo "玄同 Worker SDK $(VERSION)（$(CONTRACT)）"
	@echo ""
	@echo "  make fmt         格式化所有非 vendor 的 Go 源码"
	@echo "  make fmt-check   检查格式（CI 用）"
	@echo "  make vet         静态检查"
	@echo "  make test        单元测试（含契约漂移测试）"
	@echo "  make check       fmt-check + vet + test（提交前必跑）"
	@echo "  make menu       打印 AI 可选项菜单（项目 / 功能包）"
	@echo "  make ai-check    校验 AI 菜单/提示词与方法覆盖（含 menu 是否最新）"
	@echo "  make spec        从 proto 重新生成 spec/rpc-manifest.json"
	@echo "  make build       编译全部包与命令"
	@echo "  make workercheck ADDR=host:port KEY=16位密钥 KIND=listener"
	@echo "                    对运行中的节点做合规检查"
	@echo "  make pluginbuild 编译插件构建命令到 dist/pluginbuild"
	@echo "  make bofcheck    编译 BOF 黑盒检查命令到 dist/bofcheck"
	@echo "  make dist        打独立分发包 dist/xuantong-sdk-$(VERSION).tar.gz"
	@echo "  make clean       清理构建产物"

# 所有源码遍历与格式化都由 Go 工具完成，不依赖 shell 的 find/cat/tar。
fmt:
	$(GO) run ./cmd/fmtcheck -w

fmt-check:
	$(GO) run ./cmd/fmtcheck

# bof 是后门侧 BOF 加载器的逐字节副本（与模板树 core/bof 一致，由主仓的一致性
# 测试守护）。它按设计用 uintptr→unsafe.Pointer 读 BOF 自己的内存，会触发
# vet 的 unsafeptr 分析器——这是加载器的固有形态，不是缺陷。该包单独跑其余
# 分析器，其余包照常全量 vet。
vet:
	$(GO) vet $(VET_PKGS)
	$(GO) vet -unsafeptr=false ./bof/

test:
	$(GO) test ./...

check: fmt-check vet test

# AI 文档层：菜单由 ai/catalog.json 生成，-check 校验 id/路径/方法覆盖/menu 一致性。
menu:
	$(GO) run ./cmd/sdkguide

ai-check:
	$(GO) run ./cmd/sdkguide -check

spec:
	$(GO) run ./cmd/specgen -out spec/rpc-manifest.json

build:
	$(GO) build ./...

workercheck:
	@test -n "$(ADDR)" || (echo "用法：make workercheck ADDR=host:port KEY=16位密钥 KIND=listener"; exit 2)
	@test -n "$(KEY)" || (echo "缺少 KEY"; exit 2)
	@test -n "$(KIND)" || (echo "缺少 KIND"; exit 2)
	$(GO) run ./cmd/workercheck -addr "$(ADDR)" -key "$(KEY)" -kind "$(KIND)"

pluginbuild:
	@mkdir -p dist
	$(GO) build -o dist/pluginbuild ./cmd/pluginbuild
	@echo "已生成 dist/pluginbuild"

bofcheck:
	@mkdir -p dist
	$(GO) build -o dist/bofcheck ./cmd/bofcheck
	@echo "已生成 dist/bofcheck"

dist:
ifeq ($(OS),Windows_NT)
	@if not exist dist mkdir dist
else
	@mkdir -p dist
endif
	@tar -czf "dist/xuantong-sdk-$(VERSION).tar.gz" \
		--exclude='./dist' \
		--exclude='./.git' \
		--exclude='./key.txt' \
		--exclude='./*_sdk.json' \
		--exclude='./*.db' \
		--exclude='./rpc-certs' \
		--exclude='./.cache' \
		.
	@echo "已生成 dist/xuantong-sdk-$(VERSION).tar.gz"

ifeq ($(OS),Windows_NT)
clean:
	@if exist dist rmdir /s /q dist
else
clean:
	@rm -rf dist
endif
