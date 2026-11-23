package main

// 命令表 · fs 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_fs() []*command {
	return []*command{
		// patch 族（GAP-20261103-01：给对话补上「造补丁」这一步）。
		// 并入 fs 族表而不新开族 —— 族件按「函数名 == 文件名」解析，新开族要新建 cmdtable_patch.go。
		{
			path:    []string{"patch", "build"},
			danger:  &dangerSpec{dangerD2, "（补丁落点）", "造补丁件写到落点（缺省 `~/.zerg/state/patches/<时刻>-<件名>.json` · `--out` 可改）—— 只写补丁件、不动目标件；可逆：删掉补丁件即原状", "family_fs.go:522-533（缺 `--yes` ⇒ 2 · `--dry-run` 零写）· GAP-20261103-01 · T68 普查", false, dangerScopeOutRepo},
			kind:    "Patch",
			opened:  true,
			summary: "造一份补丁文件：给「原文片段＋替换片段」，供 `fs write --replace` 直接用（原文片段在目标件里必须恰好出现 1 次，否则不生成）",
			usage:   "zerg patch build --file <仓内相对路径> [--anchor-file <锚点件>] [--anchor-text <锚点文本>] [--new-file <新片段件>] [--new-text <新片段文本>] [--out <输出件>] [--dry-run] [--yes]",
			arity:   "none",
			args:    []string{},
			run:     cmdPatchBuild,
		},

		// ---- T3b（2026-11-24）：`fs pull` 跨机拉取单件（设计稿 v0.4 §4）--------------
		{
			path:    []string{"fs", "pull"},
			danger:  &dangerSpec{dangerD2, "（本机落点）", "从另一台机器分块拉取单件并原子落到本机白名单内 —— 会覆盖同名落点；可重拉覆盖", "family_fs_pull.go · v0.4 §4", false, dangerScopeRemote},
			kind:    "FsPull",
			opened:  true,
			summary: "跨机拉取单件：分块 32 MiB · 本机落点白名单 · 逐块 sha 核对（不符退 4）· `.part` 后原子 rename · D2 档",
			usage:   "zerg fs pull <机器>:<远端路径> <本机落点> [--port N] [--token-file <件>] [--dry-run | --yes]",
			arity:   "any",
			args:    []string{"<机器>:<远端路径>", "本机落点"},
			run:     cmdFSPull,
		},
		// ---- T7（2026-11-24）：`fs xfer gc` 清 `.part` 孤儿（设计稿 v0.4 §10.2）------
		{
			path:    []string{"fs", "xfer", "gc"},
			danger:  &dangerSpec{dangerD2, "（状态目录）", "清掉无锁持有且超 TTL 的 `.part`/`.part.manifest`/`.part.lock`；可逆：被清的只是未完成的传输残留", "family_fs_gc.go · v0.4 §10.2", false, dangerScopeOutRepo},
			kind:    "FsXferGc",
			opened:  true,
			summary: "清跨机传输残留：`.part` + manifest + lock（孤儿判据 = 无锁持有 且 mtime 超 TTL；默认 30m）",
			usage:   "zerg fs xfer gc [<目录>] [--ttl 30m] [--dry-run | --yes]",
			arity:   "any",
			args:    []string{"目录（缺省状态目录）"},
			run:     cmdFSXferGc,
		},
		// ---- T3a（2026-11-24）：`fs push` 跨机推送单件（设计稿 v0.4 §4）--------------
		{
			path:    []string{"fs", "push"},
			danger:  &dangerSpec{dangerD2, "（远端落点）", "把本机件分块推到另一台机器并落盘 —— 会写对端白名单内的件；可重推覆盖", "family_fs_push.go · 设计稿 v0.4 §4", true, dangerScopeRemote},
			kind:    "FsPush",
			opened:  true,
			summary: "跨机推送单件：分块 32 MiB · 本机源双向白名单 · 逐块 sha 核对（不符退 4）· D2 档",
			usage:   "zerg fs push <本机件> <机器>:<远端路径> [--port N] [--token-file <件>] [--dry-run | --yes]",
			arity:   "any",
			args:    []string{"本机源件", "<机器>:<远端路径>"},
			run:     cmdFSPush,
		},
		// ---- F37（2026-10-15）：`fs` 族（乙档 · 用户已拍 · 族名照账面 want 逐字）----------------
		// ★ 本笔**只接 `fs unprotected` 一条**（`hidden-faces` 半归 F44 ⇒ ✗ 不碰 `family_fs.go`）。
		// 族名与子动作名照账面三条 want 原文（`GAP-20260927-223`/`-224`/`-225` 的 ③ 长线逐字写
		// `zerg fs unprotected` / `zerg fs hidden-faces`）⇒ 零口径改名。
		// ★ 分工（用户 2026-10-15 拍定）：`zerg repo status` 管「本仓面现状」（七栏不动）·
		//   `zerg fs` 管「**盘 ⟷ 版本面的差**」（含被忽略面 ＋ 体量排行）。
		// ★ 判据一字不落本表项：判据核心 = `family_fs.go:fsUnprotectedCore`（F38 已落 · 本笔只接线 ·
		//   ✗ 不改判据语义 · ✗ 不落第二套判脏口径 —— 真源仍全在 git 自己那一面：
		//   `git ls-files --others`（未跟踪 ∩ 盘上在）＋ `git check-ignore`（未被忽略））。
		// ★ 体量口径 = 降序前 50（`fsUnprotectedDefaultTop`）· 覆盖树 = 全仓（显式排除首段
		//   `bin`/`dist`/`.git`）。退码原样转出核心三态：0 无件 / 1 有件（逐件点名）/ 2 不给结论。
		// ★ ✗ 不新增旗标（usage 只列既有的 `--json` ⇒ 门73 旗标名表零改动 · usageDeclaresFlag 无新增落点）。
		{
			path:    []string{"fs", "unprotected"},
			kind:    "FsUnprotected",
			summary: "列没人管（未纳入版本管理）的文件：盘上有、版本库里没有、也没被忽略 · 只读 · 按体积从大到小取前 50（扫全仓，跳过 `bin`/`dist`/`.git`）· 退码 0 = 没有这类件 / 1 = 有（逐件点名）/ 2 = 拿不到结论",
			usage:   "zerg fs unprotected [--json <字段>]",
			arity:   "none",
			args:    []string{"（不收位置参数 —— 仓根取现读工作树：「盘 ⟷ 版本面的差」是**本仓**的读数 · ✗ 不开 `--root`）"},
			fields:  []string{"path", "bytes", "kind"},
			run:     cmdFSUnprotected,
		},
		{
			path:    []string{"fs", "inspect"},
			kind:    "FsInspect",
			summary: "查看盘上事实（只读）：卷类型与容量 / 目录或文件的体积 / 单件权限与 sha256 —— 给「测量类」任务用，不开放任意 shell",
			usage:   "zerg fs inspect <volume|size|file> <路径>",
			arity:   "any",
			args:    []string{"子命令（闭集 volume/size/file）", "路径（相对当前目录或绝对）"},
			run:     cmdFSInspect,
		},
		// ---- GAP-20261017-10（P0 · 2026-10-17）：`fs` 族三条**正门** `read`/`write`/`run` -----------
		// 动因（缺口正文逐字）：对话面要撤 `bash`/`read`/`write`/`edit`，而虫族 CLI **没有对应正门** ——
		// `zerg run|exec|shell|sh` 四条全是未知命令（rc=2），`fs` 族只有 `unprotected` 一个动作
		// （`fs read` / `fs write` 报「是族名/中间节点」）⇒ 先造三条正门，才撤得动对话面。
		// ★ 判据/实现**全部**落在 `core/cmd/zerg/family_fs_tools.go`（✗ 一个字都不落 `family_fs.go` ——
		//   那件是 `fs unprotected` 的判据核心，本笔不改它的语义）。本处只做命令树登记（八格 + 危险档）。
		// ★ 三档：`fs read` **危险档 0**（只读）· `fs write` **D2**（照 `script inventory sync` 那一套）·
		//   `fs run` **D3**（最高 · 首词硬白名单 fail-closed · argv 直投不经 shell）。
		{
			path:    []string{"fs", "read"},
			kind:    "FsRead",
			summary: "读文件：看看这个文件的内容（只读 · 人面出带行号文本）· 允许根与写面**同一套**（仓根 ＋ 状态目录 ＋ 追加根 ＋ 兄弟仓）· 系统目录与 `..` 穿越仍拒 · `--json` 五格固定（path/content/total_lines/offset/limit）· 不写盘 · 件不存在 ⇒ 2（不冒充空件）",
			usage:   "zerg fs read <件> [--offset N] [--limit N] [--allow-sibling-repo <名>] [--json <字段>]",
			arity:   "any",
			args:    []string{"件（仓根相对路径 · 也收**允许根内**的绝对路径：状态目录 / 追加根 / 兄弟仓；仓外 ⇒ 2；给 `--allow-sibling-repo <名>` 时改按**兄弟仓根**解析 · 闭集只认登记过的兄弟仓名）", "仓外允许根（与 `fs write` 同一套 · 同一个 `fsAllowedRoots`）：状态目录 `~/.zerg/state` ＋ `ZERG_FS_WRITE_EXTRA_ROOTS`（兼容旧名 `ZERG_FS_EXTRA_ROOTS`）· 系统目录 `/etc` `/usr` `/System` … 与 `..` 穿越**仍拒**（拒读判词与拒写同口径）", "窗口：`--offset N` 起始行（1 起 · 缺省 1）· `--limit N` 取几行（缺省 0 = 到件尾）"},
			fields:  fsReadFields,
			run:     cmdFSRead,
		},
		{
			path:    []string{"fs", "write"},
			kind:    "FsWrite",
			summary: "写文件：存文件或追加一件（D2 写面 · `--dry-run` 零副作用 · 缺 `--yes` ⇒ 2 · 先落审计 `edit_audit.jsonl`）· 允许根与读面**同一套**（仓根 ＋ 状态目录 ＋ 追加根 ＋ 兄弟仓）· 父目录不存在 ⇒ **自动建** · 禁符号链接 · `--replace <补丁件>` 定点替换（每格 `old` 恰好命中 1 次才改 · 多处命中用 `--at <件:行>` 在**文件内**定点到唯一一行、不是时间）· `--allow-sibling-repo <名>` 显式开闸写登记过的兄弟仓（缺省 fail-closed）· 子代理正门 `--by subagent:<id>`（须派单方注入 `ZERG_SUBAGENT_SESSION` · 审计行带 `actor`/`session`）",
			usage:   "zerg fs write <件> [--content <文本> | --content-file <仓外件> | --content-stdin | --replace <补丁件>] [--at <件:行>] [--create] [--append] [--by <谁>|subagent:<子代理 id>] [--plan <计划 id>] [--allow-sibling-repo <名>] [--json <字段>] [--dry-run | --yes]",
			arity:   "any",
			args:    []string{"件（仓根相对路径 · 也收**允许根内**的绝对路径：状态目录 / 追加根 / 兄弟仓；给 `--allow-sibling-repo <名>` 时改按**兄弟仓根**解析 · 闭集只认登记过的兄弟仓名）", "仓外允许根：状态目录 `~/.zerg/state` ＋ `ZERG_FS_WRITE_EXTRA_ROOTS`（兼容旧名 `ZERG_FS_EXTRA_ROOTS`）· 系统目录 `/etc` `/usr` `/System` … 与 `..` 穿越**仍拒** · 拒执判词点名落点与全部允许根", "自动建目录：目标父链不存在 ⇒ `os.MkdirAll`（仅目标父链 · 0o755）· 建之前父链真实形态必须已在允许根内 —— ✗ 不因建目录放宽任何一条根判据", "内容来源：`--content <文本>` / `--content-stdin` / `--replace <补丁件>`（**三选一**；补丁件 = `[{\"old\":…,\"new\":…}]` · 每格 `old` 恰好命中 1 次 · 与 `dev edit --replace` 同形 · 走它**不必先读全文**）", "`--at <件:行>`：**文件内定点，不是时间**（件 ＋ 行号 · 只与 `--replace` 同用）—— `old` 多处命中时把那格只改这一行（两处逐字相同时加长上下文也无解）：可重复、按补丁格顺序一一对应；行号越界 / 该行内容与 `old` 不符 ⇒ 2 并逐格点名", "子代理正门（`GAP-20261105-02`）：`--by subagent:<子代理 id>` ＋ 环境变量 `ZERG_SUBAGENT_SESSION`（派单方注入）⇒ 放行**同一条**写路径，并把 `actor`（id 段）/`session`（该 env）落进 `fs_file_written` 审计行；缺 session ⇒ 2 且**点名**该变量；允许根 / 系统目录 / `..` 穿越**一条不放宽**"},
			fields:  fsWriteFields,
			examples: []string{
				"zerg fs write notes/demo.md --content 'hi' --dry-run",
				"zerg fs write notes/demo.md --replace '[{\"old\":\"hi\",\"new\":\"hello\"}]' --dry-run",
			},
			danger: &dangerSpec{dangerD2, "件路径（仓根相对 / 允许根内绝对：状态目录 / 追加根 / 兄弟仓）", "写/追加**一件**（落点须在允许根内：本仓工作树 / 状态目录 / 追加根 / 兄弟仓 · 同目录临时件 + rename 原子写 · 写后读回对拍 · 不等即按前态写回 · 父链不存在 ⇒ 真写档自动建 0o755）；审计先落 `<状态目录>/edit_audit.jsonl`（事件 `fs_file_written`）—— 可逆：按该审计行的 `fs_before_sha256` 恢复（件原本不在 ⇒ 删件）· 审计行可带 `--plan <计划 id>` 记计划件归因（缺省取 $ZERG_PLAN_ID）", "缺口 `GAP-20261017-10`（P0）· 同族 D2 写面先例 `script inventory sync`（--dry-run 零副作用 · 缺 --yes fail-closed · 写面进审计）· `GAP-20261024-03`（允许根含状态目录 · 自动建父目录不放宽写闸）", false, dangerScopeRepo},
			opened: true,
			run:    cmdFSWrite,
		},
		// ---- 2026-11-05：写面 **session 回执** 的只读对账口 -------------------------------------
		// 两条写面（`fs write` / `dev edit`）都往 `edit_audit.jsonl` 落既有格式的一行；本命令只读，
		// 按 session 把两种事件归一化后逐件现算盘上 sha256 对账（**不新造审计格式** · **不写任何东西**）。
		// 三态退码：无记录 0（空表）· 全对得上 0 · 有对不上 1（逐件点名）。
		{
			path:    []string{"fs", "receipt"},
			kind:    "FsReceipt",
			summary: "核对写操作回执（只读）：按会话列出 `fs write` 与 `dev edit` 的每一笔写，逐件重算盘上 sha256 与审计里记的写入值比对 · 退码 0 = 无记录或全对得上 / 1 = 有对不上的（逐件点名）/ 8 = 审计读不了",
			usage:   "zerg fs receipt --session <id>",
			arity:   "none",
			args:    []string{"（不收位置参数 —— 只按 `--session` 筛；session 来自 `ZERG_CHAT_SESSION` / 子代理正门 `ZERG_SUBAGENT_SESSION`）", "同一件被写过多次时，只有**最后一次写**对盘上现算（更早的标 `verdict=superseded`）—— 否则同件写两次必然误报"},
			run:     cmdFSReceipt,
		},
		{
			path:    []string{"fs", "run"},
			kind:    "FsRun",
			layer:   "host",
			summary: "跑命令：执行一条命令（D3：首词硬白名单 `zerg|go|git|make|npm|cargo` · 其余 rc=2 拒执 · argv 直投、不经 shell · `--cwd` 必须在仓内 · 超时缺省 120s · 输出超 64KB 截断并标注）",
			usage:   "zerg fs run <命令…> [--cwd <目录>] [--timeout <秒>] [--json <字段>] [--dry-run | --yes]",
			arity:   "any",
			args:    []string{"命令与实参（首词只许 zerg/go/git/make/npm/cargo/du；子命令另有闭集：go `build|test|vet|fmt` · git `status|log|diff|show|cat-file|ls-files`（worktree 只放 list · branch 只放 --list/-l/-a/-r/-v）· du 只放只读旗标）", "子命令自己的旗标写在 `--` 之后（例：`zerg fs run git log -- --oneline -3 --yes`）—— CLI 解析器把 `-` 开头的词当本命令旗标，`--` 之后一律原样转给子命令"},
			fields:  fsRunFields,
			danger:  &dangerSpec{dangerD3, "整条 argv（命令串）", "以本仓为工作目录**真起子进程**（argv 直投 · 不起 shell · 输出合流回显）；子命令闭集当场拒掉 `go run` / `git push` / `git reset --hard` 一类 —— 本命令**自己不写仓件、不落审计**（写不写由被跑的那条命令自己的危险档负责）", "缺口 `GAP-20261017-10`（P0）· 危险档最高档（D3）· fail-closed 硬白名单", false, dangerScopeUnknown},
			opened:  true,
			run:     cmdFSRun,
		},
	}
}
