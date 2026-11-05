# 配置（CONFIGURATION）

[English](CONFIGURATION.en.md) | **中文**

> *中文原版（唯一真相源）。英文版（[CONFIGURATION.en.md](CONFIGURATION.en.md)）为派生翻译；两版如有不一致，以**本文**为准。*

虫族没有中心配置文件：**令牌 + 登记表 + 环境变量**就是全部配置。
所有硬编码都收敛到"合理默认值 + 环境变量覆盖"，因此同一份代码在你的机器上也能跑。

---

## 1. 令牌（必填）

解析优先级（所有组件一致）：

1. 环境变量 `ZERG_AUTH_TOKEN`（兼容旧名 `ZERG_API_TOKEN` / `ZERG_TOKEN`）
2. 文件 `~/.zerg/token`（单行；建议 `chmod 600`）
3. 仓库根 `.env`（**不入库**，`.gitignore` 已覆盖）+ `.env.example` 模板

```bash
cp .env.example .env
umask 077; openssl rand -hex 32 > ~/.zerg/token   # 令牌档（600 权限 · 推荐入口，仓库外）
set -a; . ./.env; set +a          # 让当前 shell 及子进程拿到
```

规则：`fleet.yaml` 里的 `auth.token` **保持空**；子端**不用** `--token` 传（令牌会进本机 `ps` 与 shell 历史 ✗），由部署脚本 `--token-file <600档>` / `printf '%s\n' <令牌> | $0 --token-stdin …` 写入 600 环境档，子端从环境读；环境变量 `ZERG_AUTH_TOKEN` 已弃用（仍能跑 · 会打一次性警告；文档/用法不再教）。
主控与子端在令牌缺失时**拒绝启动**（避免"所有 API 401 但日志正常"的隐形故障）。

---

## 2. 端口

| 用途 | 默认 | 环境变量（core 侧） | 子端参数 |
|---|---|---|---|
| 主控 API | `8580` | `ZERG_PORT` | — |
| 网关（OpenAI 兼容） | `8082` | `ZERG_GATEWAY_PORT` | — |
| 子端 HTTP | `8100` | `ZERG_AGENT_PORT` | `--port` |
| searxng 服务（`web_search` 外部依赖） | `8888` | `ZERG_SEARXNG_URL` | — |
| 子端监听地址 | `127.0.0.1` | — | `--host`（跨机部署用 `0.0.0.0`） |

UI 侧指向主控/网关：

| 变量 | 默认 | 说明 |
|---|---|---|
| `ZERG_API_BASE` | `http://127.0.0.1:8580` | 主控 API |
| `ZERG_AI_BASE` | `http://127.0.0.1:8082` | 网关 |

> 端口是"约定"而非编译期常量——想换端口只改环境变量，内部互调会自动跟随。

---

## 3. 路径与外部数据

| 变量 | 默认 | 用途 |
|---|---|---|
| `ZERG_WORKSPACE` | 自动推断（向上找 `.git`/`core/go.mod`，或 `bin/` 的父目录） | 工作区根 |
| `ZERG_TMP_DIR` | `/tmp` | 临时根（任务目录/日志/缓存的父目录） |
| `ZERG_TASK_ROOT` | `<tmp>/zerg-tasks` | CA 任务目录 |
| `ZERG_CA_LOG_DIR` | `<tmp>/zerg-ca-logs` | CA 事件日志（`events.jsonl`） |
| `ZERG_LOG_DIR` | `<tmp>` | 运行日志目录 |
| `ZERG_STATE_DIR` | `~/.zerg/state` | 工具计数、事件、错误桶 |
| `ZERG_CHAT_DB_PATH` | `~/.zerg-chat/chat.db` | 对话库 |
| `ZERG_MEMORY_DIR` | `~/.zerg/memory` | 记忆 |
| `ZERG_KB_PATH` | `<工作区>/data/knowledge.db` | 知识库 SQLite（**不存在则相关工具自动跳过**） |
| `ZERG_COMPRESS_MODELS` | `<工作区>/compress_models` | 可选压缩模型（LLMLingua-2 等） |
| `ZERG_EXTRA_ALLOW_DIR` | 空 | CA 任务的**额外白名单目录**（冒号分隔）——文件工具与 rm 闸门都会放行这些目录 |

