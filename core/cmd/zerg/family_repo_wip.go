package main

// family_repo_wip.go —— `zerg repo wip ls`：**只读 WIP 清单面**（任务 `task-1793210400610113000` · 清单体系 S1-a）。
//
// 口径（任务单逐字）：读 `git status --porcelain=v2`，逐件四栏 —— **件 / XY 状态 / HEAD 与工作树 oid**。
// 本版**没有 owner 列**：owner 留到 S2 的派单登记；本命令只答「盘上现在有什么」，不答「该谁做」。
//
// 为什么落在 `repo` 族（而非 `dev` 族）：`dev` 被钉成「只增改环 · 读环一条都不新增」
// （`dev_proposal_test.go:TestDevFamilyIsACHangedOnlyRingNoNewReadCommands` ＋ `stage_gate.go` 的
// `devFamilyClosureForGate`）⇒ 只读的 WIP 视图挂 `repo`（与 `repo status` / `repo uncommitted` 同族），
// 两边判据一条都不放宽。
//
// 工作树 oid 怎么来：`git hash-object -- <件>`（**不带 `-w`** ⇒ 只算不写对象库）。
// 件被删 / 读不到 ⇒ 照写「(无)」，**不拿空串或 40 个 0 顶替**。
//
// 只读牙：`gitRunNoLock`（`--no-optional-locks` ⇒ 不取锁、不刷新索引）；写旗标闭集
// `repoWriteWords` 命中 ⇒ 拒 2；不写仓内件、不建索引、不碰对象库。
//
// 退码：0 读到（**工作树干净也是 0** · 脏不是错）；2 用法错 / 定不到仓根 / 不是 git 仓；
// 8 `git status` 读不动（**不给结论**，不拿空清单冒充「干净」）。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// repoWipAbsent —— 「这一格没有 oid」的唯一字面（三值纪律：✗ 空串 / ✗ 40 个 0 顶替）。
const repoWipAbsent = "(无)"

// repoWipFields —— 行面冻结字段表（`--json` 点得出来的那些）。
// 与 `cmdtable_repo.go` 里 `fields:` 同一份；改这里必须同步改那里（门73 的字段面对拍）。
var repoWipFields = []string{"path", "xy", "head_oid", "wt_oid"}

// repoWipEntry —— 一件 WIP（四栏 · 人面与 `--json` 同源）。
type repoWipEntry struct {
	path string
	xy   string
	head string // 该件在 HEAD / 合并基里的 blob oid（没有 ⇒ `repoWipAbsent`）
	wt   string // 工作树现读内容的 blob oid（文件不在 ⇒ `repoWipAbsent`）
}

