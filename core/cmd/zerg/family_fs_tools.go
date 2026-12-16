// family_fs_tools.go —— `zerg fs` 族三条**正门**：`fs read` / `fs write` / `fs run`（缺口 `GAP-20261017-10` · P0）。
//
// 动因（缺口正文逐字）：对话面要撤掉 `bash`/`read`/`write`/`edit`，但虫族 CLI 当时**没有对应正门** ——
// `zerg run` / `exec` / `shell` / `sh` 四条全是未知命令（rc=2），`fs` 族只有 `unprotected` 一个动作
// （`fs read` / `fs write` 报「是族名/中间节点」）⇒ **先造三条正门，才撤得动对话面**。
//
// 三条规格（逐字落在这里 = 本件的判据面）：
//
//	`fs read`   只读 · 人面出带行号文本（同 `code show` 的渲染面）· `--json` 字段闭集
//	            `path`/`content`/`total_lines`/`offset`/`limit` · 件不存在 ⇒ rc=2（不给结论）· 危险档 0
//	            **允许根与写面同一套**（仓根 ＋ 状态目录 ＋ 追加根 ＋ 兄弟仓）· 系统目录与 `..` 穿越仍拒
//	`fs write`  D2（照 `script inventory sync` 那一套：`--dry-run` 零副作用 · 缺 `--yes` ⇒ 2 ·
//	            写面进审计 `edit_audit.jsonl`）· 允许根内绝对路径可写 · 禁符号链接 · 父目录不存在 ⇒ **自动建**
//	            **允许根与读面同一套**（仓根 ＋ 状态目录 ＋ 追加根 ＋ 兄弟仓 · 同一个 `fsAllowedRoots`）
//	            · `--replace <补丁件>`（`GAP-20261018-09`）：**定点替换**，每格 `old` 恰好命中 1 次才改
//	            （0 次 / 多次 ⇒ rc=2 具名）—— 走这条路**不必先把全文读进上下文**（拼全文改一行正是死锁点）
//	`fs run`    D3（最高 · **fail-closed**）：首词硬白名单只许 `zerg`/`go`/`git`/`make`/`npm`/`cargo` 六枚
//	            ⇒ 其余一律 rc=2 拒执 · ✗ **不经 shell 解释一个字**（argv 直投）· `--cwd` 必须在仓内 ·
//	            超时缺省 **120s** · 输出超 **64KB** 截断并标截断
//
// ★ 三条都**不另立第二套口径**：仓根走 `repoRoot()`（唯一真源）· 出仓判据走 `pathWithinDir()`（路径段口径，
// 与 `code find --path` 同源）· 两道确认档自相矛盾走 `dryRunYesConflict()`（已签共享判定）·
// 审计落点走 `editAuditPath()`（`dev edit` 同一件 · 三级优先）—— 一条都不重抄式子。
//
// ★ 审计事件名**自己的**（`fs_file_written`）：`edit_audit.jsonl` 里既有那几格讲的是「改件」
// （`before_sha256`/`after_sha256`）与 `gap_ledger_written`（`gap_*` 九格）⇒ 本件按同一条先例
// **只增自己的字段名**，既有的读面（`event == "edit"` / `event == "approve_signed"` 各自过滤）一位不受影响。

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// ── `--json` 字段表（**闭集**：表外的键一律由 `emitSelected` 逐字拒收，退码 2）───────────────
//
// ★ 三张表是**唯一真源**：命令树 `fields:` 引用它们（帮助面 / `requireFields` 的「可选字段」行 /
// 收受端白名单三处同读这一份）⇒ ✗ 不在第二处再抄一遍字段名。
var (
	fsReadFields  = []string{"path", "content", "total_lines", "offset", "limit"}
	fsWriteFields = []string{"path", "result", "bytes", "before_sha256", "after_sha256", "append", "audit_path"}
	fsRunFields   = []string{"cmd", "cwd", "timeout_s", "rc", "bytes", "truncated", "output"}
)

const (
	// fsRunDefaultTimeoutS —— `fs run` 的墙钟上界缺省（规格逐字：**120 秒**）。
	fsRunDefaultTimeoutS = 120
	// fsRunOutputCap —— 输出截断上界（规格逐字：**64KB** · 超即截断并标截断）。
	fsRunOutputCap = 64 << 10
	// fsReadOffsetDefault —— `--offset` 缺省 = 第 1 行（1 起）。
	fsReadOffsetDefault = 1
	// fsReadDefaultMaxLines —— `fs read` 的**缺省窗口**（GAP-20261018-08）：缺省只读这么多行。
	//
	// 病灶（对话里真撞 · 已亲核）：缺省「读整件」⇒ 一篇 400+ 行 md 加上后续内容就把模型 ctx 顶爆
	// （连续两次 `system_warning: Input tokens have exceeded the limit`），而正文里同时出现**未解析的
	// 工具调用原文**（模型拿不到结果 ⇒ 同一调用重发两次），两篇文档一篇未改。
	//
	// 定 2000 行（与 `tool_output.max_lines` 同量级）—— 两个硬要求：
	//  ① **不静默截断**：超窗口时最后一行逐字报「已截断：显示 a–b / 共 N 行，续读用 --offset b+1」
	//     （✗ 不许只说「已截断」—— 模型拿不到续读起点就会重发同一条调用，正是本 GAP 的原始病灶）；
	//  ② **显式即授权**：`--limit N` 显式给值 ⇒ 按 N（**不封顶**，✗ 不偷偷再夹一次）。
	fsReadDefaultMaxLines = 2000
)

// fsRunHeadAllow —— `fs run` 的**首词硬白名单**（规格逐字六枚 · fail-closed：不在表里一律 rc=2）。
// ★ 这是一张**闭集**：新增一枚 = 改规格，✗ 不许「顺手放行」。
// ★ 2026-11-21（Mr2109 拍）：加一枚 `du`（只读磁盘占用）—— 实验类任务要量体积，
//
//	原来只能靠 `zerg fs inspect`（单件）量不动整棵树。
var fsRunHeadAllow = []string{"zerg", "go", "git", "make", "npm", "cargo", "du"}

// fsRunSubAllow —— 首词的**子命令闭集**（第二层 fail-closed）。
//
// 规格逐字：`go run` / `git push` / `git reset --hard` 这类**单独禁** ⇒ 先只开
// `go build|test|vet|fmt` 与 `git status|log|diff|show|cat-file|ls-files`。
// 其余四枚同一种形态给闭集（✗ 不许「首词对了就全放」）：
//
//	`zerg`  —— 只开两条**只读自证面**（`version` / `help`）：本命令的用途就是「跑仓内正门」，
//	          但把整个 `zerg` 命令树当可跑面会把 `repo commit`/`dev edit` 这类写面绕成一条 argv
//	          ⇒ 首版只开这两条，放开是下一版的规格变更（先拍后开）。
//	`make`  —— 只开构建/判据类靶子（`-n`/`--dry-run` 是干跑靶）。
//	`npm`   —— 只开 `ls`/`test`（`npm install`/`publish` 一律拒）。
//	`cargo` —— 只开 `--version`/`version`/`check`/`build`/`test`/`fmt`/`tree`（`publish`/`install` 拒）。
var fsRunSubAllow = map[string][]string{
	"zerg": {"version", "help"},
	"go":   {"build", "test", "vet", "fmt"},
	// ★ 2026-11-21（Mr2109 拍）：+worktree/+branch，但**只有只读形态**（见 fsRunSubAllowed 二层闸）
	"git":   {"status", "log", "diff", "show", "cat-file", "ls-files", "worktree", "branch"},
	"make":  {"-n", "--dry-run", "-C", "build", "test", "check", "vet", "fmt", "help", "--version"},
	"npm":   {"ls", "test", "--version"},
	"cargo": {"--version", "version", "check", "build", "test", "fmt", "tree"},
	// `du`：只读磁盘占用。第二层只放**只读形态旗标**（值/路径在第 3 位起，不校验）。
	"du": {"-s", "-sh", "-h", "-a", "-k", "-m", "-c", "-x", "-d", "--max-depth"},
}

// fsToolRoot —— 三条正门共用的仓根解析（`repoRoot()` = 唯一真源）。
// 取不到 ⇒ rc=8（不给结论：判不了「件在不在仓内」就一个字节都不动）。
func fsToolRoot(inv *invocation, stderr io.Writer) (string, int) {
	root := repoRoot()
	if strings.TrimSpace(root) == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 判不了仓内/仓外（**不给结论** · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "在仓内跑，或设 ZERG_REPO=<仓根>\n")
		return "", exitBlocked
	}
	return root, exitOK
}

// ── GAP-20261018-07（2026-10-18）：兄弟仓读写正门 `--allow-sibling-repo <仓名>` ──────────────────
//
// 病灶（现读 · 对话里真撞）：目标件在**仓根的兄弟目录** `Zerg-docs/`（`../Zerg-docs/项目文档/…md`）时，
// `fs read` / `fs write` 一律 rc=2「件出仓了 ⇒ ✗ 只碰本仓工作树」⇒ **文档面在对话里既读不到原文、
// 也写不回去**（判红看得见、原文够不着），只能由人手工搬。
//
// 本条照 `dev edit --allow-sibling-repo <名>` 的既有先例（`GAP-20261001-07` 甲案 · `family_dev_edit.go`）
// 开一道**正门**，口径逐条对齐：
//
//	· 旗标**只收仓名、不收路径**；名必须**逐字** ∈ `devEditSiblingRepos` —— 那是**同一份编译期闭集**
//	  （✗ 不另立第二张白名单）。给路径形态（`../Zerg-docs`）/ 别家仓名 / 空名 ⇒ rc=2 且**具名**报
//	  「非白名单兄弟仓」。
//	· **默认态逐字不变**：不给旗标 ⇒ `fsToolResolvePath` 那条旧判据、退码、文案一位不动（仍 fail-closed）。
//	· 给旗标 ⇒ 解析根换成 `<仓根>/../<仓名>`（= `filepath.Join(repoRoot, "..", 仓名, rel)`），且对**解析结果**
//	  再校一次 `filepath.Rel(兄弟仓根, 结果)`：以 `..` 开头 / 是绝对路径 ⇒ rc=2（✗ 不许
//	  `--allow-sibling-repo Zerg-docs ../../etc/passwd` 从兄弟仓再绕出去）；另加「路径段版」`pathWithinDir` 复核。
//	· 兄弟仓根不在盘上 ⇒ rc=8（**不给结论** · 与 `dev edit` 同码同判词）。
//	· 人面落点写成 `<仓名>/<仓内相对>`（`Zerg-docs/项目文档/…`）；**机器面 `path` 仍是兄弟仓内相对路径**
//	  （与 `dev edit` 的 `File` 同口径 ⇒ 回读时原样喂回这个相对路径即可），兄弟仓名与根进审计行。
var fsToolSiblingRepos = devEditSiblingRepos // 唯一真源：与 `dev edit` 同一份闭集（✗ 不抄第二份）

