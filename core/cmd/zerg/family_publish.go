// family_publish.go —— 产出树「在 / 不在」**只读**一格（组4 §二.4 `W-50` · `研-禁:129` `R-16` ·
// 任务单序132 · 与组3 `Q-026` 同条）。
//
// 为什么它排这一波（源件原话，不重述）：`/tmp/zerg-pub-*` 这类产出树**不在 glob 内**
// ⇒ 同一句「在树否」**两代树答案相反**（`缺口-命令面-20260922.md:62` 的 `G-12`：
// 「缓存数字**读屏抄**；「现产出树」靠手敲 `/tmp` 下的目录名对拍」）—— 每个会话各自手搓一次，
// 而且**读出来的那个数没有口径、没有身份** ⇒ 两代树混着看必然得出相反结论。
//
// 口径（照源件 `R-16` 逐字，不自造）：
//
//	形态 `zerg publish tree has <件> --tree <树>… [--json <字段>]`（**只读** · 不写盘 · 不改状态 ·
//	     不新开端点 —— 只读本机既有的产出树目录 + 那棵树自己的 git 头）
//	判据 凡「在 / 不在」的答案都要带**口径 + 树 `head_sha`**；
//	     两代产出树答案不同 ⇒ 判「**口径不同**」· **不许并成一个数**（一树一行 ⇒ 两行）
//	退码 `0` 每棵树都给出了答案（「不在」也是一条答案）· `8` **不给结论**（树不在盘 / 树身份读不到）
//	     · `2` 用法错（缺件名 / 缺 `--tree` / `--json` 缺身份两格 / 未知旗标 —— 照既有 `K2` 一套）
//
// ★ 退码 8 的**两档分得很清**（与 `net probe` 同一条纪律：把两者并成同一个形状会让消费侧丢掉答案）：
//
//	① **树不在盘**（点名的目录不是目录 / 不存在）⇒ rc=8 且**一行都不出**
//	② **树身份读不到**（该树自己不带 `.git` ⇒ 拿不到它自己的压平提交）⇒ rc=8 且**一行都不出**
//	   为什么 ② 也归 8 而不是「head_sha 写个 `-` 照出」：源件那句是「**凡**「在 / 不在」的答案
//	   **都要**带口径 + 树 `head_sha`」—— 身份写不出来的那条**不是一条合规读数**；
//	   出半张表会被消费侧当成若干条完整读数（与 `net probe` 档① 同一条理由）。
//
// ★ 为什么树身份取**该树自己的** `git rev-parse HEAD`：
//
//	`scripts/build/publish-public.sh` 第 5 步「生成单个压平提交（SQUASH）」⇒ 一棵产出树**自带**
//	一个提交，那个提交 sha 就是这棵树的身份（换一棵树 ⇒ 换一个 sha）。
//	**不许**拿上层仓的头顶替（`git -C <子目录> rev-parse HEAD` 会往上走 ⇒ 父仓的头上来了，
//	两棵不同的树会读出**同一个** head_sha —— 那正好是源件要治的病）⇒ 本命令先判「树自己有没有
//	`.git`」，判不过就 **8**、一行不出。
//
// ★ 两处「不许」（源件 `R-16` 引 GitHub 的那句「The filepath **has to be consistent across the
// runs** to enable a computation of a stable fingerprint」的落点）：
//
//	① **件名口径写死**：相对树根的相对路径 · `/` 分隔 · 无前导 `./` · 大小写敏感 · 不许 `..` 出树
//	② **树名口径写死**：一律印**绝对路径**（相对写法随 cwd 变 ⇒ 同一棵树会读出两个名字）
//
// ★ 本命令**绝不去重、绝不合并**：同一棵树点名两次 ⇒ **两行**（「并成一行 ⇒ 判红」的那半边）。
//
// ★ 一处照实记的偏离：源件（`缺口-命令面-20260922.md:62`）的建议形态是
// `zerg publish tree ls [--json <字段>]`（给产出树一个**清单**面）；本枚只落**判据栏钉的那一格**
// ——「在 / 不在」的读数带口径 + `head_sha`、两代树两行。清单面（`tree ls`）**未落** ✗
// （照实登记在回执 §七，不扩面、不半落）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// publishTreeCaliber —— 「在 / 不在」那条读数的**口径**（写死一处 · 人面与机器面都读它）。
//
// 为什么抽成一个常量：源件 `R-16` 的整个要点就是「读数**必须**带口径」。口径散在文案里
// ⇒ 下一位只会看见「在：否」两个字，仍然讲不出「按什么算的否」。
const publishTreeCaliber = "rel-path-exact+lstat（相对树根 · `/` 分隔 · 大小写敏感 · 不跟随符号链接）"

