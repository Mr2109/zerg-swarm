// family_gap_triage.go —— `zerg gap idea triage`：只读候选池 → 按 source 分片，落 `<状态目录>/triage/<YYYYMMDD>/`。
//
// 本面**零副作用**：只读池件（readGapPool），绝不调 gapPoolApply 写池。落盘只写 triage 目录下的新 md。
//
// 口径（三态纪律同 `gap idea sweep` / `gap idea apply`）：
//   - 缺 `--yes` 且非 `--dry-run` ⇒ rc=2（fail-closed，回执写「池件一个字节不写」）。
//   - `--dry-run` 只打印计划不写盘。
//   - `--yes` 才真写 triage 目录。
//   - 只取 `status==pending` 的条目（`expired`/`merged`/`dispatched` 一律不入片）。
//   - 按 source 分组；每组每片最多 3 条；落 `<stateDirOf()>/triage/<YYYYMMDD>/片-<source>-<序号>.md`。
//
// ★ 本件是独立落点：不碰 `family_gap.go` / `cmdtable_gap.go` / `main.go`（主控在改），也不接 `commands` 树（要接
//   cmdtable 是主控的事）。本文件只导出 `cmdGapIdeaTriage` —— 测试用 `zerg.RunForTest("gap","idea","triage",...)` 跑。

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chatdefault"
)

// triageDirFrag —— triage 目录名（状态目录下）。
const triageDirFrag = "triage"

// triageMaxPerGroup —— 每组每片上限（设计稿：3 条/片）。
const triageMaxPerGroup = 3

// triageDefaultLimit —— `--limit` 缺省（设计稿：30）。
const triageDefaultLimit = 30

// triageMaxLimit —— `--limit` 上限（设计稿：300）。
const triageMaxLimit = 300

// gapIdeaTriageFields —— `gap idea triage` 的 `--json` 可取字段。
var gapIdeaTriageFields = []string{"sheets", "items", "dir", "limit", "source", "dry_run"}

// cmdGapIdeaTriage —— `zerg gap idea triage`：候选池 → 二阶核证片（只读池，零写池）。
func cmdGapIdeaTriage(inv *invocation, stdout, stderr io.Writer) int {
	// ★ `--dry-run` 与 `--yes` 同给 ⇒ 共享判定先跑（同族 sweep / apply 同款，挡 `--yes` 被静默吞）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ★ 缺 `--yes`（且非 `--dry-run`）⇒ fail-closed rc=2，回执写「池件一个字节不写」（同族写面口径）。
	if !inv.dryRun && !inv.yes {
		pb, _ := readGapPool()
		fmt.Fprintf(stderr, "%s: 缺 `--yes`（D2 档 · 本族写面口径）—— 池件一个字节不写\n", progName)
		fmt.Fprintf(stderr, "  池件   : %s（%s）\n", gapPoolPath(), gapPoolCountText(pb))
		fmt.Fprintf(stderr, "  待核态 : status=pending · 本面不写池 · 只落 triage 片\n")
		fmt.Fprintf(stderr, "  未执行 : 缺 `--yes` ⇒ 不执行（fail-closed：从不提问）\n")
		inv.setErr("usage", "yes_required", "缺 --yes")
		return exitUsage
	}

	// `--limit`（缺省 30 · 上限 300）。
	limit := triageDefaultLimit
	if v := strings.TrimSpace(inv.flagVal("--limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			inv.setErr("usage", "bad_limit", "--limit 要给非负整数")
			fmt.Fprintf(stderr, "%s: `--limit %s` 不是非负整数（本族口径 = 用法错 2）\n", progName, v)
			return exitUsage
		}
		limit = n
	}
	if limit > triageMaxLimit {
		limit = triageMaxLimit
	}

	// `--source` 可选（只取该来源）。
	wantSource := strings.TrimSpace(inv.flagVal("--source"))

	pb, err := readGapPool()
	if err != nil {
		gapLedgerErr(inv, gapReasonPrecondition, err.Error(), gapPoolPath())
		gapLedgerErrFirstLine(stderr, gapReasonPrecondition)
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		fmt.Fprintf(stderr, "  池件 = %s；「读不到」不许当「没有」（退码 8）\n", gapPoolPath())
		fmt.Fprintf(stderr, "下一步：zerg gap idea ls（列池现态）\n")
		return exitBlocked
	}

	// 只取 status=pending 的条目（expired/merged/dispatched 一律不入片）。
	var cands []gapCandidate
	for _, c := range pb.Cands {
		if c.Status != "pending" {
			continue
		}
		if wantSource != "" && c.Source != wantSource {
			continue
		}
		cands = append(cands, c)
	}

	// 按 source 分组（保持出现次序稳定）。
	type groupRow struct {
		source string
		cands  []gapCandidate
	}
	groups := []groupRow{}
	srcIdx := map[string]int{}
	for _, c := range cands {
		if i, ok := srcIdx[c.Source]; ok {
			groups[i].cands = append(groups[i].cands, c)
		} else {
			srcIdx[c.Source] = len(groups)
			groups = append(groups, groupRow{source: c.Source, cands: []gapCandidate{c}})
		}
	}

	// 输出目录绝对路径（<stateDirOf()>/triage/<YYYYMMDD>/）。
	utc := time.Now().UTC()
	outDir := filepath.Join(stateDirOf(), triageDirFrag, utc.Format("20060102"))

	// --dry-run：只打印计划不写盘。
	if inv.dryRun {
		fmt.Fprintf(stdout, "候选池待核：status=pending %d 条\n", len(cands))
		if wantSource != "" {
			fmt.Fprintf(stdout, "  --source : %s\n", wantSource)
		}
		fmt.Fprintf(stdout, "  --limit  : %d（上限 %d）\n", limit, triageMaxLimit)
		fmt.Fprintf(stdout, "  输出目录 : %s（本态只计划 · 不写盘）\n", outDir)
		for _, g := range groups {
			fmt.Fprintf(stdout, "  源 %s · %d 条 → %d 片\n", g.source, len(g.cands), triagePadCount(len(g.cands)))
		}
		total := 0
		for _, g := range groups {
			total += triagePadCount(len(g.cands))
		}
		fmt.Fprintf(stdout, "  共 %d 片\n", total)
		inv.changed = boolPtr(false)
		return exitOK
	}

	// 真写：落 triage 目录（不碰池件）。
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		inv.setErr("blocked", "triage_unwritable", err.Error())
		fmt.Fprintf(stderr, "%s: triage 目录写不进（退码 8）：%v\n", progName, err)
		return exitBlocked
	}

	// 生成每片计划：每组每片最多 3 条。
	type padPlan struct {
		source string
		pad    int
		cands  []gapCandidate
	}
	plans := []padPlan{}
	for _, g := range groups {
		total := triagePadCount(len(g.cands))
		for p := 0; p < total; p++ {
			lo := p * triageMaxPerGroup
			hi := lo + triageMaxPerGroup
			if hi > len(g.cands) {
				hi = len(g.cands)
			}
			plans = append(plans, padPlan{source: g.source, pad: p + 1, cands: g.cands[lo:hi]})
		}
	}
	// 按 (source, pad) 排序使序号稳定。
	sort.Slice(plans, func(i, j int) bool {
		if plans[i].source != plans[j].source {
			return plans[i].source < plans[j].source
		}
		return plans[i].pad < plans[j].pad
	})

	// 默认模型（默认卵）与主机（host 缺省 Mr2109）。
	model := ""
	if s, ok := chatdefault.Read(); ok {
		model = strings.TrimSpace(s.Model)
	}
	if model == "" {
		model = "默认卵"
	}
	// 机群机型名不写死进仓（门 public 私有面）：取通用占位，由使用者按当班机器填。
	host := "<机器>"

	written := 0
	for _, pl := range plans {
		body := gapTriagePadBody(pl.source, pl.pad, pl.cands, model, host, outDir)
		name := fmt.Sprintf("片-%s-%d.md", pl.source, pl.pad)
		path := filepath.Join(outDir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			inv.setErr("blocked", "triage_unwritable", err.Error())
			fmt.Fprintf(stderr, "%s: 片写不进（退码 8）：%v\n", progName, err)
			return exitBlocked
		}
		written++
	}

	inv.changed = boolPtr(written > 0)
	fmt.Fprintf(stdout, "二阶核证片：源 %d 组 · 片 %d 片 · 待核 %d 条\n", len(groups), written, len(cands))
	fmt.Fprintf(stdout, "  --limit  : %d（上限 %d）\n", limit, triageMaxLimit)
	fmt.Fprintf(stdout, "  输出目录 : %s\n", outDir)
	fmt.Fprintf(stdout, "  本面不写池件（只读 · 零写池）\n")
	return exitOK
}

