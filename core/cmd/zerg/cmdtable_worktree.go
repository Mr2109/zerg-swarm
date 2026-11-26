package main

// 命令表 · worktree 族（工作树隔离第 ⑤ 步 · 只读面）
//
// 纪律同其他族：本文件只放**命令表条目**，实现逻辑在 family_worktree.go。
// 两条都是只读（Tier ro）：✗ 不写、不删、不合并 — 只把「谁有树 / 改了哪些件」摊开给人看。
//   唯独 `worktree merge` 例外：它真跑 git merge --no-ff 合流主干 ⇒ D3（GAP-20261126-10 已收）。
func cmdtable_worktree() []*command {
	return []*command{
		{
			path:    []string{"worktree", "ls"},
			kind:    "WorktreeLs",
			summary: "**工作树只读面**：列出有工作树的会话 —— 会话 / 分支 / 领先主干几笔 / 脏件数 / 增删行；数据源是本地 `zerg-wt/`（与 createWorktree 同布局），不依赖主控",
			usage:   "zerg worktree ls [--root <仓根>] [--json <字段>]",
			arity:   "none",
			args:    []string{"（不收位置参数）"},
			fields:  worktreeLsFields,
			run:     cmdWorktreeLs,
		},
		{
			path:    []string{"worktree", "diff"},
			kind:    "WorktreeDiff",
			summary: "**工作树只读面**：某条会话的工作树相对 HEAD 的逐件增删（含二进制标记）—— 合流前看清楚改了什么",
			usage:   "zerg worktree diff <会话|树名> [--root <仓根>] [--json <字段>]",
			arity:   "any",
			args:    []string{"会话 id（chat_…）或树名（chat-…）"},
			fields:  worktreeDiffFields,
			run:     cmdWorktreeDiff,
		},
		{
			path:    []string{"worktree", "merge"},
			kind:    "WorktreeMerge",
			summary: "**工作树合流**：把某条会话的工作树合进主干（--no-ff 留可回溯的合并提交）—— 前置：树干净且领先主干 > 0；冲突即停不自动解；`--dry-run` 只算不合",
			usage:   "zerg worktree merge <会话|树名> [--dry-run] [--json <字段>]",
			arity:   "exact(1)",
			args:    []string{"会话 id（chat_…）或树名（chat-…）"},
			// ★ GAP-20261126-10 已收：worktree merge 真跑 git merge --no-ff 合流主干（改主干历史、不可逆）
			//   ⇒ 登记 D3 + 确认档闸（writeGuardYes，落 family_worktree.go:cmdWorktreeMerge）。
			fields: worktreeDiffFields,
			danger: &dangerSpec{dangerD3, "主干",
				"把某条会话的工作树经 git merge --no-ff 合进主干（改主干历史、不可逆 · 不留回退件）",
				"缺口 GAP-20261126-10 · 同族先例 agent deploy/restart（D3）", true, dangerScopeRepo},
			opened: true,
			run:    cmdWorktreeMerge,
		},
	}
}

