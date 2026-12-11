# Zerg 虫族 — 本地 AI 系统

## 这是什么

本地多模型 AI 系统（Mr2109定名虫族 Zerg——文化隐喻：主宰=主控/虫群=模型群/孵化=按需加载/虫后=子端 agent）。
**目的**：用小模型（量化本地）完成网络大模型任务——系统弥补模型生成削弱（Hermes 工具模式/适配器/引导式防循环）。
项目根：/Volumes/AHZ/00 项目/模型类/Zerg（macOS 本机——X3 远程模型机 g01@10.0.0.2）。

## 仓库结构

```
core/                Go 主控（zerg-core——网关/任务/对话/工具/API）
  cmd/zerg-core/     入口
  internal/api/      HTTP 层（/api/chat/* /api/tasks /api/resources/*）
  internal/chat/     对话（工具循环/Hermes 工具格式/上下文压缩）
  internal/agent/    CA 任务执行 + 工具（135+）/ LoopGuard
  internal/gateway/  模型转发（fleet 路由/熔断/错误码）
  internal/plugin/   插件体系（skill/mcp/适配器）
ui/                  Rust egui 桌面（src/app.rs + modules/）
docs/                文档（工作树内只放**要开源**的：正式面 zh/ + en/ + 站点机件 site/ + 常青/ + skills/ + 术语表；版本档案 项目文档/ 已二次分家至同级 Zerg-docs/）
Zerg-docs/           开发文档（设计稿/调研稿/评审稿/问题单；私有、不开源，在工作树之外、与 Zerg 同卷）
tools/               工具资产（versions.json 版本表 + <工具名>.md 履历——工具=资产）
bin/                 构建产物（zerg-core/zerg-ui——不入库）
vendor/              第三方（searxng/.venv 等）
```

## 开发

- **构建 core**：`cd core && GOFLAGS=-mod=mod GOPROXY=https://goproxy.cn,direct GOSUMDB=off go build -buildvcs=false -o ../bin/zerg-core ./cmd/zerg-core`
- **构建 UI**：`cd ui && CARGO_HTTP_PROXY="" cargo build`（crates.io 被墙——rsproxy-sparse 镜像）
- **测试**：`cd core && go test ./internal/chat/ -run TestXxx -v`
- **提交**：精确 add（**禁 git add -A**——信号 9 风险）——git commit 常被信号 9 杀（rtk/系统）→ 用 `write-tree + commit-tree -F msg + update-ref HEAD` 绕过——长中文消息用 `-F 文件`
- **部署**：`pkill -9 -f "bin/zerg-core"` → 后台 `exec ./bin/zerg-core`（先杀旧再启动——铁律）
- **UI 验证**：egui 无 HTTP 端口——`ps aux | grep "[z]erg-ui"`

## 铁律（改代码前必读）

1. **回复中文**（所有场景——工具输出描述也中文）
2. **思考模型保持思考**（ornith/Qwen——reasoning_effort low 控深度——不关思考）
3. **模型对话统一走 /v1/chat/completions**（llama-server responses 流式对历史 assistant 有 bug）
4. **工具=资产**：改工具要升版本（tools/versions.json 语义化）+ 更新履历（tools/<名>.md）——help:true 读履历
5. **文档随版本**：**单源 + 收尾打锚**——文档只有**一套源**（`docs/`）；每版收尾时打一个**机器可判的锚**（tag 或 manifest——**命名待定，列为待办**），**不再新建 `docs/项目文档/vX.Y.Z/` 快照目录**；17 套历史快照**冻结归档、不删**——设计先于代码（2026-09-18 Mr2109 定；原「每版复制上一版」作废）。**开发文档分家（2026-09-19）**：工作树内 `docs/` **只放要开源的文档**（正式面 `zh/`+`en/` + 站点机件 + 术语表）；设计稿/调研稿/评审稿/问题单等**过程档案物理分家**到同级目录 `Zerg-docs/`（工作树之外、与 Zerg 同卷；只本机、不开源）。**二次分家（2026-09-19）**：**活版模块文档 `docs/项目文档/`（含 `v2.5.10`）整目录也归入同级 `Zerg-docs/项目文档/`**——`docs/` 内不再有 `项目文档/`（含 17 套快照）；站点 `docs/site/mkdocs.yml` 的 nav **一字未改**，由 `docs/site/export-and-build.sh` 的**仓外取源根**在构建期拼源（`ZERG_DOCS_ALT`，默认同级 `Zerg-docs/`）；仓外根缺件 ⇒ **rc=2 不给结论**（不许假绿、不许假红）。
6. **单槽**：一台设备串行最稳（并行靠多机器）——X3 模型必须串行
7. **危险命令**：黑名单（rm 根/mkfs/shutdown 等——拦截+引导——不纯拒绝）
8. **凭据**：网关 token/API key 一律 [REDACTED]——不入代码/摘要
9. **知识库铁律**：不确定先查（knowledge.db——/Volumes/AHZ/00 项目/知识库/——kb_* 工具）——绝不编造
10. **90 天硬删**：对话数据到期硬删（SQLite 行）