> **`ZERG_EXTRA_ALLOW_DIR` 是安全边界**：只把它指到你愿意让 Agent 读写的目录。

---

## 4. 外部集成（可选）

| 变量 | 说明 |
|---|---|
| `ZERG_SEARXNG_URL` | 自建 searxng 服务地址（默认 `http://127.0.0.1:8888`） |
| `ZERG_RTK` | `0` = 关闭 rtk 命令包装。**未安装 rtk 时自动降级**，无需设置 |
| `ZERG_EXAMPLE_TEMPLATE` | 某些模型需外部 chat template 覆盖内嵌旧模板时的文件路径（也支持登记表字段，见 [MODELS.md](MODELS.zh-CN.md)） |
| `ZERG_AUTOCUT_DIR` / `ZERG_MUSIC_DIR` / `ZERG_DRP_FILE` | 影音工具链的可选目录/工程文件 |
| `ZERG_DF_PATHS` | 磁盘巡检工具额外统计的挂载点（默认只看 `/`） |
| `ZERG_FONT_PATH` | UI 中文字体文件 |

---

## 5. 运行行为开关

| 变量 | 默认 | 说明 |
|---|---|---|
| `ZERG_INTERNAL_TASKS` | **关** | 内部任务引擎（自我巡检/清理类任务）。**保持关闭**：清理类任务会删文件 |
| `ZERG_LOG_LEVEL` / `ZERG_LOG_STDOUT` | `info` / — | 日志级别与是否输出到 stdout |
| `ZERG_DEBUG` | — | 调试输出 |
| `ZERG_CHAT_CLEANUP_DRY_RUN` | — | 对话清理"只报数不改数据"预览 |
| `ZERG_HERMES_TOOLS` | 自动 | 用 XML 工具调用协议（对某些模型更稳）。任务调度会自动设置 |
| `ZERG_LEGACY_LOOP` | — | 回退到旧版工具循环（排障用） |

> 其余以 `ZERG_` 开头的变量属内部/开发用途（评测、回放、子任务实验等），不建议在生产部署里改动；
> 完整清单可直接在代码里检索：`rg -o 'ZERG_[A-Z_]+' core agent ui | sort -u`。

---

## 6. 模型登记表 `gateway/fleet.yaml`

```yaml
auth:
  token: ""                 # 保持空：令牌走环境变量/令牌文件

models:
  <模型名>:                  # 名字随意起
    - name: <模型名>
      host: local|worker1   # fleet 段里声明的机器标识
      backend: llama-server # 或 ds4-server，或配合 cmd: 自定义
      file: /abs/path/model.gguf
      mem_gb: 22            # 加载该模型预计占用（调度用）
      ctx_window: 262144    # 上下文窗口（可选）
      modality: text        # 或 multimodal
      mmproj: /abs/path/mmproj.gguf   # 多模态投影（可选）
      cmd: "llama-server -m {file} --port {port}"  # 完全自定义启动命令（可选）

aliases:                    # 客户端别名 → 标准模型名（可选）
  my-alias: <模型名>

fleet:                      # 机器清单
  local:   { host: 127.0.0.1, port: 8100, os: macos }
  worker1: { host: 192.0.2.10, port: 8100, os: ubuntu }
```

改动后无需重启主控：`POST /api/config/reload`（需令牌）。
命令行同一动作：`zerg config reload [--dry-run] --yes`（改完即刻生效、不重启主控 —— 先本地校验名册件，校验不过就不发请求、旧配置继续跑；与 `POST /api/config/reload` 同效 · 需令牌）。

---

## 7. 子端登记表 `agent_models.yaml`

子端**自己**也需要一份"这台机器上有什么模型"的登记表（与主控的 fleet 不必完全相同——主控关心"候选"，子端关心"怎么拉起"）：

```yaml
<模型名>:
  backend: llama-server
  file: /data/models/x.gguf
  mem_gb: 22
  modality: text
  mmproj: /data/models/mmproj.gguf                    # 可选
  chat_template: ~/.zerg/example-35b-v2_chat_template.jinja   # 可选（支持 ~）
```

