# 虫族 Zerg — 模型群调度系统 v2

> 中文名：**虫族** | 英文名：**Zerg**
> 集群智能调度本地模型，主宰统御虫群。

## 项目定位

本地多机模型集群的调度中枢——Go 主控统一指挥，低端机/迷你子端 Go agent 按需孵化模型，三标准接口（OpenAI/Claude/Responses）服务所有客户端（Codex/Claude Code/curl 等）。

## 架构（v2 Go 全栈）

```
┌─ zerg-core（Go 主控，headless 常驻）─────────┐
│  8580 API：fleet/tasks/status/排除本机 + 心跳  │
│  8082 网关：三标准透传（chat/messages/responses）│
│  localback：本机子端（spawn 本机 llama-server）│
└───────────────────────────────────────────┘
     ↑ 心跳（backend_state）        ↑ 调用
┌─ zerg-agent（Go 子端）─────┐
│  低端机(Linux)/迷你(macOS) │
│  :8100 按需加载/切换/自愈  │
└────────────────────────────┘
```

## 组件清单（core/cmd 共 9 个）

| 组件 | 说明 |
|------|------|
| zerg-core | 主控（8580 API + 8082 网关 + localback） |
| zerg-agent | 子端（低端机 Linux + 迷你 macOS——:8100）· **已归入命令面**：`zerg agent run (--task <任务描述> | --issue <问题单>) [--model <名>] [--workdir <目录>] [--max-turns <N>] [--tools <子集>] [--mcp <spec>] [--auto-issue] [--subtask] [--retry <N>] [--state <件>] [--gateway <URL>] [--json <字段>]`（任务运行器那一段；**常驻子端仍是 `zerg-agentd`** · 双轨期二进制仍在） |
| zerg-api | API 服务（:8083）· **已归入命令面**：`zerg api serve [--port <端口>] [--workdir <目录>] [--insecure]`（双轨期二进制仍在） |
| zerg-review | 复查工具（C4 流程——zerg-review approve）· **已归入命令面**：`zerg review <workdir> <issue-id|list> [approve|reject]`（双轨期二进制仍在） |
| zerg-scheduler | 调度器 · **已归入命令面**：`zerg sched run`（双轨期二进制仍在） |
| zerg-trace | 追踪工具（events.jsonl 时间线——冷启动❄标记）· **已归入命令面**：`zerg trace <logdir>`（双轨期二进制仍在） |
| zerg-model | 模型登记记录工具（标准 §三 的 manifests 布局——verify / probe / list）· **已归入命令面**：`zerg model record verify <记录件> [--strict] [--in-place] [--integrity] [--base-dir <目录>] [--json <字段>]` · `zerg model record probe <路径|端点URL> [--out <件>] [--store] [--store-root <目录>] [--endpoint <URL>] [--engine <引擎>] [--id <id>] [--timeout <时长>] [--parent <上一版>] [--base <基座 id>] [--json <字段>]` · `zerg model record ls [--root <模型目录根>] [--manifests <目录>] [--json <字段>]`（动作名挂 `record` 中间段 —— 族里 `model verify` 是四方对账、`model ls` 是机型投影，撞名两条不覆盖；双轨期二进制仍在） |
| zerg-compat | 跨版本状态文件兼容层（`core/internal/compat` 的实施面——list / check / migrate / manifest）· **已归入命令面**：`zerg compat list [--state-dir <目录>] [--receipts-dir <目录>] [--json <字段>]` · `zerg compat check …` · `zerg compat migrate … [--dry-run]` · `zerg compat manifest`（**新开顶层族** —— 现读没有既有 `compat` 族可挂，理由见 `core/cmd/zerg/family_compat.go` 件头；双轨期二进制仍在） |
| compressor_demo | 压缩器演示 |

## 目录结构

```
Zerg/
├── core/        # Go 主控（zerg-core：8580 + 8082 + localback + 12 个 internal 包）
├── agent/       # Go 子端（zerg-agent：低端机 Linux + 迷你 macOS 跨平台）
├── gateway/     # fleet.yaml（主控路由配置）+ 部署脚本 + protocol.md
├── bin/         # 编译产物
├── compress_models/  # 压缩模型
├── data/        # 数据
├── deploy/      # 部署脚本
├── mcp/         # MCP 相关
├── scripts/     # 脚本
├── vendor/      # 依赖
├── zerg-evals/  # 评测
└── docs/        # 规划/规格/实录/验收/设计
```

## 插件体系（v2.5.4——适配器模型模块化）

> 状态（2026-08-17 v2.5.4.10）：适配器已接入主控（方案 B——参数覆盖）——主控加载 8 适配器（ornith/ds4/nemotron/qwen38/qwable×2/gemma×2）——路由前按适配器覆盖温度/max_tokens/超时——无适配器模型回退旧路由。详细见 Zerg-docs/项目文档/v2.5.4/设计-v2.5.4.10-适配器接入主控.md。

## 调用方式（三标准）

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

认证三兼容：`X-Auth-Token` / `Authorization: Bearer` / `x-api-key`（token: $ZERG_AUTH_TOKEN）

模型名自动路由（多候选智能分配：已加载→空闲→负载低），子端按需加载/切换/卸载。

## 子端部署

- **低端机**（Linux）：`~/zerg/bin/zerg-agentd`（检出 `bin/`，非 `/usr/local/bin`），systemd 服务＝**该机自己的单元名**（现为 `x3-agent.service`），:8100
- **Mini**（macOS）：`~/zerg/bin/zerg-agentd`（检出 `bin/`），**用户域 LaunchAgent** `~/Library/LaunchAgents/com.zerg.agent.plist`（`gui/<uid>` 域），:8100
  - **关键**：macOS 走**用户域 LaunchAgent**（`~/Library/LaunchAgents/` · `gui/<uid>` 域），✗ 不用系统域 LaunchDaemon；SSH/nohup 裸起的无签名二进制访问局域网会被本地网络权限拦（no route to host）
- 心跳 5s/次 → 主控 8580，带 backend_state（idle/loading:xxx/ready/crashed）

## 当前节点

- **低端机**：192.168.110.83（Ubuntu ROCm，重模型 20+）
- **迷你子端**：192.168.110.109（macOS 16G，轻量模型 4）
- **local**：本机（M4 Max，LocalBackend 内置管理）

## 关键文档

- `gateway/protocol.md` — 通信协议
- `Zerg-docs/项目文档/v2.0.0/v2-Go重写规划.md` — v2 架构决策
- `Zerg-docs/项目文档/v2.0.0/v2-任务分解.md` — 6 阶段任务
- `Zerg-docs/项目文档/v2.0.0/Codex接入实录.md` — Codex 客户端接入
- `Zerg-docs/项目文档/v2.0.0/适配器模式设计.md` — 未来适配器规划
- 登记面（新增一件要过哪几关）自查：`zerg registry sync --dry-run` —— 只把**能由件本身推出来**的那一面补齐（`scripts/公开标记.tsv` 缺行 · 尾部追加 · 第 2 列缺省 `no`）；**语义面（干跑语义 / 门步骤 / 契约矩阵）一律不补**，缺的 `.sh` 只在输出里点名「需人写」。判据面另有一道棘轮（`go test ./core/cmd/zerg -run TestRegistryFanout`）。