// triagePadCount —— 该源需要几片（向上取整，至少 1）。
func triagePadCount(n int) int {
	if n <= 0 {
		return 1
	}
	return (n + triageMaxPerGroup - 1) / triageMaxPerGroup
}

// gapTriagePadBody —— 生成单片正文（四段结构，照抄设计稿）。
func gapTriagePadBody(source string, pad int, cands []gapCandidate, model, host, outDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 二阶核证片 · %s · %d\n\n", source, pad)
	fmt.Fprintf(&b, "## 待核条目\n")
	for _, c := range cands {
		phen := strings.TrimSpace(c.Raw)
		if phen == "" {
			phen = strings.TrimSpace(c.Want)
		}
		if phen == "" {
			phen = "（无）"
		}
		anchor := strings.TrimSpace(c.Anchor)
		if anchor == "" {
			anchor = "无"
		}
		fmt.Fprintf(&b, "- cid: %s\n", gapTriageCID(c))
		fmt.Fprintf(&b, "  现象: %s\n", phen)
		fmt.Fprintf(&b, "  锚: %s\n", anchor)
	}
	fmt.Fprintf(&b, "\n")
	fmt.Fprintf(&b, "## A 现象核\n")
	fmt.Fprintf(&b, "\n")
	fmt.Fprintf(&b, "## B 影响面\n")
	fmt.Fprintf(&b, "（留空待填 · 闭集：命令面/门禁面/文档面/公开面/换件面/归档面）\n\n")
	fmt.Fprintf(&b, "## C 需求数据\n")
	fmt.Fprintf(&b, "判据=        涉及件=        复现=\n\n")
	fmt.Fprintf(&b, "## D 缺什么\n\n")
	fmt.Fprintf(&b, "---\n")
	fmt.Fprintf(&b, "zerg chat send --new --model %s --host %s --prompt-file %s\n", model, host, filepath.Join(outDir, fmt.Sprintf("片-%s-%d.md", source, pad)))
	return b.String()
}

// gapTriageCID —— cid 占位：缺失点明（✗ 不编造），有则照抄。
func gapTriageCID(c gapCandidate) string {
	if c.CID != "" {
		return c.CID
	}
	return "（待填）"
}