// publishTreeHeadCaliber —— 树身份那一格的口径（同样写死一处）。
const publishTreeHeadCaliber = "该树自己的压平提交（`git rev-parse HEAD` · 树自己不带 `.git` ⇒ 读不到 ⇒ 8）"

// publishTreeHasFields —— `--json` 可取的四格（**顺序即人面四列的顺序**）。
//
// ★ 与 `main.go` 里那条登记**同一个值**（登记那一处必须写成 `[]string{…}` 字面量 ——
// 原因写在 `main.go` `net probe` 那条的注释里：契约脚本的 `FIELDS_RE` 只认字面量）。
// 两处同值由 `cli_publish_tree_test.go` 的 `TestPublishTreeHas_UsageFace` 用现跑对拍钉住
// （裸给 `--json` 时 stderr 印的那行「可选字段」就是登记那一份）。
var publishTreeHasFields = []string{"tree", "caliber", "head_sha", "present"}

// publishTreeHasRequired —— 每条「在 / 不在」读数**必须**带的两格（源件 `R-16` 的落点）。
//
// 为什么它俩不接受被投影掉：`--json <字段>` 是**字段投影**（§4.1 `K1`/`K2`），而这两格是这条
// 读数的**身份**（「按什么口径算的」「算的是哪一棵树」）—— 投影掉任一件，剩下的那两个字符
// 就又变成了源件要治的那个病（「在 / 不在」不带口径与身份）。⇒ 缺任一件**拒**（退码 2）。
var publishTreeHasRequired = []string{"caliber", "head_sha"}

// publishPathBad 判 `件名` 的形状 ⇒ 不合格时给一句人话（空串 = 合格）。
//
// 口径写死在这里（一处），不散在文案里：相对路径 · `/` 分隔 · 无前导 `./` · 不许空段 ·
// 不许 `..` 出树 · 不许绝对路径。
func publishPathBad(rel string) string {
	switch {
	case rel == "":
		return "件名是空的"
	case strings.HasPrefix(rel, "/"):
		return "件名是绝对路径（口径 = **相对树根**的相对路径）"
	case strings.HasPrefix(rel, "./"):
		return "件名带前导 `./`（口径：不带前导 `./`）"
	}
	for _, seg := range strings.Split(rel, "/") {
		switch seg {
		case "":
			return "件名里有空路径段（`//` 或结尾 `/`）"
		case "..":
			return "件名里有 `..`（会走出树 —— 那已经不是「在不在**这棵**树里」）"
		}
	}
	return ""
}

