// family_repo_commit.go —— 提交面（`zerg repo commit` · D3b 第三步 · 缺口-命令面 §九 I4）。
//
// 病征（D3b 逐字）：判据与取证已全在命令面，而**「提交」还走不了命令面** ⇒ 今天的提交靠人/父代理
// 手工敲 `git`，两条纪律（**按文件名暂存** 禁 `git add -A` · **一仓一写入者**）机器判不了。
//
// 本件的口径（照 §九 I4 的形态，不自造）：
//
//	① **按文件名暂存**：逐个 `--file <件>` ⇒ `git add -- <件>…`；出现 `-A` / `--all` / `-a` / `.` / 通配
//	   ⇒ **拒执**（退码 2）。落暂存后**复核暂存清单**：`git diff --cached --name-only` 必须与给的清单
//	   **逐件相同**（多一件/少一件都拒 —— 「顺手带进去」正是这条纪律要防的）。
//	② **过快速档才放行**：真跑先跑 `scripts/gates/precommit-gates.sh --fast`，退码**直通不翻译**
//	   （0 才继续；1 有失败项；2 不给结论）。门禁在**暂存之前**跑 ⇒ 拦下来时索引面**逐字未动**。
//	③ **禁 `--no-verify`**：命令面**一律不接受**（§17.3 铁律④③「AI 不许 --no-verify」）——
//	   在 dispatch 里对**所有**命令拒（不给任何命令开这个口子）。
//	④ **提交信息模板**：题 + 提案/提出者/trace/判据/逐件清单（机器可回读的固定形态，不写自由散文）。
//	⑤ **撞车**：`.git/index.lock` 在 ⇒ 退 `14`（冲突/被占 · §十五.7 ① 与资源不足分开）。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/gitpaths"
)

// repoCommitFields —— `--json` 面的全部字段（K1：机器面先定）。
var repoCommitFields = []string{"head", "files", "staged", "gate_rc", "commit", "message_path", "log_dir"}

// repoCommitOptFields —— `repo commit --json` 的**可选字段层**（`optFields` 体例：登在出口白名单、
// `--json gate_stage` 点得出来，但**不进**上面那份冻结 `fields:` 表 ⇒ 帮助面 / 命令页一行不动）。
// ★ 2026-10-28（两档制）：两格口径 —— `gate_stage`（本笔按哪一档放行：恒 `commit`）＋
// `gate_stage_note`（逐字「本笔只过提交档（快速档 N 步），未过全量档」）。
var repoCommitOptFields = []string{"gate_stage", "gate_stage_note", "reds"}

// repoCommitEmitFields —— `--json` 要投影的字段：**用户点名了就按点名的**（可选字段层
// `gate_stage`/`gate_stage_note` 才点得出来），没点名 = 命令的冻结字段表（与改前逐字同）。
// ★ 为什么必须走这一支：`emitSelected` 是按传进去的那张表渲染的 ⇒ 传死表会让
// `--json gate_stage` 被收下却渲染出别的七格（收下 ≠ 给得出来）。
func repoCommitEmitFields(inv *invocation) []string {
	if len(inv.fields) > 0 {
		return inv.fields
	}
	return repoCommitFields
}

// gitForbiddenStaging —— 暂存面的禁词（**一个都不许出现在 `--file` 里**）：
// 它们都是「一次把**不止一件**东西带进去」的写法，而本命令的纪律就是**逐件点名**。
var gitForbiddenStaging = []string{"-A", "--all", "-a", ".", "./", ":/", "*"}

// cmdRepoCommit —— `zerg repo commit`：按文件名暂存 + 过快速档 + 模板化提交信息。
//
// 两种模式（`Q-104` · 2026-09-23 已拍 = 甲：落 `repo commit --only <路径…>`，**不开顶层 `commit`**）：
//
//	默认模式（今天那一条，**语义一个字不改**）：逐个 `--file <件>` 暂存 ⇒ 索引面必须为空 ⇒ 过快速档 ⇒ 提交；
//	`--only` 模式（新增）：**点名单路径** ⇒ **不 add**（`git commit --only -F <件> -- <路径…>`）⇒
//	  索引面非空是**常态**（别人的暂存件**只许多不许少**）⇒ 被排除件**逐条打印** ⇒ 对拍 + 审计。
func cmdRepoCommit(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 缺口 GAP-20260928-13：未知旗标必须**在读业务旗标之前**具名拒。
	// 反例（改前实测）：`zerg repo commit --confirm=x` 里的 `--confirm` 是 `dev edit` 的旗标，
	// 本命令不认识；解析层把它记进 inv.unknown，但这儿没人看 ⇒ 静默吞掉，
	// 一路走到下面报「要一枚 --message」，把调用方引到完全无关的错处。
	if len(inv.unknown) > 0 {
		fmt.Fprintf(stderr, "%s: `repo commit` 不认识旗标 `%s`（未知旗标）—— 本命令的旗标见 `zerg repo commit --help`\n",
			progName, inv.unknown[0])
		return exitUsage
	}
	files := trimAll(inv.flagVals("--file"))
	only := trimAll(inv.flagVals("--only"))
	removed := trimAll(inv.flagVals("--removed"))
	message := strings.TrimSpace(inv.flagVal("--message"))

	// ★ 档位（缺口 `GAP-20260927-41` ③ · 2026-10-12）：默认走**快速档**；`--no-fast` ⇒ 三种模式一律**全量档**。
	fast := !inv.noFast

	// ① 用法面（在任何盘面动作之前）
	if message == "" {
		inv.setErr("usage", "missing_message", "缺提交信息")
		fmt.Fprintf(stderr, "%s: `repo commit` 要一枚 `--message <题>`（提交信息模板的第一行 = 题）\n", progName)
		return exitUsage
	}
	if len(only) > 0 && len(files) > 0 {
		inv.setErr("usage", "mode_conflict", "`--file` 与 `--only` 是两种模式，不许同时给")
		fmt.Fprintf(stderr, "%s: `--file`（逐件暂存，索引面必须为空）与 `--only`（点名单路径，索引面非空是常态）是**两种模式** ⇒ 同时给退 2\n", progName)
		fmt.Fprintf(stderr, "选一条：`--file <件>…`（默认模式）或 `--only <路径>…`（Q-104 点名单路径模式）\n")
		return exitUsage
	}
	// ★ 缺口 `GAP-20261009-17`（「只撤跟踪」第三模式）：`--removed <路径…>` 与另两种模式互斥。
	if len(removed) > 0 && (len(files) > 0 || len(only) > 0) {
		inv.setErr("usage", "mode_conflict", "`--removed` 与 `--file`/`--only` 是三种模式，不许同时给")
		fmt.Fprintf(stderr, "%s: `--removed`（只撤跟踪：临时索引 = HEAD ＋ 点名件的删除态）与 `--file`/`--only` 是**三种模式** ⇒ 同时给退 2\n", progName)
		fmt.Fprintf(stderr, "选一条：`--file <件>…` / `--only <路径>…` / `--removed <路径>…`\n")
		return exitUsage
	}
	// `--waive <步名>` —— **带审计的显式例外旗标**（`Q-104` 已拍：开）。缺 `--reason` ⇒ 拒（不许「无痕放行」）。
	waive := trimAll(inv.flagVals("--waive"))
	reason := strings.TrimSpace(inv.flagVal("--reason"))
	if len(waive) > 0 && reason == "" {
		inv.setErr("usage", "waive_requires_reason", "`--waive` 必须同时给 `--reason <理由>`")
		fmt.Fprintf(stderr, "%s: `--waive %s` 没带 `--reason <理由>` ⇒ **拒执**（退码 2）\n", progName, strings.Join(waive, " · "))
		fmt.Fprintf(stderr, "口径（`Q-104` 已拍）：例外旗标**带审计**才有意义 —— 不写理由的豁免就是洗白（`T5` 那句的同一口径）\n")
		fmt.Fprintf(stderr, "形态：--waive <步名> --reason <为什么这次可以带账放行>\n")
		return exitUsage
	}
	if len(only) > 0 {
		// `--only` 模式：**不新增对外面**（命令树 +0）—— 就长在 `repo commit` 这一条上（`Q-104` 甲案）。
		return repoCommitOnly(inv, stdout, stderr, only, message, waive, reason)
	}
	if len(removed) > 0 {
		// `--removed` 模式（缺口 `GAP-20261009-17`）：**只撤跟踪** —— 临时索引 = HEAD ＋ 点名件的删除态。
		return repoCommitRemoved(inv, stdout, stderr, removed, message)
	}
	// ★ GAP-20261128-06（实测 2026-11-28）：**`--file` 路径不认 `--waive`，静默忽略比报错更坏。**
	//
	// 病灶：`--waive` 的判定逻辑只写在 `repoCommitOnly`（本文件 1718-1790 · `--only` 路径）。
	// 走 `--file`（默认模式）时 waive 变量被解析、被校验有无 `--reason`，然后**再没人看它** ——
	// 命令不生效、不报错、不提示，用户以为豁免已过，实际门里那一步照样红、照样不提交。
	// 实测代价：2026-11-28 连续三次提交被同一个假红拦下，前两次都在排查「waive 为什么没用」。
	// ⇒ 不认就**明说**：拒执并点名该换哪条路径（豁免不许挂在空气上）。
	if len(waive) > 0 {
		inv.setErr("usage", "waive_unsupported_in_file_mode",
			"`--waive` 只在 `--only` 模式生效，`--file`/`--removed` 模式不支持")
		fmt.Fprintf(stderr, "%s: `--waive %s` **在本模式不生效** ⇒ **拒执**（退码 2）\n", progName, strings.Join(waive, " · "))
		fmt.Fprintf(stderr, "  口径：`--waive` 的判定与「点名的步名 ⟷ 结果表状态列」对拍只实现在 `--only` 路径（`Q-104` 甲案）。\n")
		fmt.Fprintf(stderr, "  ✗ 不许静默忽略：给了例外旗标却不判定，会让「以为放过了、其实没放过」—— 比直接报错难查得多（GAP-20261128-06）。\n")
		fmt.Fprintf(stderr, "  下一步：把 `--file <件>…` 换成 `--only <路径>…`（语义相同：逐个点名，禁 `git add -A`）。\n")
		return exitUsage
	}
	if len(files) == 0 {
		inv.setErr("usage", "missing_file", "缺件名清单")
		fmt.Fprintf(stderr, "%s: `repo commit` 要逐个 `--file <件>` —— **禁 `git add -A`**（§九 M3 纪律：按文件名暂存）\n", progName)
		fmt.Fprintf(stderr, "或走点名单路径模式：`--only <路径…>`（`Q-104`；索引面非空是常态）\n")
		fmt.Fprintf(stderr, "先看脏件：%s repo status\n", progName)
		return exitUsage
	}
	for _, f := range files {
		for _, bad := range gitForbiddenStaging {
			if f == bad {
				inv.setErr("usage", "bulk_staging_forbidden", "禁批量暂存")
				fmt.Fprintf(stderr, "%s: `--file %s` 是**批量暂存**写法 ⇒ 拒执（退码 2）—— 只有**按文件名逐件暂存**才留得下可复核的清单\n", progName, f)
				return exitUsage
			}
		}
		if strings.ContainsAny(f, "*?[") || strings.HasPrefix(f, ":") {
			inv.setErr("usage", "glob_staging_forbidden", "禁通配暂存")
			fmt.Fprintf(stderr, "%s: `--file %s` 含通配/路径规格 ⇒ 拒执（退码 2 · 一次只点名一件件）\n", progName, f)
			return exitUsage
		}
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		inv.setErr("blocked", "not_a_git_repo", "仓根下没有 .git")
		fmt.Fprintf(stderr, "%s: %s 下没有 .git ⇒ 不是 git 工作树（退码 8）\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg repo status（确认这里是 git 工作树）\n")
		return exitBlocked
	}
	// ⑤ 撞车：别人正在写这个仓
	if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); err == nil {
		inv.setErr("conflict", "repo_busy", "另一个 git 进程正在写这个仓")
		fmt.Fprintf(stderr, "%s: `.git/index.lock` 在 ⇒ **被占**（另有 git 进程在写这个仓）—— 退码 14（可等可重来）\n", progName)
		return exitConflict
	}
	// ⑤ **SIGKILL 兜底**：真跑那一趟（`--yes` 且非 `--dry-run`）**开局**先清「过窗 ∧ 无活 pid」的陈旧
	//   物化树。位置两条都卡死：① 在**物化之前**（本轮自己那棵还没建 ⇒ 绝不误删）② 在三种模式的
	//   **任何早退之前** —— 上一趟被 `kill -9` 打死的现场会留下「半截暂存面」，下一趟到「暂存面已经不是
	//   空的」那一档就早退（实测），把扫描放到那之后 ⇒ 孤儿树永远扫不到（那就等于没修）。
	if inv.yes && !inv.dryRun {
		reapStaleMatTrees(root, stderr)
	}
	proposalID := strings.TrimSpace(inv.flagVal("--proposal"))
	by := strings.TrimSpace(inv.flagVal("--by"))
	trace := strings.TrimSpace(inv.flagVal("--trace"))
	criterion := strings.TrimSpace(inv.flagVal("--criterion"))
	msg := commitMessageTemplate(message, proposalID, by, trace, criterion, files)
	// 计划件里的日志落点写**模式**、不写实值：实值带时间戳 ⇒ 同一判据跑两遍不会逐字一致
	// （§九 M11「同一判据跑两遍必须一致」）。真跑那一次才用实值（它落在 `--json` 的结果面里）。
	logDirPattern := filepath.Join(os.TempDir(), "zerg-repo-commit-<YYYYMMDD-HHMMSS>")
	// ★ `logDir` 不在这里拼：真跑那一支（④）用 `os.MkdirTemp` **原子新建**（理由见那里）——
	//   拼在这里建会让上面这一支（`--dry-run`：**零副作用**）也落一个临时目录。

	// ★ 门98（`check-dryrun-yes-conflict-coverage`）调用点粒度：`--dry-run` 与 `--yes` 同给 ⇒ 共享判定
	//   必须在任何盘面动作**之前**跑（同给时先早退/先写 ⇒ `--yes` 被静默吞或 `--dry-run` 被无视）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ② 干跑（默认按三态；`--dry-run` 或确认档不齐都只出计划件）
	if inv.dryRun || !inv.yes {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未暂存、未提交、未跑门禁）")
		fmt.Fprintf(stdout, "  动作     : %s repo commit（按文件名暂存 + **过%s才放行**）\n", progName, gateFace(fast))
		fmt.Fprintf(stdout, "  仓       : %s\n", root)
		fmt.Fprintf(stdout, "  件清单   : %s\n", strings.Join(files, " · "))
		fmt.Fprintf(stdout, "  暂存方式 : git add -- <逐件>（**禁 `git add -A`**）· 暂存后复核 `git diff --cached --name-only` 与清单逐件相同\n")
		fmt.Fprintf(stdout, "  门禁     : bash scripts/gates/precommit-gates.sh%s --outdir %s（**退码直通**：0 才继续）\n", gateFastFlag(fast), logDirPattern)
		// ★ 2026-10-28（两档制 · Mr2109 拍板）：干跑也把**这一笔按哪一档放行**如实打出来 ——
		//   只读判定（不跑门、不写盘）；干跑的退码**不动**（`--dry-run` 仍是唯一返回 0 的那一态）。
		fin := gateFreshnessDryRun(root, stdout)
		tierStage, tierNote := commitTierCells(fin)
		// ⑤ 的**只读**面：计划件如实列出「真跑那一趟会清掉哪些陈旧物化树」（`--dry-run` 零删）。
		//   与 `reapStaleMatTrees` 同源同判据 ⇒ 这里说「将删」的，真跑开局就删那些。
		printMatTreePlan(root, stdout)
		fmt.Fprintf(stdout, "  提交信息 :\n")
		for _, ln := range strings.Split(strings.TrimRight(msg, "\n"), "\n") {
			fmt.Fprintf(stdout, "    | %s\n", ln)
		}
		fmt.Fprintf(stdout, "  出口     : git commit -F <临时件>（**不加 `--no-verify`** —— 命令面一律不接受它）\n")
		if !inv.yes {
			fmt.Fprintf(stdout, "  未执行   : 缺 `--yes` ⇒ 不执行（fail-closed：从不提问）\n")
		}
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			_ = selectJSON(stdout, stderr, inv, inv.path, repoCommitEmitFields(inv), map[string]string{
				"head": "", "files": strings.Join(files, ","), "staged": "", "gate_rc": "",
				"commit": "", "message_path": "", "log_dir": logDirPattern,
				"gate_stage": tierStage, "gate_stage_note": tierNote,
			})
		}
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未跑门禁、未暂存、未提交）")
		// 三态：`--dry-run` 是**唯一会返回 0** 的那一态（§九 M3 C4）；没给 `--dry-run` 而只缺 `--yes`
		// ⇒ 计划件 + 退码 2（fail-closed：从不提问，也不偷偷提交）。
		if !inv.yes && !inv.dryRun {
			fmt.Fprintf(stderr, "%s: `repo commit` 要 `--yes`（D2 档：提交可逆 —— `git reset --soft HEAD~1`）⇒ 缺它不执行\n", progName)
			return exitUsage
		}
		return exitOK
	}

	// ③ 暂存前：索引面必须是空的（不许把「别人已暂存的」顺手提交）
	// ★ 件名**只**经 A1 出口（`core/internal/gitpaths` · C-1）：`FaceDiffCached` = 索引 vs HEAD，
	// argv 逐字 `git -C <仓> diff --cached --name-only -z` ⇒ `-z` 全免疫（真名逐字节）。
	// 旧写法那枚 `-c core.quotepath=false` 只管非 ASCII 一类，且本件 `gitRun` 已自带一枚（重复）；
	// 这不是放宽判据，是把两处读的**同一个东西**（件名）读成同一种形态。
	preEntries, err := gitpaths.List(root, gitpaths.FaceDiffCached)
	if err != nil {
		inv.setErr("blocked", "git_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 读不了暂存面：%v ⇒ 不给结论（退码 8）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：zerg repo status（看暂存面现态）\n")
		return exitBlocked
	}
	if len(preEntries) > 0 {
		inv.setErr("usage", "index_not_empty", "暂存面不是空的")
		fmt.Fprintf(stderr, "%s: 暂存面**已经不是空的**（已暂存：%s）⇒ 拒执（退码 2）：\n",
			progName, strings.Join(entryNames(preEntries), " · "))
		fmt.Fprintf(stderr, "本命令只认「按文件名逐件暂存」这一条路 —— 先把别人的暂存清掉（`git reset`），别让它们混进这次提交\n")
		return exitUsage
	}

	// ③′ **门新鲜度闸**（缺口 `GAP-20260928-194` · 设计稿《流程规则程序化 v1.0》§2.2 的 `A2`/`A5` · §4 第 2 件）：
	//   **提交前**先算当前工作树指纹，再去**现有**门跑结果里找「全链 + 含单测步且通过 + 指纹逐字相符」的一趟；
	//   差任何一条 ⇒ 拒（退码 2）并逐条点名 + 给出该跑的完整真命令。**留痕跳道** = `--allow-stale-gates <理由>`
	//   （缺理由 ⇒ 拒 2；理由非空 ⇒ 真写一笔审计行，落不下痕也不许跳）。
	//   ★ 位置在**快速档之前**：闸判的是**别处那一趟**的产物，与本次要不要再跑快速档无关（快速档照旧跑）。
	// ★ T-06：本笔的计时器（只记账 · 不改判决）—— t0 打在门新鲜度闸之前，gate 段另掐。
	perf := newCommitPerf("file", len(files))
	fresRC, fresInfo := gateFreshnessGate(root, "files", inv, stderr)
	if fresRC != exitOK {
		return fresRC
	}

	// ③′ 公开面页重生（从 .githooks/pre-commit:73-97 搬入 · 门⑦ R2 归零）
	// ★ 2026-12-13（治本：实测「重生循环」——门每次重生页并要求 re-add，带上又因清单不一致被拒，
	//   纯文档提交永久卡死）：重生**自己动过**的页由**本笔一并提交**，不再中止、不再要求用户重来。
	if regenPages := regenPublicFacePages(root, stderr); len(regenPages) > 0 {
		for _, p := range regenPages {
			dup := false
			for _, f := range files {
				if f == p {
					dup = true
					break
				}
			}
			if !dup {
				files = append(files, p)
			}
		}
		fmt.Fprintf(stderr, "%s: 公开面页已自动重生并**并入本笔提交**：%s（%d 件）\n",
			progName, strings.Join(regenPages, " · "), len(regenPages))
	}

	// ④ **逐件暂存 + 复核暂存清单**（缺口 `GAP-20260927-79`：闸取**索引面** ⇒ 物化索引前索引必须
	//   先**含点名件** ⇒ 调序为「先 `git add` 再物化再跑闸」；被拦下时逐件 `git reset` 把索引面复原）。
	// ★ 与旧序（闸在暂存之前）相反的理由：旧序跑闸时索引为空 ⇒ 物化索引只能见 HEAD ⇒ 看不见本次改动。
	addArgs := append([]string{"add", "--"}, files...)
	if _, err := gitRun(root, addArgs...); err != nil {
		inv.setErr("failed", "git_add_failed", err.Error())
		fmt.Fprintf(stderr, "%s: `git add` 失败（逐件暂存）：%v\n", progName, err)
		return exitFail
	}
	postEntries, err := gitpaths.List(root, gitpaths.FaceDiffCached)
	if err != nil {
		inv.setErr("blocked", "git_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 读不了暂存面：%v ⇒ 不给结论（退码 8）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：zerg repo status（看暂存面现态）\n")
		return exitBlocked
	}
	staged := entryNames(postEntries)
	if same, extra, missing := compareFileSets(files, staged); !same {
		inv.setErr("usage", "staged_mismatch", "暂存清单与给的清单不一致")
		fmt.Fprintf(stderr, "%s: **暂存清单与给的清单不一致 ⇒ 拒执**（退码 2）\n", progName)
		if len(extra) > 0 {
			fmt.Fprintf(stderr, "  多出来的：%s\n", strings.Join(extra, " · "))
		}
		if len(missing) > 0 {
			fmt.Fprintf(stderr, "  少了的  ：%s\n", strings.Join(missing, " · "))
		}
		if _, err := gitRun(root, append([]string{"reset", "-q", "--"}, files...)...); err != nil {
			fmt.Fprintf(stderr, "  ⚠ 撤销暂存失败（索引面留在暂存态）：%v\n", err)
		}
		return exitUsage
	}

	// ④′ **物化索引 + 过快速档**（闸取**索引面**：物化树 = 本次要提交的内容）
	// ★ 2026-09-27（缺口 `GAP-20260927-434` · 与 `gate run` 那一支同形）：原来目录名按**秒级**时间戳拼 +
	//   `MkdirAll` 复用同名目录 ⇒ 同一秒内两次提交**共用同一处**日志目录；门禁脚本按 `--outdir` 读回
	//   `results.tsv` 数失败数（`report`）⇒ 后一次会把前一次落的表算成自己的（**陈旧判决回读**：
	//   这一轮没落表时「不许当绿」被旧表绕开）。
	//   改成 `MkdirTemp`：名字前缀带**纳秒**时间戳（给人看的时序）、后缀由它加一段随机串，且**原子新建**
	//   —— 目录必是**本次调用新建的空目录** ⇒ 这一轮没落表就一定读不回（不靠 mtime 一类脆判据，
	//   也不与任何旧目录重名）。`logDirPattern` 不动：它是计划件里的**模式**（§九 M11 同一判据跑两遍必须一致）。
	prefix := "zerg-repo-commit-" + time.Now().Format("20060102-150405.000000000") + "-"
	// ★ 2026-12-08（P0 · 设计稿 v1.7 §4.1）：日志落点从系统临时区（/var/folders · 会被清）迁到
	//   `~/.zerg/state/gates/` —— 失败证据要能事后复查；保留策略见 pruneGateLogDirs。
	gateRoot := filepath.Join(stateDirOf(), "gates")
	if err := os.MkdirAll(gateRoot, 0o755); err != nil {
		// ★ 落点建不出来**不许改退码**（契约：辅助面写失败只出声）⇒ 回落旧临时区照跑。
		fmt.Fprintf(stderr, "%s: ⚠ 建不了门禁日志根 %s（%v）⇒ 回落系统临时区（本趟日志事后可能被清）\n", progName, gateRoot, err)
		gateRoot = osTempRoot()
	}
	logDir, mkErr := os.MkdirTemp(gateRoot, prefix+"*")
	if mkErr != nil {
		inv.setErr("failed", "logdir_failed", mkErr.Error())
		fmt.Fprintf(stderr, "%s: 建不了门禁日志目录 %s：%v\n", progName, filepath.Join(gateRoot, prefix), mkErr)
		return exitFail
	}
	pruneGateLogDirs(gateRoot, logDir) // ★ 200MB / 30 天 / 最近 10 趟永不清 / 失败趟优先；旧注释（缺口 `GAP-20261001-58`：清掉过窗口的旧日志目录；本轮目录 keep 不动 · 见件内 helper）
	// ① 收口：登记已挪进 `materializeInto`（建目录**立刻**登记，覆盖 checkout-index 全程）；
	//   这里只装**回收**，与改前同一条 `defer removeActiveMaterialized()`（信号面另有一份）。
	defer removeActiveMaterialized()
	// ★ 改1（同指纹复用 · 2026-11-05）：fresInfo 已判「同指纹 + 阻断步全 PASS + 结果件在盘」⇒
	//   本笔**直接引用**那一趟，不重跑快速档；审计写「复用 R-xxxx · 指纹」。复用不成立 ⇒ 现跑（下面这条老路）。
	// ★ SD-10（2026-12-08 · 设计稿《提交门减负》§3.4）：**提交前自动补齐派生面**。
	//   病：8 处派生面里 4 处早有生成器，但没人知道该跑哪条 ⇒ 2026-12-07 一夜 19 次被门挡回。
	//   处置：跑一次 `gate check sync-derivations --yes`（它自己逐面执行、单面失败不牵连）。
	//   ★ 不阻断：派生面红由门自己判（这里只把读数打给人看），否则等于又加一道门。
	//   旁路：`ZERG_NO_SYNC=1`（设计稿原写 `--no-sync` 旗标；新旗标要同批改用法串/旗标对拍表/门73
	//   名表四处，本轮先用 env 旁路，旗标随下一版补 —— 已在任务清单 SD-10 里记明偏离）。
	if os.Getenv("ZERG_NO_SYNC") != "1" && !inv.dryRun {
		// ★ 2026-12-08（回归修复）：**只对本仓跑**。
		//   病：提交类用例在**夹具仓**（t.TempDir()）里真跑 `repo commit`，而这条默认 sync 一旦在
		//   夹具里执行，就会去跑 d2/d6/d8 的重生成命令、d5a/d7 的真写面 ⇒ 单个用例跑成 25 分钟超时
		//   （实测 `go test ./cmd/zerg` 卡在第 12 步，子进程 `zerg.test gate check sync-derivations --yes`）。
		//   判据：本仓才有 `scripts/gates/precommit-gates.sh`（夹具仓没有）⇒ 缺它就不补，并明说跳过的理由。
		// ★ 2026-12-08 第二道：**正在 `go test` 里就别跑**（`os.Args[0]` 以 `.test` 结尾）。
		//   实测只有第一道不够：门禁会把整仓物化到 `.zerg-gate-idx-stable/`，那棵树里
		//   `scripts/gates/precommit-gates.sh` 是**在的** ⇒ 用例里的 `repo commit` 照样触发重生成
		//   （单个用例从秒级涨到 20+ 分钟、还写了物化树外的文件）。
		if strings.HasSuffix(os.Args[0], ".test") {
			fmt.Fprintf(stderr, "%s: 跳过派生面补齐（正在 go test 里：%s）\n", progName, filepath.Base(os.Args[0]))
		} else if _, statErr := os.Stat(filepath.Join(root, "scripts", "gates", "precommit-gates.sh")); statErr != nil {
			fmt.Fprintf(stderr, "%s: 跳过派生面补齐（不是本仓：缺 scripts/gates/precommit-gates.sh）\n", progName)
		} else if self, err := os.Executable(); err == nil {
			fmt.Fprintf(stderr, "%s: 先补齐派生面（sync-derivations · 不阻断）\n", progName)
			syncCmd := exec.Command(self, "gate", "check", "sync-derivations", "--yes")
			syncCmd.Stdout = stderr
			syncCmd.Stderr = stderr
			if err := syncCmd.Run(); err != nil {
				fmt.Fprintf(stderr, "%s: 派生面补齐未全绿（%v）—— 不阻断，由门自己判\n", progName, err)
			}
		}
	}

	reuse := fresInfo.Reuse && fast
	gtRC := exitOK
	if reuse {
		fmt.Fprintf(stderr, "%s: 门禁**复用** %s · 指纹 %s —— 同指纹最近一趟全绿（%s）⇒ 本笔不重跑快速档\n",
			progName, fresInfo.ReuseID, short16(fresInfo.ReuseFP), fresInfo.ReuseDir)
	} else {
		perf.gateStart()
		matRoot, mErr := materializeIndex(root)
		if mErr != nil {
			// ★ 信号面收尾把物化子进程停掉 ⇒ 与改前同一条判词：人打断 = `130`（§九 M8），
			//   不报「物化失败 · 退码 8」（那不是失败，是有人在打断这一趟）。
			if errors.Is(mErr, errMatFillStopped) {
				return exitInterrupted
			}
			inv.setErr("blocked", "index_materialize_failed", mErr.Error())
			fmt.Fprintf(stderr, "%s: **物化索引失败：%v ⇒ 不给结论（退码 8 · 绝不静默回落到工作树面）**\n", progName, mErr)
			if rc := resetStagedPaths(root, files, stderr); rc != exitOK {
				fmt.Fprintf(stderr, "%s: ⚠ 索引面复原失败 ⇒ 逐件暂存仍在：%s\n", progName, strings.Join(staged, " · "))
			}
			fmt.Fprintf(stderr, "下一步：zerg repo uncommitted（看索引面与工作树的差）\n")
			return exitBlocked
		}
		gtRC, err = runFastGate(root, matRoot, logDir, fast, stderr)
		if err != nil {
			inv.setErr("failed", "gate_run_failed", err.Error())
			fmt.Fprintf(stderr, "%s: 跑不动门禁脚本：%v\n", progName, err)
			return exitFail
		}
		if gtRC != exitOK {
			// **不给结论 ≠ 绿**：门禁 1（有失败项）/ 2（不给结论）都拦 ⇒ 退码直通；**被拦下 ⇒ 索引面复原**。
			restored := resetStagedPaths(root, files, stderr) == exitOK
			if gtRC == exitFail {
				inv.setErr("failed", "gate_failed", "快速档有失败项")
			} else {
				inv.setErr("usage", "gate_blocked", "快速档不给结论")
			}
			if !restored {
				inv.setErr("failed", "unstage_failed", "被拦下但索引面复原失败")
				writeBlockedReceipt(message, "file", files, logDir, gtRC, stderr)
				emitRedsJSON(stdout, inv, logDir)
				fmt.Fprintf(stderr, "%s: **快速档没过（rc=%d · 索引面）⇒ 不提交**（⚠ 索引面复原失败 ⇒ 逐件暂存仍在 · 日志 %s）\n", progName, gtRC, logDir)
				return gtRC
			}
			writeBlockedReceipt(message, "file", files, logDir, gtRC, stderr)
			emitRedsJSON(stdout, inv, logDir)
			fmt.Fprintf(stderr, "%s: **快速档没过（rc=%d · 索引面）⇒ 不提交**（索引面与工作树逐字未动 · 日志 %s）\n", progName, gtRC, logDir)
			fmt.Fprintf(stderr, "复核：%s gate run --fast --outdir %s\n", progName, logDir)
			return gtRC
		}
		fmt.Fprintf(stderr, "%s: 快速档 rc=0 ✓（**索引面** · 日志 %s）⇒ 放行本次提交\n", progName, logDir)
	}
	if p, perr := issuePrecommitPass(root, "", logDir); perr == nil {
		precommitPassPath = p
		defer os.Remove(p)
		fmt.Fprintf(stderr, "%s: 已发钩子通行证（单次 · 600s）⇒ 钩子不再重复跑快速档\n", progName)
	}

	// ★ 2026-12-12（G1 审阅：门82 结构性永绿）：`core.hooksPath` 断链时 `.githooks/pre-commit` **根本不跑**
	//   ⇒ 门82 永远观测不到自己的红态，而 `git commit` 会静默绕过**全部**钩子门。
	//   治法：把判据前移到本命令（这里才观测得到），提交之前先确认钩子确实挂上。
	if hp, _ := gitRun(root, "config", "--get", "core.hooksPath"); strings.TrimSpace(hp) != ".githooks" {
		inv.setErr("blocked", "hooks_path_unset", "core.hooksPath 未挂 .githooks（提交会绕过钩子门）")
		fmt.Fprintf(stderr, "%s: **钩子未挂载**（core.hooksPath=%q ≠ %q）⇒ 拒提交；先 `git config core.hooksPath .githooks`\n",
			progName, strings.TrimSpace(hp), ".githooks")
		return exitFail
	}

	// ⑥ 提交（信息走临时件 ⇒ 不经过 shell 转义；**不加 `--no-verify`**）
	msgPath := filepath.Join(logDir, "commit-message.txt")
	if err := os.WriteFile(msgPath, []byte(msg), 0o600); err != nil {
		inv.setErr("failed", "message_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 提交信息临时件写不了：%v\n", progName, err)
		return exitFail
	}
	rc := runGitCommit(root, msgPath, stdout, stderr)
	if rc != exitOK {
		inv.setErr("failed", "commit_rejected", "提交被拦")
		fmt.Fprintf(stderr, "%s: 提交未落地（rc=%d）—— 索引面留在暂存态，逐件已暂存：%s\n",
			progName, rc, strings.Join(staged, " · "))
		return rc
	}
	head, _ := gitRun(root, "rev-parse", "--short", "HEAD")
	head = strings.TrimSpace(head)
	// ★ 「轮 = 一笔提交」：一笔提交落一页回执（缺口 `GAP-20261005-16`）—— 只出声，不改判决。
	writeCommitReceipt(message, head, "file", files, by, stderr)

	// ⑦ 审计（两档制 · Mr2109 2026-10-28 拍板）：每笔提交都要在审计里留下「本笔按哪一档放行」这一格。
	// ★ 本模式（按文件名暂存）过去**不写** commit 审计行（`--only`/`--removed` 两模式写）⇒ 就地补上：
	//   两档制的口径若只在只两处留痕，第三处就成了「口径不可核的那条路」（append-only · 只记账 · 不改判决）。
	{
		auditPath := commitAuditPath()
		line := commitAuditLine{At: time.Now().Format(time.RFC3339), Event: "commit", By: by, Mode: "file",
			Only: staged, GateRC: 0, Head: head, Commit: head, AuditPath: auditPath}
		line.GateStage, line.GateStageNote = commitTierCells(fresInfo)
		// ★ 改1（只追加）：复用/现跑 · 路径 · 指纹 · （现跑时的）三态判词。
		line.GateReuse, line.GateReuseRun, line.GateReuseFP, line.GateReuseWhy = commitReuseCells(fresInfo, reuse, logDir)
		if aerr := appendCommitAudit(auditPath, line); aerr != nil {
			fmt.Fprintf(stderr, "%s: ⚠ 审计落不下（%s）：%v —— 判决照旧（本行只记账）\n", progName, auditPath, aerr)
		}
	}
	// ★ T-06：性能台账（追加一行 · 落不下只告警 —— 本笔判决/退码一字不动）
	{
		gm := "现跑"
		if reuse {
			gm = "复用"
		}
		writeCommitPerf(stderr, perf.done(head, gm, gtRC, logDir))
	}
	tierStage, tierNote := commitTierCells(fresInfo)
	row := map[string]string{
		"head": head, "files": strings.Join(files, ","), "staged": strings.Join(staged, ","),
		"gate_rc": "0", "commit": head, "message_path": msgPath, "log_dir": logDir,
		"gate_stage": tierStage, "gate_stage_note": tierNote,
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, repoCommitEmitFields(inv), row)
	}
	for _, f := range staged {
		fmt.Fprintln(stdout, f)
	}
	fmt.Fprintf(stderr, "%s: 已提交 %s（%d 件 · 快速档 rc=0 · 提交信息 %s）\n", progName, head, len(staged), msgPath)
	return exitOK
}

