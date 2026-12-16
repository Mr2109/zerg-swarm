// family_repo.go —— 仓面只读一条（§九 I3 · 缺口-命令面-20260921 §十一 P0-2）。
//
// 为什么它排 P0：「开工底 / 收工对拍」今天都是手敲 `git log + git status`（**11 行**），
// 而**一仓一写入者**这条纪律机器判不了。命令化之后：开工前基线可回读、多代并行时
// 「谁在写这个仓」有据、`dev receipt new --commit` 有真源、提交闸拿得到干净的输入。
//
// 口径（照 §十一 P0-2 的形态，不自造）：
//
//	形态 `zerg repo status [--root <仓根>]… [--json <字段>]`
//	输出 `HEAD/分支/脏件清单/未跟踪件/是否被别的会话占`
//	退码 `0` 干净 / `1` 有脏件（**不是错** —— 「脏」是状态不是故障）/ `2` 用法错（含**写旗标一律拒**）/ `8` 读不到
//
// `W-28` 加的两半（2026-09-24 · 波12 序111 · 组4 §二.2 · `Q-028`/`A7`/`R-10`）：
//
//	① **多仓汇总**：`--root` 给 **≥2 次** ⇒ 一条**只读**命令出两仓（或多仓）`HEAD + 脏件数`
//	   （组3 §一 序28 逐字：「跨两仓没有一处给两仓 `git status`」）。口径**与单仓同源** ——
//	   每仓仍走同一条 `git status --porcelain=v1`，**不另立第二份计数口径**。
//	② **写旗标一律拒**（`rc=2`）：见 `repoWriteWords`（形态无关 · 不看位置）——
//	   因为这条命令跑在**仓外仓**上（`Zerg-docs/` 是并排仓），且写词里有些是**真旗标名**
//	   （`--commit`），解析器会静默收下 ⇒ 必须自己判一道。
//
// `W-56` 加的两半（2026-09-24 · 波19 序137 · 组4 §二.4 · `研-禁:211` §六 栗②）：
//
//	① **逐件身份两格** `mtime` + `sha256`（单仓面 · `--json` 字段表同批 +2）：
//	   porcelain 点出来的每一件都出这两格（读不到 ⇒ 逐字 `（读不到）`，不编造、不拿 0 顶替）。
//	   ★ 判「哪些件脏」的真源**仍是 git porcelain**（一个字未改）—— 这两格只描述**那一件是什么**
//	     （身份，不参与判脏）⇒ 与下面那句「不自己比 mtime/sha」**不相抵**。
//	② **共享件提示**（「多枚会话共享的件」）：**会话面** = 本仓 + 本仓 `git worktree list` 里的
//	   **其余工作树**（一枚会话 = 一棵工作树）；同一**相对路径**在 **≥2 个会话面**里同时脏/未跟踪
//	   ⇒ 逐件一行（名字 + 各面 + 各面的 `sha256`）。别的会话的树只走 `--no-optional-locks` 只读探针；
//	   读不到 ⇒ 照实点名并明写「提示行可能漏」（**不当绿**）。
//	   ★ 照实一处：本命令给的是**现状 + 身份**，**给不出「谁在写」**（归属要看别的面）——
//	     栗② 要的那一格，本版落的是**可机检的那一半**。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// repoStatusRow —— 一行（`--json` 的字段就是这些键；**head/branch 逐行重复**是刻意的：
// 包封六键不许加，而「哪一版 / 哪一支」必须能随任一行带出去）。
type repoStatusSummary struct {
	head      string
	branch    string
	dirty     int
	untracked int
	held      string // 「另一个 git 进程正在写这个仓」的真源：`.git/index.lock` 在不在
}

// repoWriteWords —— `W-28` 判据②的唯一真源：**写旗标闭集**（形态无关 · 不看位置）。
//
// 为什么这条命令要**自己**再判一道（`--nosuchflag-zz` 已经能退 2）：因为**写词里有些是真旗标名**
// （`--commit` 就是 `repo commit` 的旗标）—— 解析器认得它、于是**静默收下不报错**，
// 而这条命令跑在**仓外仓**上（`Zerg-docs/` 是并排仓、不在主仓仓根下）⇒ 误写的代价与 `G-06` 同族。
// ⇒ 一律先扫一道：命中任一写词 ⇒ **拒（`rc=2`）**，且**绝不代跑任何 git 写子命令**。
var repoWriteWords = []string{
	"add", "commit", "push", "stage", "amend", "tag", "fetch", "pull", "clone",
	"merge", "rebase", "reset", "revert", "checkout", "restore", "clean", "rm",
	"mv", "apply", "stash", "update-index", "write-tree", "hash-object", "gc",
	"prune", "repack", "unlock", "commit-tree", "symbolic-ref-set", "config-set",
}

