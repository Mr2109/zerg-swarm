---
title: tool-upgrade
type: how-to
status: authoritative
reviewed_at: 2026-09-18
source_of_truth:
  - core/internal/agent/exec.go
  - core/internal/agent/tools.go
  - core/internal/agent/bash_v101.go
  - core/internal/ffp/
  - core/internal/loopcore/run.go
  - scripts/build/build-all.sh
  - core/cmd/zerg/family_swap_core.go
  - tools/versions.json
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
summary: 工具升级全流程（设计→实施→部署→真任务验收）与坑清单；自进化活文档，升级闭环后必须回写。
---

# 虫族工具升级(设计→实施→部署→真任务验收全流程) {: #虫族工具升级设计实施部署真任务验收全流程 }

> 项目文档版(2026-09-08)。沉淀自 git 树 + 实录:bash v1.0.1→v1.0.3、删除范围门控(v1.0.2)、
> FFP 格式反馈协议、CA Loop 内核转正、Hermes 化(提交 dc088a3c)、报告路径沙盒修复(同日)。
> 技能库精炼版(CA 加载)与本文各自独立;本文件沉淀方法与坑,执行时按此全链走。
> **自进化:启用(2026-09-08 Mr2109定)——每次工具设计/升级闭环后必须回写本文(见 §10)。**

- **分篇索引（2026-09-18 拆分 · 1 篇 → 5 篇）**: 本页是主篇（契约 + 全流程 §0–§6 + §9）；分篇按节搬移，锚与 slug 零改动。
- **本篇含**: H1 · 契约（机器可读）· §0–§6（心智模型 / 设计 / 代码落点 / 双二进制 / 测试 / 版本履历 / 构建部署）· §9 相关文件索引。
- **§7 真任务验收 + §7b 可判定验收族 + §12.3–§12.5** → `docs/skills/tool-upgrade-acceptance.md`。
- **§8 坑清单（15 条）+ 文末实操教训** → `docs/skills/tool-upgrade-pitfalls.md`。
- **§12.1 / §12.2 / §12.6 / §12.7** → `docs/skills/tool-upgrade-rules.md`。
- **§10 自进化机制 / §11 进化日志** → `docs/skills/tool-upgrade-self-evolution.md`。

## 契约（机器可读） {: #契约机器可读 }

- **配套清单**: `docs/skills/tool-upgrade-checklist.md`（发布前/中/后三段 + 一票否决）
- **业界依据**: `Zerg-docs/调研/调研-工具升级-skill-业界对标.md`（S1–S24 判决表；该文给依据、§12 给规则，冲突时以 §12 为准）
- **自进化**: 启用(2026-09-08 Mr2109定)——每次工具设计/升级闭环后必须回写本文(见 §10)
- **构建入口**: `scripts/build/build-all.sh`（身份注入 `code_sha`/`build_time` + 重签）——严禁手搓 `go build`
- **换件入口**: `zerg swap core`（换件闸 + codesign 验证 + 备份与回滚件）
- **版本号拍板**: Mr2109（不许自动顺延）——拍板后一处不落地同步(见 §5 清单)
- **报告落点**: `Zerg-docs/issues/<topic>-<YYYYMMDD>.md`
- **系统代理**: Clash 7895（旧文写的 7890/7891 已过时）

## 0. 心智模型:一次工具升级 ≠ 改一个函数 {: #0-心智模型一次工具升级--改一个函数 }

```
设计稿(01-设计) → Mr2109确认 → 代码(中文注释) → 测试 → 版本/履历
→ 重编【两个二进制】→ 替换 → (zerg-agent 必 codesign) → 重启
→ 真任务验收(事件流取证) → 报告落盘(Zerg-docs/issues)
```

**贯穿原则**:Poka-yoke 结构防错 > 文档;错误反馈=教学(可行动,给正确示例);归因系统不归因模型;Mr2109(用户)拍板。

## 1. 设计阶段(先稿后码——Mr2109确认才动代码) {: #1-设计阶段先稿后码mr2109确认才动代码 }

- 路径:`docs/01-设计/设计-<主题>-<YYYYMMDD>.md`
- 头:`日期 ｜ 作者:Mr2109 ｜ 状态:待Mr2109确认`(开工后改 **已实施** + 落地清单行)
- 必含:根因复盘(带实测证据/日志原文)、方案、边界案例表、验收清单、开放问题(留给Mr2109拍板)
- 修复类任务走"修复报告→修复→重编→替换"闭环,报告落 `Zerg-docs/issues/`
- 调研附录:直连权威源(平台代理 7890 死;本机现走代理 **7895**（旧文写的 7890/7891 已过时）→直连 docs.claude.com / api.github.com raw / docs.vllm.ai);403 反爬站标注未取;结论表(做法→启示→取舍)
- 批准信号:Mr2109回"好/开工/确认"/"好 进设计文稿 然后 开工"——含替换 bin 授权