// regenPublicFacePages —— 从 .githooks/pre-commit:73-97 搬入（门⑦ R2 归零）。
// 五步：① gen-cli-reference --emit ② pending→publish ③ 逐行过滤 ④ check-public-face-commands --refresh ⑤ git diff 判改动。
// 裸仓守卫：bin/zerg 不存在时整段跳过（与 hook 原来的 if [ -x ... ] 同口径）。
func regenPublicFacePages(root string, stderr io.Writer) []string {
	// ★ 判据（GAP-20261211-02 治本）：**比"重生前 vs 重生后"，不比 HEAD**。
	//   旧实现用 `git diff --quiet` 判「重生有没有改页」—— 但用户本来就可能改了这两页
	//   （例如本批新增命令的行），差值永不为空 ⇒ 每轮必中止 ⇒ `--file`/`--only`/`git add-A`
	//   三条路互相打死。正确的问法是「这次重生**自己**有没有动过页」。
	pages := []string{"publish/docs/CLI.zh-CN.md", "publish/docs/CLI.en.md"}
	before := make([][]byte, len(pages))
	for i, p := range pages {
		if b, err := os.ReadFile(filepath.Join(root, p)); err == nil {
			before[i] = b
		}
	}

	self, err := os.Executable()
	if err != nil {
		return nil
	}
	binZerg := filepath.Join(root, "bin", "zerg")
	if _, err := os.Stat(binZerg); err != nil {
		return nil
	}

	// ① 重生 CLI 参考页（脏树只落 dist/pending-docs/）
	cmd1 := exec.Command(self, "gate", "check", "gen-cli-reference", "--emit")
	cmd1.Stdout = stderr
	cmd1.Stderr = stderr
	_ = cmd1.Run()

	// ②③ 把 pending 拷到 publish + 逐行过滤（保留权限 0644）
	pendingDir := filepath.Join(root, "dist", "pending-docs")
	publishDir := filepath.Join(root, "publish", "docs")
	rePending := regexp.MustCompile(`^> pending[:：]`)
	reVersion := regexp.MustCompile(`^zerg [0-9]+\.[0-9]+\.[0-9]+`)
	for _, f := range []string{"CLI.zh-CN.md", "CLI.en.md"} {
		src := filepath.Join(pendingDir, f)
		dst := filepath.Join(publishDir, f)
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		var filtered []string
		for _, line := range strings.Split(string(data), "\n") {
			if rePending.MatchString(line) || reVersion.MatchString(line) {
				continue
			}
			filtered = append(filtered, line)
		}
		_ = os.WriteFile(dst, []byte(strings.Join(filtered, "\n")), 0o644)
	}

	// ④ 刷 counts 三处锚点
	cmd4 := exec.Command(self, "gate", "check", "check-public-face-commands", "--refresh")
	cmd4.Stdout = stderr
	cmd4.Stderr = stderr
	_ = cmd4.Run()

	// ⑤ 返回**本次重生自己动过**的页（与 HEAD 的差不算）⇒ 由调用方并入本笔提交。
	var changed []string
	for i, p := range pages {
		now, err := os.ReadFile(filepath.Join(root, p))
		if err != nil || !bytes.Equal(before[i], now) {
			changed = append(changed, p)
		}
	}
	return changed
}

// commitMessageTemplate —— 提交信息的**模板**（机器可回读的固定形态；自由散文不进这个面）。
func commitMessageTemplate(title, proposal, by, trace, criterion string, files []string) string {
	var b strings.Builder
	b.WriteString(title + "\n\n")
	if proposal != "" {
		fmt.Fprintf(&b, "提案: %s\n", proposal)
	}
	if by != "" {
		fmt.Fprintf(&b, "由: %s\n", by)
	}
	if trace != "" {
		fmt.Fprintf(&b, "trace: %s\n", trace)
	}
	if criterion != "" {
		fmt.Fprintf(&b, "判据: %s\n", criterion)
	}
	fmt.Fprintf(&b, "件: %s\n", strings.Join(files, " · "))
	fmt.Fprintf(&b, "门禁: 快速档 rc=0（scripts/gates/precommit-gates.sh --fast）\n")
	return b.String()
}

// osTempRoot —— 临时根的**注入缝**（件⑤ · 2026-09-29 提速第一批：测试夹具不得污染真临时根）。
// 优先 ZERG_TMP_ROOT（测试/夹具置它 ⇒ t.TempDir()），否则退回 os.TempDir()（生产行为逐字不变）。
func osTempRoot() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_TMP_ROOT")); d != "" {
		return d
	}
	return os.TempDir()
}

// ── 日志目录的**有界回收**（缺口 `GAP-20261001-58` · 提交面）──────────────────────────────
//
// 病灶：本命令每次真跑都 `os.MkdirTemp` 建一枚 `zerg-repo-commit-*` 日志目录（`/private/var/tmp`
// 泄漏的主源之一 —— 该缺口记 2797 枚），从来没人删。
//
// 为什么**不能**照同族「建完就 `defer os.RemoveAll`」（`family_gate_bench.go` / `family_gate_run_step.go`
// 那一形态）：本目录是**输出契约的一部分** —— `--json` 的 `log_dir` / `message_path` 两格逐字指向它，
// 失败面那句「复核：… --outdir <logDir>」也要人在**函数返回之后**照它复跑 ⇒ 当场删＝契约报废
// （`gate run --step` / `gate bench` 的自建目录不进任何契约，故它们能当场删；本命令不能）。
// 故改为**有界保留**：每建一枚新目录，顺手清掉**过窗口**的旧目录（best-effort：删不掉只忽略，
// 绝不影响本轮判决，也绝不碰 `keep`＝本轮新目录）。窗口取值照回仓内同类先例
// （`family_gap.go` 的 `gapPoolTTLDays` 体例：TTL 常量 + `time.Now().Add(-TTL)` 截止）。
const repoCommitLogTTL = 24 * time.Hour

// pruneRepoCommitLogDirs —— 回收**过窗口**的 `zerg-repo-commit-*` 日志目录。
//
// Deprecated: 2026-12-08 起三处落点（缺省 / `--only` / `--removed`）全部改走 `pruneGateLogDirs`
// （200MB / 30 天 / 最近 10 趟永不清 / 失败趟优先），本函数**零调用方**。保留只为不删历史判据件
// （`repo_commit_test.go` 仍钉着它的 TTL 行为）；新代码 ✗ 再用它 —— 它只有 24h TTL，会把
// 失败证据一起扫掉。
//
// 只动四处能确定的东西：① `root` 下、② 名字前缀 `zerg-repo-commit-`、③ `mtime` 早于截止、
// ④ 且**不是** `keep`（本轮新目录）；**符号链接天然跳过**（`DirEntry.IsDir()` 是 lstat 语义）。
// 任一步读不到/删不掉一律忽略 —— 本函数**不改判决、不改退码、不改任何输出**。
func pruneRepoCommitLogDirs(root, keep string) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cut := time.Now().Add(-repoCommitLogTTL)
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "zerg-repo-commit-") {
			continue
		}
		p := filepath.Join(root, e.Name())
		if p == keep {
			continue
		}
		fi, err := e.Info()
		if err != nil || fi.ModTime().After(cut) {
			continue
		}
		_ = os.RemoveAll(p)
	}
}