// repoWriteHits 扫原样 argv（`inv.orig`）⇒ 命中的写词（原样）。
func repoWriteHits(orig []string) []string {
	var hits []string
	for _, tok := range orig {
		t := strings.TrimSpace(tok)
		if t == "" || t == "--" {
			continue
		}
		name := strings.ToLower(strings.Split(strings.TrimLeft(t, "-"), "=")[0])
		if name == "" {
			continue
		}
		// 形态无关：带旗标（`--push` / `--push=origin`）与**纯词**（`push`）都认；
		// 值位（路径 / 字段表）里含 `/` `.` `,` 的一律不当写词（避免拿路径名误判）。
		if !strings.HasPrefix(t, "-") && strings.ContainsAny(t, "/.,") {
			continue
		}
		for _, w := range repoWriteWords {
			if name == w {
				hits = append(hits, t)
				break
			}
		}
	}
	return hits
}

func cmdRepoStatus(inv *invocation, stdout, stderr io.Writer) int {
	// `W-28`（`Q-028`）第一道牙：写旗标一律拒（见 `repoWriteWords` 上方的口径）。
	if hits := repoWriteHits(inv.orig); len(hits) > 0 {
		inv.setErr("usage", "write_flag_refused", "本命令是只读汇总 · 写旗标一律拒")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：命令行里出现写旗标 %v\n", progName, hits)
		fmt.Fprintf(stderr, "%s: `repo status` **只读**（它长在仓外仓上 —— 主仓 + 并排的 Zerg-docs/）· "+
			"要写请用 `%s repo commit`（那一支是危险档、有自己的确认档）\n", progName, progName)
		return exitUsage
	}
	// `W-28`（`Q-028`）：`--root` **给 0/1 次** ⇒ 单仓面（**逐字不变**）；
	// `--root` **给 ≥2 次** ⇒ 多仓汇总面（一条只读命令出两仓 HEAD + 脏件数）。
	roots := []string{}
	for _, r := range inv.flagVals("--root") {
		if s := strings.TrimSpace(r); s != "" {
			roots = append(roots, s)
		}
	}
	if len(roots) >= 2 {
		return repoStatusMulti(roots, inv, stdout, stderr)
	}
	root := ""
	if len(roots) == 1 {
		root = roots[0]
	}
	return repoStatusOne(root, inv, stdout, stderr)
}