// fsToolSibling —— 解析 `--allow-sibling-repo <仓名>`。
//
// 返回 (仓名, 兄弟仓根, rc)。**不给旗标 ⇒ ("","",exitOK) 且零输出** —— 调用方随后走的仍是旧那条
// 仓内判据，所以默认态的输出/退码逐字不变（这条是 GAP 的硬要求）。
func fsToolSibling(inv *invocation, stderr io.Writer, root string) (string, string, int) {
	if !inv.hasFlag("--allow-sibling-repo") {
		return "", "", exitOK
	}
	name := strings.TrimSpace(inv.flagVal("--allow-sibling-repo"))
	if !devEditSiblingRepoKnown(name) {
		inv.setErr("usage", "unknown_sibling_repo", "同级仓名不在编译期闭集里")
		fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--allow-sibling-repo %s`：**非白名单兄弟仓**（只认 %s · 只收仓名、✗ 不收路径 —— 路径形态一律拒）⇒ 退码 2（GAP-20261018-07）\n",
			progName, name, strings.Join(fsToolSiblingRepos, " / "))
		return "", "", exitUsage
	}
	dir := filepath.Join(filepath.Dir(root), name)
	if st, serr := os.Stat(dir); serr != nil || !st.IsDir() {
		inv.setErr("blocked", "sibling_root_absent", "同级仓根不在盘上")
		fmt.Fprintf(stderr, "%s: 兄弟仓 %s 的根不在盘上（%s）⇒ 不给结论（退码 8 · 不猜 · GAP-20261018-07）\n",
			progName, name, dir)
		return "", "", exitBlocked
	}
	return name, dir, exitOK
}

// fsToolLabel —— 人面用的**可读落点**（兄弟仓 ⇒ `Zerg-docs/…`；本仓 ⇒ 原样 rel）。
// ★ 只动**人面**；机器面 `path` 走 `rel`（兄弟仓内相对 · 与 `dev edit` 的 `File` 同口径）。
func fsToolLabel(sibName, rel string) string {
	if sibName == "" {
		return rel
	}
	return sibName + "/" + rel
}

// fsToolResolveSiblingPath —— `--allow-sibling-repo` 模式的件路径解析（**只在该模式调用**）。
//
// 给了兄弟仓名时三种写法都收，但**一律再判一次「解析结果在不在兄弟仓根下」**：
//
//	`项目文档/x.md`          —— 相对**兄弟仓根**（主用法 · 与 `dev edit --file` 同口径）
//	`../Zerg-docs/项目文档/x.md` —— 相对**主仓根**的旧写法（人已经习惯这么敲 · 收到就能用）
//	`/abs/…/Zerg-docs/项目文档/x.md` —— 绝对路径（含空格也能用 —— argv 是一枚实参）
//
// 越界判据 = `filepath.Rel` 结果不以 `..` 开头 + 非绝对 + 路径段版 `pathWithinDir`（两道都过才收）。
//
// ★ 兄弟仓模式**只开那一棵树**（读/写两个面逐字相同 · GAP-20261018-07 的硬要求）：集合口径与
// `fsAllowedRoots` 不同 —— 仓根 / 状态目录 / 追加根在这一模式下**一律不收**（给了旗标即换根）。
func fsToolResolveSiblingPath(inv *invocation, stderr io.Writer, root, sibName, sibRoot, raw string) (string, string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		inv.setErr("usage", "path_required", "缺件路径")
		fmt.Fprintf(stderr, "%s: 要给一个件路径（仓根相对；✗ 空串）⇒ 退码 2\n", progName)
		return "", "", exitUsage
	}
	clean := filepath.Clean(filepath.FromSlash(s))
	var cand string
	switch {
	case filepath.IsAbs(clean):
		cand = clean
	case clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)):
		// 「相对主仓根」的旧写法：先按主仓根拼，落点判据在下面统一判（✗ 这里不算放行）。
		cand = filepath.Clean(filepath.Join(root, clean))
	default:
		cand = filepath.Clean(filepath.Join(sibRoot, clean))
	}
	rel, rerr := filepath.Rel(sibRoot, cand)
	outside := rerr != nil || filepath.IsAbs(rel) ||
		rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator))
	if outside || !pathWithinDir(sibRoot, cand) {
		inv.setErr("usage", "file_outside_repo", "件不在同级仓根下")
		fmt.Fprintf(stderr, "%s: 件**越出**兄弟仓 %s 的根（%s → %s）⇒ 退码 2（`--allow-sibling-repo` 只开这一棵兄弟树 · ✗ 不许 `..` 绕出 · GAP-20261018-07）\n",
			progName, sibName, s, cand)
		return "", "", exitUsage
	}
	return cand, filepath.ToSlash(rel), exitOK
}

// ★ 旧「单根解析」`fsToolResolvePath` 已**删除**（GAP-20261024-03 收尾）：它只认仓根一棵树，
// 与写面的多根集合（`fsAllowedRoots`）分家 ⇒ 同一个件「写进去了、读不回来」。
// 现在**读/写两个面共用** `fsToolResolveAllowedPath`（集合由 `fsAllowedRoots` 唯一产出）
// ⇒ 将来新增允许根只改那一处，两个面自动同步（判据件 `TestFsAllowedRoots_SameSetBothFaces` 盯这条）。
// ✗ 不许在这里再造第二套单根判据。

// ── 允许根（GAP-20261024-03 · 读/写两个面**同一套**）────────────────────────────────────────────
//
// 病灶（对话驱动模式里反复踩，三件）：
//
//	① `fs write <相对路径>` 在**目标目录不存在**时直接 rc=2（不建父目录）⇒ 每落一个新目录下的件
//	  都得先去别处弄一个目录出来（对话面没有 mkdir）。
//	② **写不进状态目录**（`~/.zerg/state/…` 一律「件出仓了」）⇒ 对话落件时只能写仓内件，
//	  状态类产物（日志 / 补丁 / 回执）只能绕。
//	③ **写进去了、读不回来**：写面已放开多根（仓根 ＋ 状态目录 ＋ 追加根），读面却仍只认仓根一棵
//	  ⇒ `zerg fs read ~/.zerg/state/atlas/probe.txt` 恒 rc=2，落下的状态件只能靠别的手段读回。
//	  ⇒ 本单收尾：**读面与写面共用同一套允许根**（`fsAllowedRoots` 唯一产出 · 同一解析函数
//	  `fsToolResolveAllowedPath`）· 系统目录与 `..` 穿越照旧拒 · 拒执判词同口径。
//
// 判据（三条**同时**成立才收；读面同样三条，只是不写盘）：
//
//	① 落点在**允许根集合**内 —— `pathWithinDir` 路径段口径，未解析与解析后**各判一次**；
//	② 落点不在**系统目录闭集**内（`/etc` `/usr` `/System` `/bin` `/sbin` `/dev` …）——
//	   即便某个根（含追加根）指到了那里，也一律拒（系统目录不给例外 · 读也不给）；
//	③ `..` 逃逸仍按**落点**判（落到根外 ⇒ 拒）—— 多根**不放宽**逃逸判据。
//
// 允许根 = 默认集（**只增不缩**）＋ 追加集：
//
//	仓根 `repoRoot()`                     —— 旧行为原样（默认集 · 两个面的主用法）
//	状态目录 `stateDirOf()`               —— 与仓根平级（GAP 正文逐字要的那条 · 默认集）
//	`--allow-sibling-repo <名>` 的兄弟仓根 —— 旧行为原样（**只在给旗标时**进集合 · 仍只开那一棵）
//	`ZERG_FS_WRITE_EXTRA_ROOTS`           —— 追加根（路径分隔符分隔 · 只加不减 · 只收绝对路径）
//	`ZERG_FS_EXTRA_ROOTS`                 —— 同一格的**兼容旧名**（读面时代先用的短名 · 两枚都读 · 并集）
//
// ★ 允许根**只**决定「哪棵树可碰」；**建父目录**（`os.MkdirAll` · 仅目标父链 · 0o755）是另一件事，
//
//	✗ 不因建目录放宽任何一条根判据（建之前的父链真实形态必须已在允许根内 ⇒ 见 `cmdFSWrite`）。
const (
	fsAllowedExtraRootsEnv = "ZERG_FS_WRITE_EXTRA_ROOTS"
	// fsAllowedExtraRootsLegacyEnv —— 兼容旧名（两枚都读 · 并集去重 · ✗ 不弃用主名）。
	fsAllowedExtraRootsLegacyEnv = "ZERG_FS_EXTRA_ROOTS"
)

// fsExtraRootEntry —— 一枚追加根**连同它来自哪一个旋钮**（报「相对路径已忽略」时要点名真源）。
type fsExtraRootEntry struct {
	Env   string
	Value string
}

// fsAllowedExtraRoots —— 两枚旋钮的追加根（主名在前 · 兼容名在后 · 空段跳过 · 原样不解析）。
func fsAllowedExtraRoots() []fsExtraRootEntry {
	var out []fsExtraRootEntry
	for _, name := range []string{fsAllowedExtraRootsEnv, fsAllowedExtraRootsLegacyEnv} {
		for _, p := range strings.Split(os.Getenv(name), string(os.PathListSeparator)) {
			if p = strings.TrimSpace(p); p == "" {
				continue
			}
			out = append(out, fsExtraRootEntry{Env: name, Value: p})
		}
	}
	// ★ 2026-11-26（Mr2109）：追加根再加一个**文件面** —— <state>/readable-roots.txt（一行一根）。
	//   为什么：对话里要读仓外源码（如 Hermes），但服务是 launchd 起的，改 env 要动 plist 且重启才生效；
	//   文件面可以热改（下一发就生效），也便于人面审计「到底放开了哪些根」。
	//   口径不变：只加不减 · 系统目录闭集仍然先判（放进 /etc 也白设）。
	// 文件面：<state>/readable-roots.txt（一行一根 · # 注释 · 空行跳过）
	if p := fsReadableRootsFilePath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				out = append(out, fsExtraRootEntry{Env: fsReadableRootsFile, Value: line})
			}
		}
	}
	return out
}

// fsReadableRootsFile —— 可读根文件（与 env 并列的第二个来源）。
const fsReadableRootsFile = "readable-roots.txt"

// fsReadableRootsFilePath —— <state>/readable-roots.txt（状态目录解析不到 ⇒ 空）。
// 状态目录口径与全仓一致：ZERG_STATE_DIR 优先，否则 ~/.zerg/state。
func fsReadableRootsFilePath() string {
	d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR"))
	if d == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		d = filepath.Join(home, ".zerg", "state")
	}
	return filepath.Join(d, fsReadableRootsFile)
}

// fsAllowedSystemDirs —— 系统目录闭集（绝对前缀 · 未解析与解析后两种形态都比）。
//
// ★ 这是一张**闭集**：新增允许根（含 `ZERG_FS_WRITE_EXTRA_ROOTS`）**不能**击穿它 ——
// 判据顺序是「先判系统目录，再判允许根」⇒ 有人把追加根设成 `/etc` 也只是白设。
var fsAllowedSystemDirs = []string{
	"/etc", "/private/etc",
	"/usr", "/private/usr",
	"/System", "/private/System",
	"/bin", "/private/bin",
	"/sbin", "/private/sbin",
	"/dev", "/private/dev",
	"/var/root", "/private/var/root",
	"/Library/Apple", "/Library/LaunchDaemons", "/Library/LaunchAgents",
}

// fsAllowedRoots —— **读写共用**的允许根集合（默认集 ＋ 兄弟仓 ＋ 两枚追加根旋钮）：去空、去重、只留绝对路径。
//
// ★ 这是**唯一真源**：`fs read` 与 `fs write` 都只经 `fsToolResolveAllowedPath` 走到这里
// （判据件 `TestFsAllowedRoots_SameSetBothFaces` 逐项对拍 + AST 断言两个 handler 都调那一个解析函数）
// ⇒ 新增允许根只改这一处，两个面自动同步，✗ 不许在读面另抄一套。
// ★ 默认集**恒在**：追加根只许**追加**，✗ 不提供「减根」的旋钮（GAP 硬约束「默认集不缩」）。
func fsAllowedRoots(root, sibRoot string) []string {
	cands := []string{root, stateDirOf()}
	if sibRoot != "" {
		cands = append(cands, sibRoot)
	}
	for _, e := range fsAllowedExtraRoots() {
		cands = append(cands, e.Value)
	}
	out := make([]string, 0, len(cands))
	seen := map[string]bool{}
	for _, p := range cands {
		p = strings.TrimSpace(p)
		// 追加根只收绝对路径：相对值无从判「落在根内」⇒ 忽略（调用方会出声，✗ 不静默吞）。
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		c := filepath.Clean(p)
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// fsAllowedRootsNote —— 拒执判词里的「允许根: …」（逐根点名 + 标出它是哪一档）。
//
// ★ 读/写两个面**共用这一句**（GAP 硬要求：拒读与拒写同口径）。
func fsAllowedRootsNote(root, sibRoot string, roots []string) string {
	if len(roots) == 0 {
		return "（空）"
	}
	state := filepath.Clean(stateDirOf())
	sib := ""
	if sibRoot != "" {
		sib = filepath.Clean(sibRoot)
	}
	labs := make([]string, 0, len(roots))
	for _, r := range roots {
		switch {
		case r == filepath.Clean(root):
			labs = append(labs, "仓根 "+r)
		case r == state:
			labs = append(labs, "状态目录 "+r)
		case sib != "" && r == sib:
			labs = append(labs, "兄弟仓 "+r)
		default:
			labs = append(labs, "追加根 "+r)
		}
	}
	return strings.Join(labs, " · ")
}

// fsAllowedRealPath —— 取一条路径的**已解析形态**：沿父链找到最深的已存在祖先做 `EvalSymlinks`，
// 再把尚未创建的那几段拼回去（⇒ 目标父目录**还不存在**时也能判「解析后落在哪」）。
//
// 解析不出来（盘错 / 链坏了）⇒ 原样返回（调用方还会用未解析形态再判一次，两形都不中才拒）。
func fsAllowedRealPath(abs string) string {
	if strings.TrimSpace(abs) == "" {
		return ""
	}
	p := filepath.Clean(abs)
	var tail []string
	for {
		if _, err := os.Lstat(p); err == nil {
			r, eerr := filepath.EvalSymlinks(p)
			if eerr != nil {
				return abs
			}
			for i := len(tail) - 1; i >= 0; i-- {
				r = filepath.Join(r, tail[i])
			}
			return r
		}
		parent := filepath.Dir(p)
		if parent == p {
			return abs
		}
		tail = append(tail, filepath.Base(p))
		p = parent
	}
}

// fsAllowedSystemDenied —— 落点是否落在系统目录闭集里；命中返回命中的那一格（供判词点名），否则空串。
//
// ★ 未解析与解析后两种形态**都要**过这一关：`/tmp` 这类符号链接在 macOS 上是
// `/private/tmp` ⇒ 只看一种就可能绕过。
func fsAllowedSystemDenied(paths ...string) string {
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		c := filepath.Clean(p)
		if c == string(filepath.Separator) {
			return "/"
		}
		for _, d := range fsAllowedSystemDirs {
			if c == d || strings.HasPrefix(c, d+"/") {
				return d
			}
		}
	}
	return ""
}

// fsResolveOpts —— 解析函数的**档位**（只影响两条遗留口径，✗ 不改判据与判据顺序）。
type fsResolveOpts struct {
	// readOnlyExplicitAbs —— **只读面**的旧口径：绝对路径 = 调用方显式指向那一件
	// （缺口 `GAP-20260928-103` · 判据件 `TestCodeShow_TildeAndAbsolutePathReadOnly` 钉着：
	// `code show ~/x` / `code show /abs/x` 在允许根外也要能读）⇒ 不在允许根内也放行。
	// ★ 系统目录闭集**照旧拒**（① 判在它之前）；写面**永不**开这一档（`fs write` 不传 ⇒ 逐字不变）。
	readOnlyExplicitAbs bool
	// face —— 判词示例行里的命令面（`fs read` / `fs write` / `code show` / `code find`）。
	// ★ 只给人读，✗ 不参与任何判定。
	face string
}

// fsToolResolveAllowedPath —— **四个命令族共用**的件路径解析：把用户给的路径解析成
// (绝对路径, 机器面路径, 人面落点, 实际落点根, rc)。
//
// ★ 唯一的根判据入口（GAP-20261024-03 收尾 + 本枚允许根单点）：`fs read` / `fs write` /
// `code show`（含 `--batch`）/ `code find --path` **都调这一个函数**，集合统统来自
// `fsAllowedRoots`（仓根 ＋ 状态目录 ＋ 追加根 · 读面**不再**只认仓根一棵）。
// 给 `--allow-sibling-repo` 时**口径逐字不变**（只开那一棵树 · 越界仍 2）—— 四个面同一条支，
// `code show` 族用的旗标与 `fs read` 同名同义同解析（✗ 不许另造第二套判据）。
//
// 判据顺序（各面一条不落）：① 系统目录闭集先拒（读也不给例外）→ ② 允许根集合（未解析与
// 解析后两种形态**都要**在根内）→ ③ `..` 逃逸由落点判（出根即拒）。拒执判词同口径：
// 「目标不在允许根内：<路径>（允许根: …）」＋ **可照抄的下一行**（兄弟仓正门）。
func fsToolResolveAllowedPath(inv *invocation, stderr io.Writer, root, sibName, sibRoot, raw string, opts ...fsResolveOpts) (abs, rel, label, rootUsed string, rc int) {
	// 档位只有一格（可变参只为**不惊动**既有调用点：`fs read`/`fs write` 一行不改）。
	o := fsResolveOpts{}
	if len(opts) > 0 {
		o = opts[0]
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		inv.setErr("usage", "path_required", "缺件路径")
		fmt.Fprintf(stderr, "%s: 要给一个件路径（仓根相对 / 允许根内绝对）；✗ 空串 ⇒ 退码 2\n", progName)
		return "", "", "", "", exitUsage
	}
	// ★ `~/…` 先展开成家目录：本命令**不经 shell**，`~` 不会被展开（2026-11-07 实测）——
	//   旧行为把 `~` 当字面目录名，接在仓根下 ⇒ 件落到 `<仓根>/~/.zerg/state/…`，
	//   而回执与审计都记的是 `~/.zerg/state/…`（看着成功、盘上找不到；`<仓根>/~/` 自 11-05 起堆了一堆探针件）。
	if s == "~" || strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			s = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(s, "~"), "/"))
		}
	}
	// 兄弟仓模式：口径**逐字不变**（只开那一棵兄弟树）。
	if sibName != "" {
		a, r, src := fsToolResolveSiblingPath(inv, stderr, root, sibName, sibRoot, raw)
		if src != exitOK {
			return "", "", "", "", src
		}
		return a, r, fsToolLabel(sibName, r), sibRoot, exitOK
	}
	clean := filepath.Clean(filepath.FromSlash(s))
	// ★ 判「调用方给的是不是**绝对路径**」必须看**输入**（不是 Join 之后的结果 —— 相对路径
	//   `../Zerg-docs/x` 拼出来也是绝对路径，拿结果判会把整条 `..` 逃逸判据放掉）。
	inputAbs := filepath.IsAbs(clean)
	cand := clean
	if !filepath.IsAbs(clean) {
		cand = filepath.Clean(filepath.Join(root, clean))
	}
	roots := fsAllowedRoots(root, "")
	// 追加根里给了相对路径 ⇒ 出声（✗ 不静默吞掉一个人的配置 · 两枚旋钮各点各的名）。
	for _, e := range fsAllowedExtraRoots() {
		if !filepath.IsAbs(e.Value) {
			fmt.Fprintf(stderr, "%s: ⚠ `%s` 只收绝对路径 —— 已忽略：%q\n", progName, e.Env, e.Value)
		}
	}
	real := fsAllowedRealPath(cand)
	// ① 系统目录先判（闭集 · 追加根也不许击穿）。
	if d := fsAllowedSystemDenied(cand, real); d != "" {
		inv.setErr("usage", "path_system_dir", "目标落在系统目录")
		fmt.Fprintf(stderr, "%s: ★ **拒执** —— 目标不在允许根内：%s（允许根: %s）\n", progName, cand, fsAllowedRootsNote(root, "", roots))
		fmt.Fprintf(stderr, "  另：它落在**系统目录** %s 下 —— 系统目录一律拒（读/写同一条 · ✗ 不给例外，追加根也不放宽）\n", d)
		return "", "", "", "", exitUsage
	}
	// ② 允许根（**两形都要在**：未解析形态在根内 ∧ 解析后形态也在同一棵根内）。
	//
	// ★ 为什么是「与」不是「或」：仓内若有 `repo/sub -> /etc`（或任意仓外目录）这种符号链接目录，
	//   只看未解析形态 ⇒ `sub/x` 会被判成「在仓内」，而真落点却在仓外 —— 那是**沙箱旁路**。
	//   两形同判 ⇒ 链接出根一律拒（判词与「目标不在允许根内」同族）。
	for _, r := range roots {
		if !pathWithinDir(r, cand) {
			continue
		}
		if !pathWithinDir(fsAllowedRealPath(r), real) {
			continue
		}
		if r == filepath.Clean(root) {
			rl, rerr := filepath.Rel(root, cand)
			if rerr != nil {
				inv.setErr("usage", "path_outside_repo", "件路径解析不出来")
				fmt.Fprintf(stderr, "%s: 件路径解析不出来（%s）：%v ⇒ 退码 2\n", progName, s, rerr)
				return "", "", "", "", exitUsage
			}
			return cand, filepath.ToSlash(rl), filepath.ToSlash(rl), r, exitOK
		}
		// 仓外允许根（状态目录 / 追加根）：机器面与人面都用**绝对路径**
		//（回读/回写都靠它 —— 相对形态离开了根就没有指代力）。
		return cand, cand, cand, r, exitOK
	}
	// ③ 只读面的**遗留口径**（本枚收敛前 `code show` / `code find --path` 各自实现的那一条）：
	//   绝对路径 = 显式指向那一件 ⇒ 只读放行（系统目录已在 ① 拒过；`..` 逃逸仍由落点判）。
	//   ★ 写面（`fs write`）**不传** `readOnlyExplicitAbs` ⇒ 一个字节都不放行。
	if o.readOnlyExplicitAbs && inputAbs {
		return cand, filepath.ToSlash(cand), filepath.ToSlash(cand), "", exitOK
	}
	inv.setErr("usage", "path_outside_repo", "件不在允许根内")
	fmt.Fprintf(stderr, "%s: 目标不在允许根内：%s（允许根: %s）⇒ 退码 2\n", progName, cand, fsAllowedRootsNote(root, "", roots))
	if real != cand {
		fmt.Fprintf(stderr, "  另：它的**解析后形态**是 %s —— 符号链接把落点带出了允许根（✗ 不跟链接出根）\n", real)
	}
	// ★ 判词改造（本枚 · B①）：不只报「不在允许根内」—— 点名旗标 + 给**一行可照抄**的真命令。
	//   病灶：同一件事被实现三遍，`code show` 那一路连旗标都没有 ⇒ 调用方读完判词仍不知道下一步
	//   （实测一轮 115 次调用、21 次失败后放弃）。
	fmt.Fprintf(stderr, "下一步（照抄）：目标在**同级仓**里 ⇒ 加 `--allow-sibling-repo <仓名>`（只收仓名、✗ 不收路径；闭集：%s）\n",
		strings.Join(fsToolSiblingRepos, " / "))
	fmt.Fprintf(stderr, "  %s\n", fsResolveSiblingExample(o.face, root, cand))
	fmt.Fprintf(stderr, "  追加根：`%s=<绝对路径>[%s<绝对路径>…]`（兼容旧名 `%s` · 只加不减 · 系统目录仍拒 · 默认集不缩）\n",
		fsAllowedExtraRootsEnv, string(os.PathListSeparator), fsAllowedExtraRootsLegacyEnv)
	return "", "", "", "", exitUsage
}

// fsResolveSiblingExample —— 拒执判词里那一行**可照抄**的兄弟仓命令（B① 的唯一产出点）。
//
// 落点真在某个兄弟仓的子树里（盘上路径段判得出）⇒ 直接把**兄弟仓内的那一截真相对路径**写进示例
// （改 `<行>` 就能跑）；判不出 ⇒ 用 `<仓内相对路径>` 占位，仍照抄即可。
// ★ 与解析口径逐字对齐：给了 `--allow-sibling-repo <仓名>` ⇒ 路径**相对兄弟仓根**（✗ 不带仓名前缀，
//
//	带了会拼成 `<兄弟仓>/<仓名>/…` 而「件不在」）；旗标本身**只收仓名**（✗ 不收路径）。
func fsResolveSiblingExample(face, root, cand string) string {
	name, inner := "", ""
	for _, n := range fsToolSiblingRepos {
		sr := filepath.Join(filepath.Dir(root), n)
		if !pathWithinDir(sr, cand) {
			continue
		}
		rl, err := filepath.Rel(sr, cand)
		if err != nil {
			continue
		}
		name, inner = n, filepath.ToSlash(rl)
		if inner == "" {
			inner = "."
		}
		break
	}
	if name == "" {
		name, inner = fsToolSiblingRepos[0], "<仓内相对路径>"
	}
	switch face {
	case "code show":
		return fmt.Sprintf("%s code show %s:<行> --allow-sibling-repo %s", progName, inner, name)
	case "code find":
		return fmt.Sprintf("%s code find <正则> --path %s --allow-sibling-repo %s", progName, inner, name)
	case "fs write":
		return fmt.Sprintf("%s fs write %s --content <文本> --allow-sibling-repo %s", progName, inner, name)
	default:
		return fmt.Sprintf("%s fs read %s --allow-sibling-repo %s", progName, inner, name)
	}
}

// fsToolSHA256 —— 整件 sha256（十六进制全长 · 审计与 `--json` 共用一处算法）。
func fsToolSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// fsToolSHA16 —— 人面读法（前 16 位 · 与仓内 `sha16` 体例一致）。
func fsToolSHA16(hexFull string) string {
	if len(hexFull) <= 16 {
		return hexFull
	}
	return hexFull[:16]
}

// fsToolIsText —— 文本判据（非 UTF-8 ⇒ 不猜行号 · 与 `code show` 同一条口径）。
func fsToolIsText(b []byte) bool { return utf8.Valid(b) }

// fsToolSplitLines —— 分行（行尾换行不算一个新行 · 与 `code show` 整件读同一条口径）。
func fsToolSplitLines(body string) []string {
	lines := strings.Split(body, "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}

// ── `fs read` ────────────────────────────────────────────────────────────────

// cmdFSRead —— `zerg fs read <件> [--offset N] [--limit N] [--json <字段>]`：**只读**。
//
// 退码三态（判据面）：
//
//	0 —— 读出来了（人面带行号 / 机器面闭集五格）
//	2 —— **不给结论**：用法错 / 件不存在 / 件不在允许根内（含系统目录 · 与写面同口径）/ 点是目录 / 窗口越界
//	     （✗ 不假绿 · 不冒充「空件」）
//	8 —— 判不了：仓根解析不到 / 件读不动 / 件不是文本
//
// ★ 允许根**与写面同一套**（`GAP-20261024-03` 收尾）：仓根 ＋ 状态目录 ＋ 追加根
// （`ZERG_FS_WRITE_EXTRA_ROOTS` / 兼容名 `ZERG_FS_EXTRA_ROOTS`）＋ `--allow-sibling-repo` 的兄弟仓 ——
// 解析走同一个 `fsToolResolveAllowedPath`，拒读判词与拒写逐字同口径。
//
// ★ 只读 ⇒ 危险档 0（命令树里 `danger` 为空）· 零写盘 · 不落审计。
//
// ★ GAP-20261018-08（2026-10-18）：**缺省不再读整件** —— 缺省窗口 `fsReadDefaultMaxLines`（2000 行），
// 超窗口时**不静默截断**：人面末行逐字给「已截断：显示 a–b / 共 N 行，续读用 --offset b+1」，
// 机器面 `limit` 报**实际生效**的窗口（拿它与 `total_lines`/`offset` 一比就知道后面还有没有）。
// `--limit N` 显式给值 ⇒ 按 N（不封顶）。
func cmdFSRead(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		inv.setErr("usage", "bad_arity", "`fs read` 只收一个件路径")
		fmt.Fprintf(stderr, "%s: `fs read` 只收**一个**件路径（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		fmt.Fprintf(stderr, "用法：%s fs read <件> [--offset N] [--limit N] [--allow-sibling-repo <名>] [--json <字段>]\n", progName)
		return exitUsage
	}
	root, rc := fsToolRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	// ★ GAP-20261018-07：不给 `--allow-sibling-repo` ⇒ 这一支零输出、旧判据一位不动。
	sibName, sibRoot, rc := fsToolSibling(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	// ★ GAP-20261024-03 收尾：读面改走**写面那一个**解析函数（同一套允许根 · 系统目录与 `..` 照旧拒）。
	abs, rel, label, base, rc := fsToolResolveAllowedPath(inv, stderr, root, sibName, sibRoot, inv.args[0],
		fsResolveOpts{face: "fs read"})
	if rc != exitOK {
		return rc
	}
	if sibName == "" && base != filepath.Clean(root) {
		fmt.Fprintf(stderr, "%s: 读的是仓外**允许根**内的件（%s）—— 与写面同一套根（GAP-20261024-03）\n",
			progName, base)
	}
	st, serr := os.Stat(abs)
	if serr != nil {
		// 规格逐字：件不存在 ⇒ rc=2 **不给结论**（✗ 不当成「空件 read 成功」）。
		inv.setErr("usage", "file_absent", "件不存在")
		fmt.Fprintf(stderr, "%s: 件不存在：%s ⇒ **不给结论**（退码 2 · ✗ 不把「没有」读成「空件」）\n", progName, label)
		return exitUsage
	}
	if st.IsDir() {
		inv.setErr("usage", "target_is_dir", "点的是目录")
		fmt.Fprintf(stderr, "%s: 点的是目录、不是件：%s ⇒ 退码 2\n", progName, label)
		return exitUsage
	}
	body, rerr := os.ReadFile(abs)
	if rerr != nil {
		inv.setErr("blocked", "file_unreadable", "件读不动")
		fmt.Fprintf(stderr, "%s: 件读不动（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
		fmt.Fprintf(stderr, "下一步：zerg fs read <件> --offset 1 --limit 40（分段读）\n")
		return exitBlocked
	}
	if !fsToolIsText(body) {
		inv.setErr("blocked", "not_text", "件不是文本")
		fmt.Fprintf(stderr, "%s: 件不是文本（非 UTF-8 ⇒ 不猜它的行号）⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：zerg fs read <件> --offset 1 --limit 40（分段读）\n")
		return exitBlocked
	}
	lines := fsToolSplitLines(string(body))
	total := len(lines)
	offset := fsReadOffsetDefault
	if inv.hasFlag("--offset") {
		n, perr := strconv.Atoi(strings.TrimSpace(inv.flagVal("--offset")))
		if perr != nil || n < 1 {
			inv.setErr("usage", "bad_offset", "--offset 要是正整数（1 起）")
			fmt.Fprintf(stderr, "%s: `--offset` 要是**正整数**（行号 1 起）：%q ⇒ 退码 2\n", progName, inv.flagVal("--offset"))
			return exitUsage
		}
		offset = n
	}
	limit := 0 // 0 = 未显式给（≠「到件尾」：见下面 effLimit）
	if inv.hasFlag("--limit") {
		n, perr := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit")))
		if perr != nil || n < 1 {
			inv.setErr("usage", "bad_limit", "--limit 要是正整数")
			fmt.Fprintf(stderr, "%s: `--limit` 要是**正整数**：%q ⇒ 退码 2\n", progName, inv.flagVal("--limit"))
			return exitUsage
		}
		limit = n
	}
	// ★ GAP-20261018-08：缺省窗口 = fsReadDefaultMaxLines（**不再是「到件尾」**）；
	//   显式 `--limit N` 按 N（显式即授权 ⇒ 不封顶 · 也不拿缺省去二次夹）。
	effLimit := fsReadDefaultMaxLines
	if inv.hasFlag("--limit") {
		effLimit = limit
	}
	if offset > total && total > 0 {
		inv.setErr("usage", "window_out_of_range", "窗口越界")
		fmt.Fprintf(stderr, "%s: `--offset %d` 越过件尾（共 %d 行）⇒ **不给结论**（退码 2 · ✗ 不冒充空页）\n",
			progName, offset, total)
		return exitUsage
	}
	start := offset - 1
	if start < 0 {
		start = 0
	}
	end := total
	if effLimit > 0 && start+effLimit < end {
		end = start + effLimit
	}
	truncated := end < total
	window := lines[start:end]
	// ★ 不静默截断（GAP-20261018-08）：stderr 始终点明「被夹了、夹到哪」——
	//   机器面（`--json`）不带这一句（stdout 必须是纯 JSON），它靠 `total_lines` / `offset` / `limit`
	//   三格自己算得出来；人面则在**末行**逐字给出续读命令（模型看到的就是 stdout）。
	if truncated {
		fmt.Fprintf(stderr, "%s: ★ **已截断** —— 显示 %d–%d 行 / 共 %d 行（缺省窗口 %d 行 · 续读 `--offset %d`）\n",
			progName, offset, end, total, fsReadDefaultMaxLines, end+1)
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		row := map[string]string{
			"path":        rel,
			"content":     strings.Join(window, "\n"),
			"total_lines": strconv.Itoa(total),
			"offset":      strconv.Itoa(offset),
			"limit":       strconv.Itoa(effLimit),
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row})
	}
	// 人面：**带行号文本**（与 `code show` 同一个渲染器 / 同一对列名 ⇒ 两个面不会长歪）。
	fmt.Fprintf(stderr, "%s: %s 第 %d 行起 %d 行（共 %d 行）\n", progName, label, offset, len(window), total)
	table := make([][]string, 0, len(window))
	for i, ln := range window {
		table = append(table, []string{strconv.Itoa(start + i + 1), ln})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"line", "text"}, table)
	if truncated {
		// ★ 末行三件：已截断 ／ 显示范围与总行数 ／ **续读命令**（逐字可照抄）。
		fmt.Fprintf(stdout, "已截断：显示 %d–%d / 共 %d 行，续读用 --offset %d（显式 `--limit N` 可放宽窗口）\n",
			offset, end, total, end+1)
	}
	return exitOK
}

// ── `fs write` ───────────────────────────────────────────────────────────────

// fsWriteAuditLine —— `event=fs_file_written` 的一行（**自己的**字段名 · 缺必需格 ⇒ 这一行不许写）。
//
// ★ GAP-20261018-07（只增两格 · 均 `omitempty`）：写**兄弟仓**时明写「哪个仓 + 它的根」——
// 写兄弟仓这种事必须留痕（`FsPath` 仍是兄弟仓内相对路径 ⇒ 绝对落点 = `FsSiblingRoot/FsPath`）。
// 不给旗标 ⇒ 两格都不写 ⇒ 既有行 / 历史行逐字节不变（只增键，既有键不动）。
type fsWriteAuditLine struct {
	At         string `json:"at"`
	Event      string `json:"event"`
	FsCmd      string `json:"fs_cmd"`
	FsPath     string `json:"fs_path"`
	FsBefore   string `json:"fs_before_sha256"`
	FsAfter    string `json:"fs_after_sha256"`
	FsBytes    int    `json:"fs_bytes"`
	FsAppend   bool   `json:"fs_append"`
	FsExisted  bool   `json:"fs_existed"`
	By         string `json:"by"`
	Confirm    string `json:"confirm"`
	RollbackTo string `json:"rollback_hint"`
	Sibling    string `json:"sibling_repo,omitempty"`
	SiblingAt  string `json:"sibling_root,omitempty"`
	// Session —— 谁改的（E0）：来自子进程环境 ZERG_CHAT_SESSION；omitempty ⇒ 无该 env 时老记录形状不变。
	Session string `json:"session,omitempty"`
	// Actor —— **子代理正门**（`GAP-20261105-02`）的执行者 id：取自 `--by 'subagent:<id>'` 的 id 段。
	//
	// 只有子代理档的写才有这一格（omitempty ⇒ 默认档 / 历史行逐字节不变）。
	// 为什么单列而不复用 `by`：`by` 是自由文本（人写的「谁」），`actor` 是**机器可读的分派身份**
	// —— 对账时要按它筛出「某个子代理写过的每一件」，靠自由文本筛不可靠。
	Actor string `json:"actor,omitempty"`
	// ActorSource —— 这次写入是**哪一类身份**放行的（T8 · 闭集 {parent, env, token}，
	// 见 internal/write/gate.go:55）。为什么要单列：`by`/`actor` 说的是「谁」，
	// 它说的是「凭什么是它」—— 例如人工放行（ZERG_WRITE_ALLOW=1）与虫族对话父进程
	// 走同一个写面，不记这一格，审计里就分不出「对话写的」与「人手动写的」。
	// omitempty ⇒ 无该档时老记录形状逐字节不变。
	ActorSource string `json:"fs_actor_source,omitempty"`
	// PlanID —— 这一笔写属于**哪份计划**（L1-T5）：取自 `--plan <plan_id>`，缺则 `$ZERG_PLAN_ID`。
	//
	// `omitempty` ⇒ 两处都不给时既有行 / 历史行**逐字节不变**（只增键，既有键不动）。
	// 为什么单列：审计能回读到「谁写的」（`session`/`actor`），却回读不到「照哪份计划写的」
	// —— 事后追「这一步的计划长什么样、是不是它授权的」只能靠人记；单列一格才可机器对账。
	PlanID string `json:"plan_id,omitempty"`
}

// fsPatchHintPath —— 补丁件「该落在哪」的**可照抄**路径（D27 的两步正解里用）。
//
// 口径：`--replace` 的补丁件与目标件走**同一套**允许根判据（`fs write` 只认允许根内）——
//
//	· 相对路径（= 仓根相对）且不像 `../…` 那样绕出根 ⇒ 回**规整后**的相对形；
//	· 绝对路径且在 `base` 根内 ⇒ 原样回；
//	· 根外（绝对，或 `..` 绕出）⇒ 回一条**根内相对**的替身路径 ＋ 一句「为什么要换」
//	  （✗ 让人拿根外路径重试 —— 父代本来就不许 `fs write` 落仓，根外件更落不了）。
func fsPatchHintPath(base, spec string) (hint, note string) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return s, ""
	}
	abs := filepath.Clean(filepath.FromSlash(s))
	if !filepath.IsAbs(abs) {
		abs = filepath.Clean(filepath.Join(base, abs))
	}
	rel, err := filepath.Rel(base, abs)
	inside := err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	if inside {
		if filepath.IsAbs(s) {
			return s, "" // 根内绝对：原样可用
		}
		return filepath.ToSlash(rel), "" // 根内相对：规整成**不绕 `..`** 的那一形（照抄即对）
	}
	alt := filepath.ToSlash(filepath.Join("补丁", filepath.Base(abs)))
	return alt, fmt.Sprintf("（%s 在允许根外 ⇒ `fs write` 落不了它；换根内相对路径 %s）", s, alt)
}

// fsReplaceInline —— `--replace` 的值是不是**内联 JSON 数组**（首字符 `[`）。
//
// 判定只用「值形状」，不 stat 盘：以 `[` 开头的值不可能是件路径（合法路径不以 `[` 起头），
// 而补丁体的合法形态恒是 `[…]` ⇒ 两者**天然可分**，✗ 不需要「先看有没有这件、没有再当 JSON」那种
// 二义回退（同一枚值两种解释 = 判据漂移）。
func fsReplaceInline(spec string) bool {
	return strings.HasPrefix(strings.TrimSpace(spec), "[")
}

// fsPatchSoleNew —— 从补丁件取「唯一一格的 new」（供 `--create` 新建件用）。
//
// 为什么单独一个函数：新建件没有「改前」，`applyReplacements` 那条「old 恰好命中 1 次」的闸
// 对空 old 无从判定（会当成模糊替换拒执）⇒ 新建走这里：**必须恰好一格**，内容 = new。
func fsPatchSoleNew(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return fsPatchSoleNewBytes(b)
}

// fsPatchSoleNewBytes —— 同 `fsPatchSoleNew`，补丁体已在手（内联档用 · 同一把尺）。
func fsPatchSoleNewBytes(b []byte) ([]byte, error) {
	var pl []struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := json.Unmarshal(b, &pl); err != nil {
		return nil, err
	}
	if len(pl) != 1 {
		return nil, fmt.Errorf("新建件的补丁必须恰好一格（得到 %d 格）", len(pl))
	}
	if pl[0].Old != "" {
		return nil, fmt.Errorf("新建件的补丁 old 必须为空（得到 %q）", pl[0].Old)
	}
	return []byte(pl[0].New), nil
}

// fsSnapshotContent —— 把一份内容按 sha256 **内容寻址**存进状态目录（E3 回滚底座）。
//
// 为什么不是「把全文塞进审计行」：`edit_audit.jsonl` 已是 append-only 且每天约 200 KiB，
// 一个 200KB 的件改 10 次就往审计里灌 2MB，且永远删不掉。内容寻址桶则是同一内容只存一份。
//
// 落点：`<状态目录>/content_shas/<sha 前两位>/<sha 全文>`（0644）。
// 幂等：桶里已有同 sha ⇒ 直接返回（不重写）。读回可自校验 —— 文件名就是它自己的 sha256。
func fsSnapshotContent(b []byte) error {
	sum := sha256.Sum256(b)
	sha := hex.EncodeToString(sum[:])
	base := stateDirOf()
	dir := filepath.Join(base, "content_shas", sha[:2])
	dst := filepath.Join(dir, sha)
	if st, err := os.Stat(dst); err == nil && !st.IsDir() && st.Size() == int64(len(b)) {
		return nil // 已在桶里（大小同 + 内容寻址 ⇒ 不重算）
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".snap-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, dst)
}

// auditActorSource —— 这次写入的**身份来源**（T8）：闭集 {parent, env, token}。
//
// 口径（按角色闸 writeActorAllowed() 的四条放行路逐条对应，✗ 自造第四类）：
//
//	· 子代理正门（--by subagent:<id> + ZERG_SUBAGENT_SESSION）⇒ env（它是「派单方注入的凭据」那一类）
//	· 人工放行（ZERG_WRITE_ALLOW=1）                ⇒ env（同上：都是外部注入的显式授权）
//	· 虫族对话父进程 / 测试进程内直调               ⇒ parent（同进程内直调，没有外部凭据）
//	· token 档目前**没有落地路径** ⇒ 本函数不返回它（闭集里留着，等真接上再用）
func auditActorSource(isSubagent bool, by string) string {
	if isSubagent || strings.HasPrefix(strings.TrimSpace(by), "subagent:") {
		return "env"
	}
	if os.Getenv(writeActorAllowEnv) == "1" {
		return "env"
	}
	return "parent"
}

// fsWriteAppendAudit —— 追加一行（`O_APPEND` · 历史行逐字节不变 · **失败即拒**）。
func fsWriteAppendAudit(path string, l fsWriteAuditLine) error {
	if strings.TrimSpace(l.At) == "" || strings.TrimSpace(l.Event) == "" ||
		strings.TrimSpace(l.FsPath) == "" || strings.TrimSpace(l.FsAfter) == "" {
		return fmt.Errorf("审计行缺必需格（at/event/fs_path/fs_after_sha256）⇒ 这一行不许写")
	}
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("审计落点解析不出来（HOME / ZERG_STATE_DIR 都取不到）")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// ★ q18（GAP-20261102-01）：写前量一次大小，超阈值先轮转（失败即报，不静默降级）。
	if err := auditRotateIfNeeded(path); err != nil {
		return fmt.Errorf("审计轮转失败 ⇒ 这一行不写：%w", err)
	}
	body, err := json.Marshal(l)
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

// cmdFSWrite —— `zerg fs write <件> [--content <文本> | --content-stdin | --replace <补丁件> [--at <件:行>]] [--append]
// [--by <谁>] [--json <字段>] [--dry-run | --yes]`：**D2 写面**（照 `script inventory sync` 那一套）。
//
// 三段式（与 `script inventory sync` 逐条同形）：
//
//	`--dry-run`  ⇒ 只出计划件 · **零副作用**（不写件 / 不落审计）· 退 0
//	缺 `--yes`   ⇒ 计划件 + **不执行** · 退 2（fail-closed · 从不提问）
//	`--yes`      ⇒ 审计先落盘 → 同目录临时件 + rename 原子写 → 写后读回对拍 → 不等即逐字节写回
//
// 内容来源三选一（✗ 不许同给）：
//
//	`--content <文本>` / `--content-stdin` —— **整件写**（覆盖 / `--append` 追加）
//	`--replace <补丁件>` —— **定点替换**（`GAP-20261018-09`）：补丁件 = `[{"old":…,"new":…}]`
//	  （与 `dev edit --replace` **同一形态、同一把尺**：每格 `old` 必须恰好命中 1 次，
//	  0 次 / 多次 ⇒ rc=2 具名拒）。★ 这条路**不必先把全文读进上下文** —— 死锁点就在这里：
//	  整件覆盖要求「完整原文 + 只改一行」，而读面有两层截断（2000 行 / 8000 字符）。
//
// 三条硬禁（规格逐字 · 全在**唯一写盘点之前**判掉）：
//
//	① 落点在**允许根集合**外 / `..` 逃逸 ⇒ 2（`fsToolResolveAllowedPath` · 与读面同一条）
//	② 目标是符号链接（含父目录经符号链接出根）⇒ 2
//	③ 父目录不存在 ⇒ **自动建**（`GAP-20261024-03` ① · `MkdirAll` 0o755 · 仅目标父链 · 真写档**才**建）
//
// ★ ③ 不是放宽：建之前父链的**未解析与解析后**两种形态都必须已在该笔的允许根内（见 `cmdFSWrite` 里那段判据）；
// `--dry-run` / 缺 `--yes` 两档一个目录都不建；建目录发生在**角色闸 ＋ 全部根判据之后** ⇒
// 仓内写仍是「正门 ＋ 角色闸」（那道闸一位不动 · 判据件 `TestFSWrite_AutoMkdirAfterGate` 盯这条）。
//
// ── 写面角色闸（2026-10-29 · Mr2109 定：「不动 Hermes，只动虫族的方式」）────────────────────────────
//
// 仓内代码写入只许**虫族对话**执行。判据取**父进程**（唯一不可伪造的一条）：
//
//	对话执行器在 `bin/zerg-core` 内 `exec.CommandContext` 直接 fork `zerg`
//	⇒ 对话发 `zerg fs write` 时，父进程名 = `zerg-core`；
//	父代（Hermes 工具面的 shell）跑出来的 zerg，父进程是 sh/bash/zsh ⇒ 拒执。
//
// ★ 人工放行旋钮 `ZERG_WRITE_ALLOW=1` **只由人在自己的终端设**；✗ 不许写进脚本 / 技能 / 文档当默认。
// ★ 本闸只拦**真写**（`--dry-run` 一律放行 —— 干跑零副作用，正是父代该走的形态）。
//
// ★ 2026-10-29 落闸当夜三态实测：① 父代真写 ⇒ rc=2「当前父进程：/bin/bash」；
//
//	② 父代 `ZERG_WRITE_ALLOW=1` ⇒ 过闸（落到参数校验）；③ 父代 `--dry-run` ⇒ 过闸（零副作用）。
const writeActorAllowEnv = "ZERG_WRITE_ALLOW"
const writeActorChatParent = "zerg-core"

// writeActorParentName —— 父进程名（darwin / linux 同一条 `ps -o comm=`；取不到返回空串）。
func writeActorParentName() string {
	out, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(os.Getppid())).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// writeActorAllowed —— 真写归谁：对话（或人工放行）⇒ true；否则 false ＋ 父进程名（进报话）。
func writeActorAllowed() (bool, string) {
	if os.Getenv(writeActorAllowEnv) == "1" {
		return true, "人工放行（" + writeActorAllowEnv + "=1）"
	}
	name := writeActorParentName()
	if strings.Contains(name, writeActorChatParent) {
		return true, "虫族对话（父进程 " + name + "）"
	}
	// 测试进程豁免：`go test` 编出的 `*.test` 二进制**进程内**直调写面（判据件就是这么测的）。
	// 判据用 os.Args[0]（本进程自己的可执行件名）—— 正常 `zerg` 跑永远不以 `.test` 结尾，
	// 所以这条豁免**扩大不了父代的写面**；要借它写仓内件，得先写一个会写件的测试并提交（可见）。
	if strings.HasSuffix(os.Args[0], ".test") || strings.HasSuffix(os.Args[0], ".test.exe") {
		return true, "测试进程（" + filepath.Base(os.Args[0]) + "）"
	}
	if name == "" {
		name = "(取不到)"
	}
	return false, name
}

// writeActorGuard —— 真写前的统一闸（两条写面门共用：`fs write` 与 `dev edit`）。
// gateLockHolder —— 门/提交是否正在跑（提交窗口只读的判据源）。
//
//	锁文件：${ZERG_GATE_LOCK_DIR:-${TMPDIR}/zerg-gate-instance}/gate-run.lock（门脚本自己落的 pid）
//	判活：pid 存在且 syscall.Kill(pid,0) 不报错 ⇒ 在跑。
//	★ 陈旧锁（进程已死）一律按「不在跑」处理 —— ✗ 不许因为一个残留文件把写面长期禁死。
func gateLockHolder() (int, bool) {
	dir := strings.TrimSpace(os.Getenv("ZERG_GATE_LOCK_DIR"))
	if dir == "" {
		dir = filepath.Join(os.Getenv("TMPDIR"), "zerg-gate-instance")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "gate-run.lock"))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return 0, false // 陈旧锁
	}
	return pid, true
}

// writeGateWindowGuard —— 「门/提交在跑 ⇒ 本窗口只读」这一条（**两条写面共用的一条**判据）。
//
// 抽出来的理由（`GAP-20261105-02`）：子代理正门只**替换**「角色」那一段，
// 「提交窗口只读」那一段必须照样有牙；抄一份到子代理支 = 两套判据，
// 一处收紧另一处必然漂移（正是本仓反复吃亏的形状）。
func writeGateWindowGuard(inv *invocation, stderr io.Writer) int {
	if inv.dryRun {
		return exitOK
	}
	// ★ 提交窗口只读（Mr2109 2026-10-30）：门/提交在跑时，真写一律拒执 —— 窗口内写一件就作废指纹。
	if pid, running := gateLockHolder(); running {
		inv.setErr("usage", "gate_running_readonly", "门/提交在跑 ⇒ 本窗口只读")
		fmt.Fprintf(stderr, "%s: ★ 拒执 —— 门/提交在跑（pid %d）⇒ 本窗口只读：任务排队，或用 --dry-run（零副作用）\n",
			progName, pid)
		return exitUsage
	}
	return exitOK
}

func writeActorGuard(inv *invocation, stderr io.Writer) int {
	if rc := writeGateWindowGuard(inv, stderr); rc != exitOK {
		return rc
	}
	if inv.dryRun {
		// ★ 干跑只出计划件、零副作用 ⇒ **角色闸不拦**（2026-10-29 既定口径「本闸只拦真写」）。
		// 这一句不能省：判据里干跑那一档过去靠「测试进程豁免」才过，真二进制在 bash 下
		// `fs write ... --dry-run` 会被误拒 ⇒ 矩阵绿格 `fs/write#--dry-run` 判红（`GAP-20261024-03` 收尾）。
		return exitOK
	}
	ok, who := writeActorAllowed()
	if ok {
		// ★ L1-T5：角色闸放行之后再判「这一笔绑没绑计划」—— 顺序有意义：
		//   拒执档的判词仍是「只许虫族对话」，不被 plan 提示抢先（既有档一字不动）。
		return planTraceGuard(inv, stderr)
	}
	inv.setErr("usage", "write_actor_denied", "仓内写入只许虫族对话执行")
	fmt.Fprintf(stderr, "%s: ★ 拒执 —— 仓内代码写入只许**虫族对话**执行（当前父进程：%s）⇒ 退码 2\n", progName, who)
	fmt.Fprintf(stderr, "  父代只许写**仓外**补丁件，再由对话发 `zerg fs write <件> --replace <补丁件> --yes`。\n")
	fmt.Fprintf(stderr, "  子代理（派单方已注入 %s）：`zerg fs write <件> --replace <补丁件> --by subagent:<你的 id> --yes`。\n", fsSubagentSessionEnv)
	fmt.Fprintf(stderr, "  （人工需要在终端直写时：`export %s=1` 后重发。）\n", writeActorAllowEnv)
	return exitUsage
}

// ── L1 写面「绑计划」这一条（L1-T5）────────────────────────────────────────────
//
// 病灶：两条写面（`fs write` / `dev edit`）的审计能回读「谁写的」（`session`/`actor`）、
// 「改前改后是什么」（两枚 sha），却回读不到「**照哪份计划**写的」—— 计划与落地之间没有
// 一格可机器对账的键 ⇒ 事后只能靠人记「这一步属于哪份计划」。
//
// 口径（本批只到 L1，**不升级成放行条件**）：
//
//	· 取 `--plan <plan_id>`，缺则取 `$ZERG_PLAN_ID`（旗标优先：一次调用可以覆盖环境默认值）；
//	· 默认档：没有 plan ⇒ stderr **一行提示**，照写（不拦、不改既有退码）；
//	· 强制档 `ZERG_PLAN_REQUIRED=1`：没有 plan ⇒ **rc=2 且一个字节不写**（fail-closed），
//	  判在第一次落盘（含审计）之前 —— 与「退点没落下 ⇒ 拒写」同一条时序口径。
const (
	// planTraceEnv —— 派单方 / 人工给的默认计划号（旗标 `--plan` 优先于它）。
	planTraceEnv = "ZERG_PLAN_ID"
	// planTraceRequiredEnv —— 强制档旋钮：`=1` ⇒ 没绑计划就拒执（其余值一律按默认档）。
	planTraceRequiredEnv = "ZERG_PLAN_REQUIRED"
)

// planTraceID —— 这一笔写绑定哪份计划：`--plan` 旗标优先，其次 `$ZERG_PLAN_ID`；都没有 ⇒ 空串。
func planTraceID(inv *invocation) string {
	if inv != nil {
		if v := strings.TrimSpace(inv.flagVal("--plan")); v != "" {
			return v
		}
	}
	return strings.TrimSpace(os.Getenv(planTraceEnv))
}

// planTraceLabel —— 计划件表头那一格（L1-T8 · **只呈现**：不改任何退码、不改拦判）。
//
// 病灶：干跑档对 `--plan` 零可观证据 —— `planTraceGuard` 在干跑早退（干跑不许拦），
// 计划件又不打计划号 ⇒ 人从干跑判断不了「这个计划号有没有被接住」。这一格把
// 同一个取值口（`planTraceID`：旗标优先 · 其次 $ZERG_PLAN_ID）的读数原样打出来。
func planTraceLabel(id string) string {
	if v := strings.TrimSpace(id); v != "" {
		return v
	}
	return "无（L1 只提示）"
}

// planTraceGuard —— 「这一笔写绑没绑计划」（两条写面共用的一条判据 · 与 `writeGateWindowGuard` 同形）。
//
// 退码：默认档恒 `exitOK`（只提示）；强制档缺 plan ⇒ `exitUsage`（2）。
// 干跑档不判：干跑零副作用（不写件、不落审计）⇒ 「绑计划」没有落点可记，与角色闸同一条口径。
func planTraceGuard(inv *invocation, stderr io.Writer) int {
	if inv.dryRun {
		return exitOK
	}
	if planTraceID(inv) != "" {
		return exitOK
	}
	if strings.TrimSpace(os.Getenv(planTraceRequiredEnv)) == "1" {
		inv.setErr("usage", "plan_id_required", "强制档：本次写入未绑定 plan")
		fmt.Fprintf(stderr, "%s: ★ 拒执 —— %s=1 而本次写入未绑定 plan（`--plan <plan_id>` 与 $%s 都没给）⇒ 退码 2 · 一个字节不写\n",
			progName, planTraceRequiredEnv, planTraceEnv)
		fmt.Fprintf(stderr, "  要写就带上计划号：`… --plan <plan_id> --yes`（或 `export %s=<plan_id>`）\n",
			planTraceEnv)
		return exitUsage
	}
	fmt.Fprintf(stderr, "%s: 本次写入未绑定 plan（L1 只提示：带 `--plan <plan_id>` 或 $%s 即落进审计的 plan_id）\n",
		progName, planTraceEnv)
	return exitOK
}

// ── 子代理正门（`GAP-20261105-02` · P0）──────────────────────────────────────────
//
// 病灶：子代理跑在 bash 下 ⇒ 上面那道**父进程闸**对它一律 rc=2，于是它只好拿编辑工具
// 直落仓内件 —— **绕过 audit 与签名链**。修法不是放宽闸，而是给一条**受审计的侧门**：
//
//	ZERG_SUBAGENT_SESSION=<派单方注入的会话 id> \
//	  zerg fs write <件> --replace <仓外补丁件> --by 'subagent:<子代理 id>' --yes
//
// 形态为什么用 `--by 'subagent:<id>'` 而**不是** `--via=subagent --actor=<id>`：
// 新旗标名必须在 `main.go` 的 `valueFlagName` 唯一真源里登记，否则旗标解析面一律
// 退 2「未知旗标」；而 `main.go` 旗标表是**禁动面**（本单只许动 fs 族）。
// `--by` 是已登记的取值旗标、本来就是「谁改的」那一格 ⇒ 用 `subagent:` 前缀承载
// 「通道」+「actor」两件事，既不用碰旗标表，也不新增第二套口径。
//
// 三道判据，全部落在**唯一写盘点之前**：
//
//	① 明示：`--by` 必须以 `subagent:` 起头才进这一支 —— 不给前缀 ⇒ 一位不动走父进程闸
//	   （✗ 不许「有 env 就自动升级」：那等于默认档静默放宽）。
//	② 会话：环境变量 `ZERG_SUBAGENT_SESSION` 必须非空（派单方注入）—— 缺 ⇒ rc=2 且**点名该变量**。
//	   **dry-run** 也照样要，理由：dry-run 是「预演这一发」，预演都不该在没凭证时通过。
//	③ 之后的允许根 / 系统目录 / `..` 穿越 / 符号链接 / 父目录策略**一字不动** ——
//	   子代理支只是**换角色**，不换路径判据（下一行就汇入同一条 fsToolResolveAllowedPath）。
//
// 审计：与默认档**同一件、同一事件名**（`fs_file_written`），只多 `actor` 一格，
// `session` 取 `ZERG_SUBAGENT_SESSION`（未注入时回落到 `ZERG_CHAT_SESSION`）。
// 所以既有读面（`chat verify` / audit 行扫描 / `repo uncommitted` 的 event 过滤）零改动即可见。
const (
	// fsSubagentByPrefix —— 子代理正门的**唯一开关**（`--by` 值前缀）。
	fsSubagentByPrefix = "subagent:"
	// fsSubagentSessionEnv —— 派单方注入的会话 id（缺 ⇒ 一律拒）。
	fsSubagentSessionEnv = "ZERG_SUBAGENT_SESSION"
)

// fsWriteSubagentGate —— 判「这一发是不是子代理正门」，返回 (actor, 是否子代理档, 退码)。
//
// `isSubagent == false` ⇒ 调用方必须走原来的 `writeActorGuard`（默认档零回归）。
func fsWriteSubagentGate(inv *invocation, stderr io.Writer) (string, bool, int) {
	by := strings.TrimSpace(inv.flagVal("--by"))
	if !strings.HasPrefix(by, fsSubagentByPrefix) {
		return "", false, exitOK
	}
	actor := strings.TrimSpace(strings.TrimPrefix(by, fsSubagentByPrefix))
	if actor == "" {
		inv.setErr("usage", "subagent_actor_missing", "`--by subagent:<id>` 缺子代理 id")
		fmt.Fprintf(stderr, "%s: ★ 拒执 —— `--by subagent:` 后面必须跟**子代理 id**（这一格进审计行的 `actor`）⇒ 退码 2\n", progName)
		fmt.Fprintf(stderr, "  例：`zerg fs write <件> --replace <补丁件> --by subagent:egg-7 --yes`\n")
		return "", true, exitUsage
	}
	if strings.TrimSpace(os.Getenv(fsSubagentSessionEnv)) == "" {
		inv.setErr("usage", "subagent_session_missing", "子代理正门缺 "+fsSubagentSessionEnv)
		fmt.Fprintf(stderr, "%s: ★ 拒执 —— 子代理正门要求环境变量 `%s` 非空（由**派单方**注入 · 这一格进审计行的 `session`）⇒ 退码 2\n",
			progName, fsSubagentSessionEnv)
		fmt.Fprintf(stderr, "  派单方注入：`%s=<会话 id> zerg fs write <件> … --by subagent:%s --yes`\n", fsSubagentSessionEnv, actor)
		fmt.Fprintf(stderr, "  没有注入就别用 `--by subagent:`（父进程直写仍按原闸拒执）。\n")
		return "", true, exitUsage
	}
	return actor, true, exitOK
}

func cmdFSWrite(inv *invocation, stdout, stderr io.Writer) int {
	// ★ GAP-20261105-02：先判「是不是子代理正门」——只有**明示** `--by subagent:<id>`
	// 才进这一支；不进去的一律原样走父进程闸（默认档零放宽）。
	subActor, isSubagent, rc := fsWriteSubagentGate(inv, stderr)
	if rc != exitOK {
		return rc
	}
	if isSubagent {
		// 只替换「角色」那一段，提交窗口只读照样有牙（同一条判据，不另立）。
		if rc := writeGateWindowGuard(inv, stderr); rc != exitOK {
			return rc
		}
		// ★ L1-T5：子代理正门绕过了 `writeActorGuard`（角色段换成会话注入）⇒「绑计划」这条
		//   必须在这里**显式再判一次**，否则侧门就是这条闸的漏点（两套判据必然漂移）。
		if rc := planTraceGuard(inv, stderr); rc != exitOK {
			return rc
		}
	} else if rc := writeActorGuard(inv, stderr); rc != exitOK {
		return rc
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) != 1 {
		inv.setErr("usage", "bad_arity", "`fs write` 只收一个件路径")
		fmt.Fprintf(stderr, "%s: `fs write` 只收**一个**件路径（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		fmt.Fprintf(stderr, "用法：%s fs write <件> [--content <文本> | --content-stdin | --replace <补丁件> [--at <件:行>]] [--append] [--by <谁>] [--allow-sibling-repo <名>] [--dry-run | --yes]\n", progName)
		return exitUsage
	}
	// ★ 2026-12-14（实测 idea-…-58：模型把报告写进 `<state>/zerg-tasks/<id>/`，
	//   而步判据查的是工作树 `reports/…` ⇒ 步2 永远 False、任务空转）
	//   口径：任务产物只许落**工作树**；系统状态目录是系统自己的进度面，任务不许往里写。
	if p := strings.TrimSpace(inv.args[0]); fsTargetIsStateTaskDir(p) {
		inv.setErr("usage", "path_system_dir", "产物不许写系统状态目录")
		fmt.Fprintf(stderr, "%s: ★ 拒执 —— 产物必须写**工作树**（如 `reports/<名>.md` 的相对路径），"+
			"不许写 `~/.zerg/state/zerg-tasks/<id>/`（那是系统进度面，步判据查不到）⇒ 退码 2\n", progName)
		return exitUsage
	}
	contentGiven := inv.hasFlag("--content")
	stdinGiven := inv.hasFlag("--content-stdin")
	// ★ 2026-11-04：`--content-file <仓外件>` = 第三种「整件写」来源（对话面给不了 stdin、--content 只能单行）
	cfGiven := inv.hasFlag("--content-file")
	replaceGiven := inv.hasFlag("--replace")
	// ★ T26：`--at <件:行>`（可重复 · 按补丁格顺序一一对应）= `--replace` 的**定点行**档：
	//   给了它的那一格只改那一行（行号越界 / 该行内容与 `old` 不符 ⇒ rc=2 逐格点名）；
	//   不给 ⇒ 一位不动走原判据（`old` 在整件里恰好命中 1 次）。
	//   为什么需要它：两处**逐字相同**的行，`old` 加多长都是两处都中 ⇒ 「加长上下文」无解。
	var atVals []string
	for _, v := range inv.flagVals("--at") {
		atVals = append(atVals, strings.TrimSpace(v))
	}
	if len(atVals) > 0 && !replaceGiven {
		inv.setErr("usage", "at_without_replace", "`--at` 只与 `--replace` 同用")
		fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--at <件:行>` 只给 `--replace <补丁件>` 用（整件写没有「哪一格」可点）⇒ 退码 2\n", progName)
		return exitUsage
	}
	if len(atVals) > 0 && inv.hasFlag("--create") {
		inv.setErr("usage", "at_with_create", "`--at` 与 `--create` 互斥（新件没有行号可点）")
		fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--at`（点既有件的一行）与 `--create`（新建件）互斥 ⇒ 退码 2\n", progName)
		return exitUsage
	}
	// ★ GAP-20261018-09（2026-10-18）：`--replace <补丁件>` = **第三种内容来源**（定点替换）。
	//
	// 病灶（对话里真撞 · 已亲核）：`fs write` 是**整件覆盖** ⇒ 改一行必须先拿到全文；而读面有两层截断
	// （`fs read` 缺省 2000 行 ＋ 对话面 `zergCmdOutLimit` 8000 字符）⇒ 19265 字节的真件只能取到约 8KB，
	// 模型判定对、`--dry-run` 也说可写，**却拼不出「完整原文 + 只改一行」** ⇒ 停手不写。
	// 解法 = 照 `dev edit --replace` **同一把尺**（`applyReplacements` · 逐格 `old` 恰好命中 1 次）：
	// 只把「要改的那一小段」喂进来，全文由**进程内**读盘 ⇒ 不必先把整件读进上下文。
	//
	// 互斥三态（全在**唯一写盘点之前**判掉）：`--replace` 与 `--content` / `--content-stdin` /
	// `--append` 两两不许同给（同给即两种内容来源 ⇒ 退码 2 · 具名）。
	if replaceGiven {
		if contentGiven || stdinGiven || cfGiven {
			inv.setErr("usage", "replace_conflict", "`--replace` 与整件写互斥")
			fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--replace <补丁件>`（定点替换）与整件写**互斥**：\n", progName)
			fmt.Fprintf(stderr, "  收到 --replace（%v）＋ --content（%v）／--content-stdin（%v）⇒ 只许给**一种**内容来源（退码 2 · GAP-20261018-09）\n",
				replaceGiven, contentGiven, stdinGiven)
			return exitUsage
		}
		if inv.hasFlag("--append") {
			inv.setErr("usage", "replace_conflict", "`--replace` 与 --append 互斥")
			fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--replace <补丁件>`（在**既有件**上定点替换）与 `--append`（追加）**互斥** ⇒ 退码 2（GAP-20261018-09）\n", progName)
			return exitUsage
		}
	} else if boolCount(contentGiven, stdinGiven, cfGiven) != 1 {
		inv.setErr("usage", "content_source", "内容来源要二选一（--content / --content-stdin）")
		fmt.Fprintf(stderr, "%s: 内容来源**二选一**：`--content <文本>` 或 `--content-stdin`（收到 %d 个）⇒ 退码 2\n",
			progName, boolCount(contentGiven, stdinGiven))
		if inv.jsonGiven && len(inv.fields) == 0 {
			_ = requireFields(inv, stderr)
		}
		return exitUsage
	}
	root, rc := fsToolRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	// ★ GAP-20261018-07：兄弟仓正门（不给旗标 ⇒ 零输出 · 旧判据一位不动）。
	sibName, sibRoot, rc := fsToolSibling(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	// 写面的「根」= 实际落点那棵树（本仓 / 状态目录 / 追加根 / 兄弟仓）—— 符号链接父目录判据
	// 必须跟着换根，否则状态目录的每一次写都会被「父目录经符号链接出仓」误杀
	//（状态目录本来就在仓根外）。
	//
	// ★ GAP-20261024-03：允许根不再是「仓根一棵」，而是 `fsAllowedRoots` 的集合
	//（仓根 ＋ 状态目录 ＋ 两枚追加根旋钮；给 `--allow-sibling-repo` 时仍只开那一棵）。
	// ★ 与读面**同一个解析函数**（`fsToolResolveAllowedPath`）—— 根集合天然逐项相等。
	// ★ 解析后的根恒取一次（`fsAllowedRealPath`）：`/tmp` 这类根本身就是符号链接
	//（macOS `/tmp -> /private/tmp`），只拿未解析的 base 去比已解析的 parent 会误判。
	abs, rel, label, base, rc := fsToolResolveAllowedPath(inv, stderr, root, sibName, sibRoot, inv.args[0],
		fsResolveOpts{face: "fs write"})
	if rc != exitOK {
		return rc
	}
	baseReal := fsAllowedRealPath(base)
	// 仓外允许根（状态目录 / 追加根）出声：人面要点明「这一笔落在仓外、但仍在允许根内」，
	// ✗ 不让它看起来像「出仓了却没报」。
	if sibName == "" && base != filepath.Clean(root) {
		fmt.Fprintf(stderr, "%s: ★ 落点在仓外的**允许根**（%s）—— 状态类产物落这里（本笔审计 `fs_path` 用绝对路径）\n",
			progName, base)
	}
	// ② 符号链接：终段 lstat 直接判；父目录按**解析后的真实路径**判「没出仓」。
	if st, lerr := os.Lstat(abs); lerr == nil && st.Mode()&os.ModeSymlink != 0 {
		inv.setErr("usage", "target_is_symlink", "目标件是符号链接")
		fmt.Fprintf(stderr, "%s: 目标件是**符号链接**：%s ⇒ 退码 2（写面只写真件 · ✗ 不跟链接出仓）\n", progName, label)
		return exitUsage
	}
	parent := filepath.Dir(abs)
	parentReal := fsAllowedRealPath(parent)
	// ★ GAP-20261024-03 ①：目标父目录不存在 ⇒ **自动建**（只建这一条父链 · MkdirAll 0o755）。
	// 建之前先按「解析后形态」判父链落点（fsAllowedRealPath 把未创建的段拼回最深已存在祖先）——
	// 出根 ⇒ 仍退 2、且一个目录都不建。
	parentMissing := false
	if pst, perr := os.Stat(parent); perr != nil || !pst.IsDir() {
		if !pathWithinDir(base, parent) || !pathWithinDir(baseReal, parentReal) {
			inv.setErr("usage", "path_outside_repo", "父目录经符号链接指向允许根之外")
			fmt.Fprintf(stderr, "%s: 父目录经符号链接指向允许根之外（%s · 允许根 %s）⇒ 退码 2（✗ 不跟链接出根 · 也不建这一链）\n",
				progName, parentReal, base)
			return exitUsage
		}
		if perr == nil && !pst.IsDir() {
			inv.setErr("usage", "parent_not_dir", "父路径是件、不是目录")
			fmt.Fprintf(stderr, "%s: 父路径在盘上但**不是目录**：%s ⇒ 退码 2（✗ 不拿建目录去盖一件）\n", progName, parent)
			return exitUsage
		}
		parentMissing = true
	} else if !pathWithinDir(base, parent) || !pathWithinDir(baseReal, parentReal) {
		inv.setErr("usage", "path_outside_repo", "父目录经符号链接出仓")
		fmt.Fprintf(stderr, "%s: 父目录经符号链接指向允许根之外（%s）⇒ 退码 2（✗ 不跟链接出根）\n", progName, parentReal)
		return exitUsage
	}
	appendMode := inv.hasFlag("--append")
	var before []byte
	existed := false
	if st, serr := os.Lstat(abs); serr == nil {
		if st.IsDir() {
			inv.setErr("usage", "target_is_dir", "点的是目录")
			fmt.Fprintf(stderr, "%s: 点的是目录、不是件：%s ⇒ 退码 2\n", progName, rel)
			return exitUsage
		}
		b, rerr := os.ReadFile(abs)
		if rerr != nil {
			inv.setErr("blocked", "file_unreadable", "既有件读不动")
			fmt.Fprintf(stderr, "%s: 既有件读不动（%v）⇒ 不给结论（退码 8 · 盲写会毁掉它）\n", progName, rerr)
			fmt.Fprintf(stderr, "下一步：zerg fs read <件> --offset 1 --limit 40（分段读）\n")
			return exitBlocked
		}
		before, existed = b, true
		// ★ E3（2026-11-04 Mr2109 拍）：改前内容留**内容寻址快照** —— 审计行只有 sha256 恢复不出文件，
		//   所以把原文按 sha 存进 <状态目录>/content_shas/<sha 前两位>/<sha>（同内容只存一份）。
		//   失败**不阻断写**：快照是回滚的便利，不是写的正确性前提（写错要拒，存快照失败不该拒）。
		if err := fsSnapshotContent(b); err != nil {
			fmt.Fprintf(stderr, "%s: ⚠ 改前快照没存上（%v）—— 本次写入照常，但这一件将无法回滚\n", progName, err)
		}
	}
	// ★ GAP-20261018-09：`--replace` 走**定点替换**支 —— 内容由「盘上原文 ＋ 补丁件」在**进程内**算出
	//   （✗ 不读 stdin · ✗ 不需要调用方先把全文读进上下文）。
	var after []byte
	replaceNote := ""
	payloadN := 0
	if replaceGiven {
		// ★ 2026-11-04：`--create` 让补丁件在**新件**上生效（补丁必须恰好一格、`old` 为空）。
		//   为什么需要它：`--content` 不能带换行、`--content-stdin` 对话面给不了 ⇒ 此前对话**无法新建任何件**。
		if !existed && !inv.hasFlag("--create") {
			inv.setErr("usage", "file_absent", "定点替换的靶件不存在")
			fmt.Fprintf(stderr, "%s: `--replace` 的**靶件不存在**：%s ⇒ 退码 2（定点替换只在**既有件**上做 —— 新建走 `--content`/`--content-stdin`）\n",
				progName, label)
			return exitUsage
		}
		replSpec := strings.TrimSpace(inv.flagVal("--replace"))
		if replSpec == "" {
			inv.setErr("usage", "replace_failed", "`--replace` 缺补丁件路径")
			fmt.Fprintf(stderr, "%s: `--replace` 给了**空值** ⇒ 退码 2（要补丁：内联 JSON 数组 `[{\"old\":…,\"new\":…}]`，或它的件路径 · GAP-20261018-09）\n", progName)
			return exitUsage
		}
		// ★ 2026-11-07（本枚 · 内联补丁）：值以 `[` 开头 ⇒ **直接当 JSON 数组**用（✗ stat 盘 · ✗ 先造件）。
		//   病灶（chat_20261107_194211 · 52 轮 214 次调用 0 写入）：补丁件必须落在允许根内，
		//   而对话面唯一能直写的仓外落点 `/tmp` 不在允许根内 ⇒「先造件」与「用它」互为前提，
		//   模型 7 次 `fs write` 全死在同一句「补丁件不在盘上」。补丁内容它本来就有 —— 缺的只是
		//   **一个不必落盘就能把内容递进来的入口**。
		inline := fsReplaceInline(replSpec)
		var replPath string
		var replBody []byte
		if inline {
			replBody = []byte(replSpec)
			// 计划件里只报形态与字节数（内联值可能几百字节 ⇒ 不把入参整段再念一遍）。
			replaceNote = fmt.Sprintf("内联 JSON（%d 字节 · 值以 `[` 开头 ⇒ 直接当 JSON 数组解析 · ✗ 不落盘）", len(replSpec))
		} else {
			// 补丁件路径口径 = `dev edit --replace` 那一套（**仓内相对按仓根** · 绝对路径按原样）；
			// 兄弟仓模式下按**兄弟仓根**解析（写哪棵树就在哪棵树里找补丁件）。
			replPath = devPathResolveFrom(base, replSpec)
		}
		// ★ D27＋本枚：只有**件路径档**才 stat 盘 —— 内联档一个字节都不读盘。
		//   判在 `--create` 分叉**之前**（两支都要它）。
		if !inline {
			if st, serr := os.Stat(replPath); serr != nil || st.IsDir() {
				why := "不在盘上"
				if st != nil && st.IsDir() {
					why = "是目录、不是件"
				}
				inv.setErr("usage", "replace_failed", "补丁件不在盘上")
				fmt.Fprintf(stderr, "%s: `--replace` 的**补丁件%s**：%s ⇒ 退码 2（一个字节都没写）\n", progName, why, replSpec)
				// ★ 本枚：正解**先给内联写法**（一行照抄 · ✗ 不要求先造中间件）。旧文案把「先造补丁件」
				//   当唯一正解，而造件又要先过允许根 ⇒ 那正是死循环本身。
				fmt.Fprintf(stderr, "正解（照抄 · **不必先造补丁件**）：把补丁**内联**给 `--replace` —— 值以 `[` 开头就按 JSON 数组解析\n")
				fmt.Fprintf(stderr, "    %s fs write '%s' --replace '[{\"old\":\"<原文片段>\",\"new\":\"<改后片段>\"}]' --yes\n", progName, rel)
				fmt.Fprintf(stderr, "    先看计划（零副作用 · 一个字节都不写）就加 `--dry-run`；每格 `old` 须在件里**恰好命中 1 次**（0 次/多次 ⇒ 2 · 多次时用 `--at '<件>:<行>'` 定点）\n")
				// 件路径档仍留着（补丁很大 / 同一份补丁要复用时才值当）—— 件须在允许根内，给可照抄的替身。
				hint, note := fsPatchHintPath(base, replSpec)
				fmt.Fprintf(stderr, "仍用件路径（补丁很大时才值当 · 件须在允许根内）：%s fs write '%s' --replace %s --yes\n", progName, rel, hint)
				fmt.Fprintf(stderr, "    要造件则**要两步**：① 内联先写一件（%s fs write <根内补丁件.json> --content '<JSON数组>' --yes）；② 已有 JSON 件则 %s fs write <根内补丁件.json> --content-file <该件> --yes\n", progName, progName)
				if note != "" {
					fmt.Fprintf(stderr, "    %s\n", note)
				}
				return exitUsage
			}
		}
		// ★ `--create`：新件没有「改前」⇒ 直接把补丁那一格的 new 当整件内容（不走定点替换）。
		if !existed {
			var nb []byte
			var nerr error
			if inline {
				nb, nerr = fsPatchSoleNewBytes(replBody)
			} else {
				nb, nerr = fsPatchSoleNew(replPath)
			}
			if nerr != nil {
				inv.setErr("usage", "replace_failed", nerr.Error())
				fmt.Fprintf(stderr, "%s: 新建件**拒执**：%v\n", progName, nerr)
				return exitUsage
			}
			after = nb
			if !inline {
				replaceNote = replSpec
			}
		} else {
			// ★ D28：带上目标件的显示路径 ⇒ 多命中时判词能逐条给 `<件>:<行>`。
			// ★ T26：`--at` 按格顺序传进去 ⇒ 给的格只改那一行。
			// ★ 内联档与件路径档**同一把尺**（`applyReplacementsBody`）—— 只换补丁体的来源。
			var replaced []byte
			var rerr error
			if inline {
				replaced, rerr = applyReplacementsInline(before, replBody, rel, atVals)
			} else {
				replaced, rerr = applyReplacementsAt(before, replPath, rel, atVals)
			}
			if rerr != nil {
				inv.setErr("usage", "replace_failed", rerr.Error())
				fmt.Fprintf(stderr, "%s: 定点替换**拒执**：%v\n", progName, rerr)
				fmt.Fprintf(stderr, "（判据 = 每格 `old` 在目标件里**恰好命中 1 次**；0 次 / 多次都到此退码 2 · 一个字节都没写 · GAP-20261018-09）\n")
				return exitUsage
			}
			after = replaced
			if !inline {
				replaceNote = replSpec
			}
		}
	} else {
		var payload []byte
		if stdinGiven {
			b, rerr := io.ReadAll(os.Stdin)
			if rerr != nil {
				inv.setErr("blocked", "stdin_unreadable", "stdin 读不动")
				fmt.Fprintf(stderr, "%s: `--content-stdin` 读 stdin 失败（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
				fmt.Fprintf(stderr, "下一步：zerg fs write <件> --content <文本> --dry-run\n")
				return exitBlocked
			}
			payload = b
		} else if cf := strings.TrimSpace(inv.flagVal("--content-file")); cf != "" {
			// ★ 2026-11-04：从**仓外件**读整件内容（允许换行）—— 对话面给不了 stdin、`--content` 只能单行。
			b, rerr := os.ReadFile(cf)
			if rerr != nil {
				inv.setErr("blocked", "content_file_unreadable", "内容件读不动")
				fmt.Fprintf(stderr, "%s: `--content-file` 的内容件读不动（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
				fmt.Fprintf(stderr, "下一步：zerg fs read <内容件>\n")
				return exitBlocked
			}
			payload = b
		} else {
			payload = []byte(inv.flagVal("--content"))
		}
		payloadN = len(payload)
		after = payload
		if appendMode {
			after = append(append([]byte{}, before...), payload...)
		}
	}
	beforeSHA := ""
	if existed {
		beforeSHA = fsToolSHA256(before)
	}
	afterSHA := fsToolSHA256(after)
	auditPath := editAuditPath()
	by := strings.TrimSpace(inv.flagVal("--by"))
	if by == "" {
		by = "（未声明）"
	}

	// 计划件（干跑与「缺 --yes」两档打印同一份 · 逐条点名；真写档**不**打计划件 ——
	// 与 `script inventory sync` 同一条口径：计划面只在「不执行」的那两档出现）。
	planOut := stdout
	if inv.jsonGiven {
		planOut = stderr // 机器面分家：stdout 只留包封
	}

	if inv.dryRun {
		inv.changed = boolPtr(false) // 干跑零副作用 ⇒ 幂等面说真话
		fsWritePrintPlan(planOut, stderr, label, sibName, sibRoot, existed, appendMode, parentMissing, parent, payloadN, len(after), beforeSHA, afterSHA, auditPath, true, replaceNote, planTraceID(inv))
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{fsWriteRow(rel, "dry_run", len(after), beforeSHA, afterSHA, appendMode, auditPath)})
		}
		return exitOK
	}
	if !inv.yes {
		inv.changed = boolPtr(false) // 未执行 ⇒ 零变化
		fsWritePrintPlan(planOut, stderr, label, sibName, sibRoot, existed, appendMode, parentMissing, parent, payloadN, len(after), beforeSHA, afterSHA, auditPath, false, replaceNote, planTraceID(inv))
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			if rc := selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{fsWriteRow(rel, "need_yes", len(after), beforeSHA, afterSHA, appendMode, auditPath)}); rc != exitOK {
				return rc
			}
		}
		inv.setErr("usage", "yes_required", "D2 档缺 --yes ⇒ 不执行")
		guardMarkDecision(inv, guardDecisionApproval)
		fmt.Fprintf(stderr, "%s: `fs write` 是 D2 档 —— **缺 --yes ⇒ 不执行**（照 `repo commit` 的 fail-closed · 从不提问）\n", progName)
		fmt.Fprintf(stderr, "先看计划件：%s fs write <件> --dry-run\n", progName)
		return exitUsage
	}

	// ---- 真写：审计先落盘 → 临时件 + rename 原子写 → 写后读回对拍 → 不等即写回 ----
	// ★ GAP-20261024-03 ①：父目录不存在 ⇒ **此刻才建**（0o755 · 仅这条父链）。
	//   放在「--dry-run / 缺 --yes 都已 return」之后 ⇒ 那两档**零副作用**（一个目录都不建）；
	//   也放在根判据之后 ⇒ 建目录**不绕过**任何一条允许根/系统目录/穿越判据。
	if parentMissing {
		if merr := os.MkdirAll(parent, 0o755); merr != nil {
			inv.setErr("blocked", "mkdir_failed", "建父目录失败")
			fmt.Fprintf(stderr, "%s: 建父目录失败（%s）：%v ⇒ 一个字节都没落（退码 8 · 盘错）\n", progName, parent, merr)
			fmt.Fprintf(stderr, "下一步：ls -ld <父目录>（看父目录能不能建）\n")
			return exitBlocked
		}
		fmt.Fprintf(stderr, "%s: 已建父目录 %s（0o755 · 只建这一条父链）\n", progName, parent)
	}
	// ★ GAP-20261105-02：子代理档的 `session` 取**派单方注入**的那一格（受审计的归属）；
	// 默认档口径一位不动（仍是 ZERG_CHAT_SESSION）。
	auditSessionID := strings.TrimSpace(os.Getenv("ZERG_CHAT_SESSION"))
	if isSubagent {
		auditSessionID = strings.TrimSpace(os.Getenv(fsSubagentSessionEnv))
	}
	audit := fsWriteAuditLine{
		At: time.Now().Format(time.RFC3339), Event: "fs_file_written", FsCmd: "fs write",
		FsPath: rel, FsBefore: beforeSHA, FsAfter: afterSHA, FsBytes: len(after),
		FsAppend: appendMode, FsExisted: existed, By: by, Confirm: "--yes",
		RollbackTo:  "把该件恢复成审计行里的 fs_before_sha256（不存在 ⇒ 删件）",
		Session:     auditSessionID,
		Actor:       subActor,
		ActorSource: auditActorSource(isSubagent, by),
		PlanID:      planTraceID(inv),
		Sibling:     sibName, SiblingAt: sibRoot,
	}
	if err := fsWriteAppendAudit(auditPath, audit); err != nil {
		inv.setErr("blocked", "audit_unwritable", "审计写不进 ⇒ 不写件")
		fmt.Fprintf(stderr, "%s: 审计写不进（%s）：%v ⇒ **不写件**（没有审计的写 = 之后判不了「谁改的」）\n",
			progName, auditPath, err)
		fmt.Fprintf(stderr, "下一步：zerg doctor（看状态目录/审计落点）\n")
		return exitBlocked
	}
	if os.Getenv("ZERG_FS_KERNEL") == "1" {
		// ★ T6 薄壳（2026-11-07）：落件走 internal/write 内核；审计已在上面按既有形状落盘。
		//   成功 ⇒ 继续往下走既有回执；失败 ⇒ 内核已写 stderr，按它的退码返回。
		if rc := fsWriteKernel(inv, stderr, abs, after, by); rc != exitOK {
			return rc
		}
	} else {
		mode := os.FileMode(0o644)
		if st, serr := os.Lstat(abs); serr == nil {
			mode = st.Mode().Perm()
		}
		tmp := abs + fmt.Sprintf(".zergfs-tmp-%d", os.Getpid())
		if err := os.WriteFile(tmp, after, mode); err != nil {
			inv.setErr("failed", "write_failed", "临时件写不进")
			fmt.Fprintf(stderr, "%s: 临时件写不进（%s）：%v ⇒ 一个字节都没落\n", progName, tmp, err)
			return exitFail
		}
		if lerr := lintGoSyntaxCLI(abs, after); lerr != nil {
			_ = os.Remove(tmp)
			fmt.Fprintf(stderr, "%s: 写后自检失败：%v ⇒ 目标件未动（退码 2）\n", progName, lerr)
			return exitUsage
		}
		if err := os.Rename(tmp, abs); err != nil {
			_ = os.Remove(tmp)
			inv.setErr("failed", "write_failed", "rename 落件失败")
			fmt.Fprintf(stderr, "%s: rename 落件失败（%s）：%v ⇒ 临时件已删、目标件未动\n", progName, abs, err)
			return exitFail
		}
		back, rerr := os.ReadFile(abs)
		if rerr != nil || fsToolSHA256(back) != afterSHA {
			// 写后读回对拍不等 ⇒ 逐字节写回前态（可证回滚）。
			if existed {
				_ = os.WriteFile(abs, before, mode)
			} else {
				_ = os.Remove(abs)
			}
			inv.setErr("failed", "readback_mismatch", "写后读回对拍不等 ⇒ 已回滚")
			fmt.Fprintf(stderr, "%s: 写后读回对拍不等（现读 %s ≠ 期望 %s）⇒ 已按前态写回\n",
				progName, fsToolSHA16(fsToolSHA256(back)), fsToolSHA16(afterSHA))
			return exitFail
		}
	} // ← else：内联落件（默认路径，缺省即走这里）
	inv.changed = boolPtr(true)
	modeSuffix := ""
	switch {
	case replaceGiven:
		modeSuffix = "（定点替换）"
	case appendMode:
		modeSuffix = "（追加）"
	}
	fmt.Fprintf(stdout, "已写 %s · %d 字节 · sha %s → %s%s\n", label, len(after),
		fsToolSHA16(beforeSHA), fsToolSHA16(afterSHA), modeSuffix)
	// ★ GAP-20261105-02：子代理档在 stderr 留一行「走的是哪条正门、归属谁」——
	// 人面与审计行同源（actor/session 不是只在 JSON 里，管道输出里也看得见）。
	if isSubagent {
		fmt.Fprintf(stderr, "%s: ★ 子代理正门（actor=%s · session=%s）—— 已落审计 fs_file_written；允许根/系统目录/穿越判据与默认档同一套（GAP-20261105-02）\n",
			progName, subActor, auditSessionID)
	}
	// ★ GAP-20261018-07：写**兄弟仓**必须在 stderr 留一行痕（谁都能在管道输出里看见「这一笔出仓了」），
	// 并与审计行的 `sibling_repo`/`sibling_root` 两格同源（人面与机器面不会各说一套）。
	if sibName != "" {
		fmt.Fprintf(stderr, "%s: ★ 写了兄弟仓 %s 的件 %s（根 %s · 审计行带 sibling_repo/sibling_root · GAP-20261018-07）\n",
			progName, sibName, label, sibRoot)
	}
	fmt.Fprintf(stdout, "审计落点 %s（事件 fs_file_written · 追加只写）\n", auditPath)
	// ★ 2026-11-05：写面**统一 session 回执**（尾部一行 · 与 `dev edit` 同一形状）。
	// 取值与上面刚落的那一行审计**同源**（actor 优先取子代理正门的机器可读 id，缺则回落到自由文本 `by`）。
	receiptActor := subActor
	if receiptActor == "" {
		receiptActor = by
	}
	writeReceiptEmit(stderr, auditSessionID, receiptActor, label, !existed, beforeSHA, afterSHA, len(after))
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{fsWriteRow(rel, "written", len(after), beforeSHA, afterSHA, appendMode, auditPath)})
	}
	return exitOK
}

// fsWriteRow —— `fs write` 的机器面一行（人面与机器面**同源**：同一份读数两处渲染）。
func fsWriteRow(rel, result string, n int, beforeSHA, afterSHA string, appendMode bool, auditPath string) map[string]string {
	return map[string]string{
		"path":          rel,
		"result":        result,
		"bytes":         strconv.Itoa(n),
		"before_sha256": beforeSHA,
		"after_sha256":  afterSHA,
		"append":        map[bool]string{true: "true", false: "false"}[appendMode],
		"audit_path":    auditPath,
	}
}

// fsWritePrintPlan —— 计划件（干跑与「缺 --yes」两档**打印同一份** · 零副作用）。
//
// ★ GAP-20261018-09：`replaceNote` 非空 ⇒ 本次是**定点替换**（`--replace <补丁源>`）：
// 计划件里明写补丁源（件路径 / 内联 JSON）与「每格 old 恰好命中 1 次」这把尺，并把「本次内容」那一行换掉
// （替换模式没有「要写进去的新内容」，只有「在哪一版原文上改哪几处」）。
func fsWritePrintPlan(out, stderr io.Writer, label, sibName, sibRoot string, existed, appendMode bool, parentNew bool, parentPath string, payloadN, afterN int, beforeSHA, afterSHA, auditPath string, dryRun bool, replaceNote string, planID string) {
	head := "--yes 前的一次预览"
	if dryRun {
		head = "--dry-run"
	}
	fmt.Fprintln(out, "计划件（"+head+" · 零副作用 —— 未写件、未写审计）")
	fmt.Fprintf(out, "  落点     : %s\n", label)
	// ★ L1-T8：计划件表头补**计划号**那一格（干跑档过去对它零可观证据）。
	fmt.Fprintf(out, "  计划件   : %s\n", planTraceLabel(planID))
	// ★ GAP-20261024-03 ①：父目录不存在 ⇒ 真写档会**自动建**（0o755 · 只建这一条父链）。
	fmt.Fprintf(out, "  父目录   : %s\n", map[bool]string{
		true:  "将新建 " + parentPath + "（0o755 · 只在 --yes 真写时建；建目录不放宽允许根）",
		false: "在 " + parentPath,
	}[parentNew])
	if sibName != "" {
		fmt.Fprintf(out, "  兄弟仓   : %s（根 %s · 显式开闸 `--allow-sibling-repo` · 写面留痕进审计 `sibling_repo`/`sibling_root`）\n", sibName, sibRoot)
	}
	fmt.Fprintf(out, "  既有件   : %s\n", map[bool]string{true: "在（append 时以它为基础）", false: "不在（新建）"}[existed])
	if replaceNote != "" {
		fmt.Fprintf(out, "  模式     : 定点替换（`--replace`）—— 在**盘上原文**上逐格替换，✗ 不需要先把全文读进上下文\n")
		fmt.Fprintf(out, "  补丁源   : %s（每格 `old` 必须在目标件里**恰好命中 1 次**；0 次 / 多次 ⇒ 退码 2）\n", replaceNote)
	} else {
		fmt.Fprintf(out, "  模式     : %s\n", map[bool]string{true: "追加（--append）", false: "整件覆盖"}[appendMode])
		fmt.Fprintf(out, "  本次内容 : %d 字节\n", payloadN)
	}
	fmt.Fprintf(out, "  写后大小 : %d 字节\n", afterN)
	if beforeSHA == "" {
		fmt.Fprintf(out, "  写前 sha : （件不在）\n")
	} else {
		fmt.Fprintf(out, "  写前 sha : %s\n", fsToolSHA16(beforeSHA))
	}
	fmt.Fprintf(out, "  写后 sha : %s（按**将要写的内容**现算）\n", fsToolSHA16(afterSHA))
	fmt.Fprintf(out, "  审计落点 : %s\n", auditPath)
	fmt.Fprintln(stderr, "（"+head+"：只出计划件 · 零副作用）")
}

// ── `fs run` ─────────────────────────────────────────────────────────────────

// fsRunSubAllowed —— 首词在闭集里、且子命令在**该首词**的闭集里才算放行。
// 返回 (是否放行, 拒执理由)。
func fsRunSubAllowed(head string, rest []string) (bool, string) {
	okHead := false
	for _, h := range fsRunHeadAllow {
		if h == head {
			okHead = true
			break
		}
	}
	if !okHead {
		return false, fmt.Sprintf("首词 %q 不在硬白名单 %s 里", head, strings.Join(fsRunHeadAllow, "/"))
	}
	allow, has := fsRunSubAllow[head]
	if !has || len(allow) == 0 {
		return false, fmt.Sprintf("首词 %q 没有子命令闭集（fail-closed ⇒ 拒执）", head)
	}
	sub := ""
	if len(rest) > 0 {
		sub = rest[0]
	}
	if sub == "" {
		// 裸首词（如 `zerg`）：只许它在闭集里出现过的「无子命令」形态 —— 一律拒（fail-closed），
		// 免得 `zerg` 裸跑落进全局帮助之外的分支。
		return false, fmt.Sprintf("%q 后面必须跟闭集里的子命令（%s）", head, strings.Join(allow, "|"))
	}
	// ★ 2026-11-21（Mr2109 拍）：`du` 放行后**不看第 3 位**（它收的是路径，不是子命令）。
	// 安全性由「首词 + 只读旗标」保证：du 本身不写盘。
	if head == "du" {
		return true, ""
	}
	// ★ 2026-11-21（Mr2109 拍）：`git worktree` / `git branch` 的**三层闸** ——
	//   只放只读形态；add/remove/prune/move 会建删树，-d/-D/-m/-M 会改分支。
	if head == "git" && sub == "worktree" {
		if len(rest) >= 2 && rest[1] == "list" {
			return true, ""
		}
		return false, "`git worktree` 只放 `list`（add/remove/prune/move 会建删树 ⇒ 拒）"
	}
	if head == "git" && sub == "branch" {
		for _, t := range rest[1:] {
			switch t {
			case "--list", "-l", "-a", "-r", "-v", "-vv", "--all", "--remotes":
			default:
				return false, fmt.Sprintf("`git branch` 只放只读形态（--list/-l/-a/-r/-v），%q 不在内（-d/-D/-m/-M 会改分支 ⇒ 拒）", t)
			}
		}
		return true, ""
	}
	for _, s := range allow {
		if s == sub {
			return true, ""
		}
	}
	// ★ 2026-11-09（GAP-20261109-08）：`zerg` 的闭集只放 version/help，而 lane 做「测量类」任务
	//   需要 `zerg fs inspect`（只读：卷类型/体积/权限/sha256）。这里开**唯一的二层口子**：
	//   只认 `zerg fs inspect`，`zerg fs write` / `zerg fs run` 仍然到不了（✗ 不是「首词对了就全放」）。
	if head == "zerg" && sub == "fs" {
		if len(rest) >= 2 && rest[1] == "inspect" {
			return true, ""
		}
		return false, "`zerg fs` 只放 `inspect`（只读测量面）；其它 fs 动作 ✗ 经 `fs run` 调"
	}
	return false, fmt.Sprintf("%q 的子命令 %q 不在闭集（%s）里", head, sub, strings.Join(allow, "|"))
}

// fsRunPlanLine —— `fs run` 的 argv 回显（人面与计划件**同源**）。
func fsRunPlanLine(argv []string) string { return strings.Join(argv, " ") }

// fsRunBinary —— 首词 ⇒ 真执行体的**绝对路径**。
//
// ★ `zerg` 走**自己**（`os.Executable()`）：`fs run zerg version` 要跑的就是本制品，
// ✗ 不靠 PATH 猜（PATH 上那份可能不是仓内这一份 ⇒ 读数不是本仓的读数）。
func fsRunBinary(head string) (string, error) {
	if head != "zerg" {
		return head, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return exe, nil
}

// cmdFSRun —— `zerg fs run <命令…> [--cwd <目录>] [--timeout <秒>] [--json <字段>] [--dry-run | --yes]`：**D3**。
//
// fail-closed 三道（全在**真跑之前**判掉 · ✗ 不得静默降级 · ✗ 不得 shell 解释）：
//
//	① 首词闭集六枚（`fsRunHeadAllow`）—— 其余一律 rc=2；
//	② 子命令闭集（`fsRunSubAllow`）—— `go run` / `git push` / `git reset --hard` 这一族一律 2；
//	③ `--cwd` 必须在仓内、且是真目录（经符号链接出仓同样 2）。
//
// argv **直投** `exec.CommandContext`：一个 shell 都不起 ⇒ `|` `>` `;` `$()` 全是**字面实参**，
// 既不会被解释，也就不存在「注入」这条面。
//
// 退码：子进程退码**原样转出**（0 干净 / 非 0 即它的读数）；超时 ⇒ 11（等不起 ≠ 等到坏结果）；
// 起不来 ⇒ 8（不给结论）。
func cmdFSRun(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "bad_arity", "`fs run` 缺命令")
		fmt.Fprintf(stderr, "%s: `fs run` 要给一条命令（首词只许 %s）⇒ 退码 2\n", progName, strings.Join(fsRunHeadAllow, "/"))
		fmt.Fprintf(stderr, "用法：%s fs run <命令…> [--cwd <目录>] [--timeout <秒>] [--dry-run | --yes]\n", progName)
		return exitUsage
	}
	argv := append([]string{}, inv.args...)
	head := argv[0]
	if ok, why := fsRunSubAllowed(head, argv[1:]); !ok {
		inv.setErr("usage", "command_not_allowed", "命令不在硬白名单闭集")
		fmt.Fprintf(stderr, "%s: `fs run` **拒执**：%s ⇒ 退码 2（硬白名单 fail-closed · ✗ 不静默降级 · ✗ 不经 shell）\n", progName, why)
		if head == "git" {
			fmt.Fprintf(stderr, "（`git push` / `git reset --hard` / `git checkout` 一类写远端/毁工作树的子命令**单独禁** —— 首版只开只读面）\n")
		}
		fmt.Fprintf(stderr, "闭集逐条：%s\n", fsRunClosureLine())
		return exitUsage
	}
	root, rc := fsToolRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	workDir := root
	if inv.hasFlag("--cwd") {
		raw := strings.TrimSpace(inv.flagVal("--cwd"))
		if raw == "" {
			inv.setErr("usage", "bad_cwd", "--cwd 给了空值")
			fmt.Fprintf(stderr, "%s: `--cwd` 给了空值 ⇒ 退码 2\n", progName)
			return exitUsage
		}
		cand := filepath.Clean(filepath.FromSlash(raw))
		if !filepath.IsAbs(cand) {
			cand = filepath.Clean(filepath.Join(root, cand))
		}
		if !pathWithinDir(root, cand) {
			inv.setErr("usage", "cwd_outside_repo", "--cwd 出仓")
			fmt.Fprintf(stderr, "%s: `--cwd` 出仓了（%s 不在 %s 下）⇒ 退码 2\n", progName, raw, root)
			return exitUsage
		}
		st, serr := os.Stat(cand)
		if serr != nil || !st.IsDir() {
			inv.setErr("usage", "cwd_absent", "--cwd 不是目录")
			fmt.Fprintf(stderr, "%s: `--cwd` 指的不是目录：%s ⇒ 退码 2\n", progName, raw)
			return exitUsage
		}
		if real, eerr := filepath.EvalSymlinks(cand); eerr == nil && !pathWithinDir(root, real) {
			inv.setErr("usage", "cwd_outside_repo", "--cwd 经符号链接出仓")
			fmt.Fprintf(stderr, "%s: `--cwd` 经符号链接指向仓外（%s）⇒ 退码 2\n", progName, real)
			return exitUsage
		}
		workDir = cand
	}
	timeoutS := fsRunDefaultTimeoutS
	if inv.hasFlag("--timeout") {
		d, werr := parseWallclock(inv.flagVal("--timeout"))
		if werr != nil {
			inv.setErr("usage", "bad_wallclock", "--timeout 时长读不出来")
			fmt.Fprintf(stderr, "%s: %v ⇒ 退码 2\n", progName, werr)
			return exitUsage
		}
		timeoutS = int(d / time.Second)
		if timeoutS < 1 {
			timeoutS = 1
		}
	}
	relCWD, _ := filepath.Rel(root, workDir)

	planOut := stdout
	if inv.jsonGiven {
		planOut = stderr
	}
	if inv.dryRun {
		inv.changed = boolPtr(false) // 干跑零副作用
		fsRunPrintPlan(planOut, stderr, argv, relCWD, timeoutS, true)
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			row := map[string]string{
				"cmd": fsRunPlanLine(argv), "cwd": filepath.ToSlash(relCWD),
				"timeout_s": strconv.Itoa(timeoutS), "rc": "", "bytes": "0",
				"truncated": "false", "output": "",
			}
			return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row})
		}
		return exitOK
	}
	if !inv.yes {
		inv.changed = boolPtr(false) // 未执行 ⇒ 零变化
		fsRunPrintPlan(planOut, stderr, argv, relCWD, timeoutS, false)
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			row := map[string]string{
				"cmd": fsRunPlanLine(argv), "cwd": filepath.ToSlash(relCWD),
				"timeout_s": strconv.Itoa(timeoutS), "rc": "", "bytes": "0",
				"truncated": "false", "output": "",
			}
			if rc := selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row}); rc != exitOK {
				return rc
			}
		}
		inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
		guardMarkDecision(inv, guardDecisionApproval)
		fmt.Fprintf(stderr, "%s: `fs run` 是 D3 档（最高）—— **缺 --yes ⇒ 不执行**（fail-closed · 从不提问）\n", progName)
		fmt.Fprintf(stderr, "先看计划件：%s fs run %s --dry-run\n", progName, fsRunPlanLine(argv))
		return exitUsage
	}

	bin, berr := fsRunBinary(head)
	if berr != nil {
		inv.setErr("blocked", "binary_unresolved", "执行体解析不到")
		fmt.Fprintf(stderr, "%s: 执行体解析不到（%s）：%v ⇒ 不给结论（退码 8）\n", progName, head, berr)
		fmt.Fprintf(stderr, "下一步：zerg fs run <命令…> --dry-run（先出计划件）\n")
		return exitBlocked
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutS)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, argv[1:]...)
	cmd.Dir = workDir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf // 两条流合一份：命令行跑出来的「读数」不分家
	runErr := cmd.Run()
	outBytes := buf.Bytes()
	full := len(outBytes)
	cut := false
	if full > fsRunOutputCap {
		outBytes = outBytes[:fsRunOutputCap]
		for len(outBytes) > 0 && !utf8.Valid(outBytes) {
			outBytes = outBytes[:len(outBytes)-1] // 截断落在多字节字符中间 ⇒ 退到合法边界
		}
		cut = true
	}
	childRC := 0
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		childRC = exitTimeout
		inv.setErr("timeout", "run_timeout", "命令超时")
		fmt.Fprintf(stderr, "%s: 命令超时（>%ds）⇒ **已中止**（退码 %d = 等不起，不是「等到了坏结果」）\n",
			progName, timeoutS, exitTimeout)
	case runErr != nil:
		if ee, ok := runErr.(*exec.ExitError); ok {
			childRC = ee.ExitCode()
			if childRC < 0 {
				childRC = exitFail
			}
		} else {
			inv.setErr("blocked", "exec_failed", "子进程起不来")
			fmt.Fprintf(stderr, "%s: 子进程起不来（%s）：%v ⇒ 不给结论（退码 8）\n", progName, bin, runErr)
			fmt.Fprintf(stderr, "下一步：zerg fs run <命令…> --dry-run（先出计划件）\n")
			return exitBlocked
		}
	}
	if cut {
		inv.markTruncated()
		inv.warnf("输出已截断：只显示前 %d 字节（共 %d 字节）", fsRunOutputCap, full)
		fmt.Fprintf(stderr, "【截断】输出共 %d 字节，本页只显示前 %d 字节（`--json output` 同此截断 · 数字不省略）\n",
			full, fsRunOutputCap)
	}
	// 原样输出：人面走 stdout；`--json` 档**改投 stderr**（stdout 只留六键包封 —— 混进子进程原文
	// 会让消费侧解析不到包封，与 `script inventory sync` 的「机器面分家」同一条口径）。
	rawOut := stdout
	if inv.jsonGiven {
		rawOut = stderr
	}
	if len(outBytes) > 0 {
		_, _ = rawOut.Write(outBytes)
		if outBytes[len(outBytes)-1] != '\n' {
			fmt.Fprintln(rawOut)
		}
	}
	if inv.jsonGiven {
		row := map[string]string{
			"cmd": fsRunPlanLine(argv), "cwd": filepath.ToSlash(relCWD),
			"timeout_s": strconv.Itoa(timeoutS), "rc": strconv.Itoa(childRC),
			"bytes": strconv.Itoa(full), "truncated": map[bool]string{true: "true", false: "false"}[cut],
			"output": string(outBytes),
		}
		if rc := selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row}); rc != exitOK {
			return rc
		}
	}
	return childRC
}

