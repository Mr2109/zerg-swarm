// gate_freshness.go —— **门新鲜度闸**（缺口 `GAP-20260928-194` · 设计稿《设计-流程规则程序化-v1.0-20260928》§2.2 的 `A2`/`A5` 条 · §4 第 2 件）。
//
// 病灶（设计稿逐字）：
//
//	A2 片收口至少跑一次含单测的贵步门 —— 程序面**无**（快速档 `--fast` 不含单测步，跑完照样能提交）；
//	A5 门结果与工作树不许两代分离 —— 程序面**无**。
//
// 本件的两条口径（**唯一真源**，别处不许再写一份）：
//
//	① 指纹定义：把「提交可能包含的件」列全（tracked + 未跟踪未忽略），逐个取**工作树内容** blob sha，
//	   整串再 hash 一次 ⇒ **提交不换内容 ⇒ 指纹不变**；改一个字节 ⇒ 指纹立刻变。
//	   用的 git 命令都**只读**（`--no-optional-locks` 明令不刷索引）⇒ 算指纹不写盘。
//	② 全链：那一趟的 `results.tsv` 步名集合 ⊇ **门件自己现读的清单**（`bash <脚本> --list`，
//	   逐字照脚本 `print_steps` 的出口解析）⇒ 步数不写死；且清单里「单测那一步」都在且都 PASS。
//
// 退码语义（本件只**判**，不改任何既有出口）：
//
//	0 找得到「全链 + 单测通过 + 指纹逐字相符」的一趟 ⇒ 放行；
//	2 找不到 ⇒ **拒**（逐条点名差在哪里 + 给出该跑的完整真命令）；
//	8 判不了（指纹算不出 / 清单读不回 / 趟目录读不动）⇒ 不给结论。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// gateFreshnessFile —— 门跑那一趟产物里的**指纹随件**（与 `results.tsv` 同目录）。
const gateFreshnessFile = "freshness.json"

// gateRunLedgerRel —— 门跑台账（append-only · 每跑一门追加一行）。
// 它**不进工作树指纹**：每一趟门跑都在改它 ⇒ 若进指纹，那一趟记下的指纹
// 永远 ≠ 跑完之后的树（跑门 = 改树）⇒ 新鲜度闸结构上不可达。
// 与 seal/ledger.jsonl · last-green.json 同一治法（精确排除单件 · 不是通配）。
const gateRunLedgerRel = "scripts/gates/judge-run-ledger.jsonl"

// gateFreshnessRecord —— 随件的一行（三格真源：当时指纹 / 当时 HEAD / **这一趟是哪一档**）。
//
// ★ 2026-10-28（Mr2109 拍板 · 两档制）：新增 `stage` 格（`commit` | `full`）。
// 缺格（旧记录）⇒ **按 `full` 读** —— 旧 131 趟全是全链条跑出来的，按全量档读它们**不会**因此变绿
// （全量档要求全链步集在场 + 单测步全 PASS）；写错档名（未知值）⇒ 同样按 `full` 读（取严）。
type gateFreshnessRecord struct {
	Head        string `json:"head"`
	Fingerprint string `json:"worktree_fp"`
	At          string `json:"at"`
	Stage       string `json:"stage"`
	// ★ T30（2026-11-06）：这一趟**是不是只跑了子集**（`--step`/`--only`/`--last`）。
	//   `false` = 整档跑（无筛选）· `true` = 局部跑 ⇒ 该趟的绿**不代表整档绿**。
	//   与 `--json` 包封的 `meta.partial` **同源**（`gate_run_subset.go` 的同一个判据）——
	//   一趟门跑的「局部」事实写进它自己的随件，事后（不重跑）也读得出这一趟覆盖了什么。
	Partial bool `json:"partial"`
}

// ── 两档制（2026-10-28 · Mr2109 拍板：「开发过程中肯定会有很多 bug，**全量只有结束版本时才跑**，
// 而**提交，则尽量节约时间**」· 拍板细节：**单测步不进提交档**）────────────────────────────
//
// 档位口径（**唯一真源**，别处不许再写一份）：
//
//	stage=commit —— **提交档**：必需集 = 快速档（`precommit-gates.sh --fast`）里**阻断档**的那批步名
//	               （现读，不写死；单测步**不进**）⇒ 全部在场且 PASS ＋ 指纹逐字相符 ⇒ 放行**一笔提交**；
//	stage=full   —— **全量档**：全链步集全部在场 ＋ 单测步全 PASS ＋ 指纹逐字相符
//	               （**收版口径，一字不改** —— 收版门 `zerg gate check check-freshness-full` 只认它）。
//
// ★ 三道护栏两档都在（不许因为「变快」把判据弄哑）：指纹不符 ⇒ 拒；必需集里 BLOCKED ⇒ 拒（不给结论 ≠ 绿）；
// 必需集缺步 ⇒ 拒并逐条点名。
const (
	gateStageCommit = "commit"
	gateStageFull   = "full"
)

// gateStageNormalize —— 档名归一的**唯一一处**：空（旧记录）/未知值 ⇒ `full`（取严，绝不因写错而放宽）。
func gateStageNormalize(s string) (string, bool) {
	switch strings.TrimSpace(s) {
	case gateStageCommit:
		return gateStageCommit, true
	case gateStageFull, "":
		return gateStageFull, true
	}
	return gateStageFull, false
}

// gateStageLabel —— 人面档名（打印/点名用）。
func gateStageLabel(stage string) string {
	if stage == gateStageCommit {
		return "提交档"
	}
	return "全量档"
}

// gateStageOfRunTail —— 这一趟 `gate run` 属于哪一档（**唯一一处**）：只有**显式 `--fast`** 才算提交档；
// 其余（默认全档 / `--no-fast` / `--scope` / `--step`）一律记全量档 —— 缩窄跑的趟凑不齐全链步集
// ⇒ 结构性凑不出全量档；它们也不会被当成提交档（提交档必需集是快速档那 46 步里的一批）。
func gateStageOfRunTail(tail []string) string {
	for _, a := range tail {
		if a == "--" {
			break
		}
		if a == "--fast" || strings.HasPrefix(a, "--fast=") {
			return gateStageCommit
		}
	}
	return gateStageFull
}

// gateStepModeBlocking —— 步的**档位模式**是不是阻断（口径逐字照脚本 `STEP_MODE` 的注释）：
//
//	rc / empty / tri ⇒ 阻断（非 0 即失败 / 不给结论 ⇒ 都不许当绿）；
//	tri-report      ⇒ 只报告（rc=1 只入清单、不计失败项 ⇒ **不进**提交档必需集）；
//	表外模式        ⇒ (false,false)：交调用方**响亮失败**（✗ 不许静默按 rc 处理）。
func gateStepModeBlocking(mode string) (blocking, known bool) {
	switch mode {
	case "rc", "empty", "tri":
		return true, true
	case "tri-report":
		return false, true
	}
	return false, false
}

// gateStepNamesOf —— 步表机读面 ⇒ 步名序列（保序；空名跳过）。
func gateStepNamesOf(steps []pgsStep) []string {
	out := []string{}
	for _, s := range steps {
		if s.Name != "" {
			out = append(out, s.Name)
		}
	}
	return out
}

