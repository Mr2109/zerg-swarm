package main

// affected_ratchet.go — affected-map 棘轮（q17 · GAP-20261101-11）。
//
// 基线在 scripts/gates/affected-map-baseline.json（仓内，随评审走），**只许变好**：
//   U1 未声明脚本件数 > undeclared_max     ⇒ 红（新增未声明件必须补映射）
//   U2 声明条目数 < files_min              ⇒ 红（有映射条目被删）
//   U3 steps 合计 < steps_min              ⇒ 红（有步映射被删）
//   U4 无条目步数 > steps_uncovered_max    ⇒ 红（新增步没接进映射 ⇒ 改到实现件时不跑该判据）
//   U5 15 步去向声明失准                    ⇒ 红（A 类没真抽到件 / B 类缺 inline 或理由 / 声明被现读反驳）
//
// 口径（U4）：**现算**，不读表里 `_closure_edges.steps_uncovered` 的自述 ——
//   无条目步 = `faces` 里出现过的步名 − `files[].steps` 点到过的步名 − **合格 inline 声明**。
//   自述与现算不一致本身就是「表不可信」，但那是 ④ᐟ 新鲜度的活；棘轮只认现算读数。
//   steps 元素读不出步名 ⇒ **判不了**（rc=2，不拿半份读数冒充全量）。
//
// 口径（U5 · GAP-20261101-11）：剩 15 步分两类，棘轮**同时认**，两类都"有牙"：
//   A 类（表里 kind="A" + impl）：必须真抽到件 —— 该件盘上真在，且 files[] 里真有一条
//     `via` 属派生档（closure:1 / closure_cli:1 / closure_exec）、`pattern` 恰为该件、`step`
//     恰为该步的条目。空口声明（件不在 / 没有那条边 / 边指着别的件）⇒ 红。
//   B 类（表里 kind="B" + inline:true + reason）：必须 `inline` 显式为 true、理由非空，
//     且该步**没有**派生边（弱证据不许盖强证据：一旦推导出件，就该改成 A）。
//   ⇒ inline 不是免检章：它只允许「确实没有唯一实现件」的那些步扣 U4，且可被现读反驳。
//   声明缺行 / kind 不是 A/B / 步名不在 faces（幽灵声明）⇒ 红。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type afmRatchetBase struct {
	UndeclaredMax     int  `json:"undeclared_max"`
	FilesMin          int  `json:"files_min"`
	StepsMin          int  `json:"steps_min"`
	StepsUncoveredMax *int `json:"steps_uncovered_max"` // nil ⇒ 老基线，还没量到这一档（不拦，也不假装量过）
}

// afmRatchetDeclRow —— `_unmapped_steps.steps[]` 的一条（GAP-20261101-11）。
// `Inline` 用指针：缺字段（nil）与 `false` 都**不是**合格声明，✗ 不许靠零值蒙过。
type afmRatchetDeclRow struct {
	Step   string `json:"step"`
	Kind   string `json:"kind"`
	Inline *bool  `json:"inline"`
	Reason string `json:"reason"`
	Impl   string `json:"impl"`
}

type afmRatchetLive struct {
	Undeclared struct {
		Count int `json:"count"`
	} `json:"undeclared"`
	Faces map[string][]string `json:"faces"`
	Files []struct {
		Pattern string            `json:"pattern"`
		Steps   []json.RawMessage `json:"steps"`
	} `json:"files"`
	Unmapped struct {
		Steps          []afmRatchetDeclRow `json:"steps"`
		SkippedMissing []string            `json:"skipped_missing"`
	} `json:"_unmapped_steps"`
}

// afmRatchetStepName — 一个 steps 元素 → 步名（affected-map/2 是对象，旧形是字符串）。
func afmRatchetStepName(raw json.RawMessage) (string, bool) {
	n, _, ok := afmRatchetStepVia(raw)
	return n, ok
}

// afmRatchetStepVia — 一个 steps 元素 → (步名, via)。via 缺省 = "direct"（老形只有步名）。
func afmRatchetStepVia(raw json.RawMessage) (string, string, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return "", "", false
		}
		return s, "direct", true
	}
	var o struct {
		Step string `json:"step"`
		Via  string `json:"via"`
	}
	if err := json.Unmarshal(raw, &o); err == nil && o.Step != "" {
		via := o.Via
		if via == "" {
			via = "direct"
		}
		return o.Step, via, true
	}
	return "", "", false
}

// afmRatchetDerivedVia — 派生档（机械推出来的边）；direct 是现规则直接点到，另算。
func afmRatchetDerivedVia(via string) bool { return strings.HasPrefix(via, "closure") }