// publishTreeAbs —— 树名口径（写死一处）：一律印**绝对路径**。
//
// 源件 `R-16` 引的那句「The filepath has to be consistent across the runs」正是为此：
// 相对写法随 cwd 变 ⇒ 同一棵树会读出两个名字 ⇒ 两代树对拍时又多一处假差异。
func publishTreeAbs(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// hasFieldName —— 用户给的字段序里点名了哪几格（供 `--json` 身份两格的必查）。
func hasFieldName(fields []string, want string) bool {
	for _, f := range fields {
		if f == want {
			return true
		}
	}
	return false
}

// cmdPublishTreeHas —— `zerg publish tree has <件> --tree <树>…`：一树一行、行行带口径 + `head_sha`。
func cmdPublishTreeHas(inv *invocation, stdout, stderr io.Writer) int {
	// ③ 件级负控入口：`--self-test` ⇒ 走**合成夹具成对负控**（不碰真目标）—— 与 `approve --self-test`
	// 同形（`family_approve.go:451`）。`--self-test` 是全局布尔（`main.go` 已解析进 `inv.selfTest`）。
	if inv.selfTest {
		return publishTreeHasSelfTest(stdout, stderr)
	}
	// ── ① `K2` 甲档：给了 `--json` 而不给字段 ⇒ 退码取自退码表（`usage` = 2）+ stdout 0 字节 ──
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		// ② 身份两格必查（源件 `R-16`）：`--json` 里缺 `caliber` / `head_sha` ⇒ 拒。
		missing := []string{}
		for _, need := range publishTreeHasRequired {
			if !hasFieldName(inv.fields, need) {
				missing = append(missing, need)
			}
		}
		if len(missing) > 0 {
			inv.setErr("usage", "identity_cells_required", "在 / 不在 的读数必须带口径 + 树 head_sha")
			fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：`--json` 里缺 %s\n",
				progName, strings.Join(missing, " · "))
			fmt.Fprintf(stderr, "%s: 理由：凡「在 / 不在」的答案**都要**带「口径 + 树 `head_sha`」（源件 `R-16`）"+
				"—— 这两格是**读数的身份**，不是可选投影格 ⇒ 缺任一件就不出这一条读数\n", progName)
			return exitUsage
		}
	}

	// ── ③ 位置参数：**恰好一件**（件名） ──
	if len(inv.args) != 1 {
		inv.setErr("usage", "need_one_file", "要恰好一个件名（相对树根的相对路径）")
		fmt.Fprintf(stderr, "%s: 用法：%s publish tree has <件> --tree <树>… [--json <字段>]（现读给了 %d 个位置参数）\n",
			progName, progName, len(inv.args))
		return exitUsage
	}
	rel := strings.TrimSpace(inv.args[0])
	if bad := publishPathBad(rel); bad != "" {
		inv.setErr("usage", "bad_rel_path", bad)
		fmt.Fprintf(stderr, "%s: 件名不合格：%s（口径 = %s）\n", progName, bad, publishTreeCaliber)
		return exitUsage
	}

	// ── ④ `--tree` 必须**点名**（≥1 次）：不许拿本机 glob 猜 ──
	//
	// 为什么不做「不给 `--tree` 就扫 `/tmp/zerg-pub-*`」：那正是源件 `Q-026` 的病根形态
	// （「手敲 `/tmp` 下目录名对拍」—— 名字是**猜**出来的）。点名之后，每一条读数的树身份
	// 都是**我点的那一棵**，两代树对拍不会把「扫漏了一棵」读成「那棵树里没有」。
	trees := []string{}
	for _, t := range inv.flagVals("--tree") {
		if s := strings.TrimSpace(t); s != "" {
			trees = append(trees, s)
		}
	}
	if len(trees) == 0 {
		inv.setErr("usage", "need_tree_flag", "要点名产出树（--tree 至少一次）")
		fmt.Fprintf(stderr, "%s: 用法：%s publish tree has <件> --tree <树>… [--json <字段>]\n", progName, progName)
		fmt.Fprintf(stderr, "%s: 口径：树**要点名**（一树一行）—— 不许拿本机 glob 猜（那是 `Q-026` 的病根形态："+
			"手敲目录名对拍 ⇒ 两代树混着看必然得出相反结论）\n", progName)
		return exitUsage
	}

	// ── ⑤ 逐树取「身份 + 答案」；任一棵取不到 ⇒ **不给结论**（一行都不出） ──
	type pubTreeRow struct{ tree, head, present string }
	rows := []pubTreeRow{}
	for _, t := range trees {
		abs := publishTreeAbs(t)
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			inv.setErr("blocked", "tree_absent", "点名的产出树不在盘（或不是目录）")
			fmt.Fprintf(stderr, "%s: 树 %s 不在盘（或不是目录）⇒ **不给结论**（退码 8 · 一行都不出）\n", progName, abs)
			return exitBlocked
		}
		// 树身份的真源 = **该树自己**的压平提交 ⇒ 先判它自己有没有 `.git`
		// （不判的话 `git -C <子目录>` 会往上走到父仓、两棵树读出同一个 head_sha）。
		if _, err := os.Lstat(filepath.Join(abs, ".git")); err != nil {
			inv.setErr("blocked", "tree_identity_unreadable", "树自己不带 .git ⇒ 树身份读不到")
			fmt.Fprintf(stderr, "%s: 树 %s **自己不带 `.git`** ⇒ 树身份（`head_sha`）读不到 ⇒ "+
				"**不给结论**（退码 8 · 一行都不出）\n", progName, abs)
			fmt.Fprintf(stderr, "%s: 口径：%s —— 不许拿上层仓的头顶替、也不许用目录名当身份\n",
				progName, publishTreeHeadCaliber)
			return exitBlocked
		}
		raw, err := gitRun(abs, "rev-parse", "HEAD")
		if err != nil {
			inv.setErr("blocked", "tree_identity_unreadable", "该树自己的 HEAD 读不到")
			fmt.Fprintf(stderr, "%s: 树 %s 的 `git rev-parse HEAD` 跑不动 ⇒ **不给结论**（退码 8 · 一行都不出）：%v\n",
				progName, abs, err)
			return exitBlocked
		}
		head := strings.TrimSpace(raw)
		if head == "" {
			inv.setErr("blocked", "tree_identity_unreadable", "该树自己的 HEAD 是空的")
			fmt.Fprintf(stderr, "%s: 树 %s 的 HEAD 是空的 ⇒ **不给结论**（退码 8 · 一行都不出）\n", progName, abs)
			return exitBlocked
		}
		present := "否"
		if _, err := os.Lstat(filepath.Join(abs, filepath.FromSlash(rel))); err == nil {
			present = "是"
		}
		rows = append(rows, pubTreeRow{tree: abs, head: head, present: present})
	}

	// ── ⑥ 人面：口径 + 树身份 + **逐行**照出；两代树答案不同 ⇒ 明说「口径不同」 ──
	fmt.Fprintf(stderr, "%s: 口径 = %s · 树身份 = %s\n", progName, publishTreeCaliber, publishTreeHeadCaliber)
	fmt.Fprintf(stderr, "%s: 一树一行 · **绝不去重、绝不合并**（同一棵树点名两次 ⇒ 两行）· 本跑 %d 棵树\n",
		progName, len(rows))
	yes, no := 0, 0
	for _, r := range rows {
		if r.present == "是" {
			yes++
		} else {
			no++
		}
		fmt.Fprintf(stderr, "%s: 件=%s · 树=%s · 口径=%s · head_sha=%s · 在=%s\n",
			progName, rel, r.tree, publishTreeCaliber, r.head, r.present)
	}
	if len(rows) >= 2 && yes > 0 && no > 0 {
		fmt.Fprintf(stderr, "%s: ★ 同一句「在 / 不在」问 %d 棵树 ⇒ **答案不同**（在 %d / 不在 %d）"+
			"⇒ 判「**口径不同**」· **不许并成一个数** —— 逐行的 `head_sha` 就是它俩的身份\n",
			progName, len(rows), yes, no)
	}

	items := []map[string]string{}
	for _, r := range rows {
		items = append(items, map[string]string{
			"tree":     r.tree,
			"caliber":  publishTreeCaliber,
			"head_sha": r.head,
			"present":  r.present,
		})
	}
	// 「不在」也是一条答案（与 `net probe` 档② 同一条口径：答案是「否」⇒ 照出 · 退 0）：
	// 本命令的 `8` 只留给「讲不出答案」（树不在盘 / 身份读不到）。
	return listCmd(inv, stdout, stderr, publishTreeHasFields, items)
}

