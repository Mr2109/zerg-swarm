---
title: tool-upgrade-acceptance
type: how-to
status: authoritative
reviewed_at: 2026-09-18
source_of_truth:
  - core/internal/agent/exec.go
  - core/internal/agent/tools.go
  - core/internal/agent/bash_v101.go
  - core/internal/ffp/
  - core/internal/loopcore/run.go
  - scripts/build/cmd/zerg-build-all/main.go
  - core/cmd/zerg/family_swap_core.go
  - tools/versions.json
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
summary: 工具升级的验收面：真任务端到端取证（§7）· 可判定验收族（§7b）· 验收与上线观测硬规则（§12.3–§12.5）。
---

# 7. 真任务验收(端到端取证) {: #7-真任务验收端到端取证 }

- **分篇索引**: 本页是 `docs/skills/tool-upgrade.md` 拆出的分篇之一（2026-09-18 拆分 · 1 篇 → 5 篇；锚与 slug 零改动，正文逐字搬移）。
- **主篇**: `docs/skills/tool-upgrade.md`（契约 · §0–§6 · §9）。
- **本篇含**: 原 §7 真任务验收 + §7b 可判定验收族 + §12.3–§12.5（验收 / 上线观测 / 履历固定字段）。
- **姊妹分篇**: `docs/skills/tool-upgrade-pitfalls.md` · `docs/skills/tool-upgrade-rules.md` · `docs/skills/tool-upgrade-self-evolution.md`。
- **机器可读来源**: 本页表格与列表；契约、构建部署与自进化在主篇与姊妹分篇。

```json
{"description":"<直接可执行四步式——附 禁探索 可省 token>","type":"external","priority":1,
 "model":"ornith-1.5-35b","workdir":"<任务工作区>","flow":""}
```

- 提交:`POST http://127.0.0.1:8580/api/tasks`(头 `X-Auth-Token`);轮询 `GET /api/tasks/<id>` status(done/failed/terminate)
- 取证:`/tmp/zerg-ca-logs/<ts>/` —— events.jsonl(拦截/FFP 全文在 **Error/Result 字段**,要 json 解码后读,勿裸 grep 截断)、session.jsonl(模型视角)
- 判定:放行=exit 0;拦截=含规则名原文(不在允许删除域/家目录保护);FFP=`⚠️ 工具调用格式错误(系统断言…)` 前缀
- 失败先分流:model_error/熔断(503 无可用候选——心跳自恢复,等清窗再跑)≠ 代码错;empty_args=模型连发空参(看是否 Hermes 化未生效)
- 报告:任务要求写 `<ZERG_TASK_DIR>/internal-task-report.md`(已在白名单)——越界路径会被拒,**拒绝消息已带合法落点提示**

## 7b. 可判定验收族（2026-09-18 新增，优先用它，而不是「我看着对」） {: #7b-可判定验收族2026-09-18-新增优先用它而不是我看着对 }

| 判据 | 工具/字段 | 判什么 | 注意 |
|---|---|---|---|
| **生产件无重探针** | `scripts/gates/accept-no-probe.sh <二进制> [prod&#124;debug]` | BuildInfo 的 `-tags` + **唯一哨兵字面量** + 调试文件路径 | ⚠ `-s -w` 之后 `strings` **仍会**命中函数名与源路径 ⇒ 旧判据「strings 查不到符号」**不成立**；脚本必须带**负控**（debug 件上必须 FAIL） |
| **换件是否真生效** | 「只有新件才有的特征」/ `go version -m <bin>` | 新端点、新字段、新事件名 | **不看 mtime、不看体积**（不同构建标签的二进制体积可以完全相同） |
| **对话链路的机制归因** | `~/.zerg/state/chat_obs.jsonl` | `behavior_*`（早退/空转五信号）· `tool_decision`（允许/拒绝 + 原因码）· `geometry`（批几何）· `compaction_*` · `constraint_check` | `behavior_session` 是**每次请求一行**（一次 Run 一行）⇒ 判定要**按 session 过滤**后再看 |
| **门禁成对跑** | `go vet` / `go test` × 默认与 `-tags=debug` | 被构建标签排除的文件在默认配置下 vet/lint **完全不可见** | 只跑一侧 = 没跑 |