## 2. 代码落点(工具"长"在哪) {: #2-代码落点工具长在哪 }

| 面 | 位置 | 说明 |
|---|---|---|
| 工具执行 | `core/internal/agent/exec.go` `executeToolInner` switch case | 各工具分支;bash 在 :800 附近(空参 FFP 特例) |
| 文件路径安全 | 同文件 `validatePath` | 必须在 WorkDir 内;`ExtraAllowDirs` 白名单例外(含 ZERG_TASK_DIR——S11d 注入) |
| 工具 schema/描述 | `core/internal/agent/tools.go`(AllTools) | 三段式描述:何时用/成败判定([exit_code])/参数+示例 |
| bash 安全双检 | `bash_v101.go` | 家目录守卫 `bashRmTargetGuard` + 删除范围门控 `bashRmScopeGate`(允许根=WorkDir∪/tmp∪ExtraAllowDirs) |
| 格式反馈(FFP) | `internal/ffp`(leaf 包) | 断言首行+分类+原文回显+最小合法示例;空参/坏参特例在 exec.go bash 分支 |
| XML 模板工具(Hermes 化) | `internal/hermes` + `agent.go` `callModelHermes` | 不带 tools 字段+提示注入+`<tool_call>` 解析——**空 arguments 根治**(dc088a3c C3 实证) |
| 对话/任务侧 gate | `internal/chat/chat_gate.go` | BashCheckRmHome(家目录守卫纵深) |

## 3. 【最重要】两条执行路径 = 两个二进制,都要重编替换 {: #3-最重要两条执行路径--两个二进制都要重编替换 }

> **⚠ 2026-09-18 更正（架构口径已变，先读这段再看下表）**
> - **子端是独立模块**：`agent/`（守护 `agent/cmd/zerg-agentd` + 一次性 CLI `zerg-agent`），运行在**每台可推理的机器**上；
>   定论是「**所有可推理的计算机都是子端；主控与 UI 只是恰好装在其中一台上**」——主控内旧本地后端（localback）已整包退役。
> - **主控内 CA 任务的实际执行体**仍是由调度 spawn 的 `bin/zerg-agent`（`core/cmd/zerg-agent`）；它不是子端守护进程，
>   别与 `zerg-agentd` 混用（历史事故：拿 `core/cmd/zerg-agent` 去装 X3 的守护进程，起来只打 usage 并被 systemd 记为 failed）。
> - 下表「两个二进制都要编都要换」的**血泪结论仍有效**（工具/循环/env 改动漏换任一侧 ⇒ 改动不生效），
>   但**换什么**按现行脚本产出的制品矩阵判，而不是手写 cp。

| 二进制 | 源码入口 | 职责 |
|---|---|---|
| `bin/zerg-core` | `cmd/zerg-core` | 主控:API(8580)/网关(8082)/调度/路由/熔断 |
| `bin/zerg-agent` | `cmd/zerg-agent` | **CA 任务实际执行体**(master_scheduler.go:339 spawn `-json -model -workdir -task`) |

- 2026-09-08 血泪:只重编替换 core,任务仍跑**旧 zerg-agent**(无 FFP/无内核)→ 现象全错位,排查数小时。**工具/循环/env 相关改动:两个都编、两个都换。**
- 调度 env 透传(`master_scheduler.go` runTask baseEnv):`ZERG_HERMES_TOOLS=1` 一律注入(2026-09-08 转正,原先仅结晶模式);`ZERG_TASK_DIR`=任务目录(白名单来源);`ZERG_LEGACY_LOOP=1`=legacy 逃生门(默认内核)
- 循环:agent `loop.go` Loop() 默认转 `RunWithKernel`(loopcore 内核,工具结果 `role:"tool"` 合规 llama-server 严格协议;legacy 角色不符→续轮 400 `Cannot continue an assistant message that contains tool calls`——已根治)
- 内核唯一实现:`internal/loopcore/run.go`(状态标注 [成功·N字]/[失败]/[格式反馈];emptyArgs/badFormat/LoopGuard 五重防护)

## 4. 测试 {: #4-测试 }