## 文档入口（外部 agent 没有 zerg_overview 工具时）

- **查文档先定向**：`Zerg-docs/项目文档/<最新版>/INDEX.md`（版本目录索引——文件名/一句话/关键词——先读它再决定读哪个文件）；关键词检索走 doc_search（core 工具——命中片段）；总导航 `docs/index-nav.md`
- 版本档案：`Zerg-docs/项目文档/v*`——`00-架构-*.md`（系统总览）+ `01-09 模块-*.md` + `设计-*.md` + `使用-*.md` + `变更-vX.Y.Z.md`（CHANGELOG+ADR）。★ **已发布版 = 目录内含 `使用-虫族指南-*.md`**（`00-架构` / `01-09 模块` / `使用-` 类正式面只存在于已发布版）；★ **当前版真源 = `core/internal/version/version.go` 的 `version.Version`**（消费判据不许退化成「扫盘取最大」——`v2.5.14` 是 1 篇空壳，会被扫盘法误选）；★ **当前版无发布件时回退已发布版**（取「含发布件（`使用-虫族指南-*.md`）的最高版」——「现行指针优先、缺则回退」这条 · 与 `zerg_overview` 同源）
- 历史版本档案标"历史档案"（INDEX.md 首行）——查旧版设计进对应 vX.Y.Z 目录——勿当当前真相
- 使用指南：`Zerg-docs/项目文档/<最新>/使用-虫族指南-*.md`（人+模型双视角——任务分流规则）
- **开发类文档（设计稿 / 调研稿 / 评审稿 / 问题单）**：全在 `Zerg-docs/`（与 Zerg **同级**目录、在工作树之外；只本机、不开源）——`Zerg-docs/01-设计/`（设计稿）· `Zerg-docs/02-调研/`（调研稿）· `Zerg-docs/03-评审/`（评审稿）· `Zerg-docs/issues/`（问题单/修复报告）· `Zerg-docs/调研/`（调研与源码摘录）。**检索开发类文档、版本档案一律去那里，别在 `docs/` 下找**（`docs/` 只放开源正式面 + 站点机件 + 术语表；活版模块文档 `项目文档/` 也已二次分家至 `Zerg-docs/项目文档/`）
- 工具全景：`tools/versions.json`（141 工具）+ 每个工具履历 `tools/<名>.md`
- 本仓库内部模型：对话 tool_search 搜"系统"→ 发现 `zerg_overview`（动态全景——版本自动聚焦）

## 关键服务/端口

- zerg-core: 8580（HTTP——X-Auth-Token 认证）
- OCR 服务: tools/ocr/ocr_server.py（8790——image_ocr 工具依赖）
- 模型: X3（远程 g01@10.0.0.2——llama-server 9000/9001/9002——/data 2.7T）/ 本机 local
- 知识库: /Volumes/AHZ/00 项目/知识库/knowledge.db（MCP kb_* 或 Go 直查）

## 子代理/CA 派单铁律（仓根）

- ★ **判不了仓根 ⇒ 停手报，✗ 不得自行换树**：任务给的仓根若判为「不存在」（卷未挂 / 路径拼写不定 / 权限不足 / 读不到），**停手**，并在回执里写清「仓根判不了：任务给的是 <路径> · 现象 <逐字报错>」—— ✗ **不得自行改用别的树**，✗ 别在别处找一棵「看着像仓」的树接着干、把产物写进去。
- ★★ **特别 ✗ 别把「公开树物料化快照」当仓根**（本机 `/Volumes/AHZ/zerg-pub-snap-*` 这类目录 —— 公开树脱敏后的物料化副本）：它**同样含 `core/internal/version/version.go`** ⇒ 会被仓根判据（`core/cmd/zerg/root.go` 的 `isRepoRoot()`：只判该件在不在）**误收为合法仓根**，`zerg doctor` 甚至把它报成「仓库根 PASS」（毒化面在**报绿**这一侧）。而它与真仓的 helper 签名**不同**（实测 `requireFields`：真仓退 `int`、快照那份退 `bool`）⇒ 照快照写出的代码搬回真仓**编译失败**。（缺口 `GAP-20260925-43`）
- **取仓根一律走正门 `zerg repo status`**（首行就印仓根绝对路径 · 跨 cwd 可用）；若它印出的仓根 **≠ 任务给的那一棵** ⇒ **停手报**，✗ 别照它的读数干活。
- ★★ **派单硬隔离（取证面）**：取证必须用**只读副本**或显式 `--no-*` 旗标；**若发现自己在编译/测试，立即停止并如实报告**（✗ 拿共享工作树当取证现场 —— 编译/测试会改产物、撞门的并发锁、并把别人的未提交件算进你的读数）。
- ★★ **派单硬隔离（进程面）**：子代理终端**到点必须整组收尾**（`TERM` 整组 → 2s → `KILL` 整组），✗ 只 Kill `bash`（`go test` / `precommit-gates.sh` 会改嫁 `PPID=1` 继续跑，把共享树污染成「瞬时编译红」）；限额默认 **64 进程 / 600 CPU 秒**。
