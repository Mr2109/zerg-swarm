---
title: zerg-overview
type: how-to
status: historical
source_of_truth:
  - core/cmd/zerg-core/main.go
  - core/cmd/zerg-agent
  - core/internal/api/master_scheduler.go
  - core/internal/gateway
  - agent/
  - gateway/fleet.yaml
owner: Mr2109
updated_at: 2026-09-18
ai_assisted: ai
summary: 虫族项目现状地图（组件/目录/core 包/fleet 路由/节点/版本规划）——2026-08-29 快照，CA 项目概要的项目文档版。
---

# 虫族项目概要 {: #虫族项目概要 }

> 项目文档版（2026-08-29）。任务技能库版本（CA 加载的精炼版）在 `/tmp/zerg-tasks/skills/zerg-overview/SKILL.md`——两份各自独立，本文件完整记录项目构成，技能库提供可加载的概要。

> ⚠ **过时标注（2026-09-18 补）**：本篇为 2026-08-29 快照，`status: historical`（已出正式面）。下列数字项**已过时——不改数、只标过时**，现读见括号里的文/命令：
> - **core 包数**（本文写 12 个；目录树里也写 12 个 internal 包）→ 见 `docs/zh/架构-总览.md` 规模节（现跑 `find core/internal -maxdepth 1 -type d ! -path core/internal | wc -l`）
> - **组件数**（本文写 core/cmd 共 9 个）→ 现跑 `ls core/cmd`（正式面见 `docs/zh/架构-总览.md` 四类运行实体节）
> - **目录树**（本文写 `docs/` 下有 00-总览 / 03-计划 / 04-实施 / 05-问题 / 06-版本）→ 见 `docs/index-nav.md` 目录结构节
> - **模型数**（本文写 13 模型/候选含主机变体）→ 现跑 `gateway/fleet.yaml` 的 `models:` 节（此后增至 18 键）
> - **节点名**（本文写 local: 本机 M4 Max 64G，LocalBackend 内置管理）→ 见 `gateway/fleet.yaml` 的 `fleet:` 节（本机已按术语统一改名为 **ms01**，local 角色与 localback 已退役，另见 `docs/skills/tool-upgrade.md` §3）
> - **版本规划表**（v2.5.4 / v2.5.5 / v2.5.6 / v2.6）→ 见 `docs/zh/参考-版本与锚.md`
> - **技能库路径**（本文写 `/tmp/zerg-tasks/skills/`）→ 临时目录；现跑 `ls /tmp/zerg-tasks/skills` 不存在
> - **端点名**（8580 / 8082 / 8083 / 8100）：现读**成立**、不需更正（见 `docs/zh/架构-总览.md` 端口节）——本篇里过时的是实体「**localback（本机子端）**」，不是端口号。

## 项目定位 {: #项目定位 }

本地多机模型集群的调度中枢——Go 主控统一指挥，X3/Mini 子端 Go agent 按需孵化模型，三标准接口（OpenAI/Claude/Responses）服务所有客户端（Codex/Claude Code/curl 等）。

理念：人类=碳基/AI=硅基——共生。AGI 不是更大模型——是系统涌现（模型+环境+目标+连续性+网络）。

## 架构总览 {: #架构总览 }

```
┌─ zerg-core（Go 主控——headless 常驻）─────────┐
│  8580 API：fleet/tasks/status/排除本机 + 心跳  │
│  8082 网关：三标准透传（chat/messages/responses）│
│  localback：本机子端（spawn 本机 llama-server） │
└───────────────────────────────────────────┘
     ↑ 心跳（backend_state）        ↑ 调用
┌─ zerg-agent（Go 子端）─────┐
│  X3(Linux) / Mini(macOS)   │
│  :8100 按需加载/切换/自愈  │
└────────────────────────────┘
```

## 组件清单（core/cmd 共 9 个） {: #组件清单corecmd-共-9-个 }

