package main

import (
	"errors"
	"fmt"
	"strings"
)

// taskStep —— 复合任务里的一步。
type taskStep struct {
	N        int    `json:"n"`              // 步号，从 1 起，正整数且唯一
	Kind     string `json:"kind,omitempty"` // 步类型前缀（do/check/done · 服务端老件才有）
	Text     string `json:"text,omitempty"` // ★ 兼容服务端老件：老 steps 只有 kind/text、无 n/do
	Do       string `json:"do"`             // 这一步做什么（一句）
	Check    string `json:"check"`          // 怎么验（一条可直接照抄的命令）
	Done     bool   `json:"done"`
	Evidence string `json:"evidence,omitempty"` // 步级证据（`task step done` 存 · §17 第四片）
}

// taskStepsDoc —— 任务件的「步清单」部分（可嵌进任务 JSON）。
type taskStepsDoc struct {
	Acceptance   []string      `json:"acceptance"` // 父验收集合（拆子任务时逐条不变）
	Steps        []taskStep    `json:"steps"`
	SplitAllowed bool          `json:"split_allowed"`
	MaxDepth     int           `json:"max_depth"` // 0 ⇒ 默认 2
	Depth        int           `json:"depth"`     // 本件在拆分树里的深度（根=0）
	Mapping      map[int][]int `json:"mapping"`   // acceptance 下标 → 覆盖它的步号
}

// taskStepsValidate —— 步清单自洽性校验。
// 四条约束（对应设计稿 §17 的可机检判断）：
//   - 步清单非空
//   - N 从 1 起、严格递增、无重复
//   - 每步 Do、Check 去空白后不得为空
//   - MaxDepth 为 0 视为 2；Depth > MaxDepth 报错（防无限递归）
func taskStepsValidate(d taskStepsDoc) error {
	if len(d.Steps) == 0 {
		return errors.New("task step list is empty")
	}
	seen := map[int]bool{}
	for i, s := range d.Steps {
		if s.N < 1 {
			return errors.New(fmt.Sprintf("step %d has invalid N: %d (must be >= 1)", i+1, s.N))
		}
		if seen[s.N] {
			return errors.New(fmt.Sprintf("duplicate step N: %d", s.N))
		}
		seen[s.N] = true
		if strings.TrimSpace(s.Do) == "" {
			return errors.New(fmt.Sprintf("step %d (N=%d) has empty Do", i+1, s.N))
		}
		if strings.TrimSpace(s.Check) == "" {
			return errors.New(fmt.Sprintf("step %d (N=%d) has empty Check", i+1, s.N))
		}
	}
	maxDepth := d.MaxDepth
	if maxDepth == 0 {
		maxDepth = 2
	}
	if d.Depth > maxDepth {
		return errors.New(fmt.Sprintf("step depth %d exceeds maxDepth %d (recursion cap)", d.Depth, maxDepth))
	}
	return nil
}

// taskStepsNoShrink —— 「只许拆不许减」：子任务的父验收集合必须逐条包含父验收。
func taskStepsNoShrink(parent, child taskStepsDoc) error {
	for _, pa := range parent.Acceptance {
		found := false
		for _, ca := range child.Acceptance {
			if strings.TrimSpace(pa) == strings.TrimSpace(ca) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("子任务少了父验收：%q（只许拆、不许减）", pa)
		}
	}
	return nil
}

// taskStepsCoverage —— 每个验收下标都必须至少映射到一步，且步号真实存在。
func taskStepsCoverage(d taskStepsDoc) error {
	if d.Mapping == nil {
		return errors.New("mapping is nil")
	}
	stepSet := map[int]bool{}
	for _, s := range d.Steps {
		stepSet[s.N] = true
	}
	for idx := 0; idx < len(d.Acceptance); idx++ {
		steps, ok := d.Mapping[idx]
		if !ok {
			return errors.New(fmt.Sprintf("acceptance %d (%q) is not present in mapping", idx, d.Acceptance[idx]))
		}
		if len(steps) == 0 {
			return errors.New(fmt.Sprintf("acceptance %d (%q) is covered by no step", idx, d.Acceptance[idx]))
		}
		for _, n := range steps {
			if !stepSet[n] {
				return errors.New(fmt.Sprintf("acceptance %d (%q) maps to nonexistent step N=%d", idx, d.Acceptance[idx], n))
			}
		}
	}
	return nil
}