// publishTreeHasSelfTest —— `zerg publish tree has --self-test`：合成夹具**成对负控**（不碰真目标 ·
// 零写盘）。覆盖本件两条纯口径函数：
//
//	① 正控 = 合规相对件名 ⇒ 判合格（空串）；② 负控 = 绝对路径 / 前导 `./` / `..` 出树 / 空段 / 空名
//	   ⇒ **逐个判不合格**（期望非空 ⇒ 证「件名形状门」真会红）。
//	② 正控 = `publishTreeAbs` 相对名 ⇒ 得绝对路径。
//
// 任一格与期望不符 ⇒ rc=1（本自检**自己就能红** —— 负控不是装饰）。
func publishTreeHasSelfTest(stdout, stderr io.Writer) int {
	bad := 0
	chk := func(cond bool, label string) {
		if cond {
			fmt.Fprintf(stdout, "   ✓ %s\n", label)
			return
		}
		fmt.Fprintf(stderr, "   ✗ %s\n", label)
		bad++
	}
	// ① 正控：合规件名 ⇒ 判合格（空串 = 合格）
	chk(publishPathBad("docs/zh/参考-命令行.md") == "", "正控：合规相对件名 ⇒ 判合格")
	// ② 负控（期望 = 不合格）：逐档证「件名形状门」真会红
	chk(publishPathBad("/etc/passwd") != "", "负控：绝对路径 ⇒ 判不合格（期望非空）")
	chk(publishPathBad("./x.md") != "", "负控：前导 `./` ⇒ 判不合格")
	chk(publishPathBad("a/../b.md") != "", "负控：`..` 出树 ⇒ 判不合格")
	chk(publishPathBad("a//b.md") != "", "负控：空路径段 ⇒ 判不合格")
	chk(publishPathBad("") != "", "负控：空件名 ⇒ 判不合格")
	// ② 正控：树名绝对化（相对写法 ⇒ 绝对）
	chk(publishTreeAbs(".") != "", "正控：树名绝对化后非空（口径 = 绝对路径）")
	if bad > 0 {
		fmt.Fprintf(stderr, "%s: `publish tree has --self-test` 判红：%d 格不过\n", progName, bad)
		return exitFail
	}
	fmt.Fprintln(stdout, "publish tree has --self-test：成对负控全过（正控 2 + 负控 5 · 合成夹具 · 未碰真目标）")
	return exitOK
}