// gateFastBlockingSteps —— **提交档必需集**（不写死步名、不写死数字）：现读
// `precommit-gates.sh --list --json --fast`，取其中**阻断档**那批；单测步（步名含 `go test ./...`）**不进**。
// 机读面不在 / 形状坏 / 一条都读不出 / 模式名表外 ⇒ err（调用方 rc=8：不给结论，✗ 不猜）。
func gateFastBlockingSteps(root string) ([]string, error) {
	script := filepath.Join(root, gateScriptRel)
	if _, err := os.Stat(script); err != nil {
		return nil, fmt.Errorf("门禁最小入口不在（%s）", gateScriptRel)
	}
	cmd := armChildGroup(exec.Command("bash", script, "--list", "--json", "--fast"))
	runningChild = cmd
	defer func() { runningChild = nil }()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("`%s --list --json --fast` 跑不动：%v", gateScriptRel, err)
	}
	steps, _, isM, perr := pgsParseListJSON(string(out))
	if !isM {
		return nil, fmt.Errorf("`%s --list --json --fast` 没有机读面 ⇒ 读不回提交档必需集（✗ 不退回人面猜）", gateScriptRel)
	}
	if perr != "" {
		return nil, fmt.Errorf("快速档步表机读面形状坏：%s ⇒ 不给结论", perr)
	}
	unit := map[string]bool{}
	for _, n := range gateUnitTestSteps(steps) { // ★ 只认 `kind` 标记（✗ 不按步名猜）
		unit[n] = true
	}
	names := []string{}
	for _, s := range steps {
		if !s.fast {
			continue // 机读面已按 `--fast` 滤过一轮；这一格是二次保险（不认「没标 fast 的」）
		}
		blocking, known := gateStepModeBlocking(s.Mode)
		if !known {
			return nil, fmt.Errorf("快速档步 %q 的档位模式 %q 不在 {rc,empty,tri,tri-report} 内 ⇒ 不给结论", s.Name, s.Mode)
		}
		if !blocking {
			continue // 只报告档：不入必需集（它们本来就不参与放行判定）
		}
		if unit[s.Name] {
			continue // 单测步：**不进提交档**（拍板细节）
		}
		names = append(names, s.Name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("`--list --json --fast` 里一步阻断档都没读出来 ⇒ 不给结论")
	}
	return names, nil
}