// fsRunPrintPlan —— `fs run` 的计划件（干跑与「缺 --yes」两档打印同一份 · 零副作用）。
func fsRunPrintPlan(out, stderr io.Writer, argv []string, relCWD string, timeoutS int, dryRun bool) {
	head := "--yes 前的一次预览"
	if dryRun {
		head = "--dry-run"
	}
	fmt.Fprintln(out, "计划件（"+head+" · 零副作用 —— 未起任何子进程）")
	fmt.Fprintf(out, "  命令     : %s\n", fsRunPlanLine(argv))
	fmt.Fprintf(out, "  工作目录 : %s\n", filepath.ToSlash(relCWD))
	fmt.Fprintf(out, "  超时     : %ds\n", timeoutS)
	fmt.Fprintf(out, "  执行形态 : argv 直投（**不经 shell** —— `|` `>` `;` `$()` 一律是字面实参）\n")
	fmt.Fprintf(out, "  白名单   : 首词 ∈ %s · 子命令闭集见 `zerg help fs`\n", strings.Join(fsRunHeadAllow, "/"))
	fmt.Fprintln(stderr, "（"+head+"：只出计划件 · 零副作用）")
}

// fsRunClosureLine —— 拒执时**逐条**回显闭集（可照抄的下一步，而不是只说「不行」）。
func fsRunClosureLine() string {
	// 稳定序：按白名单次序出（✗ 不用 map 序 —— 两次跑输出会长歪）。
	out := make([]string, 0, len(fsRunHeadAllow))
	for _, h := range fsRunHeadAllow {
		if allow, ok := fsRunSubAllow[h]; ok {
			out = append(out, h+" ⇒ "+strings.Join(allow, "|"))
		}
	}
	return strings.Join(out, " · ")
}