// afmRatchetInlineRowOK — B 类声明自洽（kind=B · inline 显式 true · 理由非空）。根无关。
// ★ 只判"声明这行写没写全"，不判它是否被现读反驳（那要 root，见 afmRatchetDeclAudit）。
func afmRatchetInlineRowOK(row afmRatchetDeclRow) bool {
	return row.Kind == "B" && row.Inline != nil && *row.Inline && strings.TrimSpace(row.Reason) != ""
}

// afmRatchetUncovered — 无条目步（排序 · 去重）。
// 第二返回值 = 读不出步名的 steps 元素个数（>0 ⇒ 判不了，✗ 不静默少算）。
// ★ 扣减只认**自洽的 B 类声明**：kind=B + inline:true + 理由非空。A 类不扣（A 靠真边进 files[]）。
func afmRatchetUncovered(live afmRatchetLive) ([]string, int) {
	named := map[string]bool{}
	skipped := 0
	for _, f := range live.Files {
		for _, raw := range f.Steps {
			if n, ok := afmRatchetStepName(raw); ok {
				named[n] = true
			} else {
				skipped++
			}
		}
	}
	inline := map[string]bool{}
	for _, row := range live.Unmapped.Steps {
		if afmRatchetInlineRowOK(row) {
			inline[row.Step] = true
		}
	}
	seen := map[string]bool{}
	out := []string{}
	for _, names := range live.Faces {
		for _, n := range names {
			if n == "" || named[n] || inline[n] || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, skipped
}

// afmRatchetDeclAudit — U5 现读审计（两类同时认）。返回 (A 条数, B 条数, 失准行)。
// A 类：impl 盘上真在 ＋ 有一条 pattern==impl 且 via 属派生档、step 恰为该步的条目。
// B 类：inline:true ＋ 理由非空 ＋ 该步没有派生边（弱证据不许盖强证据）。
// 步名不在 faces（幽灵声明）、kind 非 A/B、同一步重复声明 ⇒ 失准。
func afmRatchetDeclAudit(root string, live afmRatchetLive) (int, int, []string) {
	inFaces := map[string]bool{}
	for _, names := range live.Faces {
		for _, n := range names {
			inFaces[n] = true
		}
	}
	// step → {"via\x00pattern"}
	derived := map[string]map[string]bool{}
	for _, f := range live.Files {
		for _, raw := range f.Steps {
			n, via, ok := afmRatchetStepVia(raw)
			if !ok || !afmRatchetDerivedVia(via) {
				continue
			}
			if derived[n] == nil {
				derived[n] = map[string]bool{}
			}
			derived[n][via+"\x00"+f.Pattern] = true
		}
	}
	aN, bN := 0, 0
	bad := []string{}
	seen := map[string]bool{}
	// ★ 声明步在步表查无 = 声明已过期（改名/删步）⇒ 红；✗ 静默漂移（U4 计数会少算这一条的意义）。
	for _, s := range live.Unmapped.SkippedMissing {
		bad = append(bad, "声明步在步表查无（已改名/已删 ⇒ 改 afmStepDecls）：「"+s+"」")
	}
	for _, row := range live.Unmapped.Steps {
		if row.Step == "" {
			bad = append(bad, "声明缺 step 名")
			continue
		}
		if seen[row.Step] {
			bad = append(bad, "同一步重复声明（✗ 两条口径）：「"+row.Step+"」")
			continue
		}
		seen[row.Step] = true
		if !inFaces[row.Step] {
			bad = append(bad, "声明的步不在 faces（幽灵声明）：「"+row.Step+"」")
			continue
		}
		switch row.Kind {
		case "A":
			aN++
			if strings.TrimSpace(row.Impl) == "" {
				bad = append(bad, "A 类声明缺 impl：「"+row.Step+"」")
				continue
			}
			if !afmIsFile(filepath.Join(root, filepath.FromSlash(row.Impl))) {
				bad = append(bad, "A 类声明的件盘上查无（✗ 空口声明）：「"+row.Step+"」→ "+row.Impl)
				continue
			}
			hit := false
			for k := range derived[row.Step] {
				if _, pat, okc := strings.Cut(k, "\x00"); okc && pat == row.Impl {
					hit = true
					break
				}
			}
			if !hit {
				bad = append(bad, "A 类声明没抽到真边（files[] 里该步没有指向该件的派生条目）：「"+row.Step+"」→ "+row.Impl)
				continue
			}
		case "B":
			bN++
			if row.Inline == nil || !*row.Inline {
				bad = append(bad, "B 类声明缺 inline: true：「"+row.Step+"」")
				continue
			}
			if strings.TrimSpace(row.Reason) == "" {
				bad = append(bad, "B 类声明理由为空（inline 不是免检章）：「"+row.Step+"」")
				continue
			}
			if len(derived[row.Step]) > 0 {
				bad = append(bad, "B 类声明被现读反驳：该步已有派生边（弱证据不许盖强证据 ⇒ 改 A）：「"+row.Step+"」")
				continue
			}
		default:
			bad = append(bad, "声明的 kind 不是 A/B：「"+row.Step+"」")
		}
	}
	sort.Strings(bad)
	return aN, bN, bad
}

// afmRatchetCheck — 0 通过 / 1 红 / 2 判不了（无基线 ⇒ 0，首次上线前不拦）。
func afmRatchetCheck(stdout, stderr io.Writer, root, mapPath string) int {
	basePath := filepath.Join(root, pathScriptsGates, "affected-map-baseline.json")
	bb, err := os.ReadFile(basePath)
	if err != nil {
		return 0
	}
	var base afmRatchetBase
	if err := json.Unmarshal(bb, &base); err != nil {
		fmt.Fprintf(stderr, "✗ 棘轮基线解析失败（%s）：%v ⇒ 判不了\n", basePath, err)
		return 2
	}
	livePath := mapPath
	if livePath == "" {
		livePath = filepath.Join(root, afmMapDefault)
	}
	lb, err := os.ReadFile(livePath)
	if err != nil {
		fmt.Fprintf(stderr, "✗ 声明表读不到（%s）：%v ⇒ 判不了\n", livePath, err)
		return 2
	}
	var live afmRatchetLive
	if err := json.Unmarshal(lb, &live); err != nil {
		fmt.Fprintf(stderr, "✗ 声明表解析失败：%v ⇒ 判不了\n", err)
		return 2
	}
	steps := 0
	for _, f := range live.Files {
		steps += len(f.Steps)
	}
	uncovered, skipped := afmRatchetUncovered(live)
	aN, bN, declBad := afmRatchetDeclAudit(root, live)
	rc := 0
	if base.UndeclaredMax > 0 && live.Undeclared.Count > base.UndeclaredMax {
		fmt.Fprintf(stderr, "✗ U1 未声明脚本件 %d > 上限 %d ⇒ 新增未声明件必须补映射（棘轮只许变好）\n", live.Undeclared.Count, base.UndeclaredMax)
		rc = 1
	}
	if base.FilesMin > 0 && len(live.Files) < base.FilesMin {
		fmt.Fprintf(stderr, "✗ U2 声明条目 %d < 下限 %d ⇒ 有映射条目被删（棘轮只许变好）\n", len(live.Files), base.FilesMin)
		rc = 1
	}
	if base.StepsMin > 0 && steps < base.StepsMin {
		fmt.Fprintf(stderr, "✗ U3 steps 合计 %d < 下限 %d ⇒ 有步映射被删（棘轮只许变好）\n", steps, base.StepsMin)
		rc = 1
	}
	if base.StepsUncoveredMax != nil && len(uncovered) > *base.StepsUncoveredMax {
		head := uncovered
		if len(head) > 5 {
			head = head[:5]
		}
		fmt.Fprintf(stderr, "✗ U4 无条目步 %d > 上限 %d ⇒ 新增步没接进映射（首 5 条：%v · 棘轮只许变好）\n",
			len(uncovered), *base.StepsUncoveredMax, head)
		rc = 1
	}
	if len(declBad) > 0 {
		head := declBad
		if len(head) > 5 {
			head = head[:5]
		}
		fmt.Fprintf(stderr, "✗ U5 15 步去向声明失准 %d 条（A 必须真抽到件 · B 必须 inline + 理由 · 弱证据不许盖强证据）：%v\n",
			len(declBad), head)
		rc = 1
	}
	u4 := "未登记"
	if base.StepsUncoveredMax != nil {
		u4 = fmt.Sprintf("%d ≤ %d", len(uncovered), *base.StepsUncoveredMax)
	}
	if rc == 0 && skipped > 0 {
		fmt.Fprintf(stderr, "✗ U4 判不了：%d 个 steps 元素读不出步名 ⇒ 无条目步读数不完整（不拿半份读数冒充全量）\n", skipped)
		return 2
	}
	if rc == 0 {
		fmt.Fprintf(stdout, "✓ 棘轮：未声明 %d ≤ %d · 条目 %d ≥ %d · steps %d ≥ %d · 无条目步 %s · 声明 A %d / B %d（inline 理由齐 · 全部真抽到件/真无件）\n",
			live.Undeclared.Count, base.UndeclaredMax, len(live.Files), base.FilesMin,
			steps, base.StepsMin, u4, aN, bN)
	}
	return rc
}