// ══════════════════════════════════════════════════════════════════════════════
// `zerg publish pending` —— 线上代次 + 清单声明 ⟷ 盘上实际（缺口 `GAP-20261027-02`）
//
// 缺口原文：`publish` 族原有 8 条动作只有**写动作**（`run` / `mirror` / `snapshot-self-test`，前两条的
// `--dry-run` 也只是「预演写」）⇒「现在线上发到哪一代、manifest 与仓内件是否对得上」这个问题，
// 命令面答不了，只能人肉翻 `dist/<版本>/release/manifest.json` 再逐件 `shasum`。
//
// 本条的口径（写死一处，人面与机器面都读它）：
//
//	格      `field` / `declared` / `on_disk` 三格逐行 —— 一行只比**一件事**
//	件      「盘上件」= 发布件目录**顶层**的 `zerg-*` 且**非** `*.sha256`（与 `pack release` 的
//	        `prCountArtifacts` 同一条口径：清单里那 8 件制品就是这一组；`.sha256`/`checksums.txt`/
//	        `manifest.json` 是派生件，不算「多出」）
//	件内容  逐件 sha256 + 体积现读（真源 = `pack release` 校验段 `prVerifyManifest` 的同一组键）
//	代次    清单 `version` ⟷ 目录名（`<版本>/release` 的 `<版本>`）；目录名不是版本号 ⇒ 明写「不比」
//	退码    0 全对 · 1 有差异（逐项点名）· 8 清单读不到/不可解析（不猜、不出半张表）· 2 用法错
//
// ★ 纯只读：不写清单、不动 `release/`、不联网、不 sudo；连 `.sha256` 派生件也不重算、不覆盖。
const pubPendingCaliber = "manifest.json 三格对拍：`field`=比的是哪一项 · `declared`=清单声明 · `on_disk`=盘上现读（盘上件 = 顶层 `zerg-*` 且非 `*.sha256`；逐件 sha256+体积）"

// pubPendingFields —— `--json` 的三格（**顺序即人面三列的顺序**）。
//
// ★ 与 `cmdtable_publish.go` 那条登记**同一个值**，且必须写成 `[]string{…}` 字面量
// （契约脚本的 `FIELDS_RE` 只认字面量 —— 同 `publish tree has` / `net probe` 那条纪律）。
var pubPendingFields = []string{"field", "declared", "on_disk"}