| 组件 | 说明 |
|------|------|
| zerg-core | 主控（8580 API + 8082 网关 + localback） |
| zerg-agent | 子端（X3 Linux + Mini macOS——:8100）· **已归入命令面**：`zerg agent run (--task <任务描述> | --issue <问题单>) [--model <名>] [--workdir <目录>] [--max-turns <N>] [--tools <子集>] [--mcp <spec>] [--auto-issue] [--subtask] [--retry <N>] [--state <件>] [--gateway <URL>] [--json <字段>]`（任务运行器那一段；**常驻子端仍是 `zerg-agentd`** · 双轨期二进制仍在） |
| zerg-api | API 服务（:8083）· **已归入命令面**：`zerg api serve [--port <端口>] [--workdir <目录>] [--insecure]`（双轨期二进制仍在） |
| zerg-review | 复查工具（C4 流程——zerg-review approve）· **已归入命令面**：`zerg review <workdir> <issue-id|list> [approve|reject]`（双轨期二进制仍在） |
| zerg-scheduler | 调度器 · **已归入命令面**：`zerg sched run`（双轨期二进制仍在） |
| zerg-trace | 追踪工具（events.jsonl 时间线——冷启动❄标记）· **已归入命令面**：`zerg trace <logdir>`（双轨期二进制仍在） |
| zerg-model | 模型登记记录工具（标准 §三 的 manifests 布局——verify / probe / list）· **已归入命令面**：`zerg model record verify <记录件> [--strict] [--in-place] [--integrity] [--base-dir <目录>] [--json <字段>]` · `zerg model record probe <路径|端点URL> [--out <件>] [--store] [--store-root <目录>] [--endpoint <URL>] [--engine <引擎>] [--id <id>] [--timeout <时长>] [--parent <上一版>] [--base <基座 id>] [--json <字段>]` · `zerg model record ls [--root <模型目录根>] [--manifests <目录>] [--json <字段>]`（动作名挂 `record` 中间段 —— 族里 `model verify` 是四方对账、`model ls` 是机型投影，撞名两条不覆盖；双轨期二进制仍在） |
| zerg-compat | 跨版本状态文件兼容层（`core/internal/compat` 的实施面——list / check / migrate / manifest）· **已归入命令面**：`zerg compat list [--state-dir <目录>] [--receipts-dir <目录>] [--json <字段>]` · `zerg compat check …` · `zerg compat migrate … [--dry-run]` · `zerg compat manifest`（**新开顶层族** —— 现读没有既有 `compat` 族可挂，理由见 `core/cmd/zerg/family_compat.go` 件头；双轨期二进制仍在） |
| compressor_demo | 压缩器演示 |

## 核心目录 {: #核心目录 }

```
Zerg/
├── core/        # Go 主控（8580 + 8082 + localback + 12 个 internal 包）
├── agent/       # Go 子端（zerg-agent：X3 Linux + Mini macOS 跨平台）
├── ui/          # Rust egui 界面（任务/模型/文档三栏）
├── gateway/     # fleet.yaml（模型路由配置）+ 部署脚本 + protocol.md
├── bin/         # 编译产物
├── docs/        # 00-总览/01-设计/02-调研/03-计划/04-实施/05-问题/06-版本/skills/issues
├── deploy/      # 部署脚本
├── mcp/         # MCP 相关
├── tools/       # 工具（ocr/脚本等）
└── zerg-evals/  # 评测
```

## core/internal 包（12 个） {: #coreinternal-包12-个 }

| 包 | 职责 |
|----|------|
| api | 主控 API + 任务调度器（master_scheduler）+ zerg 流程执行器 |
| agent | CA（虫族 agent）工具层——loopcore 内核 Loop(2026-09-08 转正)/验证器/子 agent/FFP 格式反馈 |
| gateway | 网关——路由/转发/熔断/适配器覆盖/客户端适配（chat/claude/codex） |
| plugin | 插件体系——适配器（模型适配器 11 个）+ runtime（llama 运行时）+ MCP/skill/tool 插件 |
| store | 内存 fleet 状态（心跳快照/任务） |
| inference | 推理运行时注册表（local/remote） |
| localback | 本机后端（spawn/管理本机 llama-server） |
| compressor | 上下文压缩器 |
| agentstate | Agent 状态持久化 |
| config | 配置加载（fleet.yaml） |
| control | 控制 API（load/unload/stop） |
| fleet | fleet 管理 |