// repoStatusMulti —— `--root` 给了 **≥2** 次：**一条只读命令出两仓（或多仓）`HEAD + 脏件数`**
// （`W-28` · `Q-028` · 组3 §一 序28「跨两仓没有一处给两仓 `git status`」）。
//
// 口径（**与单仓同源 · 不另立第二份计数口径**）：每仓仍走
// `git status --porcelain=v1 --branch --untracked-files=normal` + `rev-parse --short HEAD`；
// 脏件数 = 提交面里非 `??` 的行数 · 未跟踪数 = `??` 的行数（与单仓面**同一个式子**）。
//
// 退码：全干净 `0` / 任一仓有未提交 `1`（**「脏」是状态不是错** · 照单仓口径）/
//
//	任一 `--root` 不是 git 工作树 ⇒ `8`（**读不到不许当绿** · 也不拿它当 0）。
//
// ★ 只读：不写仓、不跑任何 git 写子命令；`--json` 面仍是同一套六键包封 + 同一张字段面
//
//	（一行一仓：`path` = 仓根 · `status` = `clean` / `dirty <N>` · `untracked` = 是/否）。
func repoStatusMulti(roots []string, inv *invocation, stdout, stderr io.Writer) int {
	type repoRow struct {
		label, root, head, branch, held string
		dirty, untracked                int
	}
	rows := []repoRow{}
	for _, r := range roots {
		if _, err := os.Stat(filepath.Join(r, ".git")); err != nil {
			inv.setErr("blocked", "not_a_git_repo", "仓根下没有 .git")
			fmt.Fprintf(stderr, "%s: %s 下没有 .git ⇒ 这不是一个 git 工作树（不给结论 · 退码 8）\n", progName, r)
			fmt.Fprintf(stderr, "下一步：zerg repo status --root <另一个仓根>\n")
			return exitBlocked
		}
		porcelain, err := gitRun(r, "status", "--porcelain=v1", "--branch", "--untracked-files=normal")
		if err != nil {
			inv.setErr("blocked", "git_status_failed", err.Error())
			fmt.Fprintf(stderr, "%s: `git status` 在 %s 跑不动 ⇒ 不给结论（退码 8）：%v\n", progName, r, err)
			fmt.Fprintf(stderr, "下一步：zerg repo doctor --root <仓根>\n")
			return exitBlocked
		}
		// laneEM：`rev-parse` 与上面 `git status` 那道守卫**同口径** —— HEAD 读不到就不给结论。
		// 分法与单仓面同源（见 repoStatusOne 里那段）：能走到这里 ⇒ `git status` 在同一仓根已成功
		// ⇒ `rev-parse` 失败只剩「HEAD 未出生」一种成因；git 本身坏掉由前面两道守卫先兜住。
		head, herr := gitRun(r, "rev-parse", "--short", "HEAD")
		if herr != nil {
			if strings.HasPrefix(porcelain, repoUnbornHeadMark) {
				inv.setErr("blocked", "git_head_unborn", herr.Error())
				fmt.Fprintf(stderr, "%s: %s 还没有任何提交（HEAD 未出生）⇒ 读不到 HEAD ⇒ 不给结论（退码 8）\n", progName, r)
				fmt.Fprintf(stderr, "下一步：zerg repo doctor --root <仓根>\n")
				return exitBlocked
			}
			inv.setErr("blocked", "git_rev_parse_failed", herr.Error())
			fmt.Fprintf(stderr, "%s: `rev-parse --short HEAD` 在 %s 跑不动 ⇒ 不给结论（退码 8）：%v\n", progName, r, herr)
			fmt.Fprintf(stderr, "下一步：zerg repo doctor --root <仓根>\n")
			return exitBlocked
		}
		it := repoRow{label: filepath.Base(strings.TrimRight(r, string(os.PathSeparator))),
			root: r, head: strings.TrimSpace(head), held: "否"}
		if _, err := os.Stat(filepath.Join(r, ".git", "index.lock")); err == nil {
			it.held = "是"
		}
		for _, ln := range strings.Split(porcelain, "\n") {
			if ln == "" {
				continue
			}
			if strings.HasPrefix(ln, "## ") {
				it.branch = parsePorcelainBranch(strings.TrimPrefix(ln, "## "))
				continue
			}
			if len(ln) < 4 {
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(ln[:2]), "?") {
				it.untracked++
			} else {
				it.dirty++
			}
		}
		if it.branch == "" {
			it.branch = "（detached / 读不到）"
		}
		rows = append(rows, it)
	}

	totalDirty, totalUnt := 0, 0
	items := []map[string]string{}
	for _, it := range rows {
		totalDirty += it.dirty
		totalUnt += it.untracked
		st := "clean"
		if it.dirty+it.untracked > 0 {
			st = fmt.Sprintf("dirty %d", it.dirty+it.untracked)
		}
		un := "否"
		if it.untracked > 0 {
			un = "是"
		}
		items = append(items, map[string]string{
			"head": it.head, "branch": it.branch, "path": it.root, "status": st, "untracked": un,
			// 波19 序137：字段表是**命令级**的 ⇒ 多仓面也必须让这两格**通得了**
			// （否则 `--json mtime` 在两个仓上退 2「未知字段」= 字段面时通时不通）。
			// 本面**不是逐件的面**（一行一仓）⇒ 身份两格给 `—`；逐件的身份在**单仓面**。
			"mtime": "—", "sha256": "—", "head_files": "—",
		})
	}
	fmt.Fprintf(stderr, "%s: 多仓汇总（`--root` 给了 %d 次 · **只读** · 口径与单仓同源）\n", progName, len(rows))
	fmt.Fprintf(stderr, "%s: %-14s %-10s %-8s %6s %8s  %s\n", progName, "仓", "HEAD", "分支", "脏件", "未跟踪", "被占")
	for _, it := range rows {
		fmt.Fprintf(stderr, "%s: %-14s %-10s %-8s %6d %8d  %s\n",
			progName, it.label, it.head, it.branch, it.dirty, it.untracked, it.held)
	}
	fmt.Fprintf(stderr, "%s: 合计：未提交 %d 处（脏 %d · 未跟踪 %d）—— 「脏」是状态不是错（照单仓口径）\n",
		progName, totalDirty+totalUnt, totalDirty, totalUnt)
	// ★ 缺口 `GAP-20260927-14`（2026-10-14 · 真修）：多仓面同一格（合计 ＋ 两数），与单仓面同源。
	if repoStatusJSONFieldFaceIntact(inv) {
		inv.metaAddJSON("total", strconv.Itoa(totalDirty+totalUnt))
		inv.metaAddJSON("dirty", strconv.Itoa(totalDirty))
		inv.metaAddJSON("untracked", strconv.Itoa(totalUnt))
		inv.metaAddStr("count_basis", repoStatusTotalBasis)
	}
	repoStatusAddTotalField(items, totalDirty+totalUnt)
	if rc := listCmd(inv, stdout, stderr, []string{"head", "branch", "path", "status", "untracked"}, items); rc != exitOK {
		return rc
	}
	repoStatusPrintTotal(stdout, inv, totalDirty+totalUnt, totalDirty+totalUnt, totalDirty, totalUnt)
	if totalDirty+totalUnt > 0 {
		return exitFail
	}
	return exitOK
}