// cmdRepoWipLs —— `repo wip ls` 的入口（只读 · 三态退码）。
func cmdRepoWipLs(inv *invocation, stdout, stderr io.Writer) int {
	if hits := repoWriteHits(inv.orig); len(hits) > 0 {
		inv.setErr("usage", "write_flag_refused", "WIP 清单面只读 · 写旗标一律拒")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：命令行里出现写旗标 %v\n", progName, hits)
		fmt.Fprintf(stderr, "%s: `repo wip ls` **只读** —— 不写仓内件 / 不建索引 / 不碰对象库\n", progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--root"); bad != "" {
		inv.setErr("usage", "bad_flag_value", "本命令不认这枚旗标")
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}

	root, rc := repoReadRoot(inv, "WIP 清单面", stderr)
	if rc != exitOK {
		return rc
	}

	out, err := gitRunNoLock(root, "status", "--porcelain=v2", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		inv.setErr("blocked", "git_status_failed", "git status 读不到")
		fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：%v\n", progName, err)
		fmt.Fprintf(stderr, "%s: 不拿空清单冒充「干净」—— 先确认仓根与索引可读\n", progName)
		return exitBlocked
	}

	entries := repoWipParse(out)
	for i := range entries {
		entries[i].wt = repoWipWorktreeOID(root, entries[i].path)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		rows := make([]map[string]string, 0, len(entries))
		for _, e := range entries {
			rows = append(rows, map[string]string{
				"path":     e.path,
				"xy":       e.xy,
				"head_oid": e.head,
				"wt_oid":   e.wt,
			})
		}
		return selectJSONList(stdout, stderr, inv, inv.path, repoWipFields, rows)
	}

	fmt.Fprintf(stdout, "zerg repo wip ls · 工作树清单（git status --porcelain=v2 · 只读）· 仓 %s\n", root)
	if len(entries) == 0 {
		fmt.Fprintf(stdout, "（干净 —— 0 件 · 退码 0）\n")
		return exitOK
	}
	fmt.Fprintf(stdout, "XY\t件\tHEAD oid\t工作树 oid\n")
	for _, e := range entries {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", e.xy, e.path, e.head, e.wt)
	}
	fmt.Fprintf(stdout, "共 %d 件（%s）· 本版无 owner 列（owner 留到 S2 的派单登记）\n", len(entries), repoWipXYSummary(entries))
	return exitOK
}

// repoWipParse —— 解 `--porcelain=v2 -z` 的四种记录（`--no-renames` ⇒ 没有 type 2，仍防御性吃原路径段）。
//
//	1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>                  ← 已跟踪件（9 段）
//	2 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <X><score> <path>\0<原>  ← 改名（10 段 + 一段原路径）
//	u <XY> <sub> <m1> <m2> <m3> <mW> <h1> <h2> <h3> <path>          ← 未合并（11 段）
//	? <path> / ! <path>                                            ← 未跟踪 / 忽略
func repoWipParse(out string) []repoWipEntry {
	var ents []repoWipEntry
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		rec := f[i]
		if rec == "" {
			continue
		}
		switch rec[0] {
		case '1':
			p := strings.SplitN(rec, " ", 9)
			if len(p) != 9 {
				continue
			}
			ents = append(ents, repoWipEntry{path: p[8], xy: p[1], head: repoWipOIDOrAbsent(p[6])})
		case '2':
			p := strings.SplitN(rec, " ", 10)
			if len(p) != 10 {
				continue
			}
			ents = append(ents, repoWipEntry{path: p[9], xy: p[1], head: repoWipOIDOrAbsent(p[6])})
			i++ // 原路径是紧跟的一段（本版不出它，但要吃掉，否则下一件错位）
		case 'u':
			p := strings.SplitN(rec, " ", 11)
			if len(p) != 11 {
				continue
			}
			ents = append(ents, repoWipEntry{path: p[10], xy: p[1], head: repoWipOIDOrAbsent(p[7])})
		case '?':
			ents = append(ents, repoWipEntry{path: rec[2:], xy: "??", head: repoWipAbsent})
		case '!':
			// 本命令不带 `--ignored` ⇒ 正常不会有这一种；有也不进 WIP 清单（忽略件不是待办）。
		}
	}
	return ents
}

// repoWipOIDOrAbsent —— porcelain 里「没有这一格」的 oid 是 40 个 0 ⇒ 翻成 `repoWipAbsent`。
func repoWipOIDOrAbsent(oid string) string {
	s := strings.TrimSpace(oid)
	if s == "" || strings.Trim(s, "0") == "" {
		return repoWipAbsent
	}
	return s
}

// repoWipWorktreeOID —— 现读工作树内容的 blob oid（`git hash-object` 不带 `-w` ⇒ 只算不写）。
func repoWipWorktreeOID(root, rel string) string {
	full := filepath.Join(root, filepath.FromSlash(rel))
	st, err := os.Lstat(full)
	if err != nil || st.IsDir() {
		return repoWipAbsent
	}
	out, err := gitRunNoLock(root, "hash-object", "--", rel)
	if err != nil {
		return repoWipAbsent
	}
	return repoWipOIDOrAbsent(out)
}

// repoWipXYSummary —— 尾行的 XY 分布（键排序 ⇒ 两跑逐字同一行）。
func repoWipXYSummary(ents []repoWipEntry) string {
	counts := map[string]int{}
	for _, e := range ents {
		counts[e.xy]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, counts[k]))
	}
	return strings.Join(parts, " · ")
}
