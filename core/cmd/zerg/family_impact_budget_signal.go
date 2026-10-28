// family_impact_budget_signal.go —— `B4` 预算面的**机读行**（降级可观测的机读口）。
//
// 为什么单独一件：`family_impact_budget.go` 是**读契约件**的那一件（它的每一个 json tag 都必须是
// 契约件里的键 —— 由 `TestImpactBudget_ContractKeysMatchImplementation` 逐字钉住）。本件恰好相反：
// 它是**输出形状**（给人读的预算块旁边那一行 JSON），键集由本件自己定义 ⇒ 两件事分开放，判据
// 各自才说得清（契约键漂了要报，输出形状变了也要报，但不能拿同一把尺子量两份东西）。
//
// 定位（不许做的事）：只**渲染**成一个字符串（写口仍只有 `emitImpactBudgetBlock` 那一处），不读契约件、
// 不写盘、不改任何一格取数 —— 同一份取值（`impactBudgetNotRunOf` + 层表状态）折成定序 JSON，与人话块**不会漂**。
package main

import (
	"encoding/json"
	"math"
	"strconv"
)

// impactBudgetSignal —— 预算面的**机读行**（`B4` 判据①② 的可观测口 · stderr 恒出一行）。
//
// 为什么要有它：降级的人话留痕散在预算块的三处（`本跑账 ⇒ 已降级` / 层行 `状态=未跑（超预算降级）` /
// `warnings[]`）—— 人读够用，机读只能对全文正则 ⇒ 判据比真相脆（「没读到」与「没发生」分不开）。
// 本行把同一份取值（`impactBudgetNotRunOf` 与层表状态）**定序**成 JSON：`degraded` 一格就能判，
// `not_run_seqs` 与层表逐行对得上（成对判据在 `cli_impact_layers_test.go`）。
//
// 形状（**不是**六键包封的一部分 —— 包封那一格一个键都不加 ✗；`kind` 是命令面保留键 ⇒ 本行用 `signal`）：
//
//	{"signal":"impact.budget","armed":…,"degraded":…,"cap_sec":…,"charged_sec":…,
//	 "charged_layers":[…],"allow":[…],"trigger":…,"not_run_seqs":[…],"not_run":[…]}
//
// 两个口径（照契约件 `cap.耗时准入` 的两个口径，不互换）：`charged_sec` = 进裁决层耗时之和（裁决输入）；
// `cap_sec` = 本跑生效上限。**降级不改答案**：本行只报账，不参与任何取数。
func impactBudgetSignal(run impactBudgetRun, layers []impactLayer) string {
	p := run.Plan
	// 没跑的层（同一份取值 · 与 `warnings[]` 同源）。
	notRun := impactBudgetNotRunOf(layers, p)
	// 只挑**因降级**没跑的层（层表状态闭集里的那一档）；`未跑` / `读不到` 等别的没跑面不混进来。
	seqs := []string{}
	for _, l := range layers {
		if l.Status == impactBudgetDegradedStatus {
			seqs = append(seqs, l.Seq)
		}
	}
	round := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	doc := struct {
		Signal        string   `json:"signal"`
		Armed         bool     `json:"armed"`
		Degraded      bool     `json:"degraded"`
		CapSec        float64  `json:"cap_sec"`
		ChargedSec    float64  `json:"charged_sec"`
		ChargedLayers []string `json:"charged_layers"`
		Allow         []string `json:"allow"`
		Trigger       string   `json:"trigger"`
		NotRunSeqs    []string `json:"not_run_seqs"`
		NotRun        []string `json:"not_run"`
	}{
		Signal:        "impact.budget",
		Armed:         p.Armed,
		Degraded:      run.Degraded,
		CapSec:        round(p.CapSec),
		ChargedSec:    round(run.Charged),
		ChargedLayers: append([]string{}, run.ChargedLayers...),
		Allow:         append([]string{}, p.Allow...),
		Trigger:       run.Trigger,
		NotRunSeqs:    seqs,
		NotRun:        notRun,
	}
	b, err := json.Marshal(doc)
	if err != nil {
		// 拼不出来就照实说（不许静默给一个空对象冒充「没降级」）。
		return `{"signal":"impact.budget","error":` + strconv.Quote("机读行拼不出来："+err.Error()) + `}`
	}
	return string(b)
}