func repoStatusOne(root string, inv *invocation, stdout, stderr io.Writer) int {
	// `--root <仓根>`（D3 缺口③）：指根 —— 不指就按 `ZERG_REPO` / 可执行件上溯 / 当前目录上溯解析。
	if root == "" {
		root = repoRoot()
	}
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 读不到仓的状态（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "在仓内跑，或设 ZERG_REPO=<仓根>\n")
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	// ★ 缺口 `GAP-20261006-08`：解析出的根若是**公开树物料化快照** ⇒ **不静默收**。
	//   快照也带 `.git` 与仓根判据件（见 `root.go` 的 `isMaterializedPublicTree_r42`）⇒ 单靠下面那道
	//   「没有 .git」守卫拦不住它 ⇒ 这里逐字点名 + 不给结论（退码 8）。
	if isMaterializedPublicTree_r42(root) {
		inv.setErr("blocked", "materialized_public_tree", "解析出的仓根是公开树物料化快照（不是 zerg 真仓）")
		fmt.Fprintf(stderr, "%s: %s 是**公开树物料化快照**（发布链产物 · 带 .git 与仓根判据件）⇒ 不是 zerg 真仓根 ⇒ 不给结论（退码 8）\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg repo status --root <真仓根>（指到 zerg 真仓根再跑）\n")
		return exitBlocked
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		inv.setErr("blocked", "not_a_git_repo", "仓根下没有 .git")
		fmt.Fprintf(stderr, "%s: %s 下没有 .git ⇒ 这不是一个 git 工作树（不给结论 · 退码 8）\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg repo status --root <另一个仓根>\n")
		return exitBlocked
	}

	// 脏件清单：**真源就是 git 自己的 porcelain 面**（不自己比 mtime/sha —— 那会造出第二套口径）。
	porcelain, err := gitRun(root, "status", "--porcelain=v1", "--branch", "--untracked-files=normal")
	if err != nil {
		inv.setErr("blocked", "git_status_failed", err.Error())
		fmt.Fprintf(stderr, "%s: `git status` 跑不动 ⇒ 不给结论（退码 8）：%v\n", progName, err)
		fmt.Fprintf(stderr, "下一步：zerg repo doctor --root <仓根>\n")
		return exitBlocked
	}
	// ★ laneEM（与上面 `git status` 那道守卫**同口径**）：**HEAD 读不到就不给结论**，不再 `head, _` 把错丢掉。
	//   可分性（现读坐实 · 见回执「三态真跑」）：能走到这一行 ⇒ `git status --porcelain=v1 --branch` 已经成功
	//   ⇒ **同一个 git 在同一个仓根上跑得动** ⇒ 此刻 `rev-parse --short HEAD` 失败只剩一种成因：
	//   **HEAD 还没出生**（这个仓里一个提交都还没有）—— 与「git 本身坏了 / 仓根不是工作树」**分得开**：
	//   后两者由前面两道守卫（`.git` 不在 ⇒ :236 · `git status` 跑不动 ⇒ :243）先退 8。
	head, herr := gitRun(root, "rev-parse", "--short", "HEAD")
	if herr != nil {
		if strings.HasPrefix(porcelain, repoUnbornHeadMark) {
			inv.setErr("blocked", "git_head_unborn", herr.Error())
			fmt.Fprintf(stderr, "%s: 这个 git 仓**还没有任何提交**（HEAD 未出生 · 仓 %s）⇒ 读不到 HEAD ⇒ 不给结论（退码 8）\n", progName, root)
			fmt.Fprintf(stderr, "下一步：zerg repo doctor --root <仓根>\n")
			return exitBlocked
		}
		inv.setErr("blocked", "git_rev_parse_failed", herr.Error())
		fmt.Fprintf(stderr, "%s: `rev-parse --short HEAD` 跑不动（仓 %s）⇒ 不给结论（退码 8）：%v\n", progName, root, herr)
		fmt.Fprintf(stderr, "下一步：zerg repo doctor --root <仓根>\n")
		return exitBlocked
	}
	head = strings.TrimSpace(head)

	sum := repoStatusSummary{head: head, held: "否"}
	if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); err == nil {
		sum.held = "是（.git/index.lock 在 —— 另一个 git 进程正在写这个仓）"
	}
	rows := []map[string]string{}
	unreadable := 0
	for _, ln := range strings.Split(porcelain, "\n") {
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "## ") {
			sum.branch = parsePorcelainBranch(strings.TrimPrefix(ln, "## "))
			continue
		}
		if len(ln) < 4 {
			continue
		}
		code := strings.TrimSpace(ln[:2])
		path := strings.TrimSpace(ln[3:])
		untracked := "否"
		if strings.HasPrefix(code, "?") {
			untracked, sum.untracked = "是", sum.untracked+1
		} else {
			sum.dirty++
		}
		// 波19 序137（`W-56`）：**逐件身份两格** `mtime` + `sha256`（只读 · 只加列）。
		// ★ 与上面那句「不自己比 mtime/sha」**不相抵**：判「哪些件脏」的真源**仍是 git porcelain**
		//   （一个字未改）；这两格只描述**porcelain 已经点出来的那一件是什么**（身份，不参与判脏）。
		mt, sh := repoFileIdentity(root, path)
		if mt == repoIdentityAbsent {
			unreadable++
		}
		rows = append(rows, map[string]string{
			"head":       sum.head,
			"branch":     sum.branch,
			"path":       path,
			"status":     code,
			"untracked":  untracked,
			"mtime":      mt,
			"sha256":     sh,
			"head_files": repoHeadFiles(root, path),
		})
	}
	if sum.branch == "" {
		sum.branch = "（detached / 读不到）"
	}
	fmt.Fprintf(stderr, "%s: 仓 %s\n", progName, root)
	fmt.Fprintf(stderr, "%s: HEAD %s · 分支 %s · 脏件 %d · 未跟踪 %d · 被占 %s\n",
		progName, sum.head, sum.branch, sum.dirty, sum.untracked, sum.held)
	// ---- 波19 序137（`W-56` · `研-禁:211` §六 栗②）：身份两格照实 + **共享件提示** ----
	// 栗② 逐字：「没有一条命令能告诉你『这件正被别的会话改』」。别的会话若在写同一件，
	// **它自己那棵树里这一件也是脏的**（工作树各有一份）—— 这是本机能取到的**唯一**机械形态。
	//
	// 口径（写死）：**会话面** = 本仓 + 本仓 `git worktree list` 里的**其余工作树**（一枚会话 = 一棵工作树）；
	// **「多枚会话共享的件」** = 同一**相对路径**在 **≥2 个会话面**里同时处于「脏 / 未跟踪」态。
	// 照实两条：① 本命令只给**现状 + 它现在的 `mtime`/`sha256`**，**给不出「谁在写」**（归属要看别的面）；
	// ② 其余工作树只走**只读**探针（`git --no-optional-locks` ⇒ 连索引刷新都不做），读不到 ⇒ 照实印、
	//    **不当绿**（提示行**可能漏**）。
	if unreadable > 0 {
		fmt.Fprintf(stderr, "%s: 身份列有 %d 件读不到（逐字 `%s` —— 不编造、不拿 0 顶替 · 也不当绿）\n",
			progName, unreadable, repoIdentityAbsent)
	}
	faces := []repoFace{{root: root, paths: repoPorcelainPaths(porcelain)}}
	if wts, err := repoWorktrees(root); err != nil {
		faces = append(faces, repoFace{root: "（`git worktree list` 读不到 ⇒ 其余会话面未知）", unread: err.Error()})
	} else {
		for _, wt := range wts {
			if repoFaceKey(wt) == repoFaceKey(root) {
				continue
			}
			ps, err := repoFacePaths(wt)
			if err != nil {
				faces = append(faces, repoFace{root: wt, unread: err.Error()})
				continue
			}
			faces = append(faces, repoFace{root: wt, paths: ps})
		}
	}
	repoPrintShared(stderr, faces)
	// ★ 本枚（缺口 `GAP-20261013-27`）：`--limit <N>` ＋ **截断自报** —— 机器面载荷随脏件数线性膨胀
	//   （每件把整份 HEAD 版正文内联进 JSON · 第二遍重扫实测 7.8 MB / 本机现读 9.3 MB），而此前
	//   `--limit` 被**静默吞**（旗标在册、值照收，本实现件一个字节都不读）。口径与同形面
	//   `GAP-20261013-19`（`gap ls --limit`）**同尺**：0 / 不给 ⇒ 不分页（旧式输出与退码**逐字不动**）；
	//   给了 ⇒ 裁行 ＋ 自报 ＋ 全量档指路（走既有出口 `markTruncated` / `truncated_detail` / `warnf`）。
	statusTotal := len(rows)
	statusLimitCut := false
	if v := strings.TrimSpace(inv.flagVal("--limit")); v != "" {
		n, lerr := strconv.Atoi(v)
		if lerr != nil || n < 0 {
			inv.setErr("usage", "bad_limit", "--limit 要给非负整数")
			fmt.Fprintf(stderr, "%s: `--limit %s` 不是非负整数（本族口径 = 用法错 2 · 0 = 不分页）\n", progName, v)
			return exitUsage
		}
		if n > 0 && n < statusTotal {
			statusLimitCut = true
			rows = rows[:n]
		}
	}
	if statusLimitCut {
		inv.markTruncated()
		inv.warnf("已裁 %d 处（repo status 一页 %d 处 / 真命中 %d 处）", statusTotal-len(rows), len(rows), statusTotal)
		inv.metaAddJSON("truncated_detail", fmt.Sprintf(
			`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d}`, len(rows), statusTotal-len(rows), statusTotal))
		inv.metaAddStr("full_hint", "全量档 = **去掉 `--limit`**：`"+progName+" repo status --json <字段>`")
		fmt.Fprintf(stderr, "%s: ⚠ 本页只列前 %d 处 · 真命中 %d 处（已裁 %d 处）—— **这不是全集**；全量档：去掉 `--limit` 就是全量\n",
			progName, len(rows), statusTotal, statusTotal-len(rows))
	}
	if len(rows) == 0 {
		// 干净仓：**仍然出一行**（否则 `--json` 里 item 为空 ⇒ head/branch 就带不出去了）。
		// 身份两格给 `—`（本行不是件）：否则 `--json mtime` 在这条命令上会**时通时不通**。
		rows = append(rows, map[string]string{
			"head": sum.head, "branch": sum.branch, "path": "（无脏件）",
			"status": "clean", "untracked": "否", "mtime": "—", "sha256": "—", "head_files": "—",
		})
		fmt.Fprintf(stderr, "%s: 干净（退码 0）—— 逐字对拍请用 `zerg repo status --json` 两跑 diff\n", progName)
		// ★ 缺口 `GAP-20260927-14`（2026-10-14 · 真修）：干净也是一条真读数 —— **合计 0 处**
		//   （「空」不是「缺这一格」：两面同出、只增不改）。
		if repoStatusJSONFieldFaceIntact(inv) {
			inv.metaAddJSON("total", "0")
			inv.metaAddJSON("dirty", "0")
			inv.metaAddJSON("untracked", "0")
			inv.metaAddStr("count_basis", repoStatusTotalBasis)
		}
		repoStatusAddTotalField(rows, 0)
		if rc := listCmd(inv, stdout, stderr, []string{"head", "branch", "path", "status"}, rows); rc != exitOK {
			return rc
		}
		repoStatusPrintTotal(stdout, inv, 0, 0, sum.dirty, sum.untracked)
		return exitOK
	}
	// 有脏件：退 1（**不是错** —— 「没提交」是状态；要看它是不是错由调用方判）。
	fmt.Fprintf(stderr, "%s: 有 %d 处未提交（退码 1 · 不是错，是状态）\n", progName, len(rows))
	// ★ 缺口 `GAP-20260927-14`（2026-10-14 · 真修）：**件数合计** —— 单仓面此前只有 stderr 那句
	//   人面话，`stdout` 没有、`--json` 也没有。现两面同出、只增不改：
	//   ① `meta.total` = `statusTotal`（**真合计处数** · 与既有的 `meta.count`＝本页处数分开）；
	//   ② `meta.dirty` / `meta.untracked` = 现读式子 `sum` 的两数（与 stderr 那句**同源**，不另立第二份口径）；
	//   ③ 人面 `stdout` 末行一句合计（`--limit` 裁过时另注「本页」）。
	if repoStatusJSONFieldFaceIntact(inv) {
		inv.metaAddJSON("total", strconv.Itoa(statusTotal))
		inv.metaAddJSON("dirty", strconv.Itoa(sum.dirty))
		inv.metaAddJSON("untracked", strconv.Itoa(sum.untracked))
		inv.metaAddStr("count_basis", repoStatusTotalBasis)
	}
	repoStatusAddTotalField(rows, statusTotal)
	if rc := listCmd(inv, stdout, stderr,
		[]string{"head", "branch", "path", "status", "untracked", "mtime", "sha256"}, rows); rc != exitOK {
		return rc
	}
	repoStatusPrintTotal(stdout, inv, statusTotal, len(rows), sum.dirty, sum.untracked)
	return exitFail
}

