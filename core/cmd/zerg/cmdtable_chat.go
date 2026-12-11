package main

// 命令表 · chat 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_chat() []*command {
	return []*command{
		// ---- `zerg chat` 族（**人类正门** · `P-1` 乙案 · 设计稿 v0.3 §5）----
		// 首版 **7 条**子命令（`F-1` 拍定 = `new`/`ls`/`send`/`show`/`abort`/`steer`/`rm`）。
		// 形态 = **薄壳**（打请求 + 渲染）：语义全在服务端（`core/internal/api/chat_handlers.go` ·
		// `core/internal/chat/**`），壳里**一个字都不重写**（§0 第一原则 · §9.1 第 3 条）；
		// 实现件 = `core/cmd/zerg/family_chat.go`（本族的 HTTP 出口 / 事件读法 / 错误分档全在它里）。
		// ★ ✗ **不登记**（`O-5`/`O-6` 已给理由）：`send-tool`
		//   —— 真敲它是「未知命令」（退码 2），✗ 不是「有登记无实现」。
		// ★ **2026-10-28 订正**（`GAP-20261028-01…08`）：`O-5` 当初不接的 `regenerate` / `message_edit` /
		//   `search` 三枚**已补登**（同批再补 `model` / `rename` / `pin` / `archive` / `compact-reset` 五枚
		//   —— UI 早就打得着、CLI 没有 ⇒ 缺口账 8 项一次性补齐）。`send-tool` **仍不登记**（`O-6` 未翻）。
		//   ⇒ 本族 path 数 16 → **24**（= 上面 16 条 ＋ 本节 8 条）。
		// ★ 裸 `zerg chat`（交互 REPL 入口 · §5.5 ①）—— **2026-10-17 Mr2109 拍定：登记裸条 · 按 TTY 分流**
		//   （本条**订正**同批早先那句「裸条归 T9 ⇒ 不登记 ⇒ 否则 +8 ≠ 255」）：
		//   **有 TTY ⇒ 进 REPL**（骨架归 T9）· **无 TTY ⇒ 退 2 ＋ 提示走 stderr** · **`--help` ⇒ rc=0**；
		//   先例 = 现读全树唯一的 **`help`**（裸条 ＋ 同族动作**并存**）。⇒ **命令树 path 数 248 → 256**：
		//   **+8** 条 = 7 条子命令 ＋ 裸条 `chat`。★ 早先写的 **255**（= 只算 7 条）是 T9 勘定给的旧值、
		//   **已被本拍定作废** —— 随动面（门⑪ `commands` / 门78 `count` / cli-matrix / 命令页）一律按 **256** 刷。
		{
			path:    []string{"chat"},
			kind:    "Chat",
			summary: "聊天与对话的入口（会话管理也归这一族）：直接跑时按有没有终端分流 —— 有终端进交互对话界面，没有终端 ⇒ 退 2 并给出提示 · 子命令见下行",
			usage:   "zerg chat [--session <会话id> | --new] [--machine <机>] [--as <别名>] [<子命令>]",
			arity:   "any",
			args: []string{"子命令（裸跑 = 交互 REPL · 无 TTY ⇒ 退 2）",
				"`|` = 三选一，不是字面分隔符（`--session <会话id>` / `--new` / 两者都不给 ⇒ 裸跑进 REPL，三档各是一条路）"},
			run: cmdChatRoot,
		},
		{
			path:     []string{"chat", "new"},
			kind:     "ChatNew",
			summary:  "新建一个对话会话（人类正门的起手式 · `POST /api/chat/sessions` · §5.1 第 1 行）",
			usage:    "zerg chat new [--model 名] [--title 题] [--source 名] [--machine <机>] [--kind main|sub] [--json <字段>]",
			arity:    "none",
			fields:   chatNewFields,
			endpoint: "POST /api/chat/sessions",
			run:      cmdChatNew,
		},
		{
			path:     []string{"chat", "ls"},
			kind:     "ChatLs",
			summary:  "列会话列表：聊过哪些会话（`GET /api/chat/sessions`；归档默认隐藏 · `--archived` 含 · §5.1 第 2 行）",
			usage:    "zerg chat ls [--archived] [--source 名] [--limit N] [--offset N] [--json <字段>]",
			arity:    "none",
			fields:   chatLsFields,
			endpoint: "GET /api/chat/sessions",
			run:      cmdChatLs,
		},
		{
			path:    []string{"chat", "send"},
			kind:    "ChatSend",
			summary: "发消息进一个会话（写面 · SSE 流式 · `POST /api/chat/sessions/{id}/send`；`--json`/非 TTY/`--no-stream` ⇒ 非流式 · 接着说、追问提问都用它 · 单轮硬限 240 秒 · `--host <机名>` 把本轮钉到该机，该机没装该模型 ⇒ 缺省点名退 1 不换机；显式 `--on-missing fallback` 才换到确有驻留的机器并回显原因）",
			usage:   "zerg chat send [--as <别名>] [--prompt-file <路径> | <提示> | -] [--batch-from <清单件> [--batch-size N] [--batch-start K]] [--session <id>] [--new] [--last] [--last-in-cwd] [--model 名] [--machine <机>] [--host <机名>] [--on-missing fail|fallback] [--images <路径>…] [--no-stream] [--markdown] [--wait] [--read-only] [--progress] [--resume] [--json <字段>] [--timeout <时长>]",
			arity:   "any",
			args: []string{"`--on-missing fail|fallback`（只与 `--host` 同用）—— 作用对象：**`--host` 点名的那台机上没有该模型**（不是本机、不是别的机器）：`fail`（缺省 · 一个请求都不发，点名该机与装载它的机器）/ `fallback`（换到**确有驻留**的那台应答，并在回执写明「因何换机」）",
				"提示（`-` = 从 stdin 读 · 与 `--prompt-file` 三选一 · 零 shell 解释 · §5.5 ③）",
				"`--resume`：**接着上次那一轮跑**（只认撞过单轮墙钟、退过 `11` 的会话 —— 到点那一刻壳把「任务原文 ＋ 已跑轮数/工具调用数/已产出正文尾段」落 `<状态目录>/chat-resume/<会话id>.json`；本旗标把那份事实翻成「接着做，别重头」的前导再发一次）。**不给题**也行（题取自检查点原文）⇒ 到点回执那一行原样可照抄；**没有检查点 ⇒ rc=2 并点名**；不给本旗标 ⇒ 行为与本版之前逐字节相同（✗ 不自动注入）。正常结束（`done`）会清掉检查点，只有撞过墙钟的一轮才留。",
				"思考预算与超时档位：引擎 --reasoning-budget 默认 4096 token，需要更长推理链就显式指定 --reasoning-budget 值；超时档位：单轮硬限 240 秒、整任务 600 秒、思考型 1800 秒，--timeout 可覆盖单轮"},
			fields: chatSendFields,
			examples: []string{
				"zerg chat send --session <会话id> \"接着把上一件事做完\" --timeout 600   # 正常发一轮（长任务给墙钟上界）",
				"zerg chat send --session <会话id> --resume --timeout 60s   # 撞过单轮墙钟（rc=11）后照抄到点回执那一行：题取自检查点原文，前导注入「接着做，别重头」（回执给的墙钟是本次的两倍 · 本行形状已真跑）",
			},
			endpoint: "POST /api/chat/sessions/{id}/send",
			run:      cmdChatSend,
		},
		{
			path:    []string{"chat", "show"},
			kind:    "ChatShow",
			summary: "看聊天记录、读会话消息（`GET /{id}` · `--window <mid>` 走 `GET /{id}/window` 召回窗口 · §5.1 第 4 行）",
			usage:   "zerg chat show [<id>] [--session <id>] [--last] [--last-in-cwd] [--limit N] [--window <mid>] [--with-evidence] [--full] [--out <件>] [--json <字段>]",
			arity:   "any",
			args: []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 三选一）",
				"`--limit N`：保留**最后 N 条消息**（单位＝消息**条数**，✗ 不是字符/字节；缺省 20 · 保尾砍头；显式给了数就以它为准）",
				"`--with-evidence`：把每条工具结果开头的 `[EXEC …]` / `[SIG …]` 两行取证头**原样显示**（缺省档整行滤掉 · 只过滤读面，库里原文一字不动 · 门73 改名消歧：原 `--evidence` 与值旗标同名两义，本版布尔义独占此名）",
				"`--full`：**取消条数上限** —— 没显式给 `--limit` 时返回**全部**消息（`meta.total` 照报总条数、`meta.dropped`＝0），且人面每条正文**逐字全给**（缺省超 1200 字符即截断，`--json` 机器面**恒不裁**）；两旗标同给 ⇒ 条数听 `--limit`、正文不裁（各管一格，✗ 不打架）",
				"`meta.total` / `meta.dropped`：会话总条数 / 本页**被裁**条数（stdout JSON 直读 · `dropped=0` 才是全集）",
				"`--out <件>`：**正文逐字落盘**到 <件>（同样不截断：落盘在 1200 字符截断**之前**）；stdout 只回一行回执 `已写入 <件> · N 字节 · sha256 <前16>`（与 `gap ls` / `task ls` 同一口径）；落点须在允许根内（仓根 / 状态目录 / `ZERG_FS_WRITE_EXTRA_ROOTS`），否则 rc=2 点名。**分工**：要 stdout 全量（不落盘）用 `--full`，要落盘用 `--out` —— 两条别同时给；不给 ⇒ 与原来逐字节相同",
				"相关：`zerg chat ls`（列会话）· `zerg chat search <词>`（搜正文）· `zerg chat show <id> --full`（看全量：全部条数 + 正文逐字）",
				"三档对照（各管一格）：\n  | 旗标 | 管什么 | 不管什么 |\n  |---|---|---|\n  | `--limit N` | 条数：保留最后 N 条消息（缺省 20 · 保尾砍头） | 正文裁剪（单条超 1200 字符照旧截断） |\n  | `--full` | 正文不裁 ＋ 取消条数上限（没显式 `--limit` ⇒ 返回全部消息） | 同给 `--limit` 时的条数（同给 ⇒ 条数听 `--limit`） |\n  | `--with-evidence` | 取证头显隐（`[EXEC …]` / `[SIG …]` 两行原样显示） | 条数与正文裁剪（一概不管） |\n  三档各管一格，✗ 不打架；某档没生效先看是不是被另一档覆盖"},
			fields:   chatShowFields,
			endpoint: "GET /api/chat/sessions/{id}",
			run:      cmdChatShow,
		},
		{
			path:    []string{"chat", "export"},
			kind:    "ChatExport",
			summary: "把一份会话**只读导出**成人可读 md 或逐条 JSON（一条 `GET /{id}` · `--out` 落盘回执 = 路径 + 字节数 + sha256 前 16 · 缺 `--out` 写 stdout · 不改会话库）",
			usage:   "zerg chat export <会话id> [--out <件>] [--format md|json] [--json <字段>]",
			arity:   "any",
			args: []string{"会话 id（完整 id · **必给** —— 导出要指名一份会话；也可 `--session <id>`）",
				"`--out <件>`：落盘（缺省写 stdout）；给了就回**回执**（路径 + 字节数 + sha256 前 16）",
				"`--format md|json`：md（缺省 · 标题/时间/角色分段，人可读）· json（逐条 `{id,role,ts,content}`）",
				"只读：只发一条 GET，**不改**会话库；会话不存在 ⇒ 2 点名 · 库读不到 ⇒ 8 不给结论",
				"相关：`zerg chat show`（看窗口）· `zerg chat ls`（列会话）"},
			fields:   chatExportFields,
			endpoint: "GET /api/chat/sessions/{id}",
			run:      cmdChatExport,
		},
		{
			path:     []string{"chat", "verify"},
			kind:     "ChatVerify",
			summary:  "验工具回执的真伪（只读 · `GAP-20261030-03`）：逐条查 `[EXEC x-…]` 后面有没有内核签的 `[SIG …]` ⇒ ok / bad / unsigned 三态；未签名**不当** ok，密钥缺失退 8",
			usage:    "zerg chat verify [<id>] [--session <id>] [--last] [--last-in-cwd] [--limit N] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 三选一）"},
			fields:   chatVerifyFields,
			endpoint: "GET /api/chat/sessions/{id}",
			run:      cmdChatVerify,
		},
		{
			path:     []string{"chat", "abort"},
			kind:     "ChatAbort",
			summary:  "中断运行中的轮次（打断它、停下这轮：`POST /{id}/abort`；已流出内容由服务端落库附「已中断」· §7.4）",
			usage:    "zerg chat abort <id> [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id）"},
			fields:   chatAbortFields,
			endpoint: "POST /api/chat/sessions/{id}/abort",
			run:      cmdChatAbort,
		},
		{
			path:     []string{"chat", "steer"},
			kind:     "ChatSteer",
			summary:  "插话：生成中补一句、纠偏（`POST /{id}/steer` · 挂下一次工具结果；`turn_running=false` ⇒ 服务端不入库 · `O-4`）",
			usage:    "zerg chat steer <id> <文字> [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id）", "插话文字"},
			fields:   chatSteerFields,
			endpoint: "POST /api/chat/sessions/{id}/steer",
			run:      cmdChatSteer,
		},
		{
			path:     []string{"chat", "rm"},
			kind:     "ChatRm",
			summary:  "删会话、删掉聊天（写面 fail-closed：`--dry-run` 出计划件 · 缺 `--yes` ⇒ 2 · `DELETE /{id}` · §5.1 第 7 行）",
			usage:    "zerg chat rm <id> [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id）"},
			fields:   chatRmFields,
			danger:   &dangerSpec{dangerD2, "会话 id", "**硬删**一个会话与其消息（服务端 `DeleteSession` ⇒ `deleted:true`）—— **不可逆**：删掉的消息取不回来", "设计稿 §5.1 第 7 行 · §5.2（写面 fail-closed）· 同族先例 `gateway breakers`（D2）", false, dangerScopeRemote},
			opened:   true,
			endpoint: "DELETE /api/chat/sessions/{id}",
			run:      cmdChatRm,
		},
		// ---- `zerg chat` 机器正门 ＋ 会话别名（2026-10-17 本枚 · 命令树 264 → 268 · **+4** 条 path）----
		// ★ 为什么加这四条（用户原话「怎么更方便长期对话和多任务对话」）：
		//   ① **长期对话的真痛点 = 记不住 `chat_xxx` 那串 id** ⇒ 会话别名（`alias set|ls|rm`），
		//      ✗ 不是再加一层 `--session`；
		//   ② **多任务的真痛点 = 一个任务一条线、互不串** ⇒ 同一套别名天然解决（`ask --as <名>`）；
		//   ③ **机器调用的真痛点 = 一次进一次出、正文即结果** ⇒ `chat ask`（✗ 不靠流式 ✗ 不靠二次 `show`）。
		// ★ 随动面已同批刷（门⑪ 计数 / 门69 冻结常量 / cli-matrix / newcmd-paths / error-detail / 命令页四件）。
		{
			path:     []string{"chat", "ask"},
			kind:     "ChatAsk",
			summary:  "问一次模型、一问一答：一次进一次出（`--as <名>` 有别名就续上、没有就新建并登记；默认只把成稿正文打上 stdout · 不走流式 · 不用再 `show` · 适合脚本里问）",
			usage:    "zerg chat ask --as <名> [--prompt-file <路径> | <题> | -] [--machine <机>] [--stream] [--no-tools] [--read-only] [--require-repo-delivery] [--progress] [--json <字段>] [--timeout <时长>]",
			arity:    "any",
			args:     []string{"提示（与 `--prompt-file` 三选一 · `-` = 从 stdin 读）"},
			fields:   chatAskFields,
			endpoint: "POST /api/chat/sessions（无别名时新建）· POST /api/chat/sessions/{id}/send",
			run:      cmdChatAsk,
		},
		{
			path:    []string{"chat", "alias", "set"},
			kind:    "ChatAliasSet",
			summary: "给会话起名：登记会话别名（起名后用别名代替完整会话 id · 落 `<状态目录>/chat-aliases.json` · 写走独占文件锁）",
			usage:   "zerg chat alias set <名> --session <会话id> [--json <字段>]",
			arity:   "any",
			args:    []string{"别名（非空 · ≤64 字符 · ✗ 不含空白/控制字符）"},
			fields:  chatAliasSetFields,
			run:     cmdChatAliasSet,
		},
		{
			path:    []string{"chat", "alias", "ls"},
			kind:    "ChatAliasLs",
			summary: "列会话别名（默认表格式 · `--json` 挑字段 · 读走共享锁快照 · 按名字排序）",
			usage:   "zerg chat alias ls [--json <字段>]",
			arity:   "none",
			fields:  chatAliasLsFields,
			run:     cmdChatAliasLs,
		},
		{
			path:    []string{"chat", "alias", "rm"},
			kind:    "ChatAliasRm",
			summary: "删一条会话别名（名字不在表里 ⇒ **2** · 会话本身不动 · 写走独占文件锁）",
			usage:   "zerg chat alias rm <名> [--json <字段>]",
			arity:   "any",
			args:    []string{"别名"},
			fields:  chatAliasRmFields,
			run:     cmdChatAliasRm,
		},
		// ---- `zerg chat` 会话/消息管理面（**八条** · 2026-10-28 · `GAP-20261028-01…08`）----
		// ★ 为什么这八条现在才补：UI（`ui/src/api.rs` 的 16 个 `chat_*_async`）早就能打 `/api/chat/*` 的
		//   这批能力，而 CLI `chat` 族只有 11 条子命令 ⇒ **UI 有、CLI 没有 = 8 项**（缺口账 GAP-20261028-01…08
		//   逐条对应：model / regenerate / rename / pin / archive / search / compact-reset / edit）。
		//   本节把**已注册**的端点补成同形的 CLI 正门 —— ✗ 不新造端点、✗ 不直连 SQLite、✗ 不另开后端
		//   （端点清单见 `core/internal/api/chat_handlers.go:190-205` 的 `RegisterChatRoutes`）。
		// ★ 形状与上面 11 条**逐字同款**：`path/kind/summary/usage/arity/args/fields/endpoint/run` 九格齐、
		//   `--json <字段>` 走同一处 `selectJSON`/`selectJSONList` 出口、退码取既有表（`exitCodeOf`）。
		// ★ 写面（model/regenerate/rename/pin/archive/compact-reset/edit）都**回读确认**：服务端多数端点
		//   只回 `{"ok":true}`（`UpdateTitle`/`UpdateModel`/`SetPinned` 现读实据）⇒ 回执成功不等于生效，
		//   故落一次 `GET /sessions/{id}` 或比对响应里的回显，**不符即 8（不给结论）**，✗ 不假绿。
		{
			path:     []string{"chat", "model"},
			danger:   &dangerSpec{dangerD2, "会话 id", "切会话的模型（`POST /api/chat/sessions/{id}/model` · 写后回读校验）—— 可逆：再切回原模型即原状", "family_chat.go:2367-2372（缺 `--yes` ⇒ 2）· 同族先例 chat delete（D2）· T68 普查", false, dangerScopeRemote},
			kind:     "ChatModel",
			opened:   true,
			summary:  "看/切会话的模型（只读报 model·machine·updated_at·可路由；写入先按路由表 models:+aliases: 校验 —— 假名 ⇒ **1**＋suggestion（零请求拒写）· 缺 `--yes` ⇒ **2** · 会话不存在 ⇒ **8** · 写后回读）",
			usage:    "zerg chat model [<id>] [--session <id>] [--model <模型名>] [--json <字段>] [--yes]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatModelFields,
			endpoint: "POST /api/chat/sessions/{id}/model（读回 GET /api/chat/sessions/{id} · 可路由读 gateway/fleet.yaml + GET /api/fleet/status）",
			run:      cmdChatModel,
		},
		{
			// ★ 2026-11-23（Mr2109 定）：**全系统只有一个对话默认模型**，落状态目录 json，运行时可改。
			//   同时删掉 agent 侧「机器级默认模型」（default_pin / 注册表 default: true）——
			//   "本机默认一个、edge-node 默认另一个"这种概念不再存在。
			path:     []string{"chat", "default"},
			danger:   &dangerSpec{dangerD2, "模型名", "设对话默认模型（写 `<状态目录>/chat-default-model.json` · 写完立刻生效、不用重启主控 · 可逆：--clear 或再设一次）", "family_chat_default.go（缺 --yes ⇒ 2）· 同族先例 chat model（D2）", false, dangerScopeOutRepo},
			kind:     "ChatDefault",
			opened:   true,
			summary:  "看/设对话默认模型（无参=读并报来源 file/env/unset · 给模型名=写（需 --yes）· --clear 清除 · 写后回读确认 · 改完下一条对话即生效，✗ 不用重启主控）",
			usage:    "zerg chat default [<模型名>] [--clear] [--json <字段>] [--yes]",
			arity:    "any",
			args:     []string{"模型名（省略 = 只看；与 --clear 二选一）"},
			fields:   chatDefaultFields,
			endpoint: "本机文件 <状态目录>/chat-default-model.json（不经服务端 · 原子写 tmp→rename + 回读）",
			run:      cmdChatDefault,
		},
		{
			path:     []string{"chat", "regenerate"},
			kind:     "ChatRegenerate",
			summary:  "回卷到末条用户消息（`POST /{id}/regenerate` 软删其后消息 —— 端点**不重跑**，重跑接着 `chat send`）",
			usage:    "zerg chat regenerate [<id>] [--session <id>] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatRegenerateFields,
			endpoint: "POST /api/chat/sessions/{id}/regenerate",
			run:      cmdChatRegenerate,
		},
		{
			path:     []string{"chat", "rename"},
			kind:     "ChatRename",
			summary:  "改会话标题（`POST /{id}/title` · `--title` 必给 · 写后回读确认标题逐字落地）",
			usage:    "zerg chat rename [<id>] [--session <id>] --title <新标题> [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatRenameFields,
			endpoint: "POST /api/chat/sessions/{id}/title（读回 GET /api/chat/sessions/{id}）",
			run:      cmdChatRename,
		},
		{
			path:     []string{"chat", "pin"},
			kind:     "ChatPin",
			summary:  "固定/取固会话（`POST /{id}/pinned` · `--off` 取固 · 写后回读确认 pinned 真值）",
			usage:    "zerg chat pin [<id>] [--session <id>] [--off] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatPinFields,
			endpoint: "POST /api/chat/sessions/{id}/pinned（读回 GET /api/chat/sessions/{id}）",
			run:      cmdChatPin,
		},
		{
			path:     []string{"chat", "archive"},
			kind:     "ChatArchive",
			summary:  "归档/取消归档会话（`POST /{id}/archive` · `--off` 取消 · 归档后 `chat ls` 默认隐藏 · 写后回读确认）",
			usage:    "zerg chat archive [<id>] [--session <id>] [--off] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatArchiveFields,
			endpoint: "POST /api/chat/sessions/{id}/archive（读回 GET /api/chat/sessions/{id}）",
			run:      cmdChatArchive,
		},
		{
			path:     []string{"chat", "search"},
			kind:     "ChatSearch",
			summary:  "全文搜会话消息（`GET /api/chat/search?q=` · FTS5 · 服务端固定 50 条上限 ⇒ `--limit` 是**本地**截尾）",
			usage:    "zerg chat search <关键字> [--limit N] [--json <字段>]",
			arity:    "any",
			args:     []string{"关键字（FTS5 查询串 · 少于 3 字的 CJK 走服务端 LIKE 降级）"},
			fields:   chatSearchFields,
			endpoint: "GET /api/chat/search",
			run:      cmdChatSearch,
		},
		{
			path:     []string{"chat", "recall"},
			kind:     "ChatRecall",
			summary:  "在指定会话内按关键词召回原文（`GET /api/chat/search` + session 过滤 · 压缩丢掉的原文靠它搜回）",
			usage:    "zerg chat recall <会话id> --grep <词> [--limit N] [--json <字段>]",
			arity:    "any", // 基数真源在 posarity.go（posArityDecl: "chat recall" = 1）
			args:     []string{"词（唯一关键词）"},
			fields:   chatRecallFields,
			endpoint: "GET /api/chat/search",
			run:      cmdChatRecall,
		},
		{
			path:     []string{"chat", "compact-log"},
			kind:     "ChatCompactLog",
			summary:  "列会话的压缩边界快照（`GET /{id}/compact-log` · 只读审计面：压前指纹/丢弃 id 集/尾巴起点/摘要行/tokens · 无快照 ⇒ 空表 rc=0 · 会话不存在 ⇒ **8**）· 第二模 `inventory` = 摘要脱敏存量只读盘点（只出计数、不出原文）",
			usage:    "zerg chat compact-log [<id>|inventory] [--session <id>] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatCompactLogFields,
			endpoint: "GET /api/chat/sessions/{id}/compact-log",
			run:      cmdChatCompactLog,
		},
		{
			path:     []string{"chat", "compact-reset"},
			kind:     "ChatCompactReset",
			summary:  "重置会话的压缩冷却/硬熔断（`POST /{id}/compact-reset` · 手动恢复入口 · 回执带冷却/熔断现状）",
			usage:    "zerg chat compact-reset [<id>] [--session <id>] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatCompactResetFields,
			endpoint: "POST /api/chat/sessions/{id}/compact-reset",
			run:      cmdChatCompactReset,
		},
		{
			path:     []string{"chat", "compact"},
			danger:   &dangerSpec{dangerD2, "会话 id", "真压一个会话（只动**发送面视图** `pruned_content`；库内原文逐字节不动）—— 可逆：`chat compact-reset` 还原", "family_chat.go:2715（apply = `--yes && !--dry-run`）· 同族先例 chat delete（D2）· T68 普查", false, dangerScopeRemote},
			kind:     "ChatCompact",
			opened:   true,
			summary:  "手动压一个会话（先算后写：`--dry-run` 报原 N 条/预计压到 M 条/释放 ≈ T tokens · `--yes` 才真压 · 只动**发送面视图** `pruned_content`，库内原文逐字节不动 · 会话不存在 ⇒ **8** · 缺 `--yes` ⇒ **2**）",
			usage:    "zerg chat compact [<id>] [--session <id>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话 id（完整 id · 可省 —— 与 `--session`/`--last` 二选一）"},
			fields:   chatCompactFields,
			endpoint: "真压 POST /api/chat/sessions/{id}/compact（复用既有单一入口 chat.MaybeCompact）· 干跑 GET /{id}/messages + chat.PlanCompact（只读，零副作用）",
			run:      cmdChatCompact,
		},
		{
			path:     []string{"chat", "edit"},
			kind:     "ChatEdit",
			summary:  "改一条消息的正文（`PATCH /api/chat/messages/{mid}` · 服务端同步 FTS · 本版**不**截断其后消息）",
			usage:    "zerg chat edit <mid> --text <新内容> [--json <字段>]",
			arity:    "any",
			args:     []string{"消息 id（**数字** id，见 `chat show` 的 message_id 列）"},
			fields:   chatEditFields,
			endpoint: "PATCH /api/chat/messages/{mid}",
			run:      cmdChatEdit,
		},
		{
			path:     []string{"chat", "turns"},
			kind:     "ChatTurns",
			summary:  "对话轮次只读快照（`GET /api/internal/chat/turns` · 逐条列出会话 / 已跑时长 / 最后心跳 / 状态；状态 running/stalled/dead 取自我端租约心跳，**只读快照，不取消任何轮次**）",
			usage:    "zerg chat turns [--json <字段>]",
			arity:    "none",
			args:     nil,
			fields:   chatTurnsFields,
			endpoint: "GET /api/internal/chat/turns",
			run:      cmdChatTurns,
		},
		{
			path:     []string{"chat", "handoffs"},
			kind:     "ChatHandoffs",
			summary:  "接续文档查询面（只读）：撞墙钟时机械抽取的那份 md（① 已完成 / ② 触及件 / ③ 下一步 / ④ 未验证）落在 <状态>/chat-handoff/<会话>/<时刻>.md；不带会话 ⇒ 列全部",
			usage:    "zerg chat handoffs [<会话>] [--json <字段>]",
			arity:    "any",
			args:     []string{"会话（可省：省则列全部）"},
			fields:   chatHandoffFields,
			endpoint: "",
			run:      cmdChatHandoffs,
		},
		{
			path:     []string{"chat", "resumes"},
			kind:     "ChatResumes",
			summary:  "续跑登记查询面（只读）：每条自动续跑一份 <状态>/chat-resumes/<pid>.json（pid / 会话 / 起于 / 超时 / 父 pid / 结局 natural|timeout|error|vanished），结局由续跑自己退出时写回同一条",
			usage:    "zerg chat resumes [--json <字段>]",
			arity:    "none",
			args:     nil,
			fields:   chatResumesFields,
			endpoint: "",
			run:      cmdChatResumes,
		},
		{
			path:    []string{"chat", "events"},
			kind:    "ChatEvents",
			summary: "事件面只读查询（缺口 GAP-20261125-01）：读 <状态>/chat_obs.jsonl，按会话/类型收窄，把每条摊成「时刻 · 类型 · 会话 · 摘要」——压缩判定原因（below_threshold / forced_answer / compression_exhausted）、turn 的 rc 与耗时都能直接看，不必手翻 2500 行 JSON",
			usage:   "zerg chat events [<会话>] [--kind <类型>] [--limit <N>] [--json <字段>]",
			arity:   "any",
			args:    []string{"会话（可省；给了就按子串匹配）"},
			fields:  chatEventsFields,
			run:     cmdChatEvents,
		},
	}
}