`chat_template` 的解析优先级：**登记表字段 → `ZERG_EXAMPLE_TEMPLATE` → `~/.zerg/example-35b-v2_chat_template.jinja` → 仓库内相对路径**；
任一处显式配置但文件不存在 → 记 WARN 并继续回退（不会把坏路径传给后端）。

---

## 8. UI 偏好

`~/.zerg-ui-prefs.json`（自动生成）：

| 字段 | 说明 |
|---|---|
| `auth_token` | 令牌（不设则走环境变量/`~/.zerg/token`） |
| `preview_renderer` | Markdown 预览渲染器选择（可用 `ZERG_PREVIEW_RENDERER` 覆盖启动默认） |

运行目录：`<tmp>/zerg-ui/`（模块清单等），可用 `ZERG_UI_DIR` 覆盖。

| `ZERG_AI_MODEL` | — | UI 文档 AI 动作（总结/续写/翻译/润色）使用的模型 id；也可写进 `~/.zerg-ui-prefs.json` 的 `ai_model` |

---

## 机器种类（`ai` / `mini` / `work`）

除了令牌与登记表，多机部署还有一层**部署事实**：每台机器属于哪一档种类。

| 档 | 含义 | 选机行为 |
|---|---|---|
| `ai` | AI 专用机（如大显存统一内存机器） | 默认承接；最优先 |
| `mini` | 小型机（内容小、装得下才接） | 只接**能力硬门**装得下的请求 |
| `work` | 工作机（自己也做主人的活） | 最后才用，且**可被抢占让位** |

- **溢出序**：`ai` → `mini` → `work`。档位更优的候选在场时，低档不抢。
- **真源**是一份部署侧的上下文件（`~/.zerg/contexts/default.yaml` 的 `kind`），主控侧的舰队投影由它生成；**没写种类时按 `work` 处理**（宁可少用，也不误占 AI 机）。
- 机器种类是**部署事实**，不写进控制层规则文件——控制层与调度策略是两回事。

---

## 运行期旋钮（安全与验收面）

除上面的路径与行为开关，另有几枚**运行期旋钮**只在特定面生效：给值就改那一面的落点，不给就用编译期默认值；它们不写进任何配置文件，只在环境里现读。

| 旋钮 | 默认 | 只影响 | 说明 |
|---|---|---|---|
| `ZERG_GATE_LOCK_DIR` | `${TMPDIR}/zerg-gate-instance/` | 门跑的单实例锁目录 | **隔离共跑用**：探针 / 沙盒把它指到私有目录 ⇒ 两趟各锁各的、互不阻塞；锁目录在**仓外**，工作树零污染 |
| `ZERG_GATE_NO_LOCK`（＋ `ZERG_GATE_NO_LOCK_REASON`） | 取锁（默认开） | 单实例闸的开关 | 显式**关闸**：置**非空**即不取锁；**必须**同带理由并入审计（空理由 ⇒ **不给结论** rc=2） |
| `PARITY_BASE` | `/tmp/zerg-parity-<时间戳>` | 两器对拍（`zerg publish verify`）的验收工作区落点 | 只改验收工作区落在哪，不改判据 |
| `ZERG_MIRROR_ALLOW_PUSH` | 不设 | 镜像器的推远端闸 | **双保险**：必须与 `--push` 旗标**同时**给才生效；默认不出网、不推送，且一律非 force |

**危险档三态**：危险命令默认**不开放**，要**显式确认**才真执行 —— `--dry-run` 只出**计划件**（系统状态逐字不变）；`--confirm=<目标>` 的取值必须与目标**逐字相同**（给错值 = 拒绝，不是「当没给」）；`--yes` 在最高档（D3）**必须与 `--confirm` 同时到**；非交互、无 TTY 时缺确认一律 fail-closed（不执行）。现读档面看 `zerg help dangerous` 的尾行：**123 条**危险动作里**已开放 111 条**（确认档齐就真执行）· **未开放 12 条**（真跑一律拒执 · 退码 2 = 不给结论，只有 `--dry-run` 计划件可出）。

