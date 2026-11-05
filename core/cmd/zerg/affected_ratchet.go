package main

// affected_ratchet.go — affected-map 棘轮（q17 · GAP-20261101-11）。
//
// 基线在 scripts/gates/affected-map-baseline.json（仓内，随评审走），**只许变好**：
//   U1 未声明脚本件数 > undeclared_max     ⇒ 红（新增未声明件必须补映射）
//   U2 声明条目数 < files_min              ⇒ 红（有映射条目被删）
//   U3 steps 合计 < steps_min              ⇒ 红（有步映射被删）
//   U4 无条目步数 > steps_uncovered_max    ⇒ 红（新增步没接进映射 ⇒ 改到实现件时不跑该判据）
//
// 口径（U4）：**现算**，不读表里 `_closure_edges.steps_uncovered` 的自述 ——
//   无条目步 = `faces` 里出现过的步名 − `files[].steps` 点到过的步名。
//   自述与现算不一致本身就是「表不可信」，但那是 ④ᐟ 新鲜度的活；棘轮只认现算读数。
//   steps 元素读不出步名 ⇒ **判不了**（rc=2，不拿半份读数冒充全量）。
//
// 为什么单独一件：主件 check_affected_map.go 已经 2700+ 行，判据面再并进去只会更难审。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

type afmRatchetBase struct {
	UndeclaredMax     int  `json:"undeclared_max"`
	FilesMin          int  `json:"files_min"`
	StepsMin          int  `json:"steps_min"`
	StepsUncoveredMax *int `json:"steps_uncovered_max"` // nil ⇒ 老基线，还没量到这一档（不拦，也不假装量过）
}

type afmRatchetLive struct {
	Undeclared struct {
		Count int `json:"count"`
	} `json:"undeclared"`
	Faces map[string][]string `json:"faces"`
	Files []struct {
		Steps []json.RawMessage `json:"steps"`
	} `json:"files"`
}

// afmRatchetStepName — 一个 steps 元素 → 步名（affected-map/2 是对象，旧形是字符串）。
func afmRatchetStepName(raw json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return "", false
		}
		return s, true
	}
	var o struct {
		Step string `json:"step"`
	}
	if err := json.Unmarshal(raw, &o); err == nil && o.Step != "" {
		return o.Step, true
	}
	return "", false
}

// afmRatchetUncovered — 无条目步（排序 · 去重）。
// 第二返回值 = 读不出步名的 steps 元素个数（>0 ⇒ 判不了，✗ 不静默少算）。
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
	seen := map[string]bool{}
	out := []string{}
	for _, names := range live.Faces {
		for _, n := range names {
			if n == "" || named[n] || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, skipped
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
	u4 := "未登记"
	if base.StepsUncoveredMax != nil {
		u4 = fmt.Sprintf("%d ≤ %d", len(uncovered), *base.StepsUncoveredMax)
	}
	if rc == 0 && skipped > 0 {
		fmt.Fprintf(stderr, "✗ U4 判不了：%d 个 steps 元素读不出步名 ⇒ 无条目步读数不完整（不拿半份读数冒充全量）\n", skipped)
		return 2
	}
	if rc == 0 {
		fmt.Fprintf(stdout, "✓ 棘轮：未声明 %d ≤ %d · 条目 %d ≥ %d · steps %d ≥ %d · 无条目步 %s\n",
			live.Undeclared.Count, base.UndeclaredMax, len(live.Files), base.FilesMin,
			steps, base.StepsMin, u4)
	}
	return rc
}