// gateGitReadOnly —— 只读 git（**只此一处**：指纹口径的两个命令都走它）。
func gateGitReadOnly(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s：%v（%s）", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// worktreeFingerprint —— 口径①（唯一一处实现）。返回（指纹 64-hex · HEAD 短 sha）。
func worktreeFingerprint(root string) (string, string, error) {
	h, err := gateGitReadOnly(root, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", "", err
	}
	head := strings.TrimSpace(h)
	// ★ 口径①（2026-09-29 修）：指纹取**内容**，不取「HEAD + diff」。
	//   为什么改：`sha256(HEAD + diff)` 在**提交那一刻**就会变（HEAD 前进、diff 清空），
	//   而树的**内容**其实一个字节没动 ⇒ 变成「每提交一次就得重跑一趟全链」，把闸变成了负担。
	//   新口径 = 先把「提交可能包含的件」列全（tracked + 未跟踪但未被忽略），逐个取**工作树内容**的
	//   blob sha，再整串 hash 一次 ⇒ **提交不换内容 ⇒ 指纹不变**；改一个字节（哪怕没跑门）⇒ 指纹立刻变。
	ls, err := gateGitReadOnly(root, "--no-optional-locks", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return "", "", err
	}
	names := []string{}
	for _, n := range strings.Split(strings.TrimRight(ls, "\x00"), "\x00") {
		if n == "" {
			continue
		}
		// ★ 口径③（2026-09-30 修 · 章账自 stale 闭环）：**精确排除章账自身**（只此一件 ——
		//   路径常量 = `sealLedgerDefaultRel`，与 `family_gate_seal_verify.go` 同源）。
		//   为什么改：章账是 append-only ⇒ **落盘 / 追加一枚章就改工作树内容** ⇒ 它若进指纹，
		//   指纹里就含「记着指纹的那份账」的内容 ⇒ **固定点不可达**（内容含指纹、指纹含内容）：
		//   每盖一章整树指纹立刻变 ⇒ `gate seal verify` 与新鲜度闸把**刚盖的章全判 stale**。
		//   只排除这一件：不动别的件、也不把指纹改粗（鉴别的粒度一字未变）。
		if n == sealLedgerDefaultRel {
			continue
		}
		// ★ D12（T-PR-17）· 固定点治法②：`last-green.json` 与章账**同坑同治** —— 它是「记着指纹的件」，
		//   若进指纹即「内容含指纹、指纹含内容」的固定点（每写一次全绿件、整树指纹就变、刚盖的章全 stale）。
		//   治法② = 落 **git-ignored 子目录**（`scripts/gates/seal/.runtime/`）＋此处**精确排除**（双保险）。
		if n == lastGreenRel {
			continue
		}
		// ★ 2026-10-28（固定点治法③ · 血证在案）：**门跑台账自身**与上面两件同坑同治。
		//   现读实测：往 `scripts/gates/judge-run-ledger.jsonl` 追加 **1 个字节** ⇒
		//   整树指纹 `4d043902→2d418e5e` 立刻变。而全链每一趟都在往这份台账追加行
		//   （`family_gate_results.go` 的逐门记账）⇒ 一趟跑完，它记下的指纹**永远
		//   ≠ 跑完之后的树**：`repo commit` 实测拒执「指纹不符：这一趟 c3e8a511… ≠
		//   当前 4d043902…」。这不是某一笔写晚了，是**结构上不可达**（跑门=改树）。
		//   治法与 `sealLedgerDefaultRel` / `lastGreenRel` 完全一致：**精确排除这一件**
		//   （路径常量 · 不是通配 · 不动别的件、不把指纹改粗）。
		//   代价与边界：只有「单独改这份台账」的提交不会被指纹变化拦下 —— 它是门自己的
		//   append-only 记账件、不含任何被判内容，与章账同类。
		if n == gateRunLedgerRel {
			continue
		}
		names = append(names, n)
	}
	// ★ 口径②（2026-09-29 修 · 血证）：`ls-files --cached --others` 是**两段拼接**（先 tracked 段、
	//   再未跟踪段）⇒ 一个件从「未跟踪」变成「已跟踪」（正是提交那一刻发生的）会**换位置**，
	//   于是内容一字未动、指纹却变 ⇒ 头一笔提交后其余几笔全被拒（实测：趟 66c03df3… ≠ 当前 6fa92a39…）。
	//   治法：清单先**排序**再逐件取内容 —— 排序键只有路径与内容，与「在不在索引里」无关。
	sort.Strings(names)
	sum := sha256.New()
	const batch = 200
	for a := 0; a < len(names); a += batch {
		b := a + batch
		if b > len(names) {
			b = len(names)
		}
		args := append([]string{"--no-optional-locks", "hash-object", "--"}, names[a:b]...)
		out, err := gateGitReadOnly(root, args...)
		blobs := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if err != nil || len(blobs) != b-a {
			// ★ 回退（2026-09-29 血证）：本批里混着 git 取不了内容的件
			//   （管线 / socket / 断链 —— 现读实测 `vendor/rtk`）⇒ 一条怪件会把整批、进而把
			//   整个指纹算废，把提交正门堵死（rc=8）。改为：逐件取，取不到的记常量 `-`。
			//   它们本来也进不了提交 ⇒ 记常量不影响「提交可能包含的内容」这一口径。
			blobs = make([]string, b-a)
			for k, n := range names[a:b] {
				one, e1 := gateGitReadOnly(root, "--no-optional-locks", "hash-object", "--", n)
				if e1 != nil {
					blobs[k] = "-"
				} else {
					blobs[k] = strings.TrimSpace(one)
				}
			}
		}
		for k, n := range names[a:b] {
			fmt.Fprintf(sum, "%s\x00%s\x00", n, strings.TrimSpace(blobs[k]))
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), head, nil
}

// writeGateFreshness —— 把**门跑当时**的指纹、HEAD 与**档位**写进那一趟的产物目录。
// ★ 只写这一枚随件；写不下去**不改**本命令的任何退码（`gate.go` 那条「只转发、不翻译」不下岗）。
// partial（可选末位 · T30）：本趟是不是**子集跑**。不给 = false（整档）；既有调用点一个都不动。
func writeGateFreshness(dir, root, fp, head, stage string, partial ...bool) error {
	if dir == "" || fp == "" {
		return fmt.Errorf("没有可写的趟目录或指纹为空")
	}
	if _, err := os.Stat(filepath.Join(dir, gateResultsTSV)); err != nil {
		return fmt.Errorf("目录里没有 %s ⇒ 不是一趟", gateResultsTSV)
	}
	st, _ := gateStageNormalize(stage)
	rec := gateFreshnessRecord{Head: head, Fingerprint: fp, At: time.Now().Format(time.RFC3339), Stage: st}
	if len(partial) > 0 {
		rec.Partial = partial[0]
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, gateFreshnessFile), append(body, '\n'), 0o644); err != nil {
		return err
	}
	// ★ 改1 观测（§4.3）：每次门跑**追加一行**摘要（档位 · 步数 · 总耗时 · 最慢三步 · 树指纹）。
	//   落状态目录（仓外 · append-only）：写不下去只是少一行观测，**一字不改**本命令退码。
	appendGateRunSummary(dir, st, head, fp)
	return nil
}

// gateRunSummaryRel —— 门跑观测账（append-only · 每跑一门一行）。
const gateRunSummaryRel = "gate-run-summary.jsonl"

type gateRunSummarySlow struct {
	Name   string  `json:"name"`
	Secs   float64 `json:"secs"`
	Status string  `json:"status"`
}

type gateRunSummaryLine struct {
	At        string               `json:"at"`
	Stage     string               `json:"stage"`
	Steps     int                  `json:"steps"`
	TotalSecs float64              `json:"total_secs"`
	Slowest   []gateRunSummarySlow `json:"slowest"`
	FP        string               `json:"worktree_fp"`
	Head      string               `json:"head,omitempty"`
	Dir       string               `json:"dir"`
}

// appendGateRunSummary —— 观测行（失败静默：观测不是判据，不许把门跑弄红）。
func appendGateRunSummary(dir, stage, head, fp string) {
	rows, _, err := gateResultsReadTSV(filepath.Join(dir, gateResultsTSV))
	if err != nil || len(rows) == 0 {
		return
	}
	line := gateRunSummaryLine{
		At: time.Now().Format(time.RFC3339), Stage: stage, Steps: len(rows),
		FP: fp, Head: head, Dir: dir, Slowest: []gateRunSummarySlow{},
	}
	for _, r := range rows {
		secs, _ := strconv.ParseFloat(strings.TrimSpace(r.Secs), 64)
		line.TotalSecs += secs
		line.Slowest = append(line.Slowest, gateRunSummarySlow{Name: r.Name, Secs: secs, Status: r.Status})
	}
	sort.SliceStable(line.Slowest, func(i, j int) bool {
		if line.Slowest[i].Secs != line.Slowest[j].Secs {
			return line.Slowest[i].Secs > line.Slowest[j].Secs
		}
		return line.Slowest[i].Name < line.Slowest[j].Name
	})
	if len(line.Slowest) > 3 {
		line.Slowest = line.Slowest[:3]
	}
	b, err := json.Marshal(line)
	if err != nil {
		return
	}
	sd := stateDirOf()
	if sd == "" {
		return
	}
	if err := os.MkdirAll(sd, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(sd, gateRunSummaryRel), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// readGateFreshness —— 只读随件（读不到 ⇒ 空记录 + err；调用方照实印「未记」）。
func readGateFreshness(dir string) (gateFreshnessRecord, error) {
	var rec gateFreshnessRecord
	b, err := os.ReadFile(filepath.Join(dir, gateFreshnessFile))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// gateRunOutdirArg —— 用户显式给的 `--outdir`（没有 ⇒ 空串：由脚本自己按时间戳建）。
func gateRunOutdirArg(tail []string) string {
	for i, a := range tail {
		if a == "--outdir" && i+1 < len(tail) {
			return tail[i+1]
		}
		if strings.HasPrefix(a, "--outdir=") {
			return strings.TrimPrefix(a, "--outdir=")
		}
	}
	return ""
}

// gateRunNewestOutdirSince —— 跑完之后认「这一趟」的目录：扫 `<TMPDIR>/zerg-gates-*`，
// 取带 `results.tsv` 且其 mtime 落在 `[since-3s, now]` 的**最新**一份（防把旧趟当这一趟）。
func gateRunNewestOutdirSince(since time.Time) string {
	base := os.TempDir()
	ents, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	best := ""
	var bestT time.Time
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), gateRunPrefix) {
			continue
		}
		p := filepath.Join(base, e.Name())
		st, err := os.Stat(filepath.Join(p, gateResultsTSV))
		if err != nil {
			continue
		}
		if st.ModTime().Before(since.Add(-3 * time.Second)) {
			continue
		}
		if best == "" || st.ModTime().After(bestT) {
			best, bestT = p, st.ModTime()
		}
	}
	return best
}

// gateFullStepNames —— 口径②的左半：**门件自己现读的完整步集**（`bash <脚本> --list`）。
// 解析逐字照脚本 `print_steps` 的出口：`printf '   %-5s %-6s %s\n'` ⇒ 头两列之外**原样**是步名。
func gateFullStepNames(root string) ([]string, error) {
	script := filepath.Join(root, gateScriptRel)
	if _, err := os.Stat(script); err != nil {
		return nil, fmt.Errorf("门禁最小入口不在（%s）", gateScriptRel)
	}
	// ★ GAP-20261010-25（本片）：机读面优先（`--list --json` 的单对象 `{"count":N,"steps":[…]}`）——
	// 复用同族助手 `pgsParseListJSON`（✗ 不另造第二套解析）；机读面在场而形状坏 ⇒ 响亮失败（err ⇒ rc=8）。
	mcmd := armChildGroup(exec.Command("bash", script, "--list", "--json"))
	runningChild = mcmd
	defer func() { runningChild = nil }()
	if mout, merr := mcmd.Output(); merr == nil {
		if steps, _, isM, perr := pgsParseListJSON(string(mout)); isM {
			if perr != "" {
				return nil, fmt.Errorf("步表机读面（`%s --list --json`）形状坏：%s ⇒ **不给结论**（✗ 不退回人面）", gateScriptRel, perr)
			}
			names := []string{}
			for _, s := range steps {
				if s.Name != "" {
					names = append(names, s.Name)
				}
			}
			if len(names) == 0 {
				return nil, fmt.Errorf("`%s --list --json` 机读面一条步骤都没读出来 ⇒ **不给结论**", gateScriptRel)
			}
			return names, nil
		}
	}
	// ② 退化路：机读面不在 ⇒ 人面 `--list`（与改前逐字相同）。
	cmd := armChildGroup(exec.Command("bash", script, "--list"))
	runningChild = cmd
	defer func() { runningChild = nil }()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("`%s --list` 跑不动：%v", gateScriptRel, err)
	}
	names := []string{}
	for _, ln := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(ln, "   ") {
			continue // 表头（以 ─ 起）与计数（以 共 起）都不带这个前导
		}
		rest := strings.TrimLeft(ln, " ")
		i := strings.IndexByte(rest, ' ')
		if i < 0 {
			continue
		}
		rest = strings.TrimLeft(rest[i:], " ")
		j := strings.IndexByte(rest, ' ')
		if j < 0 {
			continue
		}
		// 头两列都是 `printf` 的**定宽**域（`%-5s`/`%-6s`）⇒ 它俩后面可能不止一个空格；
		// 步名从「第二列之后的第一个非空字符」起**原样**取到行尾（脚本 `print_steps` 用 `%s` 原样印）。
		if name := strings.TrimLeft(rest[j:], " "); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("`%s --list` 一条步骤都没读出来", gateScriptRel)
	}
	return names, nil
}

