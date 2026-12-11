package main

// 命令表 · failures 族（2026-12-07 · 失败事实的**读取面**）
//
// 为什么新建族而不塞进别的族：失败事实是三面共用的一张表（设计稿 §0.5），
// 它的读取方不止排障 —— 面板、TUI、判据 16 都读它 ⇒ 给它自己的族名 `failures`。
// 纪律同其它 cmdtable_*.go：本文件只放**命令表条目**，实现逻辑在 family_failures.go。
func cmdtable_failures() []*command {
	return []*command{
		{
			path:    []string{"failures", "ls"},
			kind:    "FailuresList",
			summary: "列失败事实（只读）· 真源 `<状态目录>/zerg-failures.jsonl` · 可按 kind/subject 收窄、`--since` 只看新账、`--limit` 一页硬顶（缺省 50）· 坏行跳过并计数（✗ 因一行坏掉整份账）",
			usage:   "zerg failures ls [--kind <k>…] [--subject <子串>] [--since <RFC3339|持续时间如 24h>] [--limit <N>] [--count-only] [--json <字段>…]",
			examples: []string{
				"zerg failures ls   # 最近 50 条（新→旧）· 首行给「账内 N 条 · 显示 M 条 · 坏行 B」",
				"zerg failures ls --kind undelivered --since 24h   # 只看近一天未交付",
			},
			fields:        []string{"at", "dedupe_key", "kind", "subject", "basis", "action", "evidence"},
			endpoint:      "",
			groupReadOnly: true,
			run:           cmdFailuresLs,
		},
	}
}