// pruneGateLogDirs —— 门禁日志保留（2026-12-08 拍板 · 按实测定，不按趟数）。
//
// 三条同时管、先到先删：
//   - 总量 ≤ 200MB（实测快速档 448–580K/趟）
//   - 30 天时间窗
//   - **最近 10 趟永不清**（本趟 keep 也不清）
//
// 同窗内**先删成功趟**：失败证据优先留（查账只查失败；成功趟只用于对比同名步 rc）。
func pruneGateLogDirs(root, keep string) {
	const (
		maxBytes = int64(200) << 20
		ttl      = 30 * 24 * time.Hour
		keepN    = 10
	)
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	type dirInfo struct {
		path   string
		mod    time.Time
		size   int64
		failed bool
	}
	var dirs []dirInfo
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "zerg-repo-commit-") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		d := dirInfo{path: filepath.Join(root, e.Name()), mod: fi.ModTime()}
		d.size = gateDirSize(d.path)
		d.failed = gateDirHasFail(d.path)
		dirs = append(dirs, d)
	}
	if len(dirs) == 0 {
		return
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].mod.After(dirs[j].mod) })
	cut := time.Now().Add(-ttl)
	var total int64
	for _, d := range dirs {
		total += d.size
	}
	// 从最旧往新删：
	//   · **超 30 天一律删**（时间窗不受 keepN 保护 —— 否则只剩 3 趟时 30 天规则形同虚设）
	//   · **按体积删时只动第 11 趟及更旧的**（最近 10 趟永不清）
	//   · **失败趟优先保留**：同样超体积时先删成功趟；成功趟删完仍超限，才轮到失败趟。
	//     ★ 2026-12-08（实测）：原实现只算出 `d.failed` 就再没用过 ⇒ 这条规则等于没做
	//     （设计稿 §4.1 第四条、任务清单 T3 判据都写着它）。两趟都受 keepN 保护，不受 TTL 保护。
	var overSz []int // 命中体积规则的下标（从旧到新）
	removed := map[int]bool{}
	for i := len(dirs) - 1; i >= 0; i-- {
		if dirs[i].path == keep {
			continue
		}
		if !dirs[i].mod.Before(cut) && total > maxBytes && i >= keepN {
			overSz = append(overSz, i)
		}
	}
	// 先删成功趟，再删失败趟（同一目标：把 total 压回上限内）
	for _, pass := range []bool{false, true} {
		for _, i := range overSz {
			if total <= maxBytes {
				break
			}
			d := dirs[i]
			if d.failed != pass {
				continue
			}
			if _, done := removed[i]; done {
				continue
			}
			if err := os.RemoveAll(d.path); err == nil {
				total -= d.size
				removed[i] = true
			}
		}
	}
	// 时间窗单独一趟：超 TTL 的一律删（不受 keepN / failed 保护）
	for i := len(dirs) - 1; i >= 0; i-- {
		d := dirs[i]
		if d.path == keep || removed[i] {
			continue
		}
		if d.mod.Before(cut) {
			_ = os.RemoveAll(d.path)
		}
	}
}

// gateDirSize —— 目录总字节（读不动按 0 算，✗ 阻断清理）
func gateDirSize(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// gateDirHasFail —— 该趟里有没有失败/不给结论的步（照 results.tsv 首列判；读不到 ⇒ 当成功趟）
func gateDirHasFail(p string) bool {
	b, err := os.ReadFile(filepath.Join(p, "results.tsv"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "FAIL\t") || strings.HasPrefix(line, "BLOCKED\t") {
			return true
		}
	}
	return false
}

// ═══════════ 提交闸取「索引面」：物化索引（缺口 `GAP-20260927-79` · 2026-10-08）═══════════
//
// 病根（现读坐实）：提交闸对**工作树**取证而非**索引面** —— 31/31 快档步内容面取自工作树、0/31
// 取自索引 ⇒ **未跟踪件 / 未暂存件会替提交者变绿**（假绿）。
//
// 修法（逐字照 want）：跑闸前 `git checkout-index -a -f --prefix=<仓外同级临时目录>/` **物化索引**，
// 再以 `ZERG_GATE_REPO_ROOT=<该目录>` 跑闸（`scripts/gates/precommit-gates.sh:196` 的**专用旋钮** ——
// 本件零改闸脚本）。★ 明确**排除 `git archive HEAD`**：HEAD ≠ 索引 ⇒ 对 HEAD 取证同样会给假绿。
//
// ★ 物化树里补一枚 `.git` 符号链接（指向真仓 `.git`）：门82（hooksPath 挂载链）等**依赖 `.git`**
// 的步在物化树里跑 —— 没有 `.git` 时 `git config --local core.hooksPath` 读不到 ⇒ 判红（实测）。
// 门禁步全体只读 ⇒ 只读共享真 `.git`，不写仓。移除时**先摘链接再删目录**（`os.RemoveAll` 不跟链，
// 但显式摘更稳）。物化失败 ⇒ 调用方按**不给结论**（退 8）处置，绝不静默回落到工作树面。
//
//	★ 另补一枚 `bin` 符号链接（→ 真仓 `bin/`）：`bin/` **未跟踪** ⇒ 物化树里没有它，而门跑面有
//	**依赖已建制品**的步（矩阵两档档位判据 / `check-gap-ledger-view` 导出器守卫）⇒ 缺它假红；
//	同 `.git` 那条（依赖非索引件就补链）。
func materializeIndex(root string) (string, error) {
	return materializeInto(root, func(dir string) error {
		prefix := dir + string(os.PathSeparator)
		// ★ 这一支走 `gitRunTracked`（同 argv 同输出）：子进程要登记进 `matFillCmd`，信号面
		//   才能「先停子进程、再摘树」（否则 `RemoveAll` 与它赛跑 ⇒ 树被填回来，实测）。
		if _, err := gitRunTracked(root, "checkout-index", "-a", "-f", "--prefix="+prefix); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join(root, ".git"), filepath.Join(dir, ".git")); err != nil {
			return err
		}
		// ★ 再补一枚 `bin` 链接（→ 真仓 `bin/`）—— 与 `.git` 同一条理由，且**必须**补：
		//   `bin/` **未被 git 跟踪** ⇒ 物化树（只含索引里的件）里**没有它** ⇒ 门跑面里**依赖已建制品**的步
		//   会假红：`core: 受影响包 go test` 的两档矩阵判据（`cli_matrix_test.go` 以「仓根有没有 `bin/`」
		//   定 local/public 档 —— 物化树缺 `bin/` ⇒ 被判成公开面档 ⇒ 7 条两档格全判不过）与
		//   `check-gap-ledger-view --self-test`（导出器在盘守卫拿 `<root>/bin/zerg` ⇒ 缺它整片 rc=2）。
		//   实测：物化树给 `bin` 链接后，两层 go 测试面全绿；`bin/` 本就没建（真仓没建过）= 缺件，照旧由门跑
		//   按缺件处置 ⇒ 不建链接。
		if st, err := os.Stat(filepath.Join(root, "bin")); err == nil && st.IsDir() {
			if err := os.Symlink(filepath.Join(root, "bin"), filepath.Join(dir, "bin")); err != nil {
				return err
			}
		}
		return nil
	})
}

// matCleanupBusy —— **正在跑的 `removeMaterialized` 计数**。
// ★ 为什么需要它（实测 · 2026-10-29，本单最后一次修）：信号面与主 goroutine 会**并发**收尾 ——
// 主 goroutine 那边 `materializeInto` 的失败支先 `discardMaterialized`（它一 `unregister`，登记位就空了），
// 信号面这一轮于是「无树可删」直接返回 ⇒ `os.Exit(130)` 把主 goroutine **删到一半的 `RemoveAll`
// 打断**（实测：4 万件里残留 85 件）。所以信号面必须等到「没有正在跑的删除」才许退出。
var matCleanupBusy int32