// gateUnitTestSteps —— 口径②的右半：单测步**只认显式标记**（`kind == unit-test`）。
// ★ 二期减负（O7 · 2026-11-05）：判据**不再看步名子串**（`go test ./...`）—— 改名/加前缀即漏筛，
//   且漏筛是静默的（单测步被当成普通阻断步计入提交档，或从全量档的单测格里消失）。
//   函数体在 `gate_unit_steps_kind.go`（同包）。

// gateFreshnessCandidate —— 一趟候选（有结果表 + 有随件的那一趟）。
type gateFreshnessCandidate struct {
	Dir   string
	Rows  []gateResultsRow
	Rec   gateFreshnessRecord
	HasFP bool
}

// gateFreshnessCandidates —— 扫 `<TMPDIR>/zerg-gates-*` 里所有**带结果表**的趟（只读）。
func gateFreshnessCandidates() ([]gateFreshnessCandidate, error) {
	base := os.TempDir()
	ents, err := os.ReadDir(base)
	if err != nil {
		return nil, fmt.Errorf("读不到临时目录 %s：%w", base, err)
	}
	out := []gateFreshnessCandidate{}
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), gateRunPrefix) {
			continue
		}
		p := filepath.Join(base, e.Name())
		if _, err := os.Stat(filepath.Join(p, gateResultsTSV)); err != nil {
			continue
		}
		rows, _, err := gateResultsReadTSV(filepath.Join(p, gateResultsTSV))
		if err != nil {
			continue
		}
		c := gateFreshnessCandidate{Dir: p, Rows: rows}
		if rec, err := readGateFreshness(p); err == nil {
			c.Rec, c.HasFP = rec, true
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir > out[j].Dir })
	return out, nil
}

// gateFreshnessMissing —— 这一趟相对现读清单**缺的步**（逐条点名用）。
func gateFreshnessMissing(c gateFreshnessCandidate, full []string) []string {
	have := map[string]string{}
	for _, r := range c.Rows {
		have[r.Name] = r.Status
	}
	missing := []string{}
	for _, n := range full {
		if _, ok := have[n]; !ok {
			missing = append(missing, n)
		}
	}
	return missing
}

// gateFreshnessStatusOf —— 这一趟里某一步的状态（不在 ⇒ 空串）。
func gateFreshnessStatusOf(c gateFreshnessCandidate, name string) string {
	for _, r := range c.Rows {
		if r.Name == name {
			return r.Status
		}
	}
	return ""
}

// stage —— 这一趟属于哪一档（无随件 ⇒ 全量档：它本来就不合格，且不许因「没档」被认成提交档）。
func (c gateFreshnessCandidate) stage() string {
	if !c.HasFP {
		return gateStageFull
	}
	st, _ := gateStageNormalize(c.Rec.Stage)
	return st
}

// gateFreshnessVerdict —— 一趟是否满足**该档**的放行条件；返回（满不满足 · 逐条差在哪）。
//
//	required = 该档必需集（提交档 = 快速档阻断步；全量档 = 全链步集）—— 必须**全部在场**且**全部 PASS**；
//	unit     = 单测步（只有全量档非空）—— 必须全部 PASS；
//	curFP    = 当前工作树指纹 —— 随件里的那一枚必须**逐字相符**。
//
// ★ 三道护栏一格都没放宽：缺步 ⇒ 拒并点名；BLOCKED ⇒ 拒（**不给结论 ≠ 绿**）；指纹不符 ⇒ 拒。
func gateFreshnessVerdict(c gateFreshnessCandidate, stage string, required, unit []string, curFP string) (bool, []string) {
	diffs := []string{}
	missing := gateFreshnessMissing(c, required)
	if len(missing) > 0 {
		diffs = append(diffs, fmt.Sprintf("%s缺步 %d/%d（这一趟只有 %d 步）：%s",
			gateStageLabel(stage), len(missing), len(required), len(c.Rows), strings.Join(clipList(missing, 4), " · ")))
	}
	inUnit := map[string]bool{}
	for _, u := range unit {
		inUnit[u] = true
	}
	notPass := []string{}
	for _, n := range required {
		if inUnit[n] {
			continue // 单测步另有一格（"单测步未全通过"），不重复点名
		}
		switch st := gateFreshnessStatusOf(c, n); st {
		case "":
			// 缺步：上面那一格已逐条点名，这里不重复
		case "PASS":
		case "BLOCKED":
			notPass = append(notPass, n+"（**BLOCKED** —— 不给结论 ≠ 绿）")
		default:
			notPass = append(notPass, fmt.Sprintf("%s（状态 %s）", n, st))
		}
	}
	if len(notPass) > 0 {
		diffs = append(diffs, gateStageLabel(stage)+"必需集未全 PASS："+strings.Join(notPass, " · "))
	}
	badUnit := []string{}
	for _, u := range unit {
		switch st := gateFreshnessStatusOf(c, u); st {
		case "":
			badUnit = append(badUnit, u+"（不在这一趟里）")
		case "PASS":
		default:
			badUnit = append(badUnit, fmt.Sprintf("%s（状态 %s）", u, st))
		}
	}
	if len(badUnit) > 0 {
		diffs = append(diffs, "单测步未全通过："+strings.Join(badUnit, " · "))
	}
	if !c.HasFP {
		diffs = append(diffs, "这一趟没有指纹随件（`"+gateFreshnessFile+"`）⇒ 指纹不可比")
	} else if c.Rec.Fingerprint != curFP {
		diffs = append(diffs, fmt.Sprintf("指纹不符：这一趟 %s ≠ 当前 %s", short16(c.Rec.Fingerprint), short16(curFP)))
	}
	return len(diffs) == 0, diffs
}