// ---- 波19 序137 的身份两格 + 共享件提示（`W-56` · `研-禁:211` §六 栗②）------------------------------

// repoIdentityAbsent —— 身份格读不到时的**逐字**占位（不编造、不拿 0 顶替）。
const repoIdentityAbsent = "（读不到）"

// repoUnbornHeadMark —— 空仓（**还没有任何提交**）在 `git status --porcelain=v1 --branch` 首行里的**逐字**标记。
// laneEM：`rev-parse --short HEAD` 失败时拿它把「HEAD 未出生（空仓）」与「git 本身坏了」**分开** ——
// 依据是**同一份 porcelain**（不新开第二次取数口径）：同一次 `git status` 已经成功 ⇒ git 在跑。
const repoUnbornHeadMark = "## No commits yet on "

// repoFace —— 一个**会话面**（一枚会话 = 一棵工作树）在本次查询里的现读。
type repoFace struct {
	root   string
	paths  []string // 该面里「脏 / 未跟踪」的相对路径（式子与单仓面同源）
	unread string   // 非空 = 这一面读不到（照实印 · 不当绿）
}

// repoFileIdentity 算一件的**身份两格**：`mtime`（RFC3339）+ `sha256`（64 位 hex）。
// 只读；读不到（已删 / 不是普通件 / 没权限）⇒ 逐字 `（读不到）`。
func repoFileIdentity(root, rel string) (string, string) {
	full := filepath.Join(root, filepath.FromSlash(rel))
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return repoIdentityAbsent, repoIdentityAbsent
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return st.ModTime().Format(time.RFC3339), repoIdentityAbsent
	}
	sum := sha256.Sum256(b)
	return st.ModTime().Format(time.RFC3339), hex.EncodeToString(sum[:])
}

