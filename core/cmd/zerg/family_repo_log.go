package main

// family_repo_log.go —— `zerg repo log`：**只读历史面**（缺口 GAP-20261125-08 · P2）。
//
// 口径（照 `repo diff` / `repo wip ls` 同族，不另立第二份）：
//
//   - 真源 = `git log`（`gitRunNoLock` · `--no-optional-locks` ⇒ 连索引刷新都不做）。
//   - 只读：写旗标闭集 `repoWriteWords` 命中 ⇒ 拒 2；绝不代跑任何 git 写子命令。
//   - 收口仓根走 `repoReadRoot`（子目录 / worktree 一律以 git 自己认的 toplevel 为准）。
//
// 形态（`--oneline` 是缺省人面，给 `--json` 机器面）：
//
//   - 人面（缺省）：`<short sha> <subject>`（逐条一行 · 与 `git log --oneline` 同观感）。
//   - `--oneline=false`：`<sha> <author> <date> <subject>`（四段，含完整 sha）。
//   - `--max-lines <N>`：截人面行数（默认 20 · 截断照实说、退码仍 0）。
//   - `--since <时长|RFC3339>` / `-- <路径>`：透传到 git（透传词不写死）。
//   - `--json`：逐条一格（`sha` / `author` / `date` / `subject`），与 `--stat` 同口径。
//
// 退码：读得着 `0`（哪怕 0 条也是真读数）；用法错 / 定不到仓根 / 不是 git 仓 `2`；
//
//   git 读不动 `8`（不给结论，不拿空历史冒充「没提交」）。
//
// 只读牙铁律：本命令**不得**因此获得任何写能力（不 commit / push / checkout / reset）。
//
// 收口仓根：`--root` 至多一次 ⇒ 用 git 自己认的 toplevel 收口（与 `repoReadRoot` 同）。

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

var repoLogFields = []string{"sha", "author", "date", "subject"}

// repoLogDefaultLines —— 人面默认截多少行（★ 具名常量：门78 T3 不许 return 位置出现裸数字，
// 否则 20 会被当成"退码表里没有的裸退出码"）。
const repoLogDefaultLines = 20