- 单测放包内 `*_test.go`,用**真实样本回放**(例:FFP 空参 4 变体:缺失/空串/空白/类型错)
- 防想当然:路径语义(`../` 相对工作区根;`../../escape` 才出域)、`os.TempDir()`=/var/folders ≠ /tmp(用字面 /tmp)、TrimSuffix 自伤(`/`→空串跳过→先判 `== "/"`)
- 命令:`cd core && export GOFLAGS=-mod=mod GOSUMDB=off GOPROXY=https://goproxy.cn,direct`
  `go build ./...`(全绿)→ `go test ./internal/ffp/ ./internal/loopcore/ ./internal/chat/ -count=1` → `go test ./internal/agent/ -count=1`(全量 ~119-158s)
- **门禁要成对且完整**（2026-09-18 补）：`gofmt -l <目录>`（⚠ gofmt **不接 `...`**，要写目录）→ `go build ./...` → `go vet ./...`
  → `go test <包> -count=1` → `go test -race <包> -count=1`；**再跑一遍 `-tags=debug` 的 vet/test** ——
  被构建标签排除的文件在默认配置下 vet/lint **完全不可见**（只跑一侧等于没跑）。
- write_file lint 的单文件 vet 噪音("undefined: X / package not in std")=假象——以包级 build/test 为准

## 5. 版本与履历(工具资产化) {: #5-版本与履历工具资产化 }

- `tools/versions.json`:`"<工具>": "vX.Y.Z"`
- `tools/<工具>.md` 履历:变更记录表 `版本/日期/改动/原因(挂设计稿)`——每次升级加一行,不删旧行
- 设计稿状态翻转"已实施"并附落地清单(文件/函数/哈希)
- **版本号一次改齐（清单，2026-09-18 补全）**：`tools/versions.json` · `tools/<工具>.md` 抬头**与履历行** · `core/internal/agent/tools.go` 中该工具 schema 的 description（如有版本字样）· 设计稿**文件名与标题** · 设计稿状态行。
  ⚠ 版本号由 **Mr2109 拍板**（不许自动顺延）；拍板后一处不落地同步，避免「半改」（见 §8 第 13 条）。
- 验收/修复报告:`Zerg-docs/issues/<topic>-<YYYYMMDD>.md`

## 6. 构建部署(签名坑!!) {: #6-构建部署签名坑 }

```bash
# 【现行口径 · 2026-09-18 更正】构建与换件**只走仓内脚本**，严禁手搓 go build：
#   构建：scripts/build/build-all.sh      —— 身份注入（code_sha/build_time）+ 重签
#   换件：zerg swap core —— 换件闸（生产路径有未提交改动则不放行）
#                                    + codesign --verify 显式门禁（输出原样打印，不吞）
#                                    + 备份与回滚件（起不来就回滚，回滚件同样验签）
# 为什么：手搓 go build 会丢 -ldflags 身份 ⇒ code_sha 变 unknown ⇒ 升级/自证链当场失效（历史事故）。
scripts/build/build-all.sh
zerg swap core
```

- **codesign 坑**:覆盖 bin/zerg-agent 后必须 `codesign -s - --force` ——否则 macOS ASP 拒载(`load code signature error 2`)→进程被 SIGKILL(exit 137、零输出,像"被秒杀")。zerg-core 原未签不用。验证:`codesign -dv bin/zerg-agent`;起进程 20s 存活
- bin 不入 git;替换即生效(每任务 spawn 读文件,core 需重启)

## 9. 相关文件索引(改工具时对照) {: #9-相关文件索引改工具时对照 }

- 设计/报告:`Zerg-docs/01-设计/`、`Zerg-docs/issues/`;技能:`docs/skills/`
- 工具执行:`core/internal/agent/exec.go`、`core/internal/agent/tools.go`、`core/internal/agent/bash_v101.go`(+*_test)
- 安全/反馈:`core/internal/agent/chat_gate.go`、`core/internal/ffp/`、`core/internal/loopguard/`
- 协议/模式:`core/internal/hermes/`(XML 模板)、`core/internal/agent/agent.go`(callModel/callModelHermes)
- 循环:`core/internal/agent/loop.go`(Loop/转正闸门)、`core/internal/agent/ca_loop.go`(RunWithKernel)、`core/internal/loopcore/run.go`
- 调度/env:`core/internal/api/master_scheduler.go`(runTask spawn+env 注入;RetryTask/PauseTask 派发;waiting_retry)
- 网关让位:`core/internal/gateway/ds4_route.go`(ensureX3RoomForFile——DS4+X3 通用)、`gateway.go`(pickRoute 出口)
- 资产:`tools/versions.json`、`tools/<工具>.md`;构建:`core/cmd/zerg-core`、`core/cmd/zerg-agent`
- ⚠️ 子端:`agent/`(根目录独立 Go module——X3/Mini 8100 server/registry/modeladapter)——部署 X3 用 systemd 单元(x3-agent.service),勿手动 nohup 占端口