## 12.3 验收（把"通过"变成机器可判） {: #123-验收把通过变成机器可判 }
- **每条新判据必须配负控**（已知必须失败的输入），且负控要打印**区分度**（命中条数）；"非零退出"不算数。模板：`scripts/gates/accept-no-probe-selftest.sh`。
- **末态为主、轨迹为辅（S6）**：判据比末态（文件哈希 / 仓库状态 / 事件存在性 / 被拒次数），**不许**写成"必须按某顺序调用某工具"（τ²-bench 明确 ACTION 默认不进 reward_basis；且本仓坑 #15 已实证-拒绝路径的失败模式是无限重试）。
- **语料落盘（S7）**：`core/internal/agent/testdata/tools/<tool>/case-NN.{in.json,expect.json}`；提供显式 `-update` 重录；golden 变更**必须在报告里单列 diff**（禁止静默更新）。
- **pass^k（S8）**：同一任务重跑 k=3（高价值工具 k=5），**k 次全过**才 ACCEPT；报告同时给 pass@1 作对照；任一 trial 失败即不通过并保留该 trial 取证目录。
- **配对基线（S9）**：升级前用**旧件**跑同一批语料作 baseline；报告列 2×2 配对表（都过/仅新版过/仅旧版过/都不过）+ McNemar p；**"被弄坏的条数"单独看**——总分不变也可能是修 3 坏 3。
- **护栏指标与目标指标分离（S10）**：目标 = 本次要改善的那一件事；护栏 = 不许恶化的项（单测全绿 / 工具调用成功率 / 每任务 tool_calls 中位数 / token 与墙钟 / 被拒与原地重试次数）。**护栏任一越线 ⇒ 即使目标变绿也不判通过**。
- 起步务实：首版语料 20–50 条即可（从 §8 历史事故各抽 2–3 条），随效果量变小再扩。

## 12.4 上线、观测与定位 {: #124-上线观测与定位 }
- **单任务 canary（S16）**：换件后先只让 1 个任务 / 1 个子端跑新件，用可判定探针当指标；N 分钟或 M 个任务内**无失败、无越界拒绝**才全量。等价于 `failureLimit=0` 的本地化，不上 k8s。
- **权限档位与来源（S14）**：求值顺序 **deny → ask → allow**，先匹配先决定，specificity 不改变顺序（本仓 `internal/policy` 已如此）；**决策来源**（config / hook / user / 默认）必须入审计，以回答"是谁放行的"。
- **OTel 映射（S15）**：内部 jsonl 格式不动，加一层 `gen_ai.*` 映射 —— `gen_ai.operation.name=execute_tool`、`gen_ai.tool.name`（Required）、`gen_ai.tool.call.id`、`gen_ai.tool.type=function`；**工具参数与结果默认不落**（Opt-In，且我们已有脱敏层）；错误 / 拒绝 / 超时**全采**，正常成功可按比例。
- **事故三段（S19）**：任何工具故障按 **决策等待 → 执行 → 结果** 三段看（对应 `blocked_on_user` / `execution` / 结果语义），用 `call_id` 把事件流、会话记录、审计三处对齐，再判"没调 / 被调但被拒 / 调了但失败"。
- **取证链（S17）**：事件文件逐行哈希 + 每日产 digest（含前一日 digest 的哈希）并**绑定 `code_sha`**；只追加不覆盖；报告里声明 digest 已复算。签名层后置。

## 12.5 履历固定字段（S18） {: #125-履历固定字段s18 }
工具文档的履历行改为固定字段，旧行只追加不改写：
`版本 ｜ 日期(ISO 8601) ｜ 类别(Added/Changed/Fixed/Security/Deprecated/Removed) ｜ 改动 ｜ 原因/设计稿 ｜ 影响面(工具/schema/权限/观测/协议) ｜ 上线方式(canary｜全量) ｜ 回滚点(备份件路径) ｜ 证据(探针命令 + 事件名) ｜ 决策人(Mr2109)`
文件顶部可留 **Unreleased / 待拍板** 段；**禁止用 `git log` 充当履历**（Keep a Changelog 口径）。