// gateFreshnessInfo —— 一次判定的**全部读数**（打印用；也让 `repo commit` 把口径写进审计）。
type gateFreshnessInfo struct {
	Stage     string   // 判的是哪一档
	Required  int      // 该档必需集步数（现读）
	Unit      int      // 单测步数（只有全量档非零）
	OK        bool     // 过没过
	Diffs     []string // 没过时逐条差在哪
	Cand      string   // 命中的那一趟
	Best      string   // 最接近的那一趟
	Scanned   int      // 扫到几趟（不分档）
	StageHits int      // 其中档位相符的有几趟
	CurFP     string
	CurHead   string

	// ★ 改1（同指纹复用 · 2026-11-05）：命中之后**能不能直接引用**这一趟。
	// 三个条件同时成立 ⇒ Reuse=true：① 指纹逐字相符（同指纹）② 该趟阻断步全 PASS
	// ③ 结果件（`results.tsv` + `freshness.json`）在盘 —— ②③ 由 gateFreshnessVerdict 与
	// gateFreshnessCandidates 保证（候选只收有结果表的趟），这里只把结论显式化。
	Reuse     bool   // 可复用（不重跑）
	ReuseDir  string // 被复用那一趟的目录
	ReuseID   string // 趟号（`R-<时间戳>`）
	ReuseFP   string // 被复用那一趟的指纹（与 CurFP 逐字相等）
	ReuseWhy  string // 复用不成立时的**三态判词**（gateReuseWhy* 之一）
	ReuseNote string // 同一句人话（屏幕与审计共用，不许两处各写一份）
}

// 复用不成立的三态判词（**互斥**，审计各写各的 —— 不许混成一句「没有可复用的一趟」）。
const (
	gateReuseWhyOK   = "reuse"                // 复用成立
	gateReuseWhyNone = "no_candidate"         // 无候选：结果件被 TMPDIR 清掉 / 从未落过提交档趟
	gateReuseWhyFP   = "fingerprint_mismatch" // 指纹不符：有提交档趟，但没有一趟同指纹
	gateReuseWhyRed  = "run_red"              // 该趟有红：同指纹那趟阻断步没全 PASS
)

// gateRunRefID —— 趟目录 ⇒ 审计里的短趟号（`R-20261105-101010`）。
func gateRunRefID(dir string) string {
	base := strings.TrimPrefix(filepath.Base(filepath.Clean(dir)), gateRunPrefix)
	if base == "" || base == "." {
		return "R-（未知趟）"
	}
	return "R-" + base
}

// gateFreshnessNonPass —— 这一趟里必需集**没 PASS 的步**（逐条点名：缺步 / BLOCKED / 其它状态）。
func gateFreshnessNonPass(c gateFreshnessCandidate, required []string) []string {
	out := []string{}
	for _, n := range required {
		switch st := gateFreshnessStatusOf(c, n); st {
		case "PASS":
		case "":
			out = append(out, n+"（缺）")
		default:
			out = append(out, n+"（"+st+"）")
		}
	}
	return out
}

// gateFreshnessMarkReuseMiss —— 复用不成立时落**一句**判词（三态互斥，逐态各写各的）。
//
// 病征（改1 要治的）：以前「没复用」只有一个含糊出口（`没有可用的一趟`），
// 结果件被 TMPDIR 清掉、指纹变了、同指纹那趟是红的 —— 三件事在审计里长得一模一样，
// 事后无法回答「这一笔为什么又跑了一遍门」。三态各自带证据（扫到几趟 / 当前指纹 / 红在哪步）。
func gateFreshnessMarkReuseMiss(info *gateFreshnessInfo, cands []gateFreshnessCandidate, required []string, curFP string) {
	if info.Reuse {
		return
	}
	if info.StageHits == 0 {
		info.ReuseWhy = gateReuseWhyNone
		if info.Scanned == 0 {
			info.ReuseNote = fmt.Sprintf("无候选：`%s` 下没有任何门跑结果件（结果件可能已被 TMPDIR 清理）⇒ 现跑", os.TempDir())
		} else {
			info.ReuseNote = fmt.Sprintf("无候选：扫到 %d 趟门跑结果，其中**提交档 0 趟**（全量档的趟不算提交档）⇒ 现跑", info.Scanned)
		}
		return
	}
	same := []gateFreshnessCandidate{}
	for _, c := range cands {
		if c.stage() == gateStageCommit && c.HasFP && c.Rec.Fingerprint == curFP {
			same = append(same, c)
		}
	}
	if len(same) == 0 {
		info.ReuseWhy = gateReuseWhyFP
		info.ReuseNote = fmt.Sprintf("指纹不符：提交档 %d 趟里没有一趟的指纹与当前 %s 相符 ⇒ 现跑", info.StageHits, short16(curFP))
		return
	}
	info.ReuseWhy = gateReuseWhyRed
	bad := []string{}
	for _, c := range same {
		np := gateFreshnessNonPass(c, required)
		if len(np) == 0 {
			np = []string{"必需集不齐（缺步）"}
		}
		bad = append(bad, gateRunRefID(c.Dir)+"："+strings.Join(clipList(np, 3), " · "))
	}
	info.ReuseNote = "该趟有红：" + strings.Join(clipList(bad, 2), " ； ") + " ⇒ 不复用，现跑"
}