## 模型路由（fleet.yaml——13 模型/候选含主机变体） {: #模型路由fleetyaml13-模型候选含主机变体 }

- **X3**（Ubuntu ROCm 重模型）：GLM-4.7-Flash / ornith-1.0-35b / ornith-1.5-35b / Qwable-v1.IQ4_XS / gemma-4-26B / Qwen3.6-35B-A3B / deepseek-v4-flash（ds4-server）/ Muse-Glimmer-30B / Nemotron-3.5-Lightning / Qwen3.8-27B
- **mini1**（macOS 16G 轻量）：gemma-4-12B
- **local**（本机 M4 Max）：ornith-1.0-35b / Nemotron-3.5-Lightning / Qwen3.8-27B（LocalBackend 内置管理）+ ornith-1.5-35b（2026-09-08 从 X3 拖回——宕机保底候选）
- 模型适配器 11 个全注册（参数唯一来源——适配器决定程序调用参数）
- 模型隔离铁律: 每模型独立目录+独立 venv；单槽串行

## 治理机制（2026-09-09 起） {: #治理机制2026-09-09-起 }

- **X3 让位通用化**（网关 ds4_route.go）：路由 X3 且目标未加载 + 内存不足 或 GPU≥90% → 先 unload 清场单驻留（在飞请求不强卸——DS4 机制推广到所有模型）
- **失败分级重试**（master_scheduler.go）：模型/后端类失败(agent exit 3)→ waiting_retry(30s 恢复扫描+ping 门控+30min 上限);手动 retry/暂停恢复即派发(2026-09-09 修)
- **子端托管**：X3 agent(agent/ 独立 module——8100 server)由 systemd x3-agent.service 守护;模型实例按需加载单驻留(避免多实例 GPU 争抢假健康)
- **对话机制**(2026-09-10 批次A/B/C)：tool_search 执行器 + Hooks 接线；请求带 session_id(LLMLingua+粘性缓存)；服务端 abort+部分结果落库；发送队列 / 插话 steer / 编辑即截断重生成 / 草稿持久化(`13-模块-对话chat` §九)

## 版本规划 {: #版本规划 }

| 版本 | 状态 | 主题 |
|------|------|------|
| v2.5.4 | ✅ | 插件体系（适配器模型模块化——模型代码只在适配器内） |
| v2.5.5 | ✅ | 内部任务自主开发核心（两级调度 + 任务 git 底座 + CA 极致速度） |
| v2.5.6 | 🔄 进行中 | 需求奖励（黑盒/出生仪式/经济白皮书——2.6 开源前必须完成） |
| v2.6 | 📅 规划 | 虫族开源（分布式节点→虫币经济→算力汇聚→AGI） |

## 任务系统（两级调度） {: #任务系统两级调度 }

```
主控总调度器（master_scheduler.go——全局决策）:
  - 内部任务（16 类——进化——编排自动运行）+ 外部任务（服务他人）
  - 优先级队列（外部高/内部低）+ 并发限制（单槽串行）
  - 故障自愈: waiting_retry（环境故障挂起等恢复——不消耗重试次数）
CA 子调度器（agent scheduler.go——执行）:
  - 任务 git 底座（worktree + task.jsonl 记忆接力）
  - Skill 进化（候选→试跑→转正/作废）
```

## 内部任务 16 类（SkillKey 关联技能库） {: #内部任务-16-类skillkey-关联技能库 }

health-check / tool-check / code-quality / knowledge-digest / proc-cleanup / mem-disk-alert / circuit-inspect / test-coverage / deadcode-clean / dep-slim / kb-digest / capture-fix / lesson-list / doc-consistency / resource-grow（无冷却连续进化）/ model-eval

## 技能库（/tmp/zerg-tasks/skills/） {: #技能库tmpzerg-tasksskills }

| Skill | 状态 | 用途 |
|-------|------|------|
| code-quality | ✅ 正式 | 代码质量优化方法论（CA 执行时加载） |
| proc-cleanup | ✅ 正式 | 进程清理 |
| resource-grow | ✅ 正式 | 资源增长（工具/MCP/技能创建） |
| 通用任务 | ✅ 正式 | 通用任务模板（自举起步） |
| knowledge-digest | 🔄 候选 | 知识消化（待试跑） |
| 健康检查 | 🔄 候选 | 健康巡检（待试跑） |
| zerg-overview | ✅ 正式 | 本概要（项目地图） |