// lintGoSyntaxCLI —— 写面语法自检（GAP-20261108-06）：走内联落件这条道时也要拦。
// .go 件在 rename 之前先解析；坏了就不 rename，rc=2 并把解析器原文回给调用方。
func lintGoSyntaxCLI(path string, data []byte) error {
	// ★ 2026-11-23（GAP-20261110-04）：不是只有 .go 才该自检。
	//   `.json` 坏件以前能直接进树，只能等下游 build/运行才发现（写面是最便宜的拦截点）。
	if strings.HasSuffix(path, ".json") {
		if !json.Valid(data) {
			return fmt.Errorf("JSON 语法不合法（%d 字节）—— 拒落件，目标件未动", len(data))
		}
		return nil
	}
	// ★ 2026-12-06（任务 1795235109250541000 · GAP-20261110-04 补齐）：`.yaml/.yml` 同口径自检。
	if strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml") {
		if err := yamlParse(data); err != nil {
			return fmt.Errorf("YAML 语法不合法（%d 字节）：%v —— 拒落件，目标件未动", len(data), err)
		}
		return nil
	}
	if !strings.HasSuffix(path, ".go") {
		return nil
	}
	if _, err := parser.ParseFile(token.NewFileSet(), path, data, parser.AllErrors); err != nil {
		return err
	}
	return nil
}