// gateFreshnessEvaluate —— 按**档位**判：那一档有没有一趟合格。
//
// 返回 err 只表示**判不了**（指纹算不出 / 清单读不回 / 趟目录读不动 ⇒ 调用方 rc=8）；
// 「没有合格的一趟」不是 err，是 OK=false + Diffs。
func gateFreshnessEvaluate(root, stage, curFP, curHead string) (gateFreshnessInfo, error) {
	st, _ := gateStageNormalize(stage)
	info := gateFreshnessInfo{Stage: st, CurFP: curFP, CurHead: curHead}
	var required, unit []string
	switch st {
	case gateStageCommit:
		// 提交档：必需集 = 快速档里**阻断档**那批（单测步不进）。
		fastBlocking, err := gateFastBlockingSteps(root)
		if err != nil {
			return info, err
		}
		required = fastBlocking
	default:
		// 全量档：**收版口径一字不改** —— 全链步集 + 单测步全 PASS。
		// ★ O7：单测步要按 `kind` 格认 ⇒ 走**带 kind 的机读面**（✗ 不再从步名里推）；
		//   机读面没有 `kind` 格 ⇒ 认不出单测步 ⇒ 不给结论（fail-closed，✗ 退回步名猜）。
		rows, rerr := gateFullStepRows(root)
		if rerr != nil {
			return info, rerr
		}
		required = gateStepNamesOf(rows)
		unit = gateUnitTestSteps(rows)
	}
	info.Required, info.Unit = len(required), len(unit)
	cands, err := gateFreshnessCandidates()
	if err != nil {
		return info, err
	}
	info.Scanned = len(cands)
	nDiff := -1
	for i := range cands {
		if cands[i].stage() != st {
			continue
		}
		info.StageHits++
		ok, ds := gateFreshnessVerdict(cands[i], st, required, unit, curFP)
		if ok {
			info.OK, info.Cand, info.Diffs = true, cands[i].Dir, nil
			if st == gateStageCommit {
				// ★ 改1：同指纹 + 阻断步全 PASS + 结果件在盘 ⇒ 可直接引用（提交档不重跑）。
				info.Reuse, info.ReuseDir = true, cands[i].Dir
				info.ReuseID = gateRunRefID(cands[i].Dir)
				info.ReuseFP = cands[i].Rec.Fingerprint
				info.ReuseWhy = gateReuseWhyOK
				info.ReuseNote = fmt.Sprintf("复用 %s · 指纹 %s（%s）", info.ReuseID, short16(cands[i].Rec.Fingerprint), cands[i].Dir)
			}
			return info, nil
		}
		if nDiff < 0 || len(ds) < nDiff {
			info.Best, info.Diffs, nDiff = cands[i].Dir, ds, len(ds)
		}
	}
	if info.StageHits == 0 {
		if info.Scanned == 0 {
			info.Diffs = []string{fmt.Sprintf("没有可用的一趟：`%s` 下一份带 `%s` 的门跑产物都没有", os.TempDir(), gateResultsTSV)}
		} else if st == gateStageCommit {
			info.Diffs = []string{fmt.Sprintf("没有提交档记录：扫到 %d 趟门跑结果，其中**提交档 0 趟**（全量档的趟不算提交档 —— 两档各认各的）", info.Scanned)}
		} else {
			info.Diffs = []string{fmt.Sprintf("没有全量档记录：扫到 %d 趟门跑结果，其中**全量档 0 趟**（提交档 ≠ 全量档；旧记录没有 `stage` 格 ⇒ 按全量档读，但仍须全链在场）", info.Scanned)}
		}
	}
	if st == gateStageCommit {
		// ★ 改1：复用不成立时，三态判词各写各的（无一候选 / 指纹不符 / 该趟有红）。
		gateFreshnessMarkReuseMiss(&info, cands, required, curFP)
	}
	return info, nil
}

func clipList(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	out := append([]string{}, xs[:n]...)
	return append(out, fmt.Sprintf("…另 %d 条", len(xs)-n))
}

func short16(s string) string {
	if s == "" {
		return "（空）"
	}
	if len(s) > 16 {
		return s[:16]
	}
	return s
}

// gateStaleWaiver —— `--allow-stale-gates <一句话理由>` 的**留痕跳道**（不是白名单）。
// 真留一笔痕（写进现成的审计落点 `commit_audit.jsonl`）；**落不下痕 ⇒ 不许跳**（退 2）。
func gateStaleWaiver(root, mode, reason string, diffs []string, stderr io.Writer) int {
	if strings.TrimSpace(reason) == "" {
		fmt.Fprintf(stderr, "%s: `--allow-stale-gates` **不带理由**（裸跳）⇒ 拒执（退码 2）—— 跳道必须留一句人话理由\n", progName)
		return exitUsage
	}
	head, _, _ := worktreeFingerprint(root)
	ap := commitAuditPath()
	line := commitAuditLine{
		At: time.Now().Format(time.RFC3339), Event: "gate_stale_waived", Mode: mode,
		Head: head, Reason: reason, AuditPath: ap,
		Note: "门新鲜度闸被显式跳过（--allow-stale-gates）：" + strings.Join(diffs, " ； "),
	}
	if err := appendCommitAudit(ap, line); err != nil {
		fmt.Fprintf(stderr, "%s: 跳道的**留痕写不下去**（%s：%v）⇒ 拒执（退码 2）—— 无痕不许跳\n", progName, ap, err)
		return exitUsage
	}
	fmt.Fprintf(stderr, "%s: ⚠ **门新鲜度闸被显式跳过**（`--allow-stale-gates`）—— 理由已留痕到 `%s`：%s\n", progName, ap, reason)
	fmt.Fprintf(stderr, "%s:   跳过时差的正是这几条：%s\n", progName, strings.Join(diffs, " ； "))
	return exitOK
}

// gateFreshnessGate —— **提交正门**的新闸（`repo commit` 三模式共用这一处；只认 `stage=commit`）。
//
// 口径：提交档 = 快速档**阻断档**那批步全在场且 PASS ＋ 指纹逐字相符（**不再要求 223 步全链**）。
// 三条件全中 ⇒ 0（放行）；差任何一条 ⇒ 2（逐条点名 + 给出该跑的真命令）；判不了 ⇒ 8。
// 留痕跳道：`--allow-stale-gates <理由>` 给了理由 ⇒ 拒的那一态改成「留一笔痕后放行」（落不下痕 ⇒ 仍拒）。
//
// ★ 返回值第二格是**本次判定的读数**：`repo commit` 拿它把「本笔只过提交档（快速档 N 步），未过全量档」
// 写进审计（口径不许只活在屏幕输出里）。
func gateFreshnessGate(root, mode string, inv *invocation, stderr io.Writer) (int, gateFreshnessInfo) {
	empty := gateFreshnessInfo{Stage: gateStageCommit}
	// ⓪ 裸跳一律先拒（不传理由的跳道不存在）—— 判在**任何**门跑产物之前：理由这一格与「有没有那一趟」无关。
	waiveGiven := inv.hasFlag("--allow-stale-gates")
	reason := strings.TrimSpace(inv.flagVal("--allow-stale-gates"))
	if waiveGiven && reason == "" {
		inv.setErr("usage", "stale_waiver_requires_reason", "`--allow-stale-gates` 必须同时给一句话理由")
		fmt.Fprintf(stderr, "%s: `--allow-stale-gates` 不带理由（裸跳）⇒ 拒执（退码 2）—— 跳道必须留一句人话理由\n", progName)
		fmt.Fprintf(stderr, "  形态：--allow-stale-gates <为什么这一趟可以跳过门新鲜度闸>\n")
		return exitUsage, empty
	}
	curFP, curHead, err := worktreeFingerprint(root)
	if err != nil {
		inv.setErr("blocked", "worktree_fingerprint_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 算不出当前工作树指纹 ⇒ 不给结论（退码 8）：%v\n", progName, err)
		fmt.Fprintf(stderr, "下一步：在仓根里重跑（仓外就 `ZERG_REPO=<仓根>`）；单看指纹用 `%s gate ls --fingerprint`\n", progName)
		return exitBlocked, empty
	}
	info, err := gateFreshnessEvaluate(root, gateStageCommit, curFP, curHead)
	if err != nil {
		// ★ 判不了 + **跳道带理由** ⇒ 走跳道（不是静默放行：跳道本身会留一笔痕，并把这句判不了写进 note）。
		//   为什么这样排：`--allow-stale-gates <理由>` 的语义就是「这一趟不判这道闸」——
		//   若「判不了」比「跳道」更硬，那么在读不回清单的树里跳道**永远用不了**（自相矛盾）。
		//   ✗ 没有理由的跳道照旧在 ⓪ 就拒（裸跳不存在）⇒ 这条路不会变成静默放行。
		if waiveGiven {
			fmt.Fprintf(stderr, "%s: ⚠ 读不回「提交档必需集」（%v）—— 已带 `--allow-stale-gates` 理由 ⇒ 按跳道走（留痕）\n", progName, err)
			info.Diffs = []string{"判不了（读不回必需集/趟目录）：" + err.Error()}
			return gateStaleWaiver(root, mode, reason, info.Diffs, stderr), info
		}
		inv.setErr("blocked", "gate_step_list_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不回「提交档必需集」（快速档阻断步）或趟目录 ⇒ 不给结论（退码 8）：%v\n", progName, err)
		fmt.Fprintf(stderr, "下一步：`%s gate results --last` 看现成的趟；没有就 `%s gate run --fast`；急用可 `--allow-stale-gates <一句话理由>` 走跳道（留痕）\n", progName, progName)
		return exitBlocked, info
	}
	if info.OK {
		// ★ 改1（同指纹复用）：命中「同指纹 + 阻断步全 PASS + 结果件在盘」⇒ 本笔**直接引用**这一趟，
		//   不再重跑快速档（审计在 `repo commit` 里写「复用 R-xxxx · 指纹」）。
		fmt.Fprintf(stderr, "%s: 门新鲜度闸 ✓ **提交档** —— 可复用 %s · 快速档阻断步 %d 步全 PASS · 指纹 %s 逐字相符（那一趟 %s）\n",
			progName, info.ReuseID, info.Required, short16(curFP), info.ReuseDir)
		return exitOK, info
	}
	// ★ 改1：复用不成立 ⇒ **现跑**（不再在这里拒提交）——
	//   本闸只决定「这一趟能不能跳过重跑」；真正的硬门仍是随后那次快速档（rc≠0 照样不提交）。
	//   三态判词逐态各写（无候选 / 指纹不符 / 该趟有红），审计里也各写各的。
	fmt.Fprintf(stderr, "%s: 门新鲜度闸：本笔**不复用** —— %s\n", progName, info.ReuseNote)
	fmt.Fprintf(stderr, "  档位 **提交档** · 当前工作树指纹 %s · HEAD %s · 必需集 %d 步 · 扫过 %d 趟门跑结果（档位相符 %d 趟）%s\n",
		short16(curFP), curHead, info.Required, info.Scanned, info.StageHits, bestNote(info.Best))
	for _, d := range info.Diffs {
		fmt.Fprintf(stderr, "    · %s\n", d)
	}
	fmt.Fprintf(stderr, "  ⇒ 现跑快速档：`bash %s --fast`（日志落 <TMPDIR>/%s* · 下面直接起跑）\n", gateScriptRel, gateRunPrefix)
	// ★ 改1：`stale_gate_run` 保留为**细节码**（detail · 不再由它退码）：它描述「本笔没有可复用的绿趟」
	//   这一事实，本笔改为现跑；真正的硬门是随后那次快速档（rc≠0 照样不提交）。
	inv.setErr("usage", "stale_gate_run", "本笔无可用绿趟（"+info.ReuseWhy+"）⇒ 现跑快速档")
	if waiveGiven {
		return gateStaleWaiver(root, mode, reason, info.Diffs, stderr), info
	}
	return exitOK, info
}