进化机制: 任务完成→skill 自省→有改进写 SKILL.candidate.md→下次任务试跑→成功转正/失败作废/无增量直接作废。

## 开发标准流程（每任务必走） {: #开发标准流程每任务必走 }

①设计文档 → ①.5完整查看虫族代码（摸清现状）→ ②CA调研 → ③更新文档 → ④思考遗漏 → ⑤完善设计（大改动加风险/回滚预案）→ ⑥git → ⑦建立任务清单 → ⑧CA执行（必带自测要求）→ ⑨脑复查（含真实测试验证）→ ⑩总结+知识库 → ⑪commit合并主git → ⑫更新版本。

## 关键约定（铁律） {: #关键约定铁律 }

- **模型路由红线**: 所有模型调用走 8082 网关（认证 $ZERG_AUTH_TOKEN）——不直连后端
- **适配器铁律**: 模型适配器参数 = 程序调用参数唯一来源（程序不硬编码）
- **单槽铁律**: 一个设备同时 2-3 任务更慢——串行最稳；并行靠加机器
- **Git 铁律**: 变更必本地 commit 后部署；tasks.md→push→角色干活→review merge
- **知识库铁律**: knowledge.db 查询/入库走 MCP 工具（kb_*）——禁 sqlite3 直连
- **思考不能关**: max_tokens 是上限非目标——深度由 reasoning_effort 控制
- **拆小铁律**: 任务必拆小——一次一个完成验收一个

## 调用方式（三标准） {: #调用方式三标准 }

```bash
# OpenAI chat
curl http://<主控>:8082/v1/chat/completions -H 'Authorization: Bearer <token>' \
  -d '{"model":"deepseek-v4-flash","messages":[{"role":"user","content":"hi"}]}'
# Claude messages
curl http://<主控>:8082/v1/messages -H 'x-api-key: <token>' \
  -d '{"model":"gemma-4-12B-mini","messages":[{"role":"user","content":"hi"}]}'
# OpenAI Responses（Codex）
curl http://<主控>:8082/v1/responses -H 'Authorization: Bearer <token>' \
  -d '{"model":"deepseek-v4-flash","input":"hi"}'
```

认证三兼容: X-Auth-Token / Authorization: Bearer / x-api-key（token: $ZERG_AUTH_TOKEN）。模型名自动路由（已加载→空闲→负载低），子端按需加载/切换/卸载。

## 当前节点 {: #当前节点 }

- **x3**: 10.0.0.2（Ubuntu ROCm，重模型 20+）
- **mini1**: 10.0.1.3（macOS 16G，轻量模型 4）
- **mini2**: 10.0.1.2
- **local**: 本机（M4 Max 64G，LocalBackend 内置管理）

## 详细文档入口（docs/） {: #详细文档入口docs }

- `docs/常青/战略-虫族终极愿景.md` — 终极愿景（AGI 网络/虫币经济）
- `docs/常青/开发标准流程.md` — 开发流程
- `Zerg-docs/01-设计/` — 设计文档（v2.5.5 内部任务/适配器/故障自愈等）
- `Zerg-docs/项目文档/` — 版本文档（版本计划族在各版内 `计划-*` 文件；原「03-计划」目录已并入各版）
- `Zerg-docs/项目文档/v2.5.5/CHANGELOG-v2.5.5.md` — 版本变更
- `docs/skills/` — 项目文档版 skills
- `gateway/protocol.md` — 通信协议
- **存证指向（2026-12-05 · `GAP-20261205-07`/`GAP-20261205-08`/`GAP-20261205-10`）**：直写件补正门的三处接线（①直计、②真前态取 `--pre`→git HEAD→空、③回执证据）已落；118 行逐条处置表在文仓 `Zerg-docs/项目文档/v2.5.16/悬空引用逐条处置表-20261205.md`（本件此前那段正文被非入口覆盖 ⇒ 正文丢失，只留这一条指针；审计真源仍是 `edit_audit.jsonl`，「只追加」无自证出口）。