// pubPendingArtifact —— 清单里的一件制品。键名逐字沿用既有两份读取器：
//
//	· `dist/<版本>/release/manifest.json` 的 `name` / `sha256` / `size`（`pack_release.go:prVerifyManifest`）
//	· 合并面清单 `publish/release/manifest.json` 的 `artifact` / `sha256` / `size`（`check_merge_signature.go:cmsArtifact`）
//
// 两支都不新造名字：`name` 缺就回落 `artifact`（同一件事的两个既有写法）。
type pubPendingArtifact struct {
	Name     string `json:"name"`
	Artifact string `json:"artifact"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}

// pubPendingManifest —— 本条只读清单的这几键（其余键照旧忽略，不据此下结论）。
type pubPendingManifest struct {
	Version     string               `json:"version"`
	Tag         string               `json:"tag"`
	Commit      string               `json:"commit"`
	SourceSHA   string               `json:"source_sha"`
	Dirty       bool                 `json:"dirty"`
	BuildTime   string               `json:"build_time"`
	GeneratedAt string               `json:"generated_at"`
	Artifacts   []pubPendingArtifact `json:"artifacts"`
}

// pubPendingArtifactName —— 一件制品的名字：`name`（dist 清单纯量）优先，回落 `artifact`（合并面清单）。
func pubPendingArtifactName(a pubPendingArtifact) string {
	if s := strings.TrimSpace(a.Name); s != "" {
		return s
	}
	return strings.TrimSpace(a.Artifact)
}

// pubPendingVerLess —— 两段版本号比大小（逐段数值；非数字段按字串比）。
// 只用来在 `dist/` 里挑「版本最高的一代」，不承担任何版本语义判断。
func pubPendingVerLess(a, b string) bool {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		ai, aerr := strconv.Atoi(as[i])
		bi, berr := strconv.Atoi(bs[i])
		switch {
		case aerr == nil && berr == nil:
			if ai != bi {
				return ai < bi
			}
		default:
			if as[i] != bs[i] {
				return as[i] < bs[i]
			}
		}
	}
	return len(as) < len(bs)
}

// pubPendingIsVersion —— 目录名像不像一代版本号（`x.y.z` 三段纯数字；不认 `v` 前缀 ——
// 那是 tag 的形状，不是 `dist/<版本>` 的形状）。
func pubPendingIsVersion(s string) bool {
	segs := strings.Split(s, ".")
	if len(segs) != 3 {
		return false
	}
	for _, seg := range segs {
		if seg == "" {
			return false
		}
		if _, err := strconv.Atoi(seg); err != nil {
			return false
		}
	}
	return true
}

// pubPendingReleaseDir —— 把用户给的目录归一到「含 `manifest.json` 的那一层」：
//
//	`<版本>/release` 与 `<版本>/release/` 同义；给 `<版本>` 也认（自动探 `release/manifest.json`）。
func pubPendingReleaseDir(dir string) string {
	abs := publishTreeAbs(dir)
	if prIsFile(filepath.Join(abs, "manifest.json")) {
		return abs
	}
	if prIsFile(filepath.Join(abs, "release", "manifest.json")) {
		return filepath.Join(abs, "release")
	}
	return abs
}

// pubPendingDefaultRelease —— 不给目录时的缺省：仓内 `dist/` 下**版本号最高且带清单**的那一代。
//
// 为什么是「版本最高」而不是「mtime 最新」：代次由版本号定名（`dist/<版本>/release`），
// mtime 会因一次重建/一次拷贝而乱序，版本号不会（同 `check-version-sources` 的口径）。
func pubPendingDefaultRelease() (rel, why string) {
	root := repoRoot()
	if root == "" {
		return "", "解析不到仓根（`ZERG_REPO` / 可执行件目录上溯 / cwd 上溯 三条路都没命中）"
	}
	dist := filepath.Join(root, "dist")
	ents, err := os.ReadDir(dist)
	if err != nil {
		return "", fmt.Sprintf("仓根 %s 下读不到 `dist/`（%v）", root, err)
	}
	best := ""
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if !prIsFile(filepath.Join(dist, name, "release", "manifest.json")) {
			continue
		}
		if best == "" || pubPendingVerLess(best, name) {
			best = name
		}
	}
	if best == "" {
		return "", fmt.Sprintf("%s 下没有带 `release/manifest.json` 的代次", dist)
	}
	return filepath.Join(dist, best, "release"), ""
}

// pubPendingDiskArtifacts —— 盘上「件面」：发布件目录**顶层**的 `zerg-*` 且非 `*.sha256`
// （与 `pack release` 的 `prCountArtifacts` 同一条口径），返回（名字升序, 总字节, 错误）。
func pubPendingDiskArtifacts(rel string) ([]string, int64, error) {
	ents, err := os.ReadDir(rel)
	if err != nil {
		return nil, 0, err
	}
	names := []string{}
	var total int64
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "zerg-") || strings.HasSuffix(name, ".sha256") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			return nil, 0, err
		}
		names = append(names, name)
		total += fi.Size()
	}
	sort.Strings(names)
	return names, total, nil
}

// pubPendingSummary —— 人面头部要报的四个数（与三格行**同一次读数**：不许头部再扫一遍盘 ⇒ 头尾对不上）。
type pubPendingSummary struct {
	Manifest      pubPendingManifest
	DeclaredCount int
	DeclaredBytes int64
	DiskCount     int
	DiskBytes     int64
}

// pubPendingCompare —— 三格对拍的**全部**读数（纯函数式：只读盘、只返回行；不打印、不写）。
//
// 返回（行, 差异条数, 摘要, 错误）。错误 = 清单读不到/不可解析 ⇒ 调用方退 8、**一行都不出**。
func pubPendingCompare(rel string) ([]map[string]string, int, pubPendingSummary, error) {
	sum := pubPendingSummary{}
	data, err := os.ReadFile(filepath.Join(rel, "manifest.json"))
	if err != nil {
		return nil, 0, sum, fmt.Errorf("读不到 `%s`：%v", filepath.Join(rel, "manifest.json"), err)
	}
	var m pubPendingManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, 0, sum, fmt.Errorf("`manifest.json` 非合法 JSON：%v", err)
	}
	if strings.TrimSpace(m.Version) == "" {
		return nil, 0, sum, fmt.Errorf("`manifest.json` 缺 `version` 键（或为空）⇒ 无代次可报")
	}
	sum.Manifest = m
	sum.DeclaredCount = len(m.Artifacts)

	rows := []map[string]string{}
	diff := 0
	add := func(field, declared, onDisk string) {
		rows = append(rows, map[string]string{"field": field, "declared": declared, "on_disk": onDisk})
	}
	// 一致 ⇒ 计 0；不一致 ⇒ 计 1 并照出这一行（三格逐行，差异就是「declared ≠ on_disk」那一行）。
	addDiff := func(field, declared, onDisk string) {
		add(field, declared, onDisk)
		diff++
	}

	// ① 代次：清单 `version` ⟷ 目录名（目录名不是版本号 ⇒ 明写「不比」，不当差异）
	dirVer := filepath.Base(rel)
	if dirVer == "release" {
		dirVer = filepath.Base(filepath.Dir(rel))
	}
	if pubPendingIsVersion(dirVer) {
		if dirVer == strings.TrimSpace(m.Version) {
			add("version", m.Version, dirVer)
		} else {
			addDiff("version", m.Version, dirVer)
		}
	} else {
		add("version", m.Version, "—（目录名不是代次号 ⇒ 不比）")
	}

	// ② 盘上件面（口径见 pubPendingDiskArtifacts）
	diskNames, diskTotal, err := pubPendingDiskArtifacts(rel)
	if err != nil {
		return nil, 0, sum, fmt.Errorf("读不到发布件目录 `%s`：%v", rel, err)
	}
	declaredTotal := int64(0)
	for _, a := range m.Artifacts {
		declaredTotal += a.Size
	}
	sum.DeclaredBytes = declaredTotal
	sum.DiskCount = len(diskNames)
	sum.DiskBytes = diskTotal
	// ②a 件数
	if len(m.Artifacts) == len(diskNames) {
		add("artifacts", strconv.Itoa(len(m.Artifacts)), strconv.Itoa(len(diskNames)))
	} else {
		addDiff("artifacts", strconv.Itoa(len(m.Artifacts)), strconv.Itoa(len(diskNames)))
	}
	// ②a' 件名集合：件数相等但**换了件**（一缺一多）时，件数行会「看着相等」⇒ 另起一行点名两边集合，
	// 不许把「集合变了」藏进逐件行里让人自己数。
	declaredNames := []string{}
	for _, a := range m.Artifacts {
		if n := pubPendingArtifactName(a); n != "" {
			declaredNames = append(declaredNames, n)
		}
	}
	sort.Strings(declaredNames)
	diskSorted := append([]string{}, diskNames...)
	sort.Strings(diskSorted)
	if strings.Join(declaredNames, "\x00") != strings.Join(diskSorted, "\x00") {
		addDiff("artifacts[names]", strings.Join(declaredNames, ","), strings.Join(diskSorted, ","))
	}
	// ②b 总字节
	if declaredTotal == diskTotal {
		add("size", strconv.FormatInt(declaredTotal, 10), strconv.FormatInt(diskTotal, 10))
	} else {
		addDiff("size", strconv.FormatInt(declaredTotal, 10), strconv.FormatInt(diskTotal, 10))
	}

	// ③ 逐件：缺失 / 体积不符 / sha256 不符（**逐项点名**，field 里就带件名）
	declared := map[string]bool{}
	for _, a := range m.Artifacts {
		name := pubPendingArtifactName(a)
		if name == "" {
			addDiff("artifacts[]", "（清单里这件没写 name/artifact）", "—")
			continue
		}
		declared[name] = true
		p := filepath.Join(rel, filepath.FromSlash(name))
		if !prIsFile(p) {
			addDiff("artifacts["+name+"]", strconv.FormatInt(a.Size, 10)+" 字节", "缺失")
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.Size() != a.Size {
			addDiff("artifacts["+name+"].size", strconv.FormatInt(a.Size, 10), strconv.FormatInt(fi.Size(), 10))
		}
		real, err := prSHA256(p)
		if err != nil {
			addDiff("artifacts["+name+"].sha256", strings.ToLower(a.SHA256), "读不到")
			continue
		}
		if a.SHA256 == "" {
			addDiff("artifacts["+name+"].sha256", "（清单未写 sha256）", real)
		} else if !strings.EqualFold(real, a.SHA256) {
			addDiff("artifacts["+name+"].sha256", strings.ToLower(a.SHA256), real)
		}
	}

	// ④ 多出：盘上有、清单未声明（同一件面口径）
	for _, name := range diskNames {
		if declared[name] {
			continue
		}
		fi, err := os.Stat(filepath.Join(rel, name))
		size := "—"
		if err == nil {
			size = strconv.FormatInt(fi.Size(), 10)
		}
		addDiff("artifacts["+name+"]", "（未声明）", size+" 字节")
	}

	return rows, diff, sum, nil
}

// cmdPublishPending —— `zerg publish pending [<发布件目录>]`：只读，三格逐行。
func cmdPublishPending(inv *invocation, stdout, stderr io.Writer) int {
	// ⓪ `--json` 面：三格是**读数的身份**（`field`/`declared`/`on_disk` 缺任一格，这份表就读不出
	// 「谁」和「哪一半」）⇒ 照 `publish tree has` 的身份格纪律：缺格 ⇒ 退 2、不给结论。
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		missing := []string{}
		for _, need := range pubPendingFields {
			if !hasFieldName(inv.fields, need) {
				missing = append(missing, need)
			}
		}
		if len(missing) > 0 {
			inv.setErr("usage", "identity_cells_required", "三格对拍必须带 field/declared/on_disk")
			fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：`--json` 里缺 %s\n",
				progName, strings.Join(missing, " · "))
			fmt.Fprintf(stderr, "%s: 理由：三格是**读数的身份**（`field`=比的是哪一项 · `declared`=清单声明 · "+
				"`on_disk`=盘上现读），不是可选投影格 ⇒ 缺任一格出门读不出「哪一件对不上」\n", progName)
			return exitUsage
		}
	}

	// ① 位置参数：0 或 1 枚（多给 ⇒ 用法错，不猜「最后一个是目录」）
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_args", "`publish pending` 只收 0 或 1 个发布件目录")
		fmt.Fprintf(stderr, "%s: 用法：%s publish pending [<发布件目录>] [--json <字段>]（现读给了 %d 个位置参数）\n",
			progName, progName, len(inv.args))
		return exitUsage
	}

	rel := ""
	if len(inv.args) == 1 {
		rel = pubPendingReleaseDir(strings.TrimSpace(inv.args[0]))
	} else {
		var why string
		rel, why = pubPendingDefaultRelease()
		if rel == "" {
			inv.setErr("blocked", "release_absent", why)
			fmt.Fprintf(stderr, "%s: 取不到当前线上代次 —— %s ⇒ **不给结论**（退码 8 · 一行都不出）\n", progName, why)
			fmt.Fprintf(stderr, "%s: 口径：%s\n", progName, pubPendingCaliber)
			return exitBlocked
		}
	}
	if st, err := os.Stat(rel); err != nil || !st.IsDir() {
		inv.setErr("blocked", "release_absent", "点名的发布件目录不在盘（或不是目录）")
		fmt.Fprintf(stderr, "%s: 发布件目录 %s 不在盘（或不是目录）⇒ **不给结论**（退码 8 · 一行都不出）\n", progName, rel)
		fmt.Fprintf(stderr, "%s: 口径：%s\n", progName, pubPendingCaliber)
		return exitBlocked
	}

	// ② 三格对拍：清单读不到 / 不可解析 ⇒ 8（**不出半张表** —— 与 `publish tree has` 同一条纪律）
	rows, diff, sum, err := pubPendingCompare(rel)
	if err != nil {
		inv.setErr("blocked", "manifest_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: %s ⇒ **不给结论**（退码 8 · 一行都不出）\n", progName, err)
		fmt.Fprintf(stderr, "%s: 口径：%s\n", progName, pubPendingCaliber)
		return exitBlocked
	}

	// ③ 人面头部：代次身份 + 口径（清单自带的 tag/source_sha/dirty 只报，不参与对拍；
	//    四个数与三格行同一次读数 ⇒ 头尾不会各说各话）
	m := sum.Manifest
	fmt.Fprintf(stderr, "%s: 口径 = %s\n", progName, pubPendingCaliber)
	fmt.Fprintf(stderr, "%s: 发布件目录 = %s\n", progName, rel)
	fmt.Fprintf(stderr, "%s: 线上代次 = %s（tag %s · source_sha %s · commit %s · dirty %t · build_time %s · generated_at %s）\n",
		progName, m.Version, m.Tag, m.SourceSHA, m.Commit, m.Dirty, m.BuildTime, m.GeneratedAt)
	fmt.Fprintf(stderr, "%s: 清单声明 %d 件 · 总字节 %d ⟷ 盘上 %d 件 · 总字节 %d\n",
		progName, sum.DeclaredCount, sum.DeclaredBytes, sum.DiskCount, sum.DiskBytes)

	// ④ 三格逐行：机器面走 `--json <field,declared,on_disk>`，人面同一份行
	if rc := listCmd(inv, stdout, stderr, pubPendingFields, rows); rc != exitOK {
		return rc
	}
	if diff > 0 {
		fmt.Fprintf(stderr, "%s: ❌ 对不上 %d 项（已在上面逐项点名 · 退码 1）\n", progName, diff)
		return exitFail
	}
	fmt.Fprintf(stderr, "%s: ✅ 清单声明与盘上件一致（%d 件 · 退码 0）\n", progName, sum.DeclaredCount)
	return exitOK
}