// ── `fs inspect` 函数层（只加函数 · 不注册命令树）────────────────────────────────
//
// 本件给对话 lane 造一枚**内部函数** `cmdFSInspect`，给后续命令树用（GAP 的函数前置）。
// 本轮不注册命令树、不改其它件、不跑整包测试。
//
// `cmdFSInspect` —— `zerg fs inspect <size|file> <路径>` 的行为定义：
//
// \t· `args[0]` = 子命令 · 闭集 {`size`, `file`, `volume`}（别的值 ⇒ 打一行错误到 stderr · 退码 2）
// \t· `args[1]` = 路径 · 相对或绝对都收（相对按**当前工作目录**解析）
// \t· `size`   —— 点是文件 ⇒ 输出该文件字节数；点是目录 ⇒ 递归累加所有普通文件字节数，并输出文件个数
// \t· `file`   —— 输出 存在与否 / 字节数 / 权限位（八进制）/ mtime（RFC3339）/ sha256（仅文件）
// \t· 输出一律 `key=value` 一行一项到 stdout（✗ 不 JSON 封装 · ✗ 不彩色）
// \t· 路径不存在 ⇒ 都输出 `exists=false` · 退码 1（✗ 不报 0 冒充成功）
// \t· 出错原因写 stderr · 退码 2
//
// ★ 退码 1 独立命名（与 `exitFail`=1 同值 · 表「路径不存在」意图）；退码 2 复用 `exitUsage`。
const exitFSInspectAbsent = 1

