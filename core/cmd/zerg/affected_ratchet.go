package main

// affected_ratchet.go — affected-map 棘轮（q17 · GAP-20261101-11）。
//
// 基线在 scripts/gates/affected-map-baseline.json（仓内，随评审走），**只许变好**：
//   U1 未声明脚本件数 > undeclared_max ⇒ 红（新增未声明件必须补映射）
//   U2 声明条目数 < files_min        ⇒ 红（有映射条目被删）
//   U3 steps 合计 < steps_min        ⇒ 红（有步映射被删）
//
// 为什么单独一件：主件 check_affected_map.go 已经 2700+ 行，判据面再并进去只会更难审。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type afmRatchetBase struct {
	UndeclaredMax int `json:"undeclared_max"`
	FilesMin      int `json:"files_min"`
	StepsMin      int `json:"steps_min"`
}

type afmRatchetLive struct {
	Undeclared struct {
		Count int `json:"count"`
	} `json:"undeclared"`
	Files []struct {
		Steps []json.RawMessage `json:"steps"`
	} `json:"files"`
}

// afmRatchetCheck — 0 通过 / 1 红 / 2 判不了（没有基线也算判不了？不 —— 无基线 ⇒ 0，首次上线前不拦）。
func afmRatchetCheck(stdout, stderr io.Writer, root string) int {
	basePath := filepath.Join(root, "scripts", "gates", "affected-map-baseline.json")
	bb, err := os.ReadFile(basePath)
	if err != nil {
		return 0
	}
	var base afmRatchetBase
	if err := json.Unmarshal(bb, &base); err != nil {
		fmt.Fprintf(stderr, "✗ 棘轮基线解析失败（%s）：%v ⇒ 判不了\n", basePath, err)
		return 2
	}
	livePath := filepath.Join(root, afmMapDefault)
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
	if rc == 0 {
		fmt.Fprintf(stdout, "✓ 棘轮：未声明 %d ≤ %d · 条目 %d ≥ %d · steps %d ≥ %d\n",
			live.Undeclared.Count, base.UndeclaredMax, len(live.Files), base.FilesMin, steps, base.StepsMin)
	}
	return rc
}