// cmdRepoLog —— `repo log` 的入口（只读 · 三态退码）。
func cmdRepoLog(inv *invocation, stdout, stderr io.Writer) int {
	// ① 写旗标先拒：`--merge` / `--cherry-pick` 这类词别的子命令真认，解析器会静默收下 ⇒
	//   本命令自己再判一道，且绝不代跑任何 git 写子命令。
	if hits := repoWriteHits(inv.orig); len(hits) > 0 {
		inv.setErr("usage", "write_flag_refused", "历史面只读 · 写旗标一律拒")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：命令行里出现写旗标 %v\n", progName, hits)
		fmt.Fprintf(stderr, "%s: `repo log` **只读** —— 不 commit / push / checkout / reset\n", progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--root", "--json", "--oneline", "--max-lines", "--since", "--until", "--author", "--grep", "--all", "--merges", "--first-parent"); bad != "" {
		inv.setErr("usage", "bad_flag_value", "本命令不认这枚旗标")
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。", progName)
		return exitUsage
	}

	root, rc := repoReadRoot(inv, "历史面", stderr)
	if rc != exitOK {
		return rc
	}

	maxLines, rc := repoLogMaxLines(inv, stderr)
	if rc != exitOK {
		return rc
	}

	args := repoLogGitArgs(inv)

	logs, err := gitRunNoLock(root, args...)
	if err != nil {
		inv.setErr("blocked", "git_log_failed", "git log 读不到（不给结论）")
		fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：%v\n", progName, err)
		fmt.Fprintf(stderr, "%s: 不拿空历史冒充「没提交」—— 先确认仓根与 git 面可读\n", progName)
		return exitBlocked
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		rows := make([]map[string]string, 0, repoLogCount(logs))
		for _, l := range repoLogSplit(logs) {
			rows = append(rows, repoLogRow(l))
		}
		return selectJSONList(stdout, stderr, inv, inv.path, repoLogFields, rows)
	}

	fmt.Fprintf(stdout, "zerg repo log · 历史（git log · 只读）· 仓 %s\n", root)
	if len(args) > 0 {
		fmt.Fprintf(stdout, "口径：%s\n", strings.Join(args, " "))
	}
	lines := repoLogSplit(logs)
	if len(lines) == 0 {
		fmt.Fprintf(stdout, "（无历史 —— 0 条）\n")
		return exitOK
	}
	if len(lines) > maxLines {
		kept := lines[:maxLines]
		for _, l := range kept {
			fmt.Fprintf(stdout, "%s\n", l)
		}
		fmt.Fprintf(stderr, "%s: 截断（退码 0）：历史共 %d 条，按 `--max-lines %d` 只出前 %d 条 —— 看全请调大 `--max-lines`\n",
			progName, len(lines), maxLines, maxLines)
		return exitOK
	}
	for _, l := range lines {
		fmt.Fprintf(stdout, "%s\n", l)
	}
	return exitOK
}

// repoLogGitArgs —— 组装 `git log` 的 argv（透传 `--since` / `--until` / `--author` / `--grep` / `--` 路径）。
func repoLogGitArgs(inv *invocation) []string {
	var args []string
	args = append(args, "log")
	if !inv.hasFlag("--oneline") {
		args = append(args, "--pretty=format:%H %an <%ae> %ad%n%s")
	}
	for _, s := range inv.flagVals("--since") {
		if s = strings.TrimSpace(s); s != "" {
			args = append(args, "--since", s)
		}
	}
	for _, s := range inv.flagVals("--until") {
		if s = strings.TrimSpace(s); s != "" {
			args = append(args, "--until", s)
		}
	}
	for _, s := range inv.flagVals("--author") {
		if s = strings.TrimSpace(s); s != "" {
			args = append(args, "--author", s)
		}
	}
	for _, s := range inv.flagVals("--grep") {
		if s = strings.TrimSpace(s); s != "" {
			args = append(args, "--grep", s)
		}
	}
	// 2026-11-26：三枚是**裸形态布尔**（git 侧 `--all` / `--merges` / `--first-parent` 都不带值）。
	//   旧写法 flagVals 会把裸形态的 "true" 当值拼进 argv（`... %n%s true --`）⇒ git rc=128 拿空历史。
	for _, f := range []string{"--all", "--merges", "--first-parent"} {
		if inv.hasFlag(f) {
			args = append(args, f)
		}
	}
	args = append(args, "--")
	args = append(args, inv.args...)
	return args
}

// repoLogMaxLines —— `--max-lines` 只收正整数（缺省 20）。
func repoLogMaxLines(inv *invocation, stderr io.Writer) (int, int) {
	s := ""
	if v := inv.flagVals("--max-lines"); len(v) > 0 {
		s = strings.TrimSpace(v[0])
	}
	if s == "" {
		return repoLogDefaultLines, exitOK
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, exitUsage
	}
	return n, exitOK
}

// repoLogSplit —— 按换行拆 `git log` 原文（去掉尾部空行）。
func repoLogSplit(logs string) []string {
	body := strings.TrimRight(logs, "\n")
	if body == "" {
		return nil
	}
	return strings.Split(body, "\n")
}

// repoLogCount —— 行数（供 `--json` 档预分配）。
func repoLogCount(logs string) int {
	body := strings.TrimRight(logs, "\n")
	if body == "" {
		return 0
	}
	return len(strings.Split(body, "\n"))
}

// repoLogRow —— 把 `git log` 一行摊成 `{sha, author, date, subject}`（`--oneline` 人面 = 整行原文）。
func repoLogRow(l string) map[string]string {
	// `%H %an <%ae> %ad%n%s`：第一段 sha、第四段起 subject（subject 可能含空格）。
	fields := strings.SplitN(l, " ", 4)
	row := map[string]string{"sha": "", "author": "", "date": "", "subject": l}
	if len(fields) >= 4 {
		row["sha"] = fields[0]
		row["author"] = fields[1]
		row["date"] = fields[2]
		// 剥掉 `<ae>` 邮箱后缀，只留用户名。
		if e := strings.Index(row["author"], "<"); e >= 0 {
			row["author"] = row["author"][:e]
		}
		row["subject"] = fields[3]
	} else if len(fields) == 1 {
		row["sha"] = fields[0]
	}
	// ★ oneline 形态（`<short sha> <subject>`）会落进 2~3 段那一档 ⇒ sha 取不到，
	//   `--json` 就成了空 sha。这里按「首段是 hex 就当 sha」补一格（✗ 不影响 subject 原文）。
	if row["sha"] == "" {
		if head := strings.SplitN(l, " ", 2)[0]; len(head) >= 7 && isHex(head) {
			row["sha"] = head
		}
	}
	return row
}

// isHex —— 全 hex 字符（判 sha 形态用；✗ 不判长度，短 sha 也认）。
func isHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return s != ""
}
