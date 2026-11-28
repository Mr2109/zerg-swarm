package main

// 命令表 · memory 族（虫族记忆体系 `core/internal/memory` 的正门 · 与 `family_memory.go` 配对）
//
// 为什么补这一族：记忆包**早就在跑**（条目式存储 · 2200/1375 预算 · 批量原子 `Apply` ·
// 威胁扫描 ＋ 出处分级），而命令面**零对应** ⇒ 人看不见记了什么、也改不了一条。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
// 写面只动 `<记忆根>/<scope>/`（`ZERG_MEMORY_DIR` → 默认 `~/.zerg/memory`）＋ 审计一行；
// `--json` 字段表写 `[]string{…}` 字面量（契约脚本直读这一行）。
func cmdtable_memory() []*command {
	return []*command{
		// ---- 读面（ls / show · 零写）----
		{
			path:    []string{"memory", "ls"},
			kind:    "MemoryLs",
			summary: "列记忆条目（**只读**：序号 · 目标 · 字数 · 原文；序号就是 `rm <序号>` / `show <序号>` 认的那个数）",
			usage:   "zerg memory ls [--scope global|agents/<id>] [--target memory|user] [--grep <词>] [--limit <N>] [--usage] [--json <字段>]",
			examples: []string{
				"zerg memory ls   # 缺省 global + memory（= MEMORY.md）",
				"zerg memory ls --target user --grep 偏好   # 看用户画像里含「偏好」的条",
				"zerg memory ls --usage   # 先打一行「用量 x/y 字符 · n 条」再列条目",
			},
			arity:  "none",
			args:   []string{"（无位置参数 —— 作用域走 `--scope` · 缺省 `global`）"},
			fields: []string{"index", "scope", "target", "chars", "text", "source"},
			run:    cmdMemoryLs,
		},
		{
			path:    []string{"memory", "show"},
			kind:    "MemoryShow",
			summary: "看一条记忆的正文（**只读**：正文逐字进 stdout · 说明行走 stderr ⇒ 可 `| pbcopy`）",
			usage:   "zerg memory show <序号> [--scope global|agents/<id>] [--target memory|user] [--json <字段>]",
			examples: []string{
				"zerg memory show 3   # 序号取自 `zerg memory ls` 的 index 列（从 1 起）",
			},
			arity:  "any",
			args:   []string{"序号（`zerg memory ls` 的 `index` 列 · 从 1 起 · 不在册 ⇒ 2）"},
			fields: []string{"index", "scope", "target", "chars", "text", "dir", "source"},
			run:    cmdMemoryShow,
		},
		// ---- 写面（add / rm · D2 三态：`--dry-run` 零副作用 · 缺 `--yes` ⇒ 2 · 审计先落盘）----
		{
			path:    []string{"memory", "add"},
			kind:    "MemoryAdd",
			summary: "记一条（**D2 写面**：默认干跑 · 缺 `--yes` ⇒ 2 · 已在册 ⇒ unchanged 不重写 · 超 2200/1375 ⇒ 10 并指出「要同批腾位」· 写面进审计）",
			usage:   "zerg memory add --text <一句事实> [--scope global|agents/<id>] [--target memory|user] [--source user|model|tool|web] [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			examples: []string{
				"zerg memory add --text \"本机 Go 工具链在 /opt/homebrew/bin/go\" --dry-run   # 先看计划件（零写）",
				"zerg memory add --text \"本机 Go 工具链在 /opt/homebrew/bin/go\" --yes",
			},
			arity:  "none",
			args:   []string{"（无位置参数 —— 条目正文走 `--text` · 一条 add 只落一条，含条目分隔符 ⇒ 2）"},
			fields: []string{"result", "index", "scope", "target", "chars", "usage", "entry_count", "text"},
			// D2 的理由与 rm 同源：它**真写** `<记忆根>/<scope>/MEMORY.md|USER.md`（仓外），
			// 且是本仓 `writeGuardYes` 的唯一语义（`--yes` ⇔ 危险档，见 `agent reload` / `gate refresh` 同形）——
			// 树里不标 D2 会让 `zerg help` 与运行时判词「是 D2 档」两处打架。
			danger: &dangerSpec{dangerD2, "（记忆条目）",
				"向 `<记忆根>/<scope>/MEMORY.md|USER.md` 追加一整条（memory 包原子写 · 预算 2200/1375 · 超了整批不落 ⇒ 要同批腾位）",
				"设计稿 Zerg-内部文档/01-设计/设计-虫族记忆体系.md §3.2（逐条防呆表 · 超预算整批拒）· 同族先例 skill new（D2）",
				false, dangerScopeOutRepo},
			opened: true,
			run:    cmdMemoryAdd,
		},
		{
			path:    []string{"memory", "rm"},
			kind:    "MemoryRm",
			summary: "删一条（**D2 写面**：唯一命中才删 · `--text` 命中多条 ⇒ 2 并列候选 · 默认干跑 · 缺 `--yes` ⇒ 2 · 写面进审计）",
			usage:   "zerg memory rm <序号|--text <片段>> [--scope global|agents/<id>] [--target memory|user] [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			examples: []string{
				"zerg memory rm --text \"旧端口 8080\" --dry-run   # 先看命中哪一条（零写）",
				"zerg memory rm 7 --yes",
			},
			arity:  "any",
			args:   []string{"序号（`zerg memory ls` 的 `index` 列）或 `--text <片段>`（**二选一** · 必须恰好给一个）"},
			fields: []string{"result", "index", "scope", "target", "chars", "usage", "entry_count", "text"},
			danger: &dangerSpec{dangerD2, "（记忆条目）",
				"从 `<记忆根>/<scope>/MEMORY.md|USER.md` 删掉一整条（memory 包原子写 · **无自动备份** ⇒ 审计先落盘、删后回读核对条数）",
				"设计稿 Zerg-内部文档/01-设计/设计-虫族记忆体系.md §3.2（逐条防呆表 · 匹配歧义即拒）· 同族先例 skill rm（D2）",
				false, dangerScopeOutRepo}, // 落点 = `~/.zerg/memory`（仓外）；`ZERG_MEMORY_DIR` 可改，但仍在仓外
			opened: true,
			run:    cmdMemoryRm,
		},
	}
}
