# Zerg 虫族 —— 顶层构建/门禁入口（薄转发，不重复实现）
# 约定：Makefile 只做入口；逻辑在各 scripts/ 脚本里（业界同做法：project-layout / kserve）
.PHONY: help build build-full build-go check-families gates test fmt

help:
	@echo "make build       —— 构建全部组件（默认档：UI **不含**仓外虫茧 · 兄弟仓缺/坏也能跑完）"
	@echo "make build-full  —— 同上，但把仓外虫茧（圆桌派｜文档）编进 UI（缺/坏兄弟仓 ⇒ 直接失败，不降级）"
	@echo "make build-go    —— 只编 Go 件，跳过 UI（自举最快一档）"
	@echo "make gates       —— 跑提交前门禁（转发 scripts/gates/precommit-gates.sh）"
	@echo "make test        —— 跑 core 与 agent 两模块测试"
	@echo "make fmt         —— 列出两模块未格式化的文件（只读）"
	@echo "三个构建目标都收 ARGS（例：make build ARGS='--no-sign' / make build-go ARGS='--only-cli'）"

# 族件↔注册一致性自检：不一致就在重编**之前**停（省一趟全量构建）
check-families:
	@sh -c 'bad=0; for f in $$(grep -oE "cmdtable_[a-z0-9_]+\(\)\.\.\." core/cmd/zerg/main.go | sed -E "s/\(\)\.\.\.//"); do if [ ! -f core/cmd/zerg/$$f.go ]; then echo "✗ 注册了 $$f 但族件 core/cmd/zerg/$$f.go 不在 ⇒ 先建件再注册"; bad=1; elif ! grep -q "func $$f(" core/cmd/zerg/$$f.go; then echo "✗ $$f.go 里没有 func $$f("; bad=1; fi; done; [ $$bad -eq 0 ] || { echo "⇒ 族件↔注册不一致，重编前就停（省 20 分钟）"; exit 2; }'

build: check-families
	@echo "→ 默认档：UI 不含仓外虫茧（要茧用 make build-full）"
	@# ★ 2026-11-25（GAP-20261125-06）：先抢门禁锁 —— 门在跑就等，不并发替换制品
	@bash scripts/ops-tools/with-gate-lock.sh bash -c 'cd scripts/build && go run ./cmd/zerg-build-all $(ARGS)'

build-full: check-families
	@bash scripts/ops-tools/with-gate-lock.sh bash -c 'cd scripts/build && go run ./cmd/zerg-build-all --with-cocoons $(ARGS)'

build-go: check-families
	@bash scripts/ops-tools/with-gate-lock.sh bash -c 'cd scripts/build && go run ./cmd/zerg-build-all --no-ui $(ARGS)'

gates:
	bash scripts/gates/precommit-gates.sh

test:
	cd core && go test ./... -count=1 -timeout 20m
	cd agent && go test ./... -count=1 -timeout 20m

fmt:
	gofmt -l core agent
