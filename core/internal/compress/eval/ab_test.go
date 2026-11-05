// ab_test.go —— 压缩开/关对拍守住的那几条（不许只证明「跑起来了」）。
//
// 每条断言对准一个「读数会说谎」的口子：
//   - 关臂必须是 identity（facts/constraints=1、释放 0）—— 否则「基线」不成立，开臂的差就没有意义；
//   - 开臂必须**真的压**（freed>0 ∧ compressions>0）—— 否则「释放 0 token」会被读成引擎失效；
//   - 缺模型时 ① 完成率 / ④ 轮次必为 skip 且 Value=nil —— ✗ 记 0（0 是「量出来是零」）；
//   - summary 引擎无摘要器 ⇒ 整批 skip，✗ 降级成 free 再贴 summary 的名；
//   - 同一输入两次的确定性指纹逐字相同（剔除时间/耗时）。
package eval

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const abTestBudget = 8192 // 与门136 同档：此预算下 MRR_win 应为 1（压缩有损点还没到）

func abRun(t *testing.T, n, budget int, engine string, model bool) *ABReport {
	t.Helper()
	samples, sel, err := SelectAB(n)
	if err != nil {
		t.Fatalf("SelectAB(%d): %v", n, err)
	}
	if len(samples) != n {
		t.Fatalf("SelectAB(%d) 给了 %d 条", n, len(samples))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	rep, err := RunAB(ctx, samples, ABConfig{
		Budget: budget, Engine: engine, N: n,
		WorkDir: t.TempDir(), ModelAvailable: model,
		RunID: "test-ab",
	})
	if err != nil {
		t.Fatalf("RunAB: %v", err)
	}
	if rep.Selection != sel && !rep.Skipped {
		t.Fatalf("报告里的抽样口径与 SelectAB 不一致")
	}
	return rep
}

// TestAB_N10 —— 父任务口径：N=10 起步，两臂五格齐全。
func TestAB_N10(t *testing.T) {
	rep := abRun(t, 10, abTestBudget, "free", false)
	if rep.Skipped {
		t.Fatalf("free 引擎不该 skip：%s", rep.SkipReason)
	}
	if len(rep.Arms) != 2 || rep.Arms[0].Name != ArmOff || rep.Arms[1].Name != ArmOn {
		t.Fatalf("两臂不是 off/on：%+v", rep.Arms)
	}
	if len(rep.Rows) != 10 {
		t.Fatalf("逐行读数 %d 条，要 10", len(rep.Rows))
	}
	off, on := rep.Arms[0], rep.Arms[1]
	for _, a := range rep.Arms {
		if len(a.Cells) != 5 {
			t.Fatalf("%s 臂五格不齐：%d", a.Name, len(a.Cells))
		}
		for _, k := range []string{"completion", "facts", "constraints", "turns", "savings"} {
			if a.Cell(k) == nil {
				t.Fatalf("%s 臂缺格 %s", a.Name, k)
			}
		}
	}

	// 关臂 = identity：满分与 0 释放都是构造性的。
	if v := valOf(off.Cell("facts")); v != 1 {
		t.Errorf("关臂 facts=%.4f，identity 应为 1", v)
	}
	if v := valOf(off.Cell("constraints")); v != 1 {
		t.Errorf("关臂 constraints=%.4f，identity 应为 1", v)
	}
	if off.Savings.FreedTokens != 0 || off.Savings.Compressions != 0 {
		t.Errorf("关臂释放/压缩应为 0/0，得到 %d/%d", off.Savings.FreedTokens, off.Savings.Compressions)
	}

	// 开臂：必须真压；8192 档事实/锚点按门136 应全保。
	if on.Savings.Compressions == 0 || on.Savings.FreedTokens == 0 {
		t.Errorf("开臂没压出东西（压缩 %d 次 / 释放 %d tok）⇒ 对拍无信息量", on.Savings.Compressions, on.Savings.FreedTokens)
	}
	if v := valOf(on.Cell("facts")); v != 1 {
		t.Errorf("开臂 facts=%.4f，8192 档应为 1（门136 同档）", v)
	}
	if on.AnchorsLost != 0 || on.GuardFails != 0 {
		t.Errorf("开臂锚点丢 %d / guard 失败 %d，应为 0", on.AnchorsLost, on.GuardFails)
	}
	if on.Cell("facts").Den == 0 || on.Cell("constraints").Den == 0 {
		t.Errorf("分母为 0 ⇒ 率无意义：facts %d/%d · constraints %d/%d",
			on.Cell("facts").Num, on.Cell("facts").Den, on.Cell("constraints").Num, on.Cell("constraints").Den)
	}

	// ①④：无模型 ⇒ skip 且 Value=nil（不许拿 0 冒充）。
	for _, k := range []string{"completion", "turns"} {
		c := on.Cell(k)
		if c.Status != ABSkip {
			t.Errorf("缺模型时 %s 应 skip，得到 %q", k, c.Status)
		}
		if c.Value != nil {
			t.Errorf("skip 格 %s 的 value 必须是 null，得到 %v", k, *c.Value)
		}
		if c.Reason == "" {
			t.Errorf("skip 格 %s 没写理由", k)
		}
	}
	if !strings.Contains(on.Cell("completion").Proxy, "≠ 模型完成率") {
		t.Errorf("夹具代理没标注它不是模型完成率")
	}
	if on.Latency.P95MS <= 0 || on.Latency.N != 10 {
		t.Errorf("开臂耗时没量到：%+v", on.Latency)
	}
	if off.Latency.N != 0 {
		t.Errorf("关臂不该有 Apply 耗时样本：%+v", off.Latency)
	}
}

// TestAB_JSONRoundTripAndSummary —— 机器面 + 一行人读摘要都得能用。
func TestAB_JSONRoundTripAndSummary(t *testing.T) {
	rep := abRun(t, 10, abTestBudget, "free", false)
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var back ABReport
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if back.Rows[0].SampleID != rep.Rows[0].SampleID || len(back.Arms) != 2 {
		t.Fatalf("JSON 往返丢字段")
	}
	line := rep.SummaryLine()
	for _, want := range []string{"压缩开/关对拍", "N=10", "skip(无模型端点)", "tok"} {
		if !strings.Contains(line, want) {
			t.Errorf("摘要行缺 %q：%s", want, line)
		}
	}
	if strings.Count(line, "\n") != 0 {
		t.Errorf("摘要行不止一行：%q", line)
	}
	t.Logf("摘要行：%s", line)
	t.Logf("确定性指纹：%s", rep.Digest)
}

// TestAB_Deterministic —— 同输入两次，行为指纹逐字相同（耗时/时间不进指纹）。
func TestAB_Deterministic(t *testing.T) {
	a := abRun(t, 10, abTestBudget, "free", false)
	b := abRun(t, 10, abTestBudget, "free", false)
	if a.Digest != b.Digest {
		t.Fatalf("两次指纹不同：%s vs %s", a.Digest, b.Digest)
	}
	if a.Delta.FreedTokens != b.Delta.FreedTokens || a.Rows[3].OnAfter != b.Rows[3].OnAfter {
		t.Fatalf("两次读数漂了：freed %d/%d · after %d/%d",
			a.Delta.FreedTokens, b.Delta.FreedTokens, a.Rows[3].OnAfter, b.Rows[3].OnAfter)
	}
}

// TestAB_SummaryWithoutSummarizerSkips —— 缺引擎 ⇒ skip 且写清理由，✗ 降级。
func TestAB_SummaryWithoutSummarizerSkips(t *testing.T) {
	rep := abRun(t, 10, abTestBudget, "summary", false)
	if !rep.Skipped {
		t.Fatalf("summary 无摘要器应整批 skip")
	}
	if rep.SkipReason == "" || !strings.Contains(rep.SkipReason, "skip") {
		t.Errorf("skip 没写理由：%q", rep.SkipReason)
	}
	if len(rep.Arms) != 0 || len(rep.Rows) != 0 {
		t.Errorf("skip 不该产出读数")
	}
	if !strings.Contains(rep.SummaryLine(), "skip") {
		t.Errorf("摘要行没体现 skip：%s", rep.SummaryLine())
	}
}

// TestSelectAB_DeterministicAndCapped —— 抽样确定、盖满五类、超上限拒跑。
func TestSelectAB_DeterministicAndCapped(t *testing.T) {
	a, selA, err := SelectAB(10)
	if err != nil {
		t.Fatal(err)
	}
	b, selB, err := SelectAB(10)
	if err != nil {
		t.Fatal(err)
	}
	if selA != selB {
		t.Fatalf("抽样口径漂了：%s / %s", selA, selB)
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			t.Fatalf("第 %d 条抽样漂了：%s / %s", i, a[i].ID, b[i].ID)
		}
	}
	classCount := map[string]int{}
	for _, s := range a {
		classCount[s.Class]++
	}
	for _, c := range ClassNames {
		if classCount[c] != 2 {
			t.Errorf("N=10 时类 %s 取了 %d 条，应轮转各 2", c, classCount[c])
		}
	}
	if _, _, err := SelectAB(len(AllSamples()) + 1); err == nil {
		t.Errorf("超上限应报错（不许重复计入分母）")
	}
}
