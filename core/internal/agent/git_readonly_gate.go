package agent

// git_readonly_gate.go —— 只读会话里「只准跑 git 只读子命令」的判据（B2 · 2026-12-12）。
//
// 背景：对话 lane 现在跑在**独立工作树**里（`~/zerg-wt/<会话>`），读 git 面（`git status`
// 「我这棵树脏了什么」、`git log`「这行是哪次改的」、`git diff`「改前改后差什么」）是
// 排查与取证的第一步；而只读闸原先对 `bash` 一刀拒 ⇒ 模型只能猜。
//
// 口径（fail-closed）：
//   - 只认 `git [-C <dir>] <子命令> …` 的**单条**命令；含 `; | & > < $ ` 反引号 换行
//     一律拒（否则 `git status; rm -rf …` 就穿过去了）
//   - 子命令闭集见 gitReadOnlySubs；每个子命令另有**参数级**禁写项（如 `branch -d`、
//     `tag -a`、`config x y`、`stash drop`、`--output`）
//   - 判不准就拒：不在闭集 = 拒（✗ 不靠"看起来只读"猜）
//
// 与 `zergCommandIsReadOnly` 是**两道独立的闸**：那条判 `zerg` 工具的子命令，这条判 `bash`。

import "strings"

// gitReadOnlySubs —— 放行的 git 子命令 → 该子命令下**必须拒**的参数前缀。
//
// 值是「禁写参数」列表（精确串或前缀，见 hitsDenyParam）。空列表 = 该子命令没有已知写参数
// （仍过通用禁写扫描）。
var gitReadOnlySubs = map[string][]string{
	"status":      {},
	"log":         {},
	"diff":        {"--output", "--ext-diff", "--textconv"},
	"show":        {"--output", "--ext-diff"},
	"blame":       {},
	"rev-parse":   {},
	"ls-files":    {},
	"ls-tree":     {},
	"cat-file":    {},
	"shortlog":    {},
	"describe":    {},
	"whatchanged": {},
	"worktree":    {"add", "remove", "move", "prune", "repair", "lock", "unlock"},
	"stash":       {"drop", "clear", "pop", "apply", "push", "save", "branch", "create", "store"},
	"remote":      {"add", "remove", "rename", "set-url", "prune", "update"},
	"config":      {"--add", "--replace-all", "--unset", "--global", "--system", "--file"},
	"branch":      {"-d", "-D", "--delete", "-m", "-M", "--move", "-c", "-C", "--copy", "--set-upstream-to", "-u", "--unset-upstream", "--edit-description"},
	"tag":         {"-d", "--delete", "-a", "-s", "-u", "-f", "--force", "-m", "-F"},
	"submodule":   {"add", "update", "init", "deinit", "sync", "foreach"},
	"notes":       {"add", "remove", "append", "edit"},
	"reflog":      {"expire", "delete"},
}

// gitReadOnlyShellMeta —— 命令串里出现这些字符就不判了（一律拒）：能拼出第二条命令或重定向。
const gitReadOnlyShellMeta = ";|&><$`()\n\r"

// gitReadOnlyCommand —— 只读会话里 `bash` 工具的命令串是否可放行。
func gitReadOnlyCommand(cmd string) bool {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return false
	}
	if strings.ContainsAny(s, gitReadOnlyShellMeta) {
		return false
	}
	toks := strings.Fields(s)
	if len(toks) < 2 || toks[0] != "git" {
		return false
	}
	i := 1
	// 允许 `git -C <dir>`：lane 在自己的工作树里，定位树是常态；后面必须真跟子命令。
	if toks[i] == "-C" {
		if len(toks) < 4 {
			return false
		}
		i += 2
	}
	if i >= len(toks) {
		return false
	}
	sub := toks[i]
	denies, ok := gitReadOnlySubs[sub]
	if !ok || denies == nil {
		return false
	}
	rest := toks[i+1:]
	for _, d := range denies {
		if hitsDenyParam(rest, d) {
			return false
		}
	}
	return gitSubArgsReadOnly(sub, rest)
}

// gitSubArgsReadOnly —— 子命令级**参数面**判据（只放行，不猜）。
//
// 必拒的一类：**位置参数会创建/改写东西** ——
//   - `git branch <名>` / `git tag <名>` 是创建（不是列），必须无位置参数
//     （`tag` 的例外：`-l/--list` 后面跟模式，那是列）
//   - `git config` 只有带 `--get/--get-all/--get-regexp/--list/-l` 才是读
//   - `worktree` / `stash` / `reflog` 只有子动作属于「看」
func gitSubArgsReadOnly(sub string, rest []string) bool {
	pos := make([]string, 0, len(rest))
	for _, t := range rest {
		if !strings.HasPrefix(t, "-") {
			pos = append(pos, t)
		}
	}
	switch sub {
	case "branch", "tag":
		if len(pos) == 0 {
			return true
		}
		// tag 的列模式：`git tag -l` / `--list` + 模式
		if sub == "tag" {
			for _, t := range rest {
				if t == "-l" || t == "--list" {
					return true
				}
			}
		}
		return false
	case "config":
		for _, t := range rest {
			switch t {
			case "--get", "--get-all", "--get-regexp", "--list", "-l":
				return true
			}
		}
		return false
	case "worktree":
		return len(pos) == 0 || pos[0] == "list"
	case "stash":
		return len(pos) == 0 || pos[0] == "list" || pos[0] == "show"
	case "reflog":
		return len(pos) == 0 || pos[0] == "show"
	case "submodule", "notes", "remote":
		// 只列（无位置参数）或 `show <名>`（只读）。
		if len(pos) == 0 {
			return true
		}
		return pos[0] == "show" || pos[0] == "status"
	}
	return true
}

// hitsDenyParam —— rest 里是否出现禁写参数 d。
//
// 两种形态都算：精确 token（`-d`）与前缀（`--output=/tmp/x`）。对短旗标只做精确匹配，
// 免得 `-m` 把 `-m5`（log 的其它用法）也误杀；宁可多拒，不许漏放。
func hitsDenyParam(rest []string, d string) bool {
	for _, t := range rest {
		if t == d {
			return true
		}
		if strings.HasPrefix(d, "--") && strings.HasPrefix(t, d+"=") {
			return true
		}
	}
	return false
}