// gateFreshnessDryRun —— `--dry-run` 档的**只读**判决（提交档）：不跑门、不写盘、**不改干跑的退码**。
// 只为一件事：让「提交档过没过」在零副作用那一态就能看见（不必真提交一次才知道）。
// ★ 输出刻意做成**确定值**（档 / 必需集步数 / 指纹短形 / 差几条）—— 不含趟目录名与趟计数，
//
//	免得「同一判据跑两遍逐字对拍」被时间戳或新趟搅红。
func gateFreshnessDryRun(root string, stdout io.Writer) gateFreshnessInfo {
	info := gateFreshnessInfo{Stage: gateStageCommit}
	curFP, curHead, err := worktreeFingerprint(root)
	if err != nil {
		fmt.Fprintf(stdout, "  门新鲜度 : 提交档 判不了（算不出工作树指纹）⇒ 真跑会退 8（不给结论）\n")
		return info
	}
	info, err = gateFreshnessEvaluate(root, gateStageCommit, curFP, curHead)
	if err != nil {
		fmt.Fprintf(stdout, "  门新鲜度 : 提交档 判不了（%v）⇒ 真跑会退 8（不给结论）\n", err)
		return info
	}
	info.CurHead = curHead
	if info.OK {
		fmt.Fprintf(stdout, "  门新鲜度 : **提交档 ✓ 可复用 %s** —— 快速档阻断步 %d 步全 PASS · 指纹 %s 逐字相符（本笔**不重跑**）\n",
			info.ReuseID, info.Required, short16(curFP))
		fmt.Fprintf(stdout, "             全量档 : 本笔**不要求**（收版门另判：`%s gate check check-freshness-full`）\n", progName)
		return info
	}
	fmt.Fprintf(stdout, "  门新鲜度 : **提交档 ✗ 不复用 ⇒ 真跑会现跑快速档** —— %s\n", info.ReuseNote)
	fmt.Fprintf(stdout, "             读数    : 必需集 %d 步 · 差 %d 条 · 指纹 %s\n",
		info.Required, len(info.Diffs), short16(curFP))
	return info
}

// commitTierCells —— 提交**审计/JSON** 两处的口径格（文案唯一一处）：本笔只过提交档。
//
// 逐字要求（Mr2109 2026-10-28 两档制）：「本笔只过提交档（快速档 N 步），未过全量档」——
// 审计里没有这一句 ⇒ 这笔提交按哪一档放行的就**不可核**（收版档是另一道门：`check-freshness-full`）。
func commitTierCells(info gateFreshnessInfo) (stage, note string) {
	stage = info.Stage
	if stage == "" {
		stage = gateStageCommit
	}
	if info.Required > 0 {
		note = fmt.Sprintf("本笔只过提交档（快速档 %d 步），未过全量档", info.Required)
	} else {
		note = "本笔只过提交档（快速档步数未读到 ⇒ 见屏幕输出/`gate run --fast`），未过全量档"
	}
	return stage, note
}

// gateFreshnessFullGate —— **收版门**（`zerg gate check check-freshness-full` 的判据体；只认 `stage=full`）。
//
// 「收版档：未过不得标版本」—— 全量档的判据**一个字没改**：全链步集全部在场 ＋ 单测步全 PASS ＋ 指纹逐字相符。
// 退码：
//
//	0 有一趟全量档**合格** ⇒ 放行收版；
//	1 有全量档记录但**不合格**（红 / 指纹不符 / 缺步）⇒ 收版档**红**；
//	2 **没有**全量档记录（或判不了 / 旧记录按全量档读后发现凑不齐）⇒ 收版档**不给结论**（不得标版本）。
func gateFreshnessFullGate(stdout, stderr io.Writer) int {
	root := repoRoot()
	if root == "" {
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 收版档不给结论（不会返回 0）\n", progName)
		return 2
	}
	curFP, curHead, err := worktreeFingerprint(root)
	if err != nil {
		fmt.Fprintf(stderr, "收版档 **不给结论**：算不出当前工作树指纹（%v）⇒ 不得标版本\n", err)
		return 2
	}
	info, err := gateFreshnessEvaluate(root, gateStageFull, curFP, curHead)
	if err != nil {
		fmt.Fprintf(stderr, "收版档 **不给结论**：读不回全链步集 / 趟目录（%v）⇒ 不得标版本\n", err)
		return 2
	}
	if info.OK {
		fmt.Fprintf(stdout, "收版档 ✓ **全量档合格**：全链 %d 步全在场 · 单测步 %d 个全 PASS · 指纹 %s 逐字相符（那一趟 %s）\n",
			info.Required, info.Unit, short16(curFP), info.Cand)
		fmt.Fprintf(stdout, "收版档：此趟可标版本（真源：`%s` · stage=full）\n", info.Cand)
		return 0
	}
	fmt.Fprintf(stderr, "收版档 ✗ **不过** —— 当前工作树指纹 %s · HEAD %s\n", short16(curFP), curHead)
	fmt.Fprintf(stderr, "  全量档必需集 %d 步（全链）· 单测步 %d 个 · 扫过 %d 趟门跑结果（档位相符 %d 趟）%s\n",
		info.Required, info.Unit, info.Scanned, info.StageHits, bestNote(info.Best))
	for _, d := range info.Diffs {
		fmt.Fprintf(stderr, "    ✗ %s\n", d)
	}
	fmt.Fprintf(stderr, "  **收版档：未过全量档，不得标版本**（要标版本先跑全链：`%s gate run`）\n", progName)
	if info.StageHits == 0 {
		return 2 // 没有全量档记录 ⇒ 不给结论（不是「红」，是「没跑」）
	}
	return 1
}

