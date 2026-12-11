---
title: tool-upgrade-rules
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
summary: 工具升级的业界对标硬规则：清单契约与传播（§12.1）· 版本与兼容（§12.2）· 为何不用（§12.6）· 待拍板（§12.7）。
---

# 12. 业界对标与新增硬规则（2026-09-18 定） {: #12-业界对标与新增硬规则2026-09-18-定 }

- **分篇索引**: 本页是 `docs/skills/tool-upgrade.md` 拆出的分篇之一（2026-09-18 拆分 · 1 篇 → 5 篇；锚与 slug 零改动，正文逐字搬移）。
- **主篇**: `docs/skills/tool-upgrade.md`（契约 · §0–§6 · §9）。
- **本篇含**: 原 §12 段首依据 + §12.1 清单契约 + §12.2 版本与兼容 + §12.6 为何不用 + §12.7 待拍板。
- **姊妹分篇**: `docs/skills/tool-upgrade-acceptance.md` · `docs/skills/tool-upgrade-pitfalls.md` · `docs/skills/tool-upgrade-self-evolution.md`。
- **机器可读来源**: 本页规则列表与 §12.6 对照表；验收规则见 `docs/skills/tool-upgrade-acceptance.md`。

依据：`Zerg-docs/调研/调研-工具升级-skill-业界对标.md`（三路网络深调研的合并判决表 S1–S24；**该文给依据，本节给可执行规则**，冲突时以本节为准）。
配套：`docs/skills/tool-upgrade-checklist.md`（发布前/中/后三段 + 一票否决）。

## 12.1 清单契约与传播（治"只换 core 不换 agent"） {: #121-清单契约与传播治只换-core-不换-agent }
- `core/internal/agent/tools.go` 的 `AllTools` 是**唯一注册表**：字段 = name / description / inputSchema / outputSchema(可选) / sideEffect(read-only｜write) / idempotent / version。**未在清单中的工具不得被执行**。
- 工具命名：内置工具用裸名；将来对外暴露一律 `mcp__<server>__<tool>`；构建期加**重名断言**（重复名直接失败）。
- 清单序列化**顺序确定**（同输入同顺序），以利缓存命中、diff 稳定与指纹可比。
- **清单指纹** = f(工具名 + 版本 + schema 哈希 + code_sha)；子端启动与每次开任务前比对，**不一致即拒绝执行**并写明双方指纹。

## 12.2 版本与兼容 {: #122-版本与兼容 }
- **兼容性判定表**（逐条设计必标）：加可选参数 / 加响应字段 / 加新工具 / 放宽校验 / 改描述措辞 = **兼容**（bump 最小位）；改名、删参数、改类型、加必填、收紧校验、改语义或默认行为 = **破坏**（bump 主位 + 走 S3/S4）。
- **别名层（S3）**：一旦改名，旧名必须能解析为新名，且**保留至少一个大版本**；命中别名时 `tool_decision` 记原因码 `alias_resolved`（可取证）。
- **弃用窗口（S4）**：默认 **≥1 个 MAJOR 且实日历 ≥8 周**；安全类最短 **2 周**；窗口与版本号一样**由 Mr2109 拍板**，登记在工具文档的履历里。
- **措辞即分数（S11）**：凡是改 `Description` / 参数名 / 返回格式，报告**必须附"措辞变体对照"**（旧措辞 vs 新措辞、同语料），否则涨跌无法归因于能力（BFCL V4 一手实验）。
- 单工具版本号**仅作台账与排障**，**不作模型可见契约**（业界已否掉工具级 SemVer；见调研 §2 的 S23）。

## 12.6 明确"为何不用"（避免以后重复调研） {: #126-明确为何不用避免以后重复调研 }
| 业界做法 | 为何本仓不用 |
|---|---|
| MCP 协议版本协商 / `server/discover` / registry 命名空间 | 本仓工具是**进程内、编译进二进制**，没有远程 server 可协商；等价物由 12.1 的**清单指纹**承担 |
| 工具级 SemVer 字段 + 客户端 `^`/`~` 约束 | 业界自己已否掉（SEP-1575 dormant，结论"版本化 server 而非逐个工具"）；本仓单工具版本只作台账 |
| SLSA provenance 全套 | 已有轻量等价物：`code_sha` + `build_time` 身份注入（12.1 的指纹再补一层） |
| k8s / Argo Rollouts 全套灰度基建 | 本仓是单机/小集群二进制，用 **12.4 单任务 canary** 等价 |
| CloudTrail 全套完整性体系 | 用 12.4 的"逐行哈希 + digest 绑 `code_sha`"取同等可验证性的最小集 |

## 12.7 待拍板（尚未落地，勿当已办） {: #127-待拍板尚未落地勿当已办 }
- **工具版本是否写进模型可见的 `Description`**（Anthropic 式）——会改提示面，等 Mr2109 定。
- 实测的 **2 处台账漂移**（`bash` 抬头 v1.0.0 vs 台账 v1.0.3 · `web_search` 抬头 v1.0.1 vs 台账 v1.0.2）+ 3 个工具缺抬头版本行（`doc_index_gen`/`doc_search`/`kb_docs_sync`，待核）——**版本值须 Mr2109 拍板**，不自动回填。