// cmdFSInspect —— 入口：先收口 arity 与子命令闭集，再解析路径，最后按子命令分派。
func cmdFSInspect(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 2 {
		inv.setErr("usage", "bad_arity", "`fs inspect` 收一枚子命令 + 一枚路径")
		fmt.Fprintf(stderr, "%s: `fs inspect` 收一枚子命令（`size`/`file`）+ 一枚路径（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		return exitUsage
	}
	sub := inv.args[0]
	if sub != "size" && sub != "file" && sub != "volume" {
		inv.setErr("usage", "bad_subcmd", "子命令不在闭集 {size,file,volume}")
		fmt.Fprintf(stderr, "%s: 子命令 `%s` 不在闭集 {`size`,`file`,`volume`} ⇒ 退码 2\n", progName, sub)
		return exitUsage
	}
	abs, err := filepath.Abs(inv.args[1])
	if err != nil {
		inv.setErr("usage", "bad_path", "路径解析失败")
		fmt.Fprintf(stderr, "%s: 路径 `%s` 解析失败（%v）⇒ 退码 2\n", progName, inv.args[1], err)
		return exitUsage
	}
	st, err := os.Stat(abs)
	if err != nil {
		// 规格逐字：路径不存在 ⇒ 都输出 `exists=false` · 退码 1（✗ 不报 0 冒充成功）。
		fmt.Fprintf(stdout, "exists=false\n")
		return exitFSInspectAbsent
	}
	switch sub {
	case "size":
		return fsInspectSize(abs, st, stdout, stderr)
	case "file":
		return fsInspectFile(abs, st, stdout, stderr)
	case "volume":
		return fsInspectVolume(abs, st, stdout, stderr)
	default:
		inv.setErr("usage", "bad_subcmd", "子命令不在闭集 {size,file}")
		fmt.Fprintf(stderr, "%s: 子命令 `%s` 不在闭集 {`size`,`file`} ⇒ 退码 2\n", progName, sub)
		return exitUsage
	}
}

// fsInspectSize —— `size` 落盘（只写 stdout）：文件 ⇒ `bytes=<n>`；目录 ⇒ 递归累加普通文件字节数，输出 `bytes=<n>` + `files=<m>`。
func fsInspectSize(abs string, st os.FileInfo, out, stderr io.Writer) int {
	if !st.IsDir() {
		fmt.Fprintf(out, "bytes=%d\n", st.Size())
		return exitOK
	}
	var total int64
	var count int
	walkErr := filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		total += info.Size()
		count++
		return nil
	})
	if walkErr != nil {
		fmt.Fprintf(stderr, "%s: 目录遍历失败（%v）⇒ 退码 2\n", progName, walkErr)
		return exitUsage
	}
	fmt.Fprintf(out, "bytes=%d\n", total)
	fmt.Fprintf(out, "files=%d\n", count)
	return exitOK
}