// repoPorcelainPaths —— 从 `git status --porcelain=v1` 现读取「脏 / 未跟踪」的相对路径。
// ★ 与单仓面那一段**同一个式子**（`strings.TrimSpace(ln[3:])`）⇒ 不另立第二份取路径口径。
func repoPorcelainPaths(out string) []string {
	ps := []string{}
	for _, ln := range strings.Split(out, "\n") {
		if ln == "" || strings.HasPrefix(ln, "## ") || len(ln) < 4 {
			continue
		}
		ps = append(ps, strings.TrimSpace(ln[3:]))
	}
	return ps
}

// repoFaceKey 把面路径归一（解软链 ⇒ 同一棵树的两种写法不会被当成两个面）。
func repoFaceKey(dir string) string {
	if p, err := filepath.EvalSymlinks(dir); err == nil {
		return p
	}
	return filepath.Clean(dir)
}

// repoWorktrees 现读本仓的会话面名单（`git worktree list --porcelain` 的每一棵）。
func repoWorktrees(root string) ([]string, error) {
	out, err := gitRun(root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var wt []string
	for _, ln := range strings.Split(out, "\n") {
		if strings.HasPrefix(ln, "worktree ") {
			wt = append(wt, strings.TrimPrefix(ln, "worktree "))
		}
	}
	return wt, nil
}

// repoFacePaths 读一棵**别的**会话面的脏 / 未跟踪路径集。
// ★ 只读：`--no-optional-locks` ⇒ 连 `git status` 的**索引刷新**都不做（别的会话的树也能安全读）。
func repoFacePaths(dir string) ([]string, error) {
	out, err := gitRunNoLock(dir, "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return nil, err
	}
	return repoPorcelainPaths(out), nil
}

// gitRunNoLock 与 `gitRun` 同形，但走 `--no-optional-locks`（**一个可选锁都不取**）。
func gitRunNoLock(root string, args ...string) (string, error) {
	// 同上：`-c core.quotepath=false` 也落在子命令**之前**（`--no-optional-locks` 在前不影响）。
	cmd := exec.Command("git", append([]string{"--no-optional-locks", "-C", root, "-c", "core.quotepath=false"}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git --no-optional-locks %s：%v（%s）",
			strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// repoPrintShared 出「会话面 N 个」+「共享件提示」（逐件一行 · 带**两个面各自的** `mtime`/`sha256`）。
// 判据三格（**每一格都有成对负控**，见 `cli_repo_status_shared_test.go`）：
//
//	① 同一相对路径在 **≥2 个可读会话面**里同时脏/未跟踪 ⇒ **逐件一行**（名字 + 各面 + 各面的 sha256）；
//	② 只有 1 个可读面 / 两棵树的**不同**路径脏 ⇒ 逐字「**无**」（不许恒出）；
//	③ 有面**读不到** ⇒ 照实点名 + **明写「提示行可能漏」**（不许当绿、也不许拿读不到当「无」）。
func repoPrintShared(stderr io.Writer, faces []repoFace) {
	ok, bad := 0, 0
	for _, f := range faces {
		if f.unread == "" {
			ok++
		} else {
			bad++
		}
	}
	fmt.Fprintf(stderr, "%s: 会话面 %d 个（本仓 + `git worktree list` 的其余工作树 · **只读** · 其余树走 `--no-optional-locks`）\n",
		progName, ok)
	for _, f := range faces {
		if f.unread != "" {
			fmt.Fprintf(stderr, "%s: 会话面读不到：%s（照实 · **不当绿**）：%s\n", progName, f.root, f.unread)
		}
	}
	owner := map[string][]string{}
	for _, f := range faces {
		if f.unread != "" {
			continue
		}
		for _, p := range f.paths {
			owner[p] = append(owner[p], f.root)
		}
	}
	shared := []string{}
	for p, ws := range owner {
		if len(ws) >= 2 {
			shared = append(shared, p)
		}
	}
	sort.Strings(shared)
	if len(shared) == 0 {
		fmt.Fprintf(stderr, "%s: 共享件提示：无（%d 个可读会话面里没有同一相对路径在两处同时脏）\n", progName, ok)
	} else {
		for _, p := range shared {
			ws := owner[p]
			ids := make([]string, 0, len(ws))
			for _, w := range ws {
				_, sh := repoFileIdentity(w, p)
				ids = append(ids, sh)
			}
			fmt.Fprintf(stderr, "%s: ★ 共享件提示：%s —— 在本仓 + %d 棵其余工作树（共 %d 个会话面）里同时脏（%s）\n",
				progName, p, len(ws)-1, len(ws), strings.Join(ws, " · "))
			fmt.Fprintf(stderr, "%s:   各面 sha256：%s ⇒ **多枚会话共享的件**：动笔前记 sha256 · 提交前复检（变了明说一行）\n",
				progName, strings.Join(ids, " ⟷ "))
		}
	}
	if bad > 0 {
		fmt.Fprintf(stderr, "%s: 共享件提示：有 %d 个会话面**读不到** ⇒ 上面那几行**可能漏**（照实 · 不当绿）\n",
			progName, bad)
	}
}

// parsePorcelainBranch —— 解析 `--branch` 的第一行：`main...origin/main [ahead 1]` ⇒ `main`。
func parsePorcelainBranch(s string) string {
	// ★ laneEM：空仓（**还没有任何提交**）时 `git status --branch` 的第一行是
	//   `No commits yet on main` —— 它**不是分支名**，而现读会把它截成 `No` 当分支报（同一种 fail-open 的第二种形态）。
	//   这里**照实返回「读不到」**（空串）⇒ 由调用方既有的占位「（detached / 读不到）」兜住。
	if strings.HasPrefix(s, "No commits yet on ") {
		return ""
	}
	if i := strings.Index(s, "..."); i >= 0 {
		s = s[:i]
	}
	if i := strings.Index(s, " "); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// gitRun 在仓根跑一条只读 git 命令（**只读**：本命令不许写仓 —— 连 `git status` 的索引刷新
// 都由 git 自己决定，命令面不加任何旗标去改这一行为）。
func gitRun(root string, args ...string) (string, error) {
	// ★ `-c core.quotepath=false` 落在**子命令之前**：不带它时 git 把含非 ASCII 的件名转义成
	//   `"\344\270\255.md"` ⇒ 这个名字 os.Stat 打不开、拿去两面对拍也对不上（静默失配）。
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.quotepath=false"}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s：%v（%s）", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// repoHeadAbsent —— HEAD 面读不到那一件时的**逐字**占位（不编造、不拿空串顶替）。
const repoHeadAbsent = "（HEAD 无此件）"

// repoHeadFiles —— 取一件在 **HEAD（已提交态）** 里的版本正文（只读 · 缺口 `GAP-20260928-135`）。
//
// 为什么在这条命令里：两态对照（改前/改后）要拿**已提交版件**到仓外跑，过去只能手搓
// `git show HEAD:<件>`；`repo status` 已逐行报出「哪些件变了 + 它们的现读身份」，
// 补上这一格 ⇒ 同一行即可拿到**两态**（工作树 `sha256` ⟷ HEAD 版正文）。
//
// 口径：走 `git show HEAD:<件>`（`gitRun` · 只读）；件在 HEAD 里没有（未跟踪 / 新件）
// ⇒ 逐字 `repoHeadAbsent`（不编造、不拿空串顶替）；git 跑不动 ⇒ 同一占位（照实）。
func repoHeadFiles(root, rel string) string {
	out, err := gitRun(root, "show", "HEAD:"+rel)
	if err != nil {
		return repoHeadAbsent
	}
	return out
}

// repoStatusTotalBasis —— 「合计」的口径串（照 `script ls` 的 `count_basis` 先例：**数＋口径同出**）。
const repoStatusTotalBasis = "合计=`git status --porcelain=v1` 现读的「脏 / 未跟踪」处数（真源就是 git 那一面 · 不自己比 mtime/sha）"

// repoStatusJSONFieldFaceIntact —— 「这一发走到 `--json` 出口时不会先死在校验上」的判据口
// （＝`listCmd` 里那句 `requireFields` 的**前置**）。为什么要有它：给 `--json` 却不给字段那一档
// 一律死在校验上、包封走**既有**的错误面，而那一面是**冻结读数**（矩阵 must-fail 格
// `repo/status#--json 不给字段` = 2 / 332 字节）⇒ 这一支**一个 meta 键都不加**，
// 免得新面把既有冻结字节推着涨（✗ 不改矩阵、✗ 不放宽任何判据）。
func repoStatusJSONFieldFaceIntact(inv *invocation) bool {
	return inv == nil || !inv.jsonGiven || len(inv.fields) > 0
}

// repoStatusAddTotalField —— 给逐行对象补 item 级**可选字段** `total`（本跑**真合计处数** ·
// 与包封 `meta.total` 同源同值）。走可选字段层（`main.go` 的 `optFields`）：`--json total` 点得出来、
// 逐行真带该键；**不给这一格时输出逐字不变**（`marshalObjectRegistered` 只投影点名的格 ——
// 本函数只往行 map 里多写一个键，不动任何既有输出 / 退码）。
func repoStatusAddTotalField(rows []map[string]string, total int) {
	t := strconv.Itoa(total)
	for _, r := range rows {
		r["total"] = t
	}
}

// repoStatusPrintTotal —— `repo status` 人面那一句合计（**只走 stdout** · `--json` 档不印，机器面走
// `meta.total` / `meta.dirty` / `meta.untracked`）。`--limit` 裁过时 `total` 与 `page` 不同 ⇒ 另注「本页」；
// 干净仓 / 空仓 ⇒ 逐字 `合计 0 处（脏件 0 · 未跟踪 0）`（「空」是一条真读数，不是缺格）。
func repoStatusPrintTotal(stdout io.Writer, inv *invocation, total, page, dirty, untracked int) {
	if inv != nil && inv.jsonGiven {
		return
	}
	if page != total {
		fmt.Fprintf(stdout, "合计 %d 处（本页 %d 处 · 脏件 %d · 未跟踪 %d）\n", total, page, dirty, untracked)
		return
	}
	fmt.Fprintf(stdout, "合计 %d 处（脏件 %d · 未跟踪 %d）\n", total, dirty, untracked)
}