// bestNote —— 「最接近的一趟」那一格的尾巴（没有候选时不留）。
func bestNote(dir string) string {
	if dir == "" {
		return ""
	}
	return "；最接近的一趟 " + dir
}

// ── D10（T-PR-15 · 已拍 α）· 部分趟「新鲜度随件」接口 α ─────────────────────────
//
// 病：`writeGateFreshness` 硬前提「目录里已有 `results.tsv`」⇒ 部分趟（只写
// `results-partial.tsv`）写不进 `freshness.json`。口径（**已拍 α**）：另发一枚随件
// `freshness-partial.json`（形状 ⊆ `freshness.json` 并加 `based_on` 基线四格）；写手按
// 「目录里有没有 `results-partial.tsv`」分派（落点见 `gate.go` 的 `recordRunFreshness`）——
// **全量写手 `writeGateFreshness` 一字不动**。α 随件落趟目录（`<TMPDIR>` 下）⇒ 非仓内、非 tracked
// ⇒ **天然不进 `worktreeFingerprint`**（若当仓内件写就会踩 §13.2 那类「写件进指纹」的固定点，
// 与 D12 的 `last-green.json` 同坑）—— 此处显式声明该口径。
const gateFreshnessPartialFile = "freshness-partial.json"

// gateFreshnessPartialRecord —— α 随件：⊆ `freshness.json` 三格 ＋ `based_on` 基线四格。
type gateFreshnessPartialRecord struct {
	Head        string             `json:"head"`
	Fingerprint string             `json:"worktree_fp"`
	At          string             `json:"at"`
	BasedOn     gatePartialBasedOn `json:"based_on"`
}

// writeGateFreshnessPartial —— 部分趟那一路：硬前提放宽为「认 `results.tsv` **或** `results-partial.tsv`」；
// 只写这一枚随件；写不下去**不改**任何退码。
func writeGateFreshnessPartial(dir, root, fp, head string, on gatePartialBasedOn) error {
	if dir == "" || fp == "" {
		return fmt.Errorf("没有可写的趟目录或指纹为空")
	}
	if _, err := os.Stat(filepath.Join(dir, gateResultsTSV)); err != nil {
		if _, err2 := os.Stat(filepath.Join(dir, gateResultsPartialTSV)); err2 != nil {
			return fmt.Errorf("目录里既没有 %s 也没有 %s ⇒ 不是一趟", gateResultsTSV, gateResultsPartialTSV)
		}
	}
	rec := gateFreshnessPartialRecord{
		Head: head, Fingerprint: fp, At: time.Now().Format(time.RFC3339), BasedOn: on,
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, gateFreshnessPartialFile), append(body, '\n'), 0o644)
}

// readGateFreshnessPartial —— 只读随件（读不到 ⇒ err；D19 的「同基线最近快照」选择要用）。
func readGateFreshnessPartial(dir string) (gateFreshnessPartialRecord, error) {
	var rec gateFreshnessPartialRecord
	b, err := os.ReadFile(filepath.Join(dir, gateFreshnessPartialFile))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// ── D12（T-PR-17）· `last-green.json`：最近一趟全绿持久化 ＋ 固定点治法② ─────────────
//
// 落点（**治法②**）：**git-ignored 子目录** `scripts/gates/seal/.runtime/` ＋ `worktreeFingerprint`
// 里**精确排除**（双保险 —— 与章账 `sealLedgerDefaultRel` 同坑同治）。为什么必须治：
// 「记着指纹的件」若进指纹 ⇒ 每写一次整树指纹就变、刚盖的章全 stale ⇒ 固定点不可达。
// ★ 「全绿」取**本机制口径**（与 P2 一致）：`FAIL==0 && BLOCKED==0 && REPORT==0`
//
//	—— 与旧退码口径（`gateResultsExitCode`：REPORT 不影响退码）**不同**，此处按已拍取严。
//
// ★ 写纪律：**全绿才写、红不覆盖** —— 只在全绿成立时覆盖写；非全绿一律不动已存的那一枚。
const lastGreenRel = "scripts/gates/seal/.runtime/last-green.json"

type gateLastGreenRecord struct {
	Schema       string `json:"schema"`
	Dir          string `json:"dir"`
	Head         string `json:"head"`
	Fingerprint  string `json:"worktree_fp"`
	At           string `json:"at"`
	ResultsMtime string `json:"results_mtime"`
	Steps        int    `json:"steps"`
	Exit         int    `json:"exit"`
}

// gateRunAllGreen —— 本机制口径的「全绿」：FAIL / BLOCKED / REPORT 三者皆 0。
func gateRunAllGreen(counts map[string]int) bool {
	return counts["FAIL"] == 0 && counts["BLOCKED"] == 0 && counts["REPORT"] == 0
}

// writeGateLastGreen —— **全绿才写**（调用方只在全绿时调；红不覆盖）；写不下去只出 err（不改退码）。
func writeGateLastGreen(root, dir, head, fp string, steps, exit int) error {
	if root == "" || dir == "" {
		return fmt.Errorf("没有可写的仓根或趟目录")
	}
	st, err := os.Stat(filepath.Join(dir, gateResultsTSV))
	if err != nil {
		return fmt.Errorf("目录里没有 %s ⇒ 不是一趟全量", gateResultsTSV)
	}
	rec := gateLastGreenRecord{
		Schema: "gate-last-green/1", Dir: dir, Head: head, Fingerprint: fp,
		At: time.Now().Format(time.RFC3339), ResultsMtime: st.ModTime().Format(time.RFC3339),
		Steps: steps, Exit: exit,
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	p := filepath.Join(root, lastGreenRel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, append(body, '\n'), 0o644)
}

// readGateLastGreen —— 只读（读不到 ⇒ err；部分趟引用上趟全绿时**优先读**它 —— §13.2 读面）。
func readGateLastGreen(root string) (gateLastGreenRecord, error) {
	var rec gateLastGreenRecord
	b, err := os.ReadFile(filepath.Join(root, lastGreenRel))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}