// fsInspectFile —— `file` 落盘（只写 stdout）：`exists` / `bytes` / `mode` / `mtime` +（仅文件）`sha256`。
func fsInspectFile(abs string, st os.FileInfo, out, stderr io.Writer) int {
	fmt.Fprintf(out, "exists=true\n")
	fmt.Fprintf(out, "bytes=%d\n", st.Size())
	fmt.Fprintf(out, "mode=%04o\n", st.Mode().Perm())
	fmt.Fprintf(out, "mtime=%s\n", st.ModTime().Format(time.RFC3339))
	if st.IsDir() {
		return exitOK
	}
	body, rerr := os.ReadFile(abs)
	if rerr != nil {
		fmt.Fprintf(stderr, "%s: 读不动文件（%v）⇒ 退码 2\n", progName, rerr)
		return exitUsage
	}
	fmt.Fprintf(out, "sha256=%s\n", fsToolSHA256(body))
	return exitOK
}

// fsInspectVolume —— `volume` 落盘（只写 stdout）：syscall.Statfs(path, &st)，
// 输出 `fs=<fstypename>` · `bsize=<st.Bsize>` · `blocks=<st.Blocks>` · `bfree=<st.Bfree>` ·
// `total_bytes=<blocks*bsize>` · `free_bytes=<bfree*bsize>`。
// 仅 darwin 有 `st.Fstypename`；其他平台 `fs=` 留空。
func fsInspectVolume(abs string, st os.FileInfo, stdout, stderr io.Writer) int {
	var s syscall.Statfs_t
	if err := syscall.Statfs(abs, &s); err != nil {
		fmt.Fprintf(stderr, "%s: 查不到该路径所在文件系统（%v）⇒ 退码 2\n", progName, err)
		return exitUsage
	}
	fmt.Fprintf(stdout, "fs=%s\n", statfsTypeName(s))
	fmt.Fprintf(stdout, "bsize=%d\n", s.Bsize)
	fmt.Fprintf(stdout, "blocks=%d\n", s.Blocks)
	fmt.Fprintf(stdout, "bfree=%d\n", s.Bfree)
	fmt.Fprintf(stdout, "total_bytes=%d\n", int64(s.Blocks)*int64(s.Bsize))
	fmt.Fprintf(stdout, "free_bytes=%d\n", int64(s.Bfree)*int64(s.Bsize))
	return exitOK
}

// fsTargetIsStateTaskDir —— 目标是不是「系统任务进度目录」`<state>/zerg-tasks/<id>/…`。
//
// 为什么单独一道（2026-12-14 实测 idea-…-58）：任务把报告写进这里，而步判据查的是
// 工作树里的 `reports/…` ⇒ 判据永远不成立、任务空转到轮次打光。
// 系统自己的进度件由 Go 内部写，不经 `fs write`，所以这条不会误伤。
func fsTargetIsStateTaskDir(p string) bool {
	s := strings.TrimSpace(p)
	if s == "" {
		return false
	}
	if s == "~" || strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			s = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(s, "~"), "/"))
		}
	}
	c := filepath.Clean(filepath.FromSlash(s))
	return strings.Contains(c, string(filepath.Separator)+"state"+string(filepath.Separator)+"zerg-tasks"+string(filepath.Separator))
}