// removeMaterialized —— 自回收物化树（先摘 `.git` / `bin` 两枚链接再删目录）。
//
// ★ 三次小退避（实测 · 2026-10-29）：信号面先停子进程再删，但 `rmdir` 仍可能撞上「子进程刚建的
// 末一截条目 / 仍有打开的句柄」⇒ 内容删净、**只留一只空目录**（macOS 实测）。退 50ms 再删一次
// 能收口；三次还不行 ⇒ 放弃（下一趟开局 `reapStaleMatTrees` 按窗口兜底，绝不在收尾里死等）。
func removeMaterialized(dir string) {
	if dir == "" {
		return
	}
	atomic.AddInt32(&matCleanupBusy, 1)
	defer atomic.AddInt32(&matCleanupBusy, -1)
	for i := 0; i < 3; i++ {
		_ = os.Remove(filepath.Join(dir, ".git"))
		_ = os.Remove(filepath.Join(dir, "bin"))
		_ = os.RemoveAll(dir)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ── 物化树的**登记 / 有界回收**（2026-10-29 · 物化树泄漏单）──────────────────────────────
//
// 病灶（实测清单 · 仓同级残留 12 棵 `.zerg-gate-idx-*` ≈ 2.26 GB · 无一条硬链）：五个独立成因，
// 本块逐条对位（每个都足以单独造成一棵漏树）：
//
//	① **登记窗口**（本块 `materializeInto`）：旧形态在 `materializeIndex` **返回之后**才
//	   `setActiveMatRoot` ⇒ 整个 `checkout-index`（实测 3s–6m58s）**未登记** ⇒ 那一段里被打断
//	   （`SIGTERM` 走 `os.Exit`、**不跑 defer**）就地漏一棵 —— 那 5 棵「物化耗时恒 6m55s–6m58s、
//	   缺 `.git` 链接」就是死在这个窗口里，正是 `fill` 跑到一半的形态。修法只有一句：
//	   **建目录之后立刻登记**，登记覆盖 `fill` 全程。
//	② **落点**（本块注释 + `scanMatTrees` 的两处扫描面）：树落在**持久卷**（`filepath.Dir(root)` =
//	   仓同级），而同趟日志走 `osTempRoot()` ⇒ 日志有回收、树没有。
//	   ★ **不把落点改成 `osTempRoot()`** —— 实测依赖面（改前逐件 grep 过）：`check_dangling_refs` /
//	   `check_lineref_limit` / `check_pending_decisions` / `check_anchor_uniqueness` / `who_references` /
//	   `family_script_inventory` 六处都按 `filepath.Join(filepath.Dir(root), "Zerg-内部文档")` 解**文档树**
//	   ⇒ 树一挪进 TMPDIR，这些步就去找 `<TMPDIR>/Zerg-内部文档`（不存在）⇒ 七道假红；`superseded` 的
//	   `.zerg-gate-idx-*` 判定面（`check_wired_scripts` / `skills_refs_dangling` / 门74）则是按**名字
//	   前缀**认树，与落点无关。故落点**一字不动**，改在三条路径上都回收：
//	   正常收口（调用方 `defer removeActiveMaterialized`）· 出错（`materializeInto` 就地 `discard`）·
//	   信号（`main.go` 的信号处理器 → `removeActiveMaterialized`，与改前同一条）。
//	③ **reaper 认前缀**（本块 `scanMatTrees` / `reapMatTrees`）：`pruneRepoCommitLogDirs` 只认
//	   `osTempRoot()` 下的 `zerg-repo-commit-`；树的前缀从来没人认 ⇒ 本块新增一枚认
//	   `.zerg-gate-idx-` 的扫描面，**只删「超过窗 ∧ 无活 pid」**。
//	⑤ **SIGKILL 兜底**（本块 `reapStaleMatTrees`）：`kill -9` 捕不到 ⇒ 下一趟提交**开局**先扫一遍。
//
// 活 pid 从哪儿来：树里**不能**放标记件（会替提交者造出一枚「未跟踪件」⇒ 门假红），故登记时在
// `osTempRoot()/zerg-matroot-claims/<树名>.pid` 落一枚**旁挂**声明件（内容 = pid），摘树时同删。
// 旁挂件落不下 / 跨 session 看不见 ⇒ 只少一层保护，**窗口判据仍兜**（见 `matTreeTTL`）。
var activeMatRootMu sync.Mutex

// activeMatRoots —— 当前**在飞**的物化树集合（`setActiveMatRoot` 登记 / `removeActiveMaterialized` 全摘）。
// ★ 旧形态是**单槽**（`activeMatRoot string`）：两条路径同时物化时后登记的会把先登记的挤掉 ⇒
//
//	先那棵**永不被摘**（这也是泄漏的一个独立成因）。集合化后取消这个上限。
var activeMatRoots = map[string]struct{}{}

// matRootPrefix —— 物化树名字前缀（`os.MkdirTemp` 的模式串逐字同源 ⇒ 扫描面与之同源）。
const matRootPrefix = ".zerg-gate-idx-"

// matRootClaimsDir —— 旁挂 pid 声明件的目录（走 `osTempRoot()`：与日志同盘、随临时根一起被清）。
func matRootClaimsDir() string { return filepath.Join(osTempRoot(), "zerg-matroot-claims") }

// matRootClaimPath —— 某棵树的旁挂声明件路径（树名当文件名，`.pid` 后缀）。
func matRootClaimPath(tree string) string {
	return filepath.Join(matRootClaimsDir(), filepath.Base(tree)+".pid")
}

// setActiveMatRoot —— 登记在飞的物化树（摘完由 `removeActiveMaterialized` 置空）。
// ★ `materializeInto` 在**建目录之后立刻**调它（①的修法）；既有调用点照旧可用（同义）。
func setActiveMatRoot(dir string) {
	if dir == "" {
		return
	}
	activeMatRootMu.Lock()
	activeMatRoots[dir] = struct{}{}
	activeMatRootMu.Unlock()
	// 旁挂声明件（best-effort：落不下只少一层保护 —— 窗口判据仍兜）。
	// ★ 只给物化树建声明件：本函数也被 publish verify 的工作区复用，别把无关目录写进这一面。
	if !strings.HasPrefix(filepath.Base(dir), matRootPrefix) {
		return
	}
	if err := os.MkdirAll(matRootClaimsDir(), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(matRootClaimPath(dir), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
}

// unregisterActiveMatRoot —— 摘掉**单棵**登记（连同旁挂声明件）。
func unregisterActiveMatRoot(dir string) {
	if dir == "" {
		return
	}
	activeMatRootMu.Lock()
	delete(activeMatRoots, dir)
	activeMatRootMu.Unlock()
	_ = os.Remove(matRootClaimPath(dir))
}

// matRootRegistered —— 这棵是否**本进程**登记在飞。
func matRootRegistered(dir string) bool {
	activeMatRootMu.Lock()
	_, ok := activeMatRoots[dir]
	activeMatRootMu.Unlock()
	return ok
}

// ── 物化**子进程**的在飞登记（信号面收尾的顺序问题）─────────────────────────────
//
// 病灶（实测 · 2026-10-29 · 本单）：`git checkout-index` 是**子进程**。zerg 收到 `SIGTERM` 时，
// `main.go` 的信号处理器 `os.Exit(130)` 之前先调 `removeActiveMaterialized()` ⇒ `RemoveAll` 与
// **还在往树里写的子进程**赛跑 ⇒ 子进程把刚删掉的树**又填回来**（实测：删完 40001 件全回来了，
// 只剩一棵"完整"的孤儿树 —— 正是清单里那 5 棵的形态）。
//
// 故收尾顺序必须改为 **先停子进程、再摘树**：`SIGTERM` → 宽限（`childKillGrace`）→ `SIGKILL`，
// 与 `main.go::cancelRunningChild` 同一段先例（GNU `timeout -k` / lefthook `Cancel`）。
var (
	matFillMu   sync.Mutex
	matFillCmd  *exec.Cmd
	matFillDone chan struct{}
)

// matFillStopGrace —— 停物化子进程的宽限（变量：判据件可压短）。
var matFillStopGrace = 2 * time.Second

// matFillStopReq —— 信号面**已要求停**物化子进程（`stopMatFillChild` 置位）。
// 它把「子进程被杀」翻成一句确定的判词：`errMatFillStopped`。
var matFillStopReq int32

// errMatFillStopped —— 物化子进程**被人为停掉**（信号面收尾）⇒ 调用方按 §九 M8 退 `130`，
// **不按**「物化失败 · 退码 8」报（那不是失败，是有人在打断这一趟）。改前这一格是信号处理器
// 独占的 `130`；现在主 goroutine 也会看到子进程的死，不翻成这句就会退成 8（实测竞态）。
var errMatFillStopped = errors.New("物化子进程被停（信号面收尾）")

// gitRunTracked —— 与 `gitRun`（`family_repo.go:622`）**同 argv 同输出形态**，唯一差别是把
// 子进程登记进 `matFillCmd`（信号面据此先停它）。只给 `checkout-index` 这一支用。
func gitRunTracked(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.quotepath=false"}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	done := make(chan struct{})
	matFillMu.Lock()
	matFillCmd, matFillDone = cmd, done
	matFillMu.Unlock()
	err := cmd.Run()
	matFillMu.Lock()
	matFillCmd, matFillDone = nil, nil
	matFillMu.Unlock()
	if err != nil {
		if atomic.LoadInt32(&matFillStopReq) != 0 {
			return "", errMatFillStopped // 信号面收尾杀的 ⇒ 不按「物化失败」处置（见 errMatFillStopped 注释）
		}
		return "", fmt.Errorf("git %s：%v（%s）", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// stopMatFillChild —— 停掉在跑的物化子进程（**摘树之前**必须调；没在跑 ⇒ 立即返回）。
func stopMatFillChild() {
	matFillMu.Lock()
	cmd, done := matFillCmd, matFillDone
	matFillMu.Unlock()
	if cmd == nil || cmd.Process == nil || done == nil {
		return
	}
	atomic.StoreInt32(&matFillStopReq, 1) // 先立旗，再发信号（子进程的死因此有确定判词）
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
		return
	case <-time.After(matFillStopGrace):
	}
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(matFillStopGrace):
	}
}

// removeActiveMaterialized —— 回收**全部**在飞物化树（正常收口与信号处理器两路共用 · 幂等）。
//
// ★ 收尾是**多轮**的（实测 · 2026-10-29）：单跑一轮「停子进程 → 摘树」仍会漏，因为存在两处
// 时序缝 —— ⓐ 树刚 `MkdirTemp` 出来、`git checkout-index` **还没起**（`matFillCmd` 仍空）⇒ 这一轮
// 停不到任何东西、树被删掉之后子进程才开始往同一路径写；ⓑ 子进程刚写完末一截、`RemoveAll` 刚好
// 落在它前面。⇒ 每轮都「先停子进程，再摘全部登记树」，只要**还有在飞的子进程或新登记**就再来一轮；
// 上限 `2 × matFillStopGrace`（4s）→ 到点即放手（剩下的交给下一趟开局的 `reapStaleMatTrees`，
// 绝不在收尾里死等 —— 退订语义仍是「只退订、不取消」）。
func removeActiveMaterialized() {
	deadline := time.Now().Add(2 * matFillStopGrace)
	touched := []string{} // 本轮真动过的树（末一截兜底再扫一遍用）
	for {
		stopMatFillChild()
		activeMatRootMu.Lock()
		dirs := make([]string, 0, len(activeMatRoots))
		for d := range activeMatRoots {
			dirs = append(dirs, d)
		}
		activeMatRoots = map[string]struct{}{}
		activeMatRootMu.Unlock()
		sort.Strings(dirs) // 定序：两路（收口 / 信号）落日志、落判据时顺序不再随机
		for _, d := range dirs {
			touched = append(touched, d)
			removeMaterialized(d)
			_ = os.Remove(matRootClaimPath(d))
		}
		matFillMu.Lock()
		filling := matFillCmd != nil
		matFillMu.Unlock()
		activeMatRootMu.Lock()
		more := len(activeMatRoots) > 0
		activeMatRootMu.Unlock()
		if !filling && !more && atomic.LoadInt32(&matCleanupBusy) == 0 {
			// 末一截兜底：子进程咽气那一瞬可能又建回一只**空目录**（实测偶发，`files=0` 的残骸）
			// ⇒ 静 100ms 再把本轮动过的路径扫一遍（只扫自己删过的，绝不扩大面）。
			if len(touched) > 0 {
				time.Sleep(100 * time.Millisecond)
				for _, d := range touched {
					removeMaterialized(d)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// discardMaterialized —— 出错面就地回收（**先摘树、再摘登记**）；`materializeInto` 的失败支专用。
// ★ 顺序为什么反过来（实测 · 2026-10-29）：先 `unregister` 再删会留一道缝 —— 登记位已空、`RemoveAll`
// 还没开始跑，此刻信号面的收尾条件（无在飞子进程 ∧ 无登记 ∧ 无在跑的删除）**全部成立** ⇒
// `os.Exit(130)` 把主 goroutine 的删除打断 ⇒ 树残留。先删后摘 ⇒ 登记位一直撑着那道门。
func discardMaterialized(dir string) {
	removeMaterialized(dir)
	unregisterActiveMatRoot(dir)
}

// materializeInto —— 建物化树 **且立刻登记**，再用 `fill` 往里填。
//
// ★ ①（登记窗口）的修法就在这三行的**顺序**上：`MkdirTemp` → `setActiveMatRoot` → `fill`。
// 旧形态是 `fill` 全程跑完、**返回之后**调用方才登记 ⇒ 中间那最长 6m58s 是**裸窗口**。
// ★ 失败面两条都收：`fill` 出错 ⇒ `discardMaterialized`（摘登记 + 摘树，绝不留半棵树）。
func materializeInto(root string, fill func(dir string) error) (string, error) {
	// ★ 2026-11-30 治本（迁移后提交慢 · 实测 602s / 25m 墙钟）：
	//   原 `os.MkdirTemp(filepath.Dir(root), ".zerg-gate-idx-*")` **每次门跑都给一棵新路径的树**
	//   ⇒ Go 构建缓存按「源码绝对路径 + 内容哈希」索引 ⇒ 路径每次都变 ⇒ **缓存永不命中**
	//   ⇒ 每次 `core: 受影响包 go test` 都全量重编译（实测：测试本身 294s，编译另占 ~300s）。
	//   改为**固定路径**：同一棵树下只编改动的包，其余命中 GOCACHE。
	//   并发安全性：`gate-run.lock`（scripts/gates/precommit-gates.sh:850 同一把锁）保证同一时刻只有一趟门，
	//   固定路径不会与另一趟打架；旧树先 RemoveAll 再 Mkdir ⇒ 内容仍来自本次索引，不会残留上一趟的件。
	dir := filepath.Join(filepath.Dir(root), ".zerg-gate-idx-stable")
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	setActiveMatRoot(dir)
	if err := fill(dir); err != nil {
		discardMaterialized(dir)
		return "", err
	}
	return dir, nil
}

// matTreeTTL —— 陈旧物化树的窗口（默认与日志目录同一口径 = 24h）。
// ★ 判据件要压短窗口（否则一条用例得等一天）⇒ 走 env `ZERG_MAT_TREE_TTL`（与 `ZERG_TMP_ROOT`
// 同一体例的**注入缝**）；生产不设 ⇒ 逐字 24h（与 `repoCommitLogTTL` 同值同源）。
func matTreeTTL() time.Duration {
	if s := strings.TrimSpace(os.Getenv("ZERG_MAT_TREE_TTL")); s != "" {
		if d, err := time.ParseDuration(s); err == nil && d > 0 {
			return d
		}
	}
	return repoCommitLogTTL
}

// matTreeState —— 一棵候选树的现读态（`KeepWhy` 空 = 可删）。
type matTreeState struct {
	Path    string
	Size    int64         // 只在 `wantSize` 时算（真删那一趟不需要它）
	Age     time.Duration // 距 mtime 多久
	LivePID int           // 旁挂声明件里的活 pid（0 = 无活 pid）
	KeepWhy string        // "在飞（本进程登记）" / "活 pid N" / "未过窗（还剩 X）"
}

// deletable —— 三档判据全否才可删（①在飞 ②活 pid ③未过窗）。
func (s matTreeState) deletable() bool { return s.KeepWhy == "" }

// matRootClaimLivePID —— 读旁挂声明件里的 pid，**活着**返回 pid（死 pid / 无件 / 坏件 ⇒ 0）。
// 判活口径：`kill(pid, 0)` 不报错，或报 `EPERM`（进程在、只是不归我）⇒ 活着。
func matRootClaimLivePID(tree string) int {
	b, err := os.ReadFile(matRootClaimPath(tree))
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0
	}
	if pid == os.Getpid() {
		return pid // 本进程自己的声明（信号面 / 夹具）⇒ 算活
	}
	if err := syscall.Kill(pid, 0); err == nil || errors.Is(err, syscall.EPERM) {
		return pid
	}
	return 0
}

// scanMatTrees —— 扫**两处落点**的物化树，逐棵定「可删 / 为什么留」。
//
// 落点（同源两处）：① `filepath.Dir(root)` = 仓同级（现行落点）② `osTempRoot()`（历史/夹具落点）。
// 只认「真目录 + 名字前缀 `matRootPrefix`」：`DirEntry.IsDir()` 是 **lstat 语义** ⇒ 符号链接天然跳过。
// 判据按**优先级**：本进程登记 > 旁挂活 pid > 窗口未过 ⇒ 留；三者皆否 ⇒ 可删。
func scanMatTrees(root string, now time.Time, ttl time.Duration, wantSize bool) []matTreeState {
	bases := []string{filepath.Dir(root), osTempRoot()}
	seenBase := map[string]bool{}
	seenTree := map[string]bool{}
	out := []matTreeState{}
	for _, base := range bases {
		if base == "" || seenBase[base] {
			continue
		}
		seenBase[base] = true
		ents, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), matRootPrefix) {
				continue
			}
			p := filepath.Join(base, e.Name())
			if seenTree[p] {
				continue
			}
			seenTree[p] = true
			fi, err := e.Info()
			if err != nil {
				continue // 读不到 ⇒ 不判（宁可留）
			}
			st := matTreeState{Path: p, Age: now.Sub(fi.ModTime())}
			if wantSize {
				st.Size = matTreeDirSize(p)
			}
			switch {
			case matRootRegistered(p):
				st.KeepWhy = "在飞（本进程登记）"
			default:
				if pid := matRootClaimLivePID(p); pid > 0 {
					st.LivePID = pid
					st.KeepWhy = fmt.Sprintf("活 pid %d", pid)
				} else if st.Age < ttl {
					st.KeepWhy = "未过窗（还剩 " + humanDurationShort(ttl-st.Age) + "）"
				}
			}
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// matTreeDirSize —— 一棵树的字节数（只做展示；读不到的子项按 0 计）。
func matTreeDirSize(dir string) int64 {
	var n int64
	_ = filepath.Walk(dir, func(_ string, fi os.FileInfo, err error) error {
		if err != nil || fi == nil {
			return nil
		}
		if !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// humanDurationShort —— 「2d3h」「40m」「12s」这种人面短时长（只做展示）。
func humanDurationShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
}

// reapMatTrees —— 真删「可删」的树；`out != nil` 时**逐棵**出声（清理日志行）。
//
// ★ 硬边界：**只删**「超过窗 ∧ 无活 pid ∧ 不在飞」—— 活 pid 的树**必须留**（另有一条路正拿它跑闸）；
// 未过窗的也留（可能是别的 session 刚建的）。删不掉只忽略：本函数**不改判决、不改退码**。
func reapMatTrees(root string, now time.Time, ttl time.Duration, out io.Writer) []matTreeState {
	deleted := []matTreeState{}
	for _, st := range scanMatTrees(root, now, ttl, false) {
		if !st.deletable() {
			continue
		}
		st.Size = matTreeDirSize(st.Path) // 先量再删（删完就量不着了 ⇒ 汇总行会写 0）
		if out != nil {
			fmt.Fprintf(out, "%s: ⚠ 清掉陈旧物化树（无活 pid · 过窗 %s · %s 前的旧树）：%s\n",
				progName, ttl, humanDurationShort(st.Age), st.Path)
		}
		removeMaterialized(st.Path)
		_ = os.Remove(matRootClaimPath(st.Path))
		deleted = append(deleted, st)
	}
	return deleted
}

// reapStaleMatTrees —— ⑤ **SIGKILL 兜底**：每趟提交**开局**（物化之前）扫一遍，把上一趟被
// `kill -9` 掉的孤儿树清掉（窗口判据 = `matTreeTTL`）。位置在 `materializeIndex` 之前 ⇒ 本轮
// 自己那棵还没建，绝不误删；删不掉不影响判决（best-effort）。
func reapStaleMatTrees(root string, stderr io.Writer) {
	deleted := reapMatTrees(root, time.Now(), matTreeTTL(), stderr)
	if len(deleted) == 0 {
		return
	}
	var total int64
	for _, st := range deleted {
		total += st.Size
	}
	fmt.Fprintf(stderr, "%s: 已回收 %d 棵陈旧物化树（合计约 %s · 口径：仓同级 + `osTempRoot()` 的 `%s*` · 过窗且无活 pid）\n",
		progName, len(deleted), humanBytes(total), matRootPrefix)
}

// printMatTreePlan —— `--dry-run` 面的**只读**清单（零删：真跑那一趟才删 —— ⑤那条路）。
// 与 `reapMatTrees` **同源**（同一枚 `scanMatTrees` + 同一套判据）⇒ 计划件说「将删」的那些，
// 真跑开局就删那些；说「保留」的（活 pid / 未过窗）真跑也不碰。
func printMatTreePlan(root string, stdout io.Writer) {
	ttl := matTreeTTL()
	states := scanMatTrees(root, time.Now(), ttl, true)
	var nDel int
	var delBytes int64
	for _, st := range states {
		if st.deletable() {
			nDel++
			delBytes += st.Size
		}
	}
	fmt.Fprintf(stdout, "  物化树   : %s* 共 %d 棵 · **将删 %d 棵**（%s · 过窗 %s 且无活 pid）· 保留 %d 棵\n",
		matRootPrefix, len(states), nDel, humanBytes(delBytes), ttl, len(states)-nDel)
	for _, st := range states {
		why := "将删"
		if !st.deletable() {
			why = "保留 · " + st.KeepWhy
		}
		fmt.Fprintf(stdout, "    · %s  %s  (%s · %s 前)\n", why, st.Path, humanBytes(st.Size), humanDurationShort(st.Age))
	}
}

// gateEnv —— 在现环境上叠加 `ZERG_GATE_REPO_ROOT`（物化树）：闸脚本据此**自动改面**（REPO_ROOT）。
//
// ★ 2026-10-09（出口② 血证 · 门①/门82 只在提交钩子面假红）：`git commit --only <路径…>` 会把
//
//	`GIT_INDEX_FILE` 指到它自己的**临时索引**（`<仓>/.git/next-index-<pid>.lock`）并**泄进 pre-commit
//	钩子**；钩子物化树 + 跑闸时那段 git 索引面若被继承，门步里凡读 `git ls-files` 的（门① 覆盖 /
//	门82 hooksPath）就取到**非暂存面**（更糟：那段临时索引还会被本趟 `go test` 的夹具改写）⇒ 假红。
//	⇒ 闸子进程一律**剥掉** `GIT_INDEX_FILE` / `GIT_DIR` / `GIT_WORK_TREE`（只留本仓默认索引面）。
//	★ 与 `.githooks/pre-commit` 的同一处剥离**同规同批**（两条出口同规）。
//
// ★ 2026-10-10（缺口 `GAP-20260927-70`）：再**钉**门的状态目录（见 `pinGateStateDir`）—— 外部继承的
//
//	`ZERG_STATE_DIR` 不再被采信（指沙箱 ⇒ 状态目录门 rc=2 假红）。与 `scripts/gates/precommit-gates.sh`
//	的封口（`gate_seal_env`）**同规同批**。
//
// ★ 2026-10-27（实测血证 · 快速档判的是工作树）：`ZERG_GATE_REPO_ROOT` 只有门脚本读（`REPO_ROOT`），
// 而**步骤命令串里的裸 `zerg`**（223 条真链步里 176 条 · 快速档 46 步里 25 条）读的是 CLI 侧仓根旋钮
// `ZERG_REPO` → 可执行件上溯 → cwd 上溯（`root.go:26-43`），**从不读** `ZERG_GATE_REPO_ROOT`。
// 门脚本 `gate_seal_env` 只钉 `ZERG_REPO_ROOT`、**不动** `ZERG_REPO` ⇒ 步骤子壳里的 `zerg` 按
// 「可执行件上溯」认回**真仓工作树**（步骤 cwd 虽是物化树，但上溯路排在 cwd 之前）⇒ 物化索引面被绕过。
//
// 修法：给闸子进程**同时**钉 `ZERG_REPO=<物化树>`（先剔继承值，免外部带毒/免重复键）。这样裸 `zerg`
// 与脚本侧 `REPO_ROOT` 落到**同一棵树** = 本次要提交的索引面。`matRoot` 为空（无物化面）⇒ 只剔继承值，
// 让 CLI 走自己的推导（= 调用方所在树），仍不采信外部继承的仓根旋钮。
// ★ 2026-12-12（③ shard 假红 · 治本）：物化树里 `git diff` 不可信（无 `.git` 或链到真仓但索引面不同）
// ⇒ 物化面下再钉两条旋钮：
//
//	`ZERG_SHARD_GIT_ROOT=<真仓根>` —— `shard-go-test.sh` 取改动集用它（否则改动集恒空 ⇒ 「空转 rc=0」假绿）；
//	`ZERG_MATERIALIZED_TREE=1`     —— 「bin 比源码旧」这类 mtime 判据在物化树里自动放行。
//
// `realRoot` 用变参保持既有调用点（与 `cfpgGoodGo` 面判据的调用形状）不变形。
func gateEnv(matRoot string, realRoot ...string) []string {
	env := stripEnvName(os.Environ(), "ZERG_REPO")
	if matRoot != "" {
		env = append(env, "ZERG_GATE_REPO_ROOT="+matRoot, "ZERG_REPO="+matRoot)
		env = append(env, "ZERG_MATERIALIZED_TREE=1")
		if len(realRoot) > 0 && realRoot[0] != "" {
			env = append(env, "ZERG_SHARD_GIT_ROOT="+realRoot[0])
		}
	}
	return pinGateStateDir(stripGitIndexFace(env))
}

// stripEnvName —— 逐条剔掉某**一名**环境变量（名字**全等**匹配；形照 `stripGitIndexFace`）。
func stripEnvName(env []string, name string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		n := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			n = kv[:i]
		}
		if n == name {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// stripGitIndexFace —— 从环境里逐条剔掉泄漏的 git 索引面三键（`GIT_INDEX_FILE` / `GIT_DIR` /
// `GIT_WORK_TREE`）。名字一律**全等**匹配（✗ 不做前缀/模糊），免得连坐别的面。
func stripGitIndexFace(env []string) []string {
	drop := map[string]bool{"GIT_INDEX_FILE": true, "GIT_DIR": true, "GIT_WORK_TREE": true}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if drop[name] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// ── 门的状态目录口径（缺口 `GAP-20260927-70` · 2026-10-10）────────────────────────────────────
//
// 病灶：门**盲信外部继承的** `ZERG_STATE_DIR` —— 指沙箱/不存在目录时，读它的子门把「取不到数」记成
// rc=2 假红（头号假红源）。修法：门内一律以门专用旋钮 `ZERG_GATE_STATE_DIR`（缺省 `~/.zerg/state`）
// 为准（照同族 `ZERG_GATE_REPO_ROOT` 的「本件专用旋钮」体例）—— 外部继承值一律不再采信。
const gateStateDirKnob = "ZERG_GATE_STATE_DIR"

// gateStateDirKnobValue —— 门专用旋钮的现读值（**空串 = 没给**，与「给了空串」同档）。
func gateStateDirKnobValue() string { return strings.TrimSpace(os.Getenv(gateStateDirKnob)) }

// pinGateStateDir —— 把 env 里的 `ZERG_STATE_DIR` 按门内口径**重定**（缺口 `GAP-20260927-70`）：
//
//	· 显式给了门旋钮 `ZERG_GATE_STATE_DIR` ⇒ 把 `ZERG_STATE_DIR` **钉**成它（合法隔离跑法）；
//	· 没给 ⇒ 逐条**剔掉**继承来的 `ZERG_STATE_DIR`（✗ 不再采信外部继承值 —— 子门落自己的缺省
//	  `~/.zerg/state`）。
//
// 照 `stripGitIndexFace` 同规：名字一律**全等**匹配（✗ 不做前缀/模糊），只动这一枚、其余一字不改。
// 「没给就剔」而不是「没给就钉成缺省值」：后者会让子门恒看到该变量非空 ⇒ 门⑰/门㉜/门⑱ 的「沙箱
// 读数」警告在正常跑里误报（而值恰恰就是真缺省）⇒ 取「剔」这一档，正常跑与改前逐字同。
func pinGateStateDir(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if kv == "ZERG_STATE_DIR" || strings.HasPrefix(kv, "ZERG_STATE_DIR=") {
			continue
		}
		out = append(out, kv)
	}
	if knob := gateStateDirKnobValue(); knob != "" {
		out = append(out, "ZERG_STATE_DIR="+knob)
	}
	return out
}

// resetStagedPaths —— **被拦下时复原索引面**（逐件 `git reset -q -- <路径…>`）：调序后索引面在跑闸前
// 已含点名件 ⇒ 拦住/不给结论时必须把它**复原**，否则违背「被拦下时索引面与工作树逐字未动」。
// 复原失败 ⇒ 照实出声并退非 0（判决照旧，但**不许谎称「索引面未动」**）。
func resetStagedPaths(root string, paths []string, stderr io.Writer) int {
	if len(paths) == 0 {
		return exitOK
	}
	if _, err := gitRun(root, append([]string{"reset", "-q", "--"}, paths...)...); err != nil {
		fmt.Fprintf(stderr, "  ⚠ 撤销暂存失败（索引面留在暂存态）：%v\n", err)
		return exitFail
	}
	return exitOK
}

// gateFace —— 人面档名（缺口 `GAP-20260927-41` ③）：`true` = 快速档 · `false` = **全量档**。
func gateFace(fast bool) string {
	if fast {
		return "快速档"
	}
	return "全量档"
}

// gateFastFlag —— 门禁命令里的档位旗标文本：走快速档 = `" --fast"`；**全量档 = 空串**（同一条命令不带 `--fast`）。
func gateFastFlag(fast bool) string {
	if fast {
		return " --fast"
	}
	return ""
}

// runFastGate —— 跑门禁（**退码直通**：不翻译、不吞输出）。
// `matRoot` = 物化索引树（缺口 `GAP-20260927-79`）：闸取**索引面**而非工作树。
// `fast` = 走快速档（`--fast`）；`false` = 走**全量档**（缺口 `GAP-20260927-41` ③ 的命令面全量档出口）。
func runFastGate(root, matRoot, logDir string, fast bool, stderr io.Writer) (int, error) {
	script := filepath.Join(root, "scripts/gates/precommit-gates.sh")
	if _, err := os.Stat(script); err != nil {
		fmt.Fprintf(stderr, "下一步：ls -l <仓根>/scripts/gates/precommit-gates.sh（门禁最小入口）\n")
		return exitBlocked, fmt.Errorf("门禁最小入口不在（%s）", script)
	}
	gateArgs := []string{script, "--outdir", logDir}
	if fast {
		gateArgs = []string{script, "--fast", "--outdir", logDir}
	}
	cmd := armChildGroup(exec.Command("bash", gateArgs...))
	runningChild = cmd
	defer func() { runningChild = nil }()
	cmd.Dir = root
	cmd.Env = gateEnv(matRoot, root)
	cmd.Stdout, cmd.Stderr = stderr, stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), nil
		}
		return exitFail, err
	}
	return exitOK, nil
}

// runGitCommit —— `git commit -F <件>`（**不加 `--no-verify`**）：输出原样打印、退码原样返回。
func runGitCommit(root, msgPath string, stdout, stderr io.Writer) int {
	cmd := exec.Command("git", "-C", root, "-c", "core.quotepath=false", "commit", "-F", msgPath)
	cmd.Env = withPrecommitPassEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(stderr, "%s: `git commit` 起不来：%v\n", progName, err)
		return exitFail
	}
	return exitOK
}

// compareFileSets —— 给的清单与暂存清单**逐件相同**才放行（多 / 少都点名）。
func compareFileSets(want, got []string) (bool, []string, []string) {
	w, g := map[string]bool{}, map[string]bool{}
	for _, f := range want {
		w[strings.TrimSpace(f)] = true
	}
	for _, f := range got {
		g[strings.TrimSpace(f)] = true
	}
	extra, missing := []string{}, []string{}
	for k := range g {
		if !w[k] {
			extra = append(extra, k)
		}
	}
	for k := range w {
		if !g[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(extra)
	sort.Strings(missing)
	return len(extra) == 0 && len(missing) == 0, extra, missing
}

// namedCovers —— `--only` 的一个点名项对该件的覆盖判定（**目录按前缀展开** · 单件按字面）。
//
// 病根（第5笔 `2bcfa2fb2` / 第6笔 `ca1a993aa` 事后假红）：`git commit --only -- <目录>` 落进提交的是
// **目录下逐件**，而事后对账把目录名（`docs` / `publish` / `scripts` / `core`）当**件名**去比 ⇒
// 差集必非空 ⇒ 真落地也判红（rc=2）。目录这一格本来就等于「整棵子树」（git pathspec 的语义），
// 不是宽容口径 ⇒ 对账按前缀展开。
//
// 两处都做**带分隔符**的比较：`docs` 不许覆盖 `docs2/x`（否则一个目录名就能吞掉整个仓）。
func namedCovers(entry, file string) bool {
	e := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(entry), "./"), "/")
	f := strings.TrimSpace(file)
	if e == "" {
		return false
	}
	return f == e || strings.HasPrefix(f, e+"/")
}

// compareOnlySets —— `--only` 点名清单与**真落进提交**的件集对拍（目录按前缀展开 · 单件按字面）。
//
// 三格：① 提交的每一件都必须被某个点名项覆盖（否则 = 多带了 ⇒ `extra` 逐条点名）；
// ② 每个点名项都必须真落进这一笔（单件 = 那一件本身；目录 = 至少一件）——「点了整棵子树
// 却一件没落地」与「点了件没落地」同样是**少**，都点名。
func compareOnlySets(entries, committed []string) (bool, []string, []string) {
	extra, missing := []string{}, []string{}
	covered := map[string]bool{}
	for _, en := range entries {
		hit := 0
		for _, f := range committed {
			if namedCovers(en, f) {
				covered[f] = true
				hit++
			}
		}
		if hit == 0 {
			missing = append(missing, en)
		}
	}
	for _, f := range committed {
		if !covered[f] {
			extra = append(extra, f)
		}
	}
	sort.Strings(extra)
	sort.Strings(missing)
	return len(extra) == 0 && len(missing) == 0, extra, missing
}

// setMinusNamed —— a − 点名面（点名项按 `namedCovers` 覆盖：目录下别人的暂存也属「点名面」）。
// 用于 `excluded` / `keptBack`：别人暂存了 `docs/x` 而我点名 `docs` ⇒ 它会被这笔带进提交，
// 不许再算成「别人的暂存少了」（否则目录格会冒出第二处假红）。
func setMinusNamed(a, entries []string) []string {
	out := []string{}
	for _, x := range a {
		named := false
		for _, en := range entries {
			if namedCovers(en, x) {
				named = true
				break
			}
		}
		if !named {
			out = append(out, x)
		}
	}
	return out
}

// entryNames —— A1 出口（`gitpaths.Entry`）→ 逐件名文本：**只渲染、不开第二个出口**。
// 出口的字节面在这里派生一次（C-10「字符串只在末端派生」），供本件的对拍与打印用。
func entryNames(entries []gitpaths.Entry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.String())
	}
	return out
}

// splitLines —— 逐行（丢空行）。
func splitLines(s string) []string {
	out := []string{}
	for _, ln := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ══════════════════════════ `Q-104`：点名单路径模式（`repo commit --only`） ══════════════════════
//
// 病根（设计稿 §1.2 逐字）：默认模式的判据是 **`index_not_empty` ⇒ 拒执**，而多写者并发时索引面
// **天然非空** ⇒ 这条路根本走不到（判据与场景不相容）；它给的替代动作 `git reset` 是**危险建议**
// （会清掉别人的暂存）。于是人自然去找另一条路（手捣 `git commit -- <路径>`，并因门禁红而顺手加
// `--no-verify`）。本模式把那条对的路（git 原生 pathspec）做成命令面的一等形态。
//
// 四件必须做出来的机制（设计稿 §四）：
//
//	① pathspec **走 argv、不经 shell**（空格/中文/`$`/引号天然不被解释）；
//	② **条数对拍三格**：点名的件真进了这次提交 · 别人的暂存件一枚都没少 · 两枚计数；
//	③ **被排除的他人件显式打印**（不是「我们跳过了」；`N=0` 也要写口径，不许沉默）；
//	④ 快速档红 ⇒ 打印门禁原样输出 + 日志目录 + 复核命令（**退码直通不翻译**）——
//	   本命令**不提供 `--no-verify`**；确需人签例外走已拍的 `--waive <步名> --reason`（**进审计**）。

// commitAuditLine —— `commit_audit.jsonl` 的一行（一行一事件 · 追加只写 · **失败即拒**；形状照 `editAuditLine`）。
type commitAuditLine struct {
	At       string   `json:"at"`
	Event    string   `json:"event"`
	By       string   `json:"by"`
	Mode     string   `json:"mode"`
	Only     []string `json:"only"`
	Excluded []string `json:"excluded"`
	GateRC   int      `json:"gate_rc"`
	// ★ 2026-10-28（两档制 · Mr2109 拍板）：本笔**只过提交档**这一格的留痕（文案唯一一处 = `commitTierCells`）。
	//   逐字：`本笔只过提交档（快速档 N 步），未过全量档` —— 审计里没有这一句，这笔提交按哪一档放行就不可核。
	GateStage     string   `json:"gate_stage"`
	GateStageNote string   `json:"gate_stage_note"`
	Head          string   `json:"head,omitempty"`
	Waive         []string `json:"waive,omitempty"`
	Reason        string   `json:"reason,omitempty"`
	Commit        string   `json:"commit,omitempty"`
	AuditPath     string   `json:"audit_path"`
	Note          string   `json:"note,omitempty"`

	// ★ 改1（同指纹复用 · 2026-11-05）**只追加**四格 —— 旧字段一字未改。
	//   `GateReuse` = `复用` | `现跑`；`GateReuseRun` = 被复用那趟的目录（现跑 ⇒ 本次新趟目录）；
	//   `GateReuseFP` = 本笔的树指纹；`GateReuseWhy` = 现跑时的三态判词（复用不写）。
	GateReuse    string `json:"gate_reuse,omitempty"`
	GateReuseRun string `json:"gate_reuse_run,omitempty"`
	GateReuseFP  string `json:"gate_reuse_fp,omitempty"`
	GateReuseWhy string `json:"gate_reuse_why,omitempty"`
}

// commitReuseCells —— 审计里那四格的**唯一一处**取值（复用/现跑 · 路径 · 指纹 · 判词）。
//
//	used=true  ⇒ 复用：路径 = 被引用那一趟，判词留空（复用成立不是「原因」）；
//	used=false ⇒ 现跑：路径 = 本次新趟目录，判词 = 三态之一（无候选 / 指纹不符 / 该趟有红）。
func commitReuseCells(info gateFreshnessInfo, used bool, freshDir string) (mode, run, fp, why string) {
	fp = info.CurFP
	run = freshDir
	if used {
		if info.ReuseDir != "" {
			run = info.ReuseDir
		}
		return "复用", run, fp, ""
	}
	if info.ReuseWhy != "" && info.ReuseWhy != gateReuseWhyOK {
		why = info.ReuseReason()
	}
	return "现跑", run, fp, why
}

// ReuseReason —— 三态判词的一行人话（`ReuseNote` 已自带「无候选/指纹不符/该趟有红」前缀）；没判过 ⇒ 空。
func (i gateFreshnessInfo) ReuseReason() string {
	switch i.ReuseWhy {
	case gateReuseWhyNone, gateReuseWhyFP, gateReuseWhyRed:
		return i.ReuseNote
	default:
		return ""
	}
}

// commitAuditPath —— 审计落点（与 `edit_audit.jsonl` 同目录：`<状态目录>/commit_audit.jsonl`）。
func commitAuditPath() string { return filepath.Join(stateDirOf(), "commit_audit.jsonl") }

// fallbackAuditPath —— **备用**审计落点（与主落点同目录：`<状态目录>/audit_fallback.jsonl`）。
//
// ★ 它**不是**主落点的替身：**只有**「主落点写不进」这件事本身落到这里（一行一事件 · 追加只写）。
// 本命令的判决与退码**一字不变**（提交/签名不可逆 ⇒ 升 fail-closed 会把「审计盘满」变成「提交做不了」）。
func fallbackAuditPath() string { return filepath.Join(stateDirOf(), "audit_fallback.jsonl") }

// auditCompensationLine —— **补偿审计行**：「主落点写不进」这件事本身的一行（落 `audit_fallback.jsonl`）。
//
// ★ 硬口径：这一行白纸黑字带**主落点路径**（`audit_path`）+ **失败原因**（`reason` 归类 · `note` 原文）；
// 字段名照同件体例（`snake_case` · 与 `commitAuditLine` 同族）。
type auditCompensationLine struct {
	At        string `json:"at"`
	Event     string `json:"event"`          // 恒 `audit_compensated`
	Reason    string `json:"reason"`         // 恒 `audit_unwritable`
	By        string `json:"by,omitempty"`   // 谁（commit=`--by` · approve=批准人）
	AuditPath string `json:"audit_path"`     // **主落点**（写不进的那一处）
	Note      string `json:"note,omitempty"` // 失败原因原文（`error.Error()`）
}

// appendAuditCompensation —— 把「主落点失败」写一条到**备用落点**（`O_APPEND` · 一行一事件）。
//
// ★ 备用落点也写不进 ⇒ 返回 err：调用方**只**出声，**不**改判决、**不**改退码（不假报失败、
// 不掩盖「提交/签名已成功」这个事实）。本函数**不**引入任何 env 开关。
func appendAuditCompensation(by, primaryPath string, cause error) error {
	line := auditCompensationLine{
		At: time.Now().Format(time.RFC3339), Event: "audit_compensated", Reason: "audit_unwritable",
		By: by, AuditPath: primaryPath, Note: cause.Error(),
	}
	body, err := json.Marshal(line)
	if err != nil {
		return err
	}
	p := fallbackAuditPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(body, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// appendCommitAudit 追加一行（O_APPEND · 一行一事件）。**失败即拒**（调用方据此不改仓）。
func appendCommitAudit(path string, line commitAuditLine) error {
	if path == "" {
		return fmt.Errorf("审计落点解析不出来")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := json.Marshal(line)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(body, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// onlyMatchPaths 点名件逐条判「在不在脏面/未跟踪面里」（`git status --porcelain` 是唯一真源）。
// ⇒ (匹配上的, 一件都没匹配上的)。
func onlyMatchPaths(root string, paths []string) (matched, unmatched []string) {
	for _, p := range paths {
		out, err := gitRun(root, "-c", "core.quotepath=false", "status", "--porcelain=v1",
			"--untracked-files=all", "--", p)
		if err != nil || strings.TrimSpace(out) == "" {
			unmatched = append(unmatched, p)
			continue
		}
		matched = append(matched, p)
	}
	return matched, unmatched
}

// setMinus a−b（保留 a 的次序与重复项 ⇒ 计数是**条数**不是集合势）。
func setMinus(a, b []string) []string {
	bset := map[string]bool{}
	for _, x := range b {
		bset[strings.TrimSpace(x)] = true
	}
	out := []string{}
	for _, x := range a {
		if !bset[strings.TrimSpace(x)] {
			out = append(out, x)
		}
	}
	return out
}

// containsLine 逐字找一行（对拍用；不做子串匹配 —— 件名要逐字比）。
func containsLine(lines []string, want string) bool {
	for _, ln := range lines {
		if ln == want {
			return true
		}
	}
	return false
}

// readGateResultsStatuses 读门禁结果表 `<outdir>/results.tsv` 的**状态列**。
//
// 列序（真源 = `scripts/gates/precommit-gates.sh:run_step` 的落行格式）：`状态\t步名\trc\t秒\t日志`。
// ⇒ 回 map[步名]状态（PASS/FAIL/BLOCKED/REPORT）。读不到 / 0 行 ⇒ `(nil, err)` —— 调用方
// **fail-closed**（`GAP-20260927-132` ④：不许拿「读不到」当豁免依据）。
// ★ 它是替代「对整段门禁输出做子串包含」的那一处取数面：豁免判据只认**状态列**，✗ 不认自由文本。
func readGateResultsStatuses(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		f := strings.Split(ln, "\t")
		if len(f) < 2 {
			continue
		}
		out[f[1]] = f[0]
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("结果表 0 行")
	}
	return out, nil
}

// repoCommitOnly —— `repo commit --only <路径…> --message <题> [--waive <步名> --reason <…>] [--dry-run] [--yes]`。
func repoCommitOnly(inv *invocation, stdout, stderr io.Writer, paths []string, message string, waive []string, reason string) int {
	// ⓪ 多余位置参数 ⇒ 拒执（**fail-closed**）。现读缺口：`--only a.go b.go c.go` 里 `--only` 只吃**一枚**值
	//    （`main.go` 的值旗标一次消费一个 argv），`b.go`/`c.go` 会掉进位置参数被**静默丢掉** ——
	//    那正是「只提交我点名的」这一格最危险的形态（点三件、交一件、还挺绿）。⇒ 多件必须逐件 `--only`。
	if len(inv.args) > 0 {
		inv.setErr("usage", "only_extra_positional", "`--only` 一次只吃一枚值：多件要逐件 `--only`")
		fmt.Fprintf(stderr, "%s: `--only` **一次只吃一枚值** —— 多件要逐件写（`--only <件1> --only <件2> …`）\n", progName)
		fmt.Fprintf(stderr, "多余的 %d 个位置参数：%s\n", len(inv.args), strings.Join(inv.args, " · "))
		fmt.Fprintf(stderr, "（不用「多余位置参数当路径用」那种宽容解析：点三件交一件还挺绿 = 静默丢件 ⇒ 一律退 2）\n")
		return exitUsage
	}
	// ① 禁词 / 通配：**照默认模式那张表逐字** —— `--only` **不是**批量暂存禁令的后门（设计稿 §3.3 写死那一句）。
	for _, f := range paths {
		for _, bad := range gitForbiddenStaging {
			if f == bad {
				inv.setErr("usage", "bulk_staging_forbidden", "禁批量暂存")
				fmt.Fprintf(stderr, "%s: `--only %s` 是**批量暂存**写法 ⇒ 拒执（退码 2）—— `--only` 后面仍只许**逐件点名**\n", progName, f)
				return exitUsage
			}
		}
		if strings.ContainsAny(f, "*?[") || strings.HasPrefix(f, ":") {
			inv.setErr("usage", "glob_staging_forbidden", "禁通配")
			fmt.Fprintf(stderr, "%s: `--only %s` 含通配/路径规格 ⇒ 拒执（退码 2 · 一次只点名一件件）\n", progName, f)
			return exitUsage
		}
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		inv.setErr("blocked", "not_a_git_repo", "仓根下没有 .git")
		fmt.Fprintf(stderr, "%s: %s 下没有 .git ⇒ 不是 git 工作树（退码 8）\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg repo status（确认这里是 git 工作树）\n")
		return exitBlocked
	}
	// ★ ② 点名件匹配判定：**在撞车判定之前**（2026-09-30 修 · 矩阵偶发退码 14 的真因）——
	//   「点名的件一件都没命中 = 我敲错了」是**永久**用法错（退 2）；`.git/index.lock` 在是**瞬时**被占
	//   （退 14 · 「可等可重来」）。**永久判决不许被瞬时态挡住**：等下去也不会把敲错的件名等对，
	//   等完拿到的仍是同一个 2 ⇒ 先报 14 是把人支去等一件等不成的事。
	//   这一判只是只读 `git status`（`onlyMatchPaths`）—— **不写索引、不取锁** ⇒ 别的进程持锁时照样判得出，
	//   故「缺件优先于参数校验」那条理由（判不出才先报缺件）在这里**不适用**。
	matched, unmatched := onlyMatchPaths(root, paths)
	if len(matched) == 0 {
		inv.setErr("usage", "only_not_matched", "点名的路径一件都没匹配上")
		fmt.Fprintf(stderr, "%s: 点名的 %d 件**一件都没匹配上**（工作树里没有这些改动）⇒ 拒执（退码 2）\n", progName, len(paths))
		for _, p := range unmatched {
			fmt.Fprintf(stderr, "  没匹配上：%s\n", p)
		}
		fmt.Fprintf(stderr, "口径（设计稿 §2.3「**不学** `jj` 的 warning」）：点名的件一件都没命中 ⇒ 那一定是我敲错了\n")
		return exitUsage
	}
	// ★ GAP-20261211-02 补（2026-12-12 实测四次）：已暂存的删除态不在"工作树脏面"里 ⇒
	//   onlyMatchPaths 判它"未匹配"、后面又被算成"他人暂存"，提交里少了被删件（删族这类提交落不了地）。
	//   ★ 并入**必须在零匹配拒执之后**：先判"点名件一件都没命中 ⇒ 我敲错了"（退 2 · stdout 0 字节），
	//   判过之后再把真索引里的 D 态并进来（--only 语义不变，其余他人暂存照样不动）。
	for _, d := range stagedDeletionPaths(root) {
		matched = append(matched, d)
	}
	// ⑤ 撞车：别人正在写这个仓（**点名件全部命中之后**才判被占 —— 理由见上）
	if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); err == nil {
		inv.setErr("conflict", "repo_busy", "另一个 git 进程正在写这个仓")
		fmt.Fprintf(stderr, "%s: `.git/index.lock` 在 ⇒ **被占**（另有 git 进程在写这个仓）—— 退码 14（可等可重来）\n", progName)
		return exitConflict
	}

	// ② 提交前读数：别人的暂存面（**允许非空** —— 那是本模式存在的理由）+ 点名件匹配面
	preEntries, err := gitpaths.List(root, gitpaths.FaceDiffCached)
	if err != nil {
		inv.setErr("blocked", "git_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 读不了暂存面：%v ⇒ 不给结论（退码 8）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：zerg repo status（看暂存面现态）\n")
		return exitBlocked
	}
	preStaged := entryNames(preEntries)
	// ★ GAP-20261211-02 补（2026-12-12）：这里必须对 **matched**（含并入的已暂存删除态）取差，
	//   而不是原始 paths —— 否则被删件既不在 paths 里、又被算成"他人暂存"，提交里永远少它。
	excluded := setMinusNamed(preStaged, matched) // ★ 目录名按前缀展开（`--only <目录>` 的病根那一处）
	// ②′ 新件（未跟踪）：`git commit --only -- <未跟踪件>` 会 `did not match any file(s) known to git`
	// ⇒ 先做**意图登记**（`git add -N`：只把路径记进索引、不写内容、不动别人的暂存 —— 这是 git 的硬要求，
	// 不是「暂存」）。现读实测：不带这一步，新件一提交就 `rc=1`（`pathspec did not match`）。
	untracked := []string{}
	uargs := append([]string{"-c", "core.quotepath=false", "ls-files", "--others", "--exclude-standard", "--"}, paths...)
	if out, uerr := gitRun(root, uargs...); uerr == nil {
		untracked = splitLines(out)
	}
	by := strings.TrimSpace(inv.flagVal("--by"))
	if by == "" {
		by = "（未声明）"
	}
	proposalID := strings.TrimSpace(inv.flagVal("--proposal"))
	trace := strings.TrimSpace(inv.flagVal("--trace"))
	criterion := strings.TrimSpace(inv.flagVal("--criterion"))
	msg := commitMessageTemplate(message, proposalID, by, trace, criterion, paths)
	logDirPattern := filepath.Join(os.TempDir(), "zerg-repo-commit-<YYYYMMDD-HHMMSS>")
	// ★ `logDir` 不在这里拼：真跑那一支（④）用 `os.MkdirTemp` **原子新建**（理由见那里）——
	//   拼在这里建会让上面这一支（`--dry-run`：**零副作用**）也落一个临时目录。
	auditPath := commitAuditPath()
	onlyRow := map[string]string{
		"head": "", "files": strings.Join(paths, ","), "staged": strings.Join(preStaged, ","),
		"gate_rc": "", "commit": "", "message_path": "", "log_dir": logDirPattern,
	}

	// ③ 三态：`--dry-run` ⇒ 计划件 rc=0；缺 `--yes` ⇒ 计划件 + rc=2；确认档齐 ⇒ 真跑。
	if inv.dryRun || !inv.yes {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未暂存、未提交、未跑门禁）")
		fmt.Fprintf(stdout, "  动作     : %s repo commit **--only**（点名单路径模式；索引面**允许非空** —— 那是常态）\n", progName)
		fmt.Fprintf(stdout, "  仓       : %s\n", root)
		fmt.Fprintf(stdout, "  点名件   : %d 件 —— %s\n", len(paths), strings.Join(paths, " · "))
		fmt.Fprintf(stdout, "  匹配面   : 匹配上 %d 件 · 一件都没匹配上 %d 件（预算值；真跑时**一件都没匹配上就判红**）\n",
			len(matched), len(unmatched))
		if len(unmatched) > 0 {
			fmt.Fprintf(stdout, "  未匹配   : %s\n", strings.Join(unmatched, " · "))
		}
		fmt.Fprintf(stdout, "  进提交的路: git commit --only -F <临时件> -- <点名件…>（**不 add**；pathspec 走 argv、不经 shell）\n")
		if len(untracked) > 0 {
			fmt.Fprintf(stdout, "  新件意图登记: %d 件 —— %s（`git add -N`：只记路径、不写内容、不动别人暂存；git 硬要求）\n",
				len(untracked), strings.Join(untracked, " · "))
		}
		fmt.Fprintf(stdout, "  别人的暂存: %s\n", commitExcludedNote(excluded))
		fmt.Fprintf(stdout, "  门禁     : bash scripts/gates/precommit-gates.sh%s --outdir %s（**退码直通**）\n", gateFastFlag(!inv.noFast), logDirPattern)
		// ★ 2026-10-28（两档制）：干跑也把**提交档判决**如实打出来（只读；退码不动）。
		tierInfo := gateFreshnessDryRun(root, stdout)
		tierStage, tierNote := commitTierCells(tierInfo)
		onlyRow["gate_stage"], onlyRow["gate_stage_note"] = tierStage, tierNote
		printMatTreePlan(root, stdout) // ⑤ 只读面（零删 · 与 `reapStaleMatTrees` 同源同判据）
		if len(waive) > 0 {
			fmt.Fprintf(stdout, "  例外旗标 : --waive %s --reason %s（**进审计**；需要 --yes）\n", strings.Join(waive, " · "), reason)
		}
		fmt.Fprintf(stdout, "  提交信息 :\n")
		for _, ln := range strings.Split(strings.TrimRight(msg, "\n"), "\n") {
			fmt.Fprintf(stdout, "    | %s\n", ln)
		}
		fmt.Fprintf(stdout, "  出口     : git commit --only -F <临时件> -- <点名件…>（**不加 `--no-verify`** —— 命令面一律不接受它）\n")
		if !inv.yes {
			fmt.Fprintf(stdout, "  未执行   : 缺 `--yes` ⇒ 不执行（fail-closed：从不提问）\n")
		}
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			_ = selectJSON(stdout, stderr, inv, inv.path, repoCommitEmitFields(inv), onlyRow)
		}
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未跑门禁、未暂存、未提交）")
		if !inv.yes && !inv.dryRun {
			fmt.Fprintf(stderr, "%s: `repo commit --only` 要 `--yes`（D2 档：提交可逆 —— `git reset --soft HEAD~1`）⇒ 缺它不执行\n", progName)
			return exitUsage
		}
		return exitOK
	}

	// ③′ **门新鲜度闸**（缺口 `GAP-20260928-194`）：同默认模式那一处 —— 本闸只管「提交」这一个落地动作。
	// ★ T-06：本笔的计时器（只记账 · 不改判决）。
	perf := newCommitPerf("only", len(paths))
	fresRC, fresInfo := gateFreshnessGate(root, "only", inv, stderr)
	if fresRC != exitOK {
		return fresRC
	}

	// ④ **先暂存点名件**（缺口 `GAP-20260927-79`：闸取**索引面** ⇒ 物化索引前索引须含点名件）。
	//   ★ 旧序对未跟踪新件**只**做 `git add -N` 意图登记 ⇒ 索引里没有内容 ⇒ 物化索引看不见改动；
	//     调序为「先 `git add` 再物化再跑闸」；被拦下时逐件 `git reset` 复原（别人的暂存一枚不动）。
	// 已暂存的删除态**不能**再进 git add（git 会报 `pathspec did not match any files`，
	// 而它本来就已经在索引里了）⇒ 只对"盘上还在的件"做暂存；删除态由后面的 commit pathspec 带上。
	addPaths := make([]string, 0, len(matched))
	for _, m := range matched {
		if _, stErr := os.Stat(filepath.Join(root, m)); stErr == nil {
			addPaths = append(addPaths, m)
		}
	}
	if _, err := gitRun(root, append([]string{"add", "-A", "--"}, addPaths...)...); err != nil {
		inv.setErr("failed", "git_add_failed", err.Error())
		fmt.Fprintf(stderr, "%s: `git add` 失败（暂存点名件）：%v ⇒ 不提交\n", progName, err)
		return exitFail
	}

	// ④′ **物化索引 + 跑快速档**（闸取**索引面**：物化树 = 本次要落的内容）；红时给归因三格 + 例外旗标判定。
	// ★ 2026-09-27（缺口 `GAP-20260927-434` · 与 `gate run` 那一支同形）：原来目录名按**秒级**时间戳拼 +
	//   `MkdirAll` 复用同名目录 ⇒ 同一秒内两次提交**共用同一处**日志目录；门禁脚本按 `--outdir` 读回
	//   `results.tsv` 数失败数（`report`）⇒ 后一次会把前一次落的表算成自己的（**陈旧判决回读**）。
	//   改成 `MkdirTemp`：名字前缀带**纳秒**时间戳（给人看的时序）、后缀由它加一段随机串，且**原子新建**
	//   —— 目录必是**本次调用新建的空目录** ⇒ 这一轮没落表就一定读不回（不靠 mtime 一类脆判据，
	//   也不与任何旧目录重名）。`logDirPattern` 不动：它是计划件里的**模式**（§九 M11 同一判据跑两遍必须一致）。
	prefix := "zerg-repo-commit-" + time.Now().Format("20060102-150405.000000000") + "-"
	// ★ 2026-12-08（P0 · 设计稿 v1.7 §4.1）：`--only` 档同样迁到 `~/.zerg/state/gates/`
	//   （系统临时区会被清 ⇒ 失败证据事后复查不到）。保留策略与缺省档同一个 pruneGateLogDirs。
	gateRoot := filepath.Join(stateDirOf(), "gates")
	if err := os.MkdirAll(gateRoot, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 建不了门禁日志根 %s（%v）⇒ 回落系统临时区（本趟日志事后可能被清）\n", progName, gateRoot, err)
		gateRoot = osTempRoot()
	}
	logDir, mkErr := os.MkdirTemp(gateRoot, prefix+"*")
	if mkErr != nil {
		inv.setErr("failed", "logdir_failed", mkErr.Error())
		fmt.Fprintf(stderr, "%s: 建不了门禁日志目录 %s：%v\n", progName, filepath.Join(gateRoot, prefix), mkErr)
		return exitFail
	}
	pruneGateLogDirs(gateRoot, logDir) // ★ 200MB / 30 天 / 最近 10 趟永不清 / 失败趟优先
	defer removeActiveMaterialized()   // ① 收口（登记已在 `materializeInto` 里，覆盖 checkout-index 全程）
	// ★ 改1（同指纹复用）：同指纹 + 阻断步全 PASS + 结果件在盘 ⇒ 直接引用那一趟，不重跑快速档。
	reuse := fresInfo.Reuse && !inv.noFast
	gtRC := exitOK
	var gtOut string
	if reuse {
		fmt.Fprintf(stderr, "%s: 门禁**复用** %s · 指纹 %s —— 同指纹最近一趟全绿（%s）⇒ 本笔不重跑快速档\n",
			progName, fresInfo.ReuseID, short16(fresInfo.ReuseFP), fresInfo.ReuseDir)
	} else {
		perf.gateStart()
		// ★ 治本（2026-12-01 · 实测：提交恒红 · 门①/⑩/73 全点名新件）：
		//   `--only` 模式**不 add**（`git commit --only` 只走 pathspec）⇒ 真索引里没有本笔件
		//   ⇒ `materializeIndex`（读**真索引**）物化出来的树 = **HEAD 的旧内容**
		//   ⇒ 门看不见本笔新增件（skeleton/workface/budget 三包、usage 里的 `--machine`）
		//   ⇒ 恒判红 ⇒ 提交永远落不了地 ⇒ 死循环（新件进不了 HEAD ⇒ 门永远看不见新件）。
		//   改：物化**临时索引**（`read-tree HEAD` + `add` 本笔件）⇒ 门看到的就是「这一笔提交后是什么样」。
		//   与 2110 行（删除路径）同一条机制 `materializeTempIndex` —— 只写临时索引，真索引一字不改。
		tmpIdx := filepath.Join(root, ".git", fmt.Sprintf("zerg-only-index-%d", os.Getpid()))
		defer os.Remove(tmpIdx)
		if _, e := gitRunIndex(root, tmpIdx, "read-tree", "HEAD"); e != nil {
			inv.setErr("failed", "tmp_index_failed", e.Error())
			fmt.Fprintf(stderr, "%s: 造不了临时索引（read-tree HEAD）：%v ⇒ 不提交\n", progName, e)
			return exitFail
		}
		if len(matched) > 0 {
			if _, e := gitRunIndex(root, tmpIdx, append([]string{"add", "--"}, matched...)...); e != nil {
				inv.setErr("failed", "tmp_index_failed", e.Error())
				fmt.Fprintf(stderr, "%s: 临时索引加不进本笔件：%v ⇒ 不提交\n", progName, e)
				return exitFail
			}
		}
		// ★ GAP-20261111-02 补（2026-12-12 实测三次）：`--only` 的临时索引只装「本笔点名件」，
		//   **不含真索引里已暂存的删除态** ⇒ 物化树里被删的件仍在（HEAD 版）、而引用它的守卫已删
		//   ⇒ `core: darwin build` 恒报 `undefined: cmdItaskStartGuarded` ⇒ 带删除的提交永远过不了闸。
		//   修：把真索引的**删除态**同样搬进临时索引（只认 D，不搬别人的新增/改动 —— 口径不扩大）。
		if dels := stagedDeletionPaths(root); len(dels) > 0 {
			args := append([]string{"update-index", "--force-remove", "--"}, dels...)
			if _, e := gitRunIndex(root, tmpIdx, args...); e != nil {
				inv.setErr("failed", "tmp_index_failed", e.Error())
				fmt.Fprintf(stderr, "%s: 临时索引搬不进已暂存的删除态：%v ⇒ 不提交\n", progName, e)
				return exitFail
			}
		}
		matRoot, mErr := materializeTempIndex(root, tmpIdx)
		if mErr != nil {
			// ★ 信号面收尾把物化子进程停掉 ⇒ 与改前同一条判词：人打断 = `130`（§九 M8），
			//   不报「物化失败 · 退码 8」（那不是失败，是有人在打断这一趟）。
			if errors.Is(mErr, errMatFillStopped) {
				return exitInterrupted
			}
			inv.setErr("blocked", "index_materialize_failed", mErr.Error())
			fmt.Fprintf(stderr, "%s: **物化索引失败：%v ⇒ 不给结论（退码 8 · 绝不静默回落到工作树面）**\n", progName, mErr)
			if rc := resetStagedPaths(root, matched, stderr); rc != exitOK {
				fmt.Fprintf(stderr, "%s: ⚠ 索引面复原失败 ⇒ 逐件暂存仍在：%s\n", progName, strings.Join(matched, " · "))
			}
			fmt.Fprintf(stderr, "下一步：zerg repo uncommitted（看索引面与工作树的差）\n")
			return exitBlocked
		}
		gtRC, gtOut, err = runFastGateCapture(root, matRoot, logDir, !inv.noFast)
		if err != nil {
			inv.setErr("failed", "gate_run_failed", err.Error())
			fmt.Fprintf(stderr, "%s: 跑不动门禁脚本：%v\n", progName, err)
			return exitFail
		}
		fmt.Fprint(stderr, gtOut)

		// ★ SD-13（2026-12-08 · 设计稿 §4.2 B 案）：门报 `undefined: X` ⇒ 把**提供 X 的已改动件**
		//   补进**临时索引**（只给门看 · `git commit --only` 的 paths 不含它们 ⇒ 不进本笔），再跑一次。
		//   为什么需要：`--only` 的临时索引 = `HEAD` ＋ 点名件；点名件引用了同一批里另一个未点名的
		//   新符号时（实测 `store.SnapshotStale`），门照旧看不到那件 ⇒ 编译红，且报错指向调用方行号。
		//   只补一次、只补 Go 源里能定位到定义者的件 —— 定位不到就让门照旧红（fail-closed，不猜）。
		if gtRC != exitOK {
			adds := commitClosureAdds(root, matched, gtOut)
			if len(adds) == 0 {
				if syms := ccUndefinedSymbols(gtOut); len(syms) > 0 {
					fmt.Fprintf(stderr,
						"%s: 门报缺符号，但**定位不到提供者**（缺的符号：%s）—— 是本笔少点名了定义它的件？`--only` 只把点名件放进临时索引，未点名件按 HEAD 旧内容参与构建\n",
						progName, strings.Join(syms, " · "))
				}
			}
			if len(adds) > 0 {
				if _, e := gitRunIndex(root, tmpIdx, append([]string{"add", "--"}, adds...)...); e == nil {
					if mr2, e2 := materializeTempIndex(root, tmpIdx); e2 == nil {
						fmt.Fprintf(stderr,
							"%s: 门报缺符号 ⇒ 已把「提供者」补进**临时索引**（只给门看，不进本笔提交）：%s\n",
							progName, strings.Join(adds, " · "))
						matRoot = mr2
						if rc2, out2, e3 := runFastGateCapture(root, matRoot, logDir, !inv.noFast); e3 == nil {
							gtRC, gtOut = rc2, out2
							fmt.Fprint(stderr, gtOut)
						}
					}
				}
			}
		}
	}
	if gtRC != exitOK {
		// ★ `GAP-20260927-132` ④（2026-10-06）：豁免的**成立判据**改读 `<logDir>/results.tsv` 的**状态列**
		//   —— 旧形态是对整段门禁输出做**子串包含**（点任一步名即可豁免整趟，且 FAIL / BLOCKED 一视同仁）。
		//   三条口径：① 点名的步必须在**结果表状态列**里出现（✗ 不认自由文本）；
		//     ② **只许豁免 FAIL**（点名到 PASS/REPORT ⇒ 不成立）；③ **禁豁免 BLOCKED** ——
		//     结果表里**只要还有任何 BLOCKED 步**，本次一律不豁免（「不给结论」≠ 红 ⇒ 不许一键洗掉）。
		//   结果表读不到 / 0 行 ⇒ **fail-closed**：不许拿「读不到」当豁免依据。
		waivedOK := len(waive) > 0 && reason != ""
		missing := []string{} // 点名了、结果表里没有（或那一行不是 FAIL）的步
		banned := []string{}  // 点名到 BLOCKED（禁豁免）的步
		hasBlocked := false   // 结果表里是否还有任何 BLOCKED 步
		statusPath := filepath.Join(logDir, "results.tsv")
		statuses, sErr := readGateResultsStatuses(statusPath)
		if sErr != nil || len(statuses) == 0 {
			why := "结果表 0 行"
			if sErr != nil {
				why = sErr.Error()
			}
			fmt.Fprintf(stderr, "%s: `--waive` **判不了**：读不到结果表 %s（%s）⇒ 不许豁免（fail-closed）\n",
				progName, statusPath, why)
			waivedOK = false
		} else {
			for _, st := range statuses {
				if st == "BLOCKED" {
					hasBlocked = true
				}
			}
			for _, w := range waive {
				st, ok := statuses[w]
				switch {
				case !ok:
					missing = append(missing, w)
				case st == "BLOCKED":
					banned = append(banned, w)
				case st != "FAIL":
					missing = append(missing, w+"（结果表状态="+st+"）")
				}
			}
			if len(missing) > 0 || len(banned) > 0 || hasBlocked {
				waivedOK = false
			}
		}
		if waivedOK {
			// **带审计的显式例外**（`Q-104` 已拍）：照实记账、照实打印，**不换出口**（仍然不是 `--no-verify`）。
			fmt.Fprintf(stderr, "%s: ⚠ **例外旗标生效**：`--waive %s`（理由：%s）—— 快速档 rc=%d 的这几步**带账放行**\n",
				progName, strings.Join(waive, " · "), reason, gtRC)
			fmt.Fprintf(stderr, "%s: 这次例外会落进 `%s`（谁 · 什么时候 · 哪一步 · 什么理由 —— 「红」从此可回读）\n", progName, auditPath)
			fmt.Fprintf(stderr, "%s: ★ 绕行仍然**只有**人能显式做（`git commit --no-verify`）；命令面**不提供** `--no-verify`，本旗标只是把它换成可查的那一条\n", progName)
		} else {
			// fail-closed：rc=1 有失败项、rc=2 不给结论都拦 ⇒ **退码直通不翻译**
			line := commitAuditLine{At: time.Now().Format(time.RFC3339), Event: "gate_blocked", By: by,
				Mode: "only", Only: paths, Excluded: excluded, GateRC: gtRC, AuditPath: auditPath}
			if len(waive) > 0 {
				line.Waive, line.Reason = waive, reason
				if len(missing) > 0 {
					line.Note = "点名要豁免的步名不在这一次的报面上：" + strings.Join(missing, " · ")
				}
			}
			if aerr := appendCommitAudit(auditPath, line); aerr != nil {
				fmt.Fprintf(stderr, "%s: ⚠ 撞红那一行审计落不下：%v\n", progName, aerr)
				// ★ 补偿行：把「主落点失败」本身记账到备用落点（**不**改判决 · **不**改退码）。
				if cerr := appendAuditCompensation(by, auditPath, aerr); cerr == nil {
					fmt.Fprintf(stderr, "%s: 已把「主落点失败」记一条补偿行到备用落点 %s\n", progName, fallbackAuditPath())
				} else {
					fmt.Fprintf(stderr, "%s: ⚠ 补偿行也落不下（%s）：%v —— 只出声（判决/退码一字不变）\n",
						progName, fallbackAuditPath(), cerr)
				}
			}
			if gtRC == exitFail {
				inv.setErr("failed", "gate_failed", "快速档有失败项")
			} else {
				inv.setErr("usage", "gate_blocked", "快速档不给结论")
			}
			fmt.Fprintf(stderr, "%s: **快速档没过（rc=%d）⇒ 不提交**（索引面与工作树逐字未动 · 日志 %s）\n", progName, gtRC, logDir)
			if len(missing) > 0 {
				fmt.Fprintf(stderr, "  `--waive` 点名的 %s **不在**这一次的**结果表状态列**上（或那一行不是 FAIL）⇒ 例外旗标不生效（豁免不许挂在空气上）\n", strings.Join(missing, " · "))
			}
			if len(banned) > 0 {
				fmt.Fprintf(stderr, "  `--waive` 点名的 %s 在结果表里是 **BLOCKED（不给结论）** ⇒ **禁豁免**（只许豁免 FAIL）\n", strings.Join(banned, " · "))
			}
			if hasBlocked {
				fmt.Fprintf(stderr, "  结果表里还有 **BLOCKED（不给结论）** 的步 ⇒ 本次一律**不豁免**（不给结论 ≠ 红 ⇒ 不许一键洗掉整趟）\n")
			}
			fmt.Fprintf(stderr, "  归因：步名逐字见上面门禁原样输出 · 日志目录 %s · 复核命令 `bash scripts/gates/precommit-gates.sh --fast --outdir %s`\n", logDir, logDir)
			fmt.Fprintf(stderr, "  合法出口三个：① 等并行写者收工后重跑 ② 按日志逐条复核 ③ 确需人签例外 ⇒ `--waive <步名> --reason <…> --yes`（**进审计**）\n")
			// 缺口 `GAP-20260927-79`：调序后索引面在跑闸前已含点名件 ⇒ **被拦下必须复原**（别人的暂存一枚不动）。
			if rrc := resetStagedPaths(root, matched, stderr); rrc != exitOK {
				fmt.Fprintf(stderr, "%s: ⚠ 索引面复原失败 ⇒ 逐件暂存仍在：%s\n", progName, strings.Join(matched, " · "))
			}
			// ★ 2026-12-08（P0/T4）：`--only` 档被拦下也落一页「未落地」回执（缺省档与删除档同款），
			//   并把红因数组交给 `--json reds`（与回执同源）。
			writeBlockedReceipt(message, "only", matched, logDir, gtRC, stderr)
			emitRedsJSON(stdout, inv, logDir)
			return gtRC
		}
	} else {
		fmt.Fprintf(stderr, "%s: 快速档 rc=0 ✓（**索引面** · 日志 %s）⇒ 放行本次提交\n", progName, logDir)
	}
	if p, perr := issuePrecommitPass(root, "", logDir); perr == nil {
		precommitPassPath = p
		defer os.Remove(p)
		fmt.Fprintf(stderr, "%s: 已发钩子通行证（单次 · 600s）⇒ 钩子不再重复跑快速档\n", progName)
	}

	// ⑤ 提交：点名件已在 ④ **暂存**（缺口 `GAP-20260927-79` 调序 —— 物化索引须先含内容；不再需要
	// `git add -N` 意图登记）；pathspec 走 argv（`exec.Command` 经 fork/exec、不经 `sh -c`）。
	// `git commit --only` 仍**只落点名件**（别人的暂存件原样保留）。
	msgPath := filepath.Join(logDir, "commit-message.txt")
	if err := os.WriteFile(msgPath, []byte(msg), 0o600); err != nil {
		inv.setErr("failed", "message_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 提交信息临时件写不了：%v\n", progName, err)
		return exitFail
	}
	preHead, _ := gitRun(root, "rev-parse", "--short", "HEAD")
	preHead = strings.TrimSpace(preHead)
	rc := runGitCommitOnly(root, msgPath, paths, stdout, stderr)
	head := preHead
	if rc == exitOK {
		if h, err := gitRun(root, "rev-parse", "--short", "HEAD"); err == nil {
			head = strings.TrimSpace(h)
		}
	}

	// ⑥ 三格对拍（缺一格不给结论）：① 点名的件真进了这次提交 ② 别人的暂存件一枚都没少 ③ 条数
	postEntries, perr := gitpaths.List(root, gitpaths.FaceDiffCached)
	postStaged := []string{}
	if perr == nil {
		postStaged = entryNames(postEntries)
	}
	committed := []string{}
	if rc == exitOK {
		if s, err := gitRun(root, "-c", "core.quotepath=false", "show", "--name-only", "--pretty=format:", "HEAD"); err == nil {
			committed = splitLines(s)
		}
	}
	keptBack := setMinusNamed(preStaged, paths) // ★ 同上：点名目录下别人的暂存也算点名面
	short := []string{}
	for _, k := range keptBack {
		if !containsLine(postStaged, k) {
			short = append(short, k)
		}
	}
	same, extra, missingF := compareOnlySets(paths, committed) // ★ 事后对账：目录按前缀展开 · 单件按字面

	// ⑦ 审计（先落盘再报判决；落不下 ⇒ 报面照实点名，不改判决）
	line := commitAuditLine{At: time.Now().Format(time.RFC3339), Event: "commit", By: by, Mode: "only",
		Only: paths, Excluded: excluded, GateRC: gtRC, Head: head, Commit: head, AuditPath: auditPath}
	line.GateStage, line.GateStageNote = commitTierCells(fresInfo)
	// ★ 改1（只追加）：复用/现跑 · 路径 · 指纹 · （现跑时的）三态判词。
	line.GateReuse, line.GateReuseRun, line.GateReuseFP, line.GateReuseWhy = commitReuseCells(fresInfo, reuse, logDir)
	if len(waive) > 0 {
		line.Waive, line.Reason = waive, reason
	}
	if rc != exitOK {
		line.Event, line.Note = "commit_rejected", "提交被拦（rc="+fmt.Sprintf("%d", rc)+"）"
	}
	if aerr := appendCommitAudit(auditPath, line); aerr != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 审计落不下（%s）：%v —— 判决照旧（本行只记账）\n", progName, auditPath, aerr)
		// ★ 补偿行：把「主落点失败」本身记账到备用落点（**不**改判决 · **不**改退码 · **不**升 fail-closed）。
		if cerr := appendAuditCompensation(by, auditPath, aerr); cerr == nil {
			fmt.Fprintf(stderr, "%s: 已把「主落点失败」记一条补偿行到备用落点 %s\n", progName, fallbackAuditPath())
		} else {
			fmt.Fprintf(stderr, "%s: ⚠ 补偿行也落不下（%s）：%v —— 只出声（判决/退码一字不变）\n",
				progName, fallbackAuditPath(), cerr)
		}
	}

	// ★ 「轮 = 一笔提交」：一笔提交落一页回执（缺口 `GAP-20261005-16`）—— 只在本笔真落地时写。
	if rc == exitOK {
		writeCommitReceipt(message, head, "only", paths, by, stderr)
		// ★ T-06：性能台账（只记真落地的这笔 · 落不下只告警 · 退码一字不动）
		gm := "现跑"
		if reuse {
			gm = "复用"
		}
		writeCommitPerf(stderr, perf.done(head, gm, gtRC, logDir))
	}

	// ⑧ 被排除件那一片：**显式逐条**（不是「我们跳过了」；`N=0` 也写口径，不许沉默）
	fmt.Fprintf(stderr, "%s: %s\n", progName, commitExcludedNote(excluded))
	for _, e := range excluded {
		fmt.Fprintf(stderr, "  · %s\n", e)
	}
	if rc != exitOK {
		fmt.Fprintf(stderr, "%s: **提交未落地（rc=%d）** ⇒ 索引面与工作树均未按本命令改动（`--only` 模式不 `add` ⇒ 失败时索引面天然未动）\n", progName, rc)
		return rc
	}
	if !same {
		// 对拍不合 ⇒ 判红（退码 2）：这是「只提交我点名的」那一格崩了
		inv.setErr("usage", "committed_mismatch", "提交的件集与点名清单不一致")
		fmt.Fprintf(stderr, "%s: **提交的件集与点名清单不一致 ⇒ 判红**（退码 2）\n", progName)
		if len(extra) > 0 {
			fmt.Fprintf(stderr, "  多出来的：%s\n", strings.Join(extra, " · "))
		}
		if len(missingF) > 0 {
			fmt.Fprintf(stderr, "  少了的  ：%s\n", strings.Join(missingF, " · "))
		}
		fmt.Fprintf(stderr, "  回滚：`git reset --soft HEAD~1`（D2 可逆 · 提交内容面）\n")
		return exitUsage
	}
	if len(short) > 0 {
		inv.setErr("failed", "others_staged_lost", "别人的暂存件少了")
		fmt.Fprintf(stderr, "%s: **别人的暂存件少了一枚**（本该只许多不许少）⇒ 判红：%s\n", progName, strings.Join(short, " · "))
		return exitFail
	}
	fmt.Fprintf(stderr, "%s: 对拍 ✓ ① 提交的 %d 件与点名清单逐件相同 ② 别人的暂存 %d 件一件没少、点名件已不在暂存面 ③ 头 %s · 门禁 rc=%d\n",
		progName, len(committed), len(keptBack), head, gtRC)
	for _, f := range committed {
		fmt.Fprintln(stdout, f)
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		onlyRow["head"], onlyRow["staged"] = head, strings.Join(postStaged, ",")
		onlyRow["gate_rc"], onlyRow["commit"] = fmt.Sprintf("%d", gtRC), head
		onlyRow["message_path"], onlyRow["log_dir"] = msgPath, logDir
		onlyRow["gate_stage"], onlyRow["gate_stage_note"] = commitTierCells(fresInfo)
		return selectJSON(stdout, stderr, inv, inv.path, repoCommitEmitFields(inv), onlyRow)
	}
	return exitOK
}

// ══════════════════════════ `GAP-20261009-17`：「只撤跟踪」模式（`repo commit --removed`）══════════════════════════
//
// 病根：`repo commit` 落不下**纯删除面**（把某件从跟踪面摘掉、**件留盘**）—— 两模式各有一处堵死：
//
//	· `--file` 模式要求索引面**先空**（删除面挂索引即拒执 rc=2）；
//	· `--only` 模式走 `git commit --only`，它取**工作树内容** ⇒ 结构上表达不了「索引删、工作树留」，
//	  反而把已撤索引的件**加回**。
//
// 修法（Mr2109 代拍 · 窄口径 · 缺口 `GAP-20261009-17`）：临时索引 = HEAD 全量 ＋ 点名件的**删除态**
// ⇒ 用该临时索引 commit ⇒ **真索引一字不动** ⇒ 别人的暂存**天然原样保留**（不靠「先记后还原」两趟）。
// ★ 全程**只动索引/临时索引**，✗ 绝不碰工作树件（「件留盘」是本模式的定义）。
func repoCommitRemoved(inv *invocation, stdout, stderr io.Writer, paths []string, message string) int {
	// ⓪ 多余位置参数 ⇒ 拒执（照 `--only` 同一口径：多件要逐件 `--removed`）。
	if len(inv.args) > 0 {
		inv.setErr("usage", "removed_extra_positional", "`--removed` 一次只吃一枚值：多件要逐件 `--removed`")
		fmt.Fprintf(stderr, "%s: `--removed` **一次只吃一枚值** —— 多件要逐件写（`--removed <件1> --removed <件2> …`）\n", progName)
		fmt.Fprintf(stderr, "多余的 %d 个位置参数：%s\n", len(inv.args), strings.Join(inv.args, " · "))
		return exitUsage
	}
	// ① 禁词 / 通配：**照默认模式那张表逐字**（`--removed` 不是批量暂存的后门）。
	for _, f := range paths {
		for _, bad := range gitForbiddenStaging {
			if f == bad {
				inv.setErr("usage", "bulk_staging_forbidden", "禁批量暂存")
				fmt.Fprintf(stderr, "%s: `--removed %s` 是**批量暂存**写法 ⇒ 拒执（退码 2）\n", progName, f)
				return exitUsage
			}
		}
		if strings.ContainsAny(f, "*?[") || strings.HasPrefix(f, ":") {
			inv.setErr("usage", "glob_staging_forbidden", "禁通配")
			fmt.Fprintf(stderr, "%s: `--removed %s` 含通配/路径规格 ⇒ 拒执（退码 2 · 一次只点名一件件）\n", progName, f)
			return exitUsage
		}
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		inv.setErr("blocked", "not_a_git_repo", "仓根下没有 .git")
		fmt.Fprintf(stderr, "%s: %s 下没有 .git ⇒ 不是 git 工作树（退码 8）\n", progName, root)
		fmt.Fprintf(stderr, "下一步：zerg repo status（确认这里是 git 工作树）\n")
		return exitBlocked
	}
	// ② 点名件逐条必须是**当前索引里的删除态**（照 want 的复现：先 `git rm --cached <件>`）——
	//    否则本模式的语义不成立（「只撤跟踪」的前提正是它已被撤出索引）。
	for _, p := range paths {
		if !removedIsDeletion(root, p) {
			inv.setErr("usage", "removed_not_staged_deletion", "点名件不在挂索引的删除面上")
			fmt.Fprintf(stderr, "%s: `--removed %s` 不在**挂索引的删除面**上 ⇒ 拒执（退码 2）\n", progName, p)
			fmt.Fprintf(stderr, "本模式只认「已 `git rm --cached <件>`（撤索引 · 件留盘）」那一态；先撤索引再来\n")
			return exitUsage
		}
	}
	// ③ 撞车：别人正在写这个仓
	if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); err == nil {
		inv.setErr("conflict", "repo_busy", "另一个 git 进程正在写这个仓")
		fmt.Fprintf(stderr, "%s: `.git/index.lock` 在 ⇒ **被占**（另有 git 进程在写这个仓）—— 退码 14（可等可重来）\n", progName)
		return exitConflict
	}
	// ④ 提交前读数：真索引面（= HEAD ＋ 删除态 ＋ 别人的暂存）—— 别人的暂存本模式**天然不动**。
	preEntries, err := gitpaths.List(root, gitpaths.FaceDiffCached)
	if err != nil {
		inv.setErr("blocked", "git_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 读不了暂存面：%v ⇒ 不给结论（退码 8）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：zerg repo status（看暂存面现态）\n")
		return exitBlocked
	}
	preStaged := entryNames(preEntries)
	excluded := setMinus(preStaged, paths)
	by := strings.TrimSpace(inv.flagVal("--by"))
	if by == "" {
		by = "（未声明）"
	}
	proposalID := strings.TrimSpace(inv.flagVal("--proposal"))
	trace := strings.TrimSpace(inv.flagVal("--trace"))
	criterion := strings.TrimSpace(inv.flagVal("--criterion"))
	msg := commitMessageTemplate(message, proposalID, by, trace, criterion, paths)
	logDirPattern := filepath.Join(os.TempDir(), "zerg-repo-commit-<YYYYMMDD-HHMMSS>")
	auditPath := commitAuditPath()
	removedRow := map[string]string{
		"head": "", "files": strings.Join(paths, ","), "staged": strings.Join(preStaged, ","),
		"gate_rc": "", "commit": "", "message_path": "", "log_dir": logDirPattern,
	}
	// ⑤ 三态：`--dry-run` ⇒ 计划件 rc=0；缺 `--yes` ⇒ 计划件 + rc=2；确认档齐 ⇒ 真跑。
	if inv.dryRun || !inv.yes {
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未暂存、未提交、未跑门禁）")
		fmt.Fprintf(stdout, "  动作     : %s repo commit **--removed**（只撤跟踪；临时索引 = HEAD ＋ 点名件的删除态）\n", progName)
		fmt.Fprintf(stdout, "  仓       : %s\n", root)
		fmt.Fprintf(stdout, "  撤跟踪件 : %d 件 —— %s（件**留盘**，只从跟踪面摘掉）\n", len(paths), strings.Join(paths, " · "))
		fmt.Fprintf(stdout, "  进提交的路: 临时索引 = HEAD ＋ 点名件删除态 ⇒ git commit -F <临时件>（**不动真索引** ⇒ 别人的暂存原样保留）\n")
		fmt.Fprintf(stdout, "  别人的暂存: %s\n", commitExcludedNote(excluded))
		fmt.Fprintf(stdout, "  门禁     : bash scripts/gates/precommit-gates.sh%s --outdir %s（**退码直通**）\n", gateFastFlag(!inv.noFast), logDirPattern)
		// ★ 2026-10-28（两档制）：干跑也把**提交档判决**如实打出来（只读；退码不动）。
		tierInfo := gateFreshnessDryRun(root, stdout)
		tierStage, tierNote := commitTierCells(tierInfo)
		removedRow["gate_stage"], removedRow["gate_stage_note"] = tierStage, tierNote
		printMatTreePlan(root, stdout) // ⑤ 只读面（零删 · 与 `reapStaleMatTrees` 同源同判据）
		fmt.Fprintf(stdout, "  提交信息 :\n")
		for _, ln := range strings.Split(strings.TrimRight(msg, "\n"), "\n") {
			fmt.Fprintf(stdout, "    | %s\n", ln)
		}
		fmt.Fprintf(stdout, "  出口     : git commit -F <临时件>（**不加 `--no-verify`** —— 命令面一律不接受它）\n")
		if !inv.yes {
			fmt.Fprintf(stdout, "  未执行   : 缺 `--yes` ⇒ 不执行（fail-closed：从不提问）\n")
		}
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			_ = selectJSON(stdout, stderr, inv, inv.path, repoCommitEmitFields(inv), removedRow)
		}
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未跑门禁、未暂存、未提交）")
		if !inv.yes && !inv.dryRun {
			fmt.Fprintf(stderr, "%s: `repo commit --removed` 要 `--yes`（D2 档：提交可逆 —— `git reset --soft HEAD~1`）⇒ 缺它不执行\n", progName)
			return exitUsage
		}
		return exitOK
	}

	// ⑤′ **门新鲜度闸**（缺口 `GAP-20260928-194`）：同另两模式同一处 —— 本闸只管「提交」这一个落地动作。
	// ★ T-06：本笔的计时器（只记账 · 不改判决）。
	perf := newCommitPerf("removed", len(paths))
	fresRC, fresInfo := gateFreshnessGate(root, "removed", inv, stderr)
	if fresRC != exitOK {
		return fresRC
	}

	// ⑥ **造临时索引 = HEAD ＋ 点名件的删除态**（★ 只动临时索引 · 真索引一字不动）
	// ★ 2026-12-08（P0 · 设计稿 v1.7 §4.1）：`--removed` 档同样迁到 `~/.zerg/state/gates/`。
	gateRoot := filepath.Join(stateDirOf(), "gates")
	if err := os.MkdirAll(gateRoot, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 建不了门禁日志根 %s（%v）⇒ 回落系统临时区（本趟日志事后可能被清）\n", progName, gateRoot, err)
		gateRoot = osTempRoot()
	}
	logDir, mkErr := os.MkdirTemp(gateRoot, "zerg-repo-commit-"+time.Now().Format("20060102-150405.000000000")+"-*")
	if mkErr != nil {
		inv.setErr("failed", "logdir_failed", mkErr.Error())
		fmt.Fprintf(stderr, "%s: 建不了门禁日志目录：%v\n", progName, mkErr)
		return exitFail
	}
	pruneGateLogDirs(gateRoot, logDir) // ★ 200MB / 30 天 / 最近 10 趟永不清 / 失败趟优先
	defer removeActiveMaterialized()   // ① 收口（登记已在 `materializeInto` 里，覆盖 checkout-index 全程）
	tmpIndex := filepath.Join(root, ".git", fmt.Sprintf("zerg-removed-index-%d", os.Getpid()))
	defer os.Remove(tmpIndex)
	if _, err := gitRunIndex(root, tmpIndex, "read-tree", "HEAD"); err != nil {
		inv.setErr("failed", "tmp_index_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 造不了临时索引（read-tree HEAD）：%v ⇒ 不提交\n", progName, err)
		return exitFail
	}
	if _, err := gitRunIndex(root, tmpIndex, append([]string{"update-index", "--force-remove", "--"}, paths...)...); err != nil {
		inv.setErr("failed", "tmp_index_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 临时索引置删除态失败：%v ⇒ 不提交\n", progName, err)
		return exitFail
	}
	// ⑦ 物化**临时索引** + 跑快速档（闸取**本次要落的内容面** = 临时索引；与缺省/`--only` 两模式同源）
	perf.gateStart()
	matRoot, mErr := materializeTempIndex(root, tmpIndex)
	if mErr != nil {
		// ★ 信号面收尾把物化子进程停掉 ⇒ 与改前同一条判词：人打断 = `130`（§九 M8），
		//   不报「物化失败 · 退码 8」（那不是失败，是有人在打断这一趟）。
		if errors.Is(mErr, errMatFillStopped) {
			return exitInterrupted
		}
		inv.setErr("blocked", "index_materialize_failed", mErr.Error())
		fmt.Fprintf(stderr, "%s: **物化临时索引失败：%v ⇒ 不给结论（退码 8 · 绝不静默回落到工作树面）**\n", progName, mErr)
		fmt.Fprintf(stderr, "下一步：zerg repo uncommitted（看索引面与工作树的差）\n")
		return exitBlocked
	}
	gtRC, err := runFastGate(root, matRoot, logDir, !inv.noFast, stderr)
	if err != nil {
		inv.setErr("failed", "gate_run_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 跑不动门禁脚本：%v\n", progName, err)
		return exitFail
	}
	if gtRC != exitOK {
		// ★ 本模式**从未动过真索引**（删除面挂在临时索引上）⇒ 被拦下时索引面与工作树**天然逐字未动**。
		if gtRC == exitFail {
			inv.setErr("failed", "gate_failed", "快速档有失败项")
		} else {
			inv.setErr("usage", "gate_blocked", "快速档不给结论")
		}
		line := commitAuditLine{At: time.Now().Format(time.RFC3339), Event: "gate_blocked", By: by,
			Mode: "removed", Only: paths, Excluded: excluded, GateRC: gtRC, AuditPath: auditPath}
		if aerr := appendCommitAudit(auditPath, line); aerr != nil {
			fmt.Fprintf(stderr, "%s: ⚠ 撞红那一行审计落不下：%v\n", progName, aerr)
		}
		fmt.Fprintf(stderr, "%s: **快速档没过（rc=%d）⇒ 不提交**（真索引与工作树逐字未动 · 日志 %s）\n", progName, gtRC, logDir)
		// ★ 2026-12-08（P0/T4）：`--removed` 档被拦下也落一页「未落地」回执，并把红因交给 `--json reds`。
		writeBlockedReceipt(message, "removed", paths, logDir, gtRC, stderr)
		emitRedsJSON(stdout, inv, logDir)
		return gtRC
	}
	fmt.Fprintf(stderr, "%s: 快速档 rc=0 ✓（临时索引面 · 日志 %s）⇒ 放行本次提交\n", progName, logDir)
	// ★ 破环口（GAP-20261027-05 · 2026-10-27）：命令面这一趟已经把**同一索引面**的快速档跑过并通过，
	// 钩子再跑一趟不但重复（每笔 +10 分钟），更致命的是**它不认 `--waive`** ⇒ 人签例外在钩子面前失效。
	// 处置：发一枚**单次、短时**通行证（内容 = 本次日志目录），由后续 `git commit` 的子进程环境带给钩子；
	// 钩子核到「文件在 + 内容非空 + 不超过 600 秒 + 与本次 OUT 同一目录」才跳过，核不到照旧自己跑。
	// 通行证用完即删（钩子负责），命令面退出前也会兜底删。
	if p, perr := issuePrecommitPass(root, tmpIndex, logDir); perr == nil {
		precommitPassPath = p
		defer os.Remove(p)
		fmt.Fprintf(stderr, "%s: 已发钩子通行证（单次 · 600s · 内容=日志目录）⇒ 钩子不再重复跑快速档\n", progName)
	}

	// ⑧ 提交：用**临时索引** commit（★ 真索引一字不动 ⇒ 别人的暂存原样保留）
	msgPath := filepath.Join(logDir, "commit-message.txt")
	if err := os.WriteFile(msgPath, []byte(msg), 0o600); err != nil {
		inv.setErr("failed", "message_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 提交信息临时件写不了：%v\n", progName, err)
		return exitFail
	}
	preHead, _ := gitRun(root, "rev-parse", "--short", "HEAD")
	preHead = strings.TrimSpace(preHead)
	rc := runGitCommitIndex(root, tmpIndex, msgPath, stdout, stderr)
	head := preHead
	if rc == exitOK {
		if h, err := gitRun(root, "rev-parse", "--short", "HEAD"); err == nil {
			head = strings.TrimSpace(h)
		}
	}
	// ⑨ 三格对拍：① 落库的件集 == 点名件 ② 别人的暂存一枚没少 ③ 工作树件仍在（本模式不碰工作树）
	committed := []string{}
	if rc == exitOK {
		if s, err := gitRun(root, "-c", "core.quotepath=false", "show", "--name-only", "--pretty=format:", "HEAD"); err == nil {
			committed = splitLines(s)
		}
	}
	postEntries, perr := gitpaths.List(root, gitpaths.FaceDiffCached)
	postStaged := []string{}
	if perr == nil {
		postStaged = entryNames(postEntries)
	}
	same, extra, missingF := compareFileSets(paths, committed)
	line := commitAuditLine{At: time.Now().Format(time.RFC3339), Event: "commit", By: by, Mode: "removed",
		Only: paths, Excluded: excluded, GateRC: gtRC, Head: head, Commit: head, AuditPath: auditPath}
	line.GateStage, line.GateStageNote = commitTierCells(fresInfo)
	// ★ 改1（只追加）：本档**一律现跑** —— 判定面是临时索引（HEAD ＋ 删除态），与工作树指纹不同源，
	//   用工作树上那趟绿结果复用会漏掉「删掉的文件还被谁引用」这一面 ⇒ 结构性不许复用。
	line.GateReuse, line.GateReuseRun, line.GateReuseFP, _ = commitReuseCells(fresInfo, false, logDir)
	line.GateReuseWhy = "撤跟踪档（--removed）：判定面 = 临时索引（HEAD ＋ 删除态），与工作树指纹不同源 ⇒ 一律现跑"
	if rc != exitOK {
		line.Event, line.Note = "commit_rejected", "提交被拦（rc="+fmt.Sprintf("%d", rc)+"）"
	}
	if aerr := appendCommitAudit(auditPath, line); aerr != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 审计落不下（%s）：%v —— 判决照旧（本行只记账）\n", progName, auditPath, aerr)
	}
	if rc == exitOK {
		writeCommitReceipt(message, head, "removed", paths, by, stderr) // 「轮 = 一笔提交」：缺口 `GAP-20261005-16`
		// ★ T-06：性能台账（本档一律现跑 —— 判定面是临时索引，结构上不许复用 · 落不下只告警）
		writeCommitPerf(stderr, perf.done(head, "现跑", gtRC, logDir))
	}
	fmt.Fprintf(stderr, "%s: %s\n", progName, commitExcludedNote(excluded))
	for _, e := range excluded {
		fmt.Fprintf(stderr, "  · %s\n", e)
	}
	if rc != exitOK {
		fmt.Fprintf(stderr, "%s: **提交未落地（rc=%d）** ⇒ 真索引与工作树均未动（本模式只动临时索引）\n", progName, rc)
		return rc
	}
	if !same {
		inv.setErr("usage", "committed_mismatch", "落库的件集与点名清单不一致")
		fmt.Fprintf(stderr, "%s: **落库的件集与点名清单不一致 ⇒ 判红**（退码 2）\n", progName)
		if len(extra) > 0 {
			fmt.Fprintf(stderr, "  多出来的：%s\n", strings.Join(extra, " · "))
		}
		if len(missingF) > 0 {
			fmt.Fprintf(stderr, "  少了的  ：%s\n", strings.Join(missingF, " · "))
		}
		fmt.Fprintf(stderr, "  回滚：`git reset --soft HEAD~1`（D2 可逆 · 提交内容面）\n")
		return exitUsage
	}
	short := []string{}
	for _, k := range excluded {
		if !containsLine(postStaged, k) {
			short = append(short, k)
		}
	}
	if len(short) > 0 {
		inv.setErr("failed", "others_staged_lost", "别人的暂存件少了")
		fmt.Fprintf(stderr, "%s: **别人的暂存件少了一枚**（本该只许多不许少）⇒ 判红：%s\n", progName, strings.Join(short, " · "))
		return exitFail
	}
	fmt.Fprintf(stderr, "%s: 对拍 ✓ ① 撤跟踪的 %d 件与点名清单逐件相同 ② 别人的暂存 %d 件一件没少 ③ 头 %s · 门禁 rc=%d\n",
		progName, len(committed), len(excluded), head, gtRC)
	for _, f := range committed {
		fmt.Fprintln(stdout, f)
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		removedRow["head"], removedRow["staged"] = head, strings.Join(postStaged, ",")
		removedRow["gate_rc"], removedRow["commit"] = fmt.Sprintf("%d", gtRC), head
		removedRow["message_path"], removedRow["log_dir"] = msgPath, logDir
		removedRow["gate_stage"], removedRow["gate_stage_note"] = commitTierCells(fresInfo)
		return selectJSON(stdout, stderr, inv, inv.path, repoCommitEmitFields(inv), removedRow)
	}
	return exitOK
}

// removedIsDeletion —— path 在当前**真索引**里是不是「删除态」（`git diff --cached` 报 D）。
func removedIsDeletion(root, path string) bool {
	out, err := gitRun(root, "-c", "core.quotepath=false", "diff", "--cached", "--name-status", "--", path)
	if err != nil {
		return false
	}
	for _, ln := range splitLines(out) {
		f := strings.SplitN(ln, "\t", 2)
		if len(f) == 2 && strings.HasPrefix(f[0], "D") && f[1] == path {
			return true
		}
	}
	return false
}

// gitRunIndex —— 跑一条 git 命令，但**索引面指到 indexFile**（`GIT_INDEX_FILE`）⇒ 只动临时索引、不碰真索引。
func gitRunIndex(root, indexFile string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.quotepath=false"}, args...)...)
	cmd.Env = append(stripGitIndexFace(os.Environ()), "GIT_INDEX_FILE="+indexFile)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s：%v（%s）", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// materializeTempIndex —— 物化**临时索引**（`git checkout-index` 走 `GIT_INDEX_FILE`）⇒ 闸取本次要落的内容面。
// 与 `materializeIndex` 同形（补 `.git`/`bin` 两枚链接的理由逐字同上），差别只在索引面指到临时索引。
func materializeTempIndex(root, indexFile string) (string, error) {
	return materializeInto(root, func(dir string) error {
		prefix := dir + string(os.PathSeparator)
		if _, err := gitRunIndex(root, indexFile, "checkout-index", "-a", "-f", "--prefix="+prefix); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join(root, ".git"), filepath.Join(dir, ".git")); err != nil {
			return err
		}
		if st, err := os.Stat(filepath.Join(root, "bin")); err == nil && st.IsDir() {
			if err := os.Symlink(filepath.Join(root, "bin"), filepath.Join(dir, "bin")); err != nil {
				return err
			}
		}
		return nil
	})
}

// precommitPassPath —— 本进程刚跑过快速档并通过时，给钩子的**单次通行证**路径（空 = 没跑过）。
var precommitPassPath string

// withPrecommitPassEnv —— 把「命令面刚验过的通行证」带给 git 子进程（钩子据此跳过重复跑）。
// 没有通行证 ⇒ 原样返回（钩子照旧自己跑，fail-closed）。
func withPrecommitPassEnv(env []string) []string {
	if precommitPassPath == "" {
		return env
	}
	return append(env, "ZERG_PRECOMMIT_PASS="+precommitPassPath)
}

// issuePrecommitPass 发一枚单次通行证：内容 = 本次门禁日志目录。
// 钩子核验「文件存在 ∧ 内容非空 ∧ 距写入 ≤600s ∧ 与它自己的 OUT 同一目录」才跳过；
// 任何一条不满足 ⇒ 钩子照旧自己跑门（fail-closed：宁可多跑一趟，不可漏跑）。
func issuePrecommitPass(root, indexFile, logDir string) (string, error) {
	// ★ 通行证内容 =「指纹<TAB>日志目录」两字段：指纹 = 本次门禁跑过的**索引面**（本次要落进提交的树）的
	//   `git write-tree` 树 SHA（40 位，git 对象名）—— 与钩子在 `git commit` 那一刻读到的**同一棵树**逐字相同
	//   （钩子 2026-11 那轮会用同一命令核「树 SHA 一致」再放行；现在它只核内容非空，前缀不破坏该判据）。
	//   索引面 = 本次提交真正落的那枚：`--only`/默认走**真索引**（`gitRun(root, "write-tree")`）；`--removed` 走
	//   **临时索引**（`runGitCommitIndex` 带 `GIT_INDEX_FILE`）⇒ 指纹须同索引面算（`gitRunIndex(root, indexFile, "write-tree")`）。
	treeSHA, err := gitWriteTreeSHA(root, indexFile)
	if err != nil || strings.TrimSpace(treeSHA) == "" {
		// 算不出指纹 ⇒ 不拦钩子：仍写日志目录，钩子照旧自己跑（fail-open on 指纹失败，fail-closed 在钩子侧）。
		treeSHA = logDir
	}
	f, err := os.CreateTemp("", "zerg-precommit-pass-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, werr := f.WriteString(treeSHA + "	" + logDir + "\n"); werr != nil {
		f.Close()
		os.Remove(name)
		return "", werr
	}
	if cerr := f.Close(); cerr != nil {
		os.Remove(name)
		return "", cerr
	}
	return name, nil
}

// gitWriteTreeSHA —— 取「本次门禁跑过的索引面」的 `git write-tree` 树 SHA（40 位，git 对象名）。
//
//	indexFile 空 ⇒ 真索引（`gitRun(root, "write-tree")`）；非空 ⇒ 临时索引（`gitRunIndex(root, indexFile, ...)`）。
//	这正是 `git commit` 那一刻钩子会读到的同一棵树 ⇒ 通行证指纹与钩子核的树同一枚、同一面。
func gitWriteTreeSHA(root, indexFile string) (string, error) {
	if indexFile == "" {
		out, err := gitRun(root, "write-tree")
		return strings.TrimSpace(out), err
	}
	out, err := gitRunIndex(root, indexFile, "write-tree")
	return strings.TrimSpace(out), err
}

// runGitCommitIndex —— 用**临时索引**提交（`GIT_INDEX_FILE`）⇒ 真索引一字不动（**不加 `--no-verify`**）。
func runGitCommitIndex(root, indexFile, msgPath string, stdout, stderr io.Writer) int {
	cmd := exec.Command("git", "-C", root, "-c", "core.quotepath=false", "commit", "-F", msgPath)
	env := append(stripGitIndexFace(os.Environ()), "GIT_INDEX_FILE="+indexFile)
	cmd.Env = withPrecommitPassEnv(env)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(stderr, "%s: `git commit`（临时索引）起不来：%v\n", progName, err)
		return exitFail
	}
	return exitOK
}

// commitExcludedNote 被排除件那一片的**口径行**（`N=0` 必写面内未见，不许静默）。
func commitExcludedNote(excluded []string) string {
	if len(excluded) == 0 {
		return "经手未提交（他人暂存，原样保留）：0 件 —— 暂存面此前为空（无他人件）"
	}
	return fmt.Sprintf("经手未提交（他人暂存，原样保留）：%d 件", len(excluded))
}

// runFastGateCapture 跑门禁并**捕获输出**（照实打回；退码直通不翻译）。
// 与 `runFastGate` 同一份口径（同一条命令、同一个 `logDir`），差别只在把 stdout/stderr 收回来判归因。
// `matRoot` = 物化索引树（缺口 `GAP-20260927-79`）：闸取**索引面**而非工作树。
// `fast` = 走快速档（`--fast`）；`false` = 走**全量档**（缺口 `GAP-20260927-41` ③ 的命令面全量档出口）。
func runFastGateCapture(root, matRoot, logDir string, fast bool) (int, string, error) {
	script := filepath.Join(root, "scripts/gates/precommit-gates.sh")
	if _, err := os.Stat(script); err != nil {
		return exitBlocked, "", fmt.Errorf("门禁最小入口不在（%s）⇒ 下一步：ls -l %s（门禁最小入口）", script, script)
	}
	// ★ 2026-11-01：物化树（checkout-index）里**没有 bin/zerg** —— 它是构建产物、不在索引面。
	//   而门自己的自检有 11 条断言要用制品（术语检查等）⇒ matRoot 里跑必然「自检不过 ⇒ 拒绝跑真目标 rc=2」，
	//   于是 results.tsv 一个字节不落、提交被拒（工作树里跑则全绿：差别只在制品在不在）。
	//   修法：把工作树的制品补进 matRoot（补的是同一趟已构建的件，不重新编译，判据面不变）。
	if err := ensureBinaryForGate(root, matRoot); err != nil {
		return exitBlocked, "", fmt.Errorf("提交档补制品失败：%w ⇒ 下一步：ls -l %s（工作树里先构建出制品）", err, filepath.Join(root, "bin/zerg"))
	}
	gateArgs := []string{script, "--outdir", logDir}
	if fast {
		gateArgs = []string{script, "--fast", "--outdir", logDir}
	}
	cmd := armChildGroup(exec.Command("bash", gateArgs...))
	runningChild = cmd
	defer func() { runningChild = nil }()
	cmd.Dir = root
	cmd.Env = gateEnv(matRoot, root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), string(out), nil
		}
		return exitFail, string(out), err
	}
	return exitOK, string(out), nil
}

// runGitCommitOnly —— `git commit --only -F <件> -- <路径…>`（**不加 `--no-verify`**）。
// ensureBinaryForGate —— 提交档跑门之前，把工作树的 `bin/zerg` 补进物化树。
//
// 为什么需要（2026-11-01 实测）：提交档用 `checkout-index` 把**索引面**物化到 matRoot 再跑门，
// 而 `bin/zerg` 是构建产物、不在索引里 ⇒ matRoot 缺制品 ⇒ 门自检 11 条断言不过 ⇒
// 「拒绝跑真目标 rc=2」⇒ 不写 results.tsv ⇒ 提交永远被拒。工作树里同一份脚本 RC=0 全绿，
// 差别只在制品在不在。这里只补这一件，且不改 matRoot 的其余内容，判据面不动。
//
// 三态：制品已在 ⇒ 什么都不做；工作树没有（还没构建）⇒ 返回错误（不给结论）；
//
//	复制失败 ⇒ 返回错误。绝不静默跳过。
func ensureBinaryForGate(root, matRoot string) error {
	if matRoot == "" {
		return nil
	}
	dst := filepath.Join(matRoot, "bin", "zerg")
	if st, err := os.Stat(dst); err == nil && st.Mode().IsRegular() {
		return nil
	}
	src := filepath.Join(root, "bin", "zerg")
	st, err := os.Stat(src)
	if err != nil {
		// 合成仓（单测夹具）里本来就没有构建产物 ⇒ 跳过补件，交给门自己判。
		// 真仓没有 bin/zerg 时门自检会红，这与本函数引入前同一条结果，不新增失败面。
		return nil
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("工作树的 bin/zerg 不是普通文件（%s）", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o755)
}

// 路径走 argv 数组直传（`fork/exec`、**不经 `sh -c`**）⇒ 空格 / 中文 / `$` / 引号天然不被解释。
func runGitCommitOnly(root, msgPath string, paths []string, stdout, stderr io.Writer) int {
	// ★ GAP-20261211-02 补（2026-12-12 实测）：`--only` 的 pathspec 只含"点名改件"，
	//   **不含真索引里已暂存的删除态** ⇒ git 把删除算成"他人暂存"、提交里少了被删件，
	//   而门禁已按含删除的树判过 ⇒ 树与提交不一致（删族这类提交永远落不了地）。
	//   修：把已暂存的删除一并放进本笔 pathspec（只认 D，不碰别人的新增/改动）。
	paths = append(paths, stagedDeletionPaths(root)...)
	args := append([]string{"-C", root, "commit", "--only", "-F", msgPath, "--"}, paths...)
	// ★ 同上：`-c core.quotepath=false` 补在 `args`（首项 `-C`）**之前** ⇒ 仍在子命令之前。
	cmd := exec.Command("git", append([]string{"-c", "core.quotepath=false"}, args...)...)
	cmd.Env = withPrecommitPassEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(stderr, "%s: `git commit --only` 起不来：%v\n", progName, err)
		return exitFail
	}
	return exitOK
}

// blockedRedItem —— 一步红的**机读形态**。`--json reds` 与「未落地」回执的 `blockers` **同一真源**
// （`<logDir>/results.cause.tsv`）⇒ 两处对不上时没人知道该信哪边，所以只许一处算。
type blockedRedItem struct {
	Step  string `json:"step"`
	RC    string `json:"rc"`
	Cause string `json:"cause"`
	Why   string `json:"why,omitempty"`
	Repro string `json:"repro,omitempty"`
}

// blockedReds —— 读 `results.cause.tsv` 的红步（侧车用 "-" 占位空值 ⇒ 这里还原）。
// 文件不在 / 全 PASS ⇒ 空切片（不是 nil：调用方要能序列化成 `[]`）。
func blockedReds(logDir string) []blockedRedItem {
	out := []blockedRedItem{}
	b, err := os.ReadFile(filepath.Join(logDir, "results.cause.tsv"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, "	")
		if len(f) < 6 || strings.TrimSpace(f[0]) == "" {
			continue
		}
		// ★ 2026-12-08（实测）：侧车按**全部步**落行（193 行里 41 行是 rc=0 的 PASS、146 行 rc 空）
		//   ⇒ 不过滤就会把「绿步」也写成红因（实测回执写了 44 条 blockers，真红只有 6 条）。
		//   口径：rc 非空且非 "0" 才算红 —— 与 `tri` 三档（1 红 / 2 不给结论）同向，✗ 不看 cause 字样。
		rc := strings.TrimSpace(f[2])
		if rc == "" || rc == "0" {
			continue
		}
		why, repro := f[3], f[4]
		if why == "-" {
			why = ""
		}
		if repro == "-" {
			repro = ""
		}
		out = append(out, blockedRedItem{Step: f[0], RC: rc, Cause: f[1],
			Why: strings.TrimSpace(why), Repro: strings.TrimSpace(repro)})
	}
	return out
}

// emitRedsJSON —— 用户**只**点了 `--json reds` 时，直接打 `{"reds":[…]}`（红因是数组，
// 而本命令的行是 `map[string]string` 投影 ⇒ 走 selectJSON 只会渲染成字符串，类型就错了）。
// 返回 true = 已输出，调用方应直接收口。
// ★ 只接管「恰好一个字段且就是 reds」这一种形态；点别的字段照走既有 selectJSON（行为一字不变）。
func emitRedsJSON(stdout io.Writer, inv *invocation, logDir string) bool {
	if inv == nil || !inv.jsonGiven || len(inv.fields) != 1 || inv.fields[0] != "reds" {
		return false
	}
	b, err := json.Marshal(map[string]any{"reds": blockedReds(logDir)})
	if err != nil {
		return false
	}
	fmt.Fprintln(stdout, string(b))
	return true
}

// ═══════════ 「轮 = 一笔提交」：提交链自动落一页回执（缺口 `GAP-20261005-16`）═══════════
//
// 病根：门⑬ 的 R5b 把「件级账最新主仓写轮 晚于 最新回执」判成 `rc=2`（不给结论 · BLOCKED），
// 而回执的一页此前**没有自动调用者**（`zerg dev receipt new` 只能手工敲）⇒ 轮级账一旦停更，
// 「最新写轮 ≤ 最新回执」这条不变式当场破，门⑬ 就锁在 BLOCKED。
//
// 本钩子把不变式补上：**一笔提交 ⇒ 自动落一页回执**（append-only · 一轮一页 · 不覆盖别人）。
// 页内容**全部取真源**：题取 `--message` 首行 · 头取提交后的 HEAD · 件清单取本命令的点名件；
// `evidence` 里落的是**本命令自己的真调用**（`zerg repo commit …`）—— 真命令面调用，不是伪串凑数
// （过门⑬ H1/R4：首词 `repo` 在命令树里可解析）。
//
// ★ 挡位（两选一 · 按证据定 = **不阻断**）：与同件 `commit_audit` 落不下时的口径逐字一致
// （「判决照旧 · 只出声」· 见 `auditCompensationLine` 那段），理由同：**升 fail-closed 会把
// 「状态盘写不进」变成「提交做不了」**，而门⑬（**不在快速档**）才是这一格的牙 —— 回执缺了，
// 门⑬ R5b 会在提交之后照实判 `rc=2`，不靠提交当时互相挡。
// writeBlockedReceipt —— **未落地**回执（2026-12-08 · P0/T4）：闸没过时也留一页。
// 红步（含 cause/复跑命令）照 `<logDir>/results.cause.tsv` 读，写进 `blockers`；
// ✗ 不伪造提交：`commits` 留空、`what` 明写「未落地」。
func writeBlockedReceipt(title, mode string, files []string, logDir string, gateRC int, stderr io.Writer) {
	dir := receiptDir()
	if dir == "" {
		fmt.Fprintf(stderr, "%s: ⚠ 回执落点解析不出来 ⇒ 本笔未落回执\n", progName)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 回执目录建不出来（%v）⇒ 本笔未落回执\n", progName, err)
		return
	}
	rid := "R-" + time.Now().Format("20060102T150405")
	path := filepath.Join(dir, rid+".json")
	for n := 2; ; n++ {
		if _, e := os.Stat(path); os.IsNotExist(e) {
			break
		}
		rid = "R-" + time.Now().Format("20060102T150405") + "-" + fmt.Sprintf("%d", n)
		path = filepath.Join(dir, rid+".json")
	}
	var blockers []string
	for _, r := range blockedReds(logDir) {
		item := fmt.Sprintf("%s · rc=%s · cause=%s", r.Step, r.RC, r.Cause)
		if r.Why != "" {
			item += " · " + r.Why
		}
		if r.Repro != "" {
			item += " · 复跑: " + r.Repro
		}
		blockers = append(blockers, item)
	}
	flag := "--file"
	if mode == "only" {
		flag = "--only"
	} else if mode == "removed" {
		flag = "--removed"
	}
	rec := receiptRecord{
		RoundID:   rid,
		TraceID:   newTraceID(),
		What:      fmt.Sprintf("【未落地】闸 rc=%d 拦下本次提交（%s 模式）：%s", gateRC, mode, strings.TrimSpace(title)),
		Next:      "整改入口：逐条看 blockers 的「复跑:」；日志目录 " + logDir,
		Blockers:  blockers,
		Evidence:  []string{fmt.Sprintf("zerg repo commit %s %s --message %q --yes", flag, strings.Join(files, " "), strings.TrimSpace(title))},
		Commits:   []string{},
		CreatedAt: time.Now().Format(time.RFC3339),
		Path:      path,
	}
	b, _ := json.MarshalIndent(rec, "", " ")
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 未落地回执落不下（%s）：%v\n", progName, path, err)
		return
	}
	fmt.Fprintf(stderr, "%s: 已落一页**未落地**回执 %s（红 %d 条写进 blockers）\n", progName, path, len(blockers))
}

func writeCommitReceipt(title, head, mode string, files []string, by string, stderr io.Writer) {
	if strings.TrimSpace(head) == "" {
		return // 拿不到 HEAD ⇒ 这一笔没落地 ⇒ 不落页（不造无头的轮）
	}
	dir := receiptDir()
	if dir == "" {
		fmt.Fprintf(stderr, "%s: ⚠ 回执落点解析不出来 ⇒ 本笔未落回执（门⑬ R5b 将据此判不给结论）\n", progName)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 回执目录建不出来（%v）⇒ 本笔未落回执\n", progName, err)
		return
	}
	// 轮次 id / 落点：与 `zerg dev receipt new` 同形（`R-` + 时间戳）；同一秒内两笔 ⇒ 加后缀，
	// **绝不覆盖别人的页**（append-only · 一轮一页）。
	rid := "R-" + time.Now().Format("20060102T150405")
	path := filepath.Join(dir, rid+".json")
	for n := 2; ; n++ {
		if _, e := os.Stat(path); os.IsNotExist(e) {
			break
		}
		rid = "R-" + time.Now().Format("20060102T150405") + "-" + fmt.Sprintf("%d", n)
		path = filepath.Join(dir, rid+".json")
	}
	t := strings.TrimSpace(title)
	if t == "" {
		t = "（无题）"
	}
	flag := "--file"
	switch mode {
	case "only":
		flag = "--only"
	case "removed":
		flag = "--removed"
	}
	rec := receiptRecord{
		RoundID:   rid,
		TraceID:   newTraceID(),
		What:      fmt.Sprintf("提交 %s（%s 模式）：%s", head, mode, t),
		Next:      "续做入口：zerg context ls --resume（本轮改过仓内件，下一轮读这一页接上）",
		Blockers:  []string{},
		Evidence:  []string{fmt.Sprintf("zerg repo commit %s %s --message %q --yes", flag, strings.Join(files, " "), t)},
		Commits:   []string{head},
		CreatedAt: time.Now().Format(time.RFC3339),
		Path:      path,
	}
	b, _ := json.MarshalIndent(rec, "", " ")
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 回执落不下（%s）：%v —— 判决照旧（门⑬ R5b 将据此判不给结论）\n", progName, path, err)
		if cerr := appendAuditCompensation(by, path, err); cerr == nil {
			fmt.Fprintf(stderr, "%s: 已把「回执主落点失败」记一条补偿行到备用落点 %s\n", progName, fallbackAuditPath())
		}
		return
	}
	fmt.Fprintf(stderr, "%s: 已落一页回执 %s（轮级账 ⟷ 件级账 · 门⑬ R5b 覆盖自证）\n", progName, path)
}

// stagedDeletionPaths —— 真索引里**已暂存**的删除态路径（`git diff --cached --diff-filter=D`）。
// ★ 只认 D：`--only` 的口径是「只提点名件」，这里只补「被删掉的那一侧」，不搬别人的新增/改动。
func stagedDeletionPaths(root string) []string {
	out, err := gitRun(root, "-c", "core.quotepath=false", "diff", "--cached", "--name-only", "--diff-filter=D")
	if err != nil {
		return nil
	}
	var paths []string
	for _, ln := range splitLines(out) {
		if p := strings.TrimSpace(ln); p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}
