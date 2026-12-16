package main

import "testing"

// GAP-20261209-11：钉住 --steps-covered 的解析口径（stepsUncoveredBy）。
// 语义：covered="all" ⇒ 未覆盖为空；covered="1,2,3" ⇒ 只认这些步号；
// 返回未 done 且未申报的步号；非步号/空 ⇒ 返错。

// 1. 步 1/2 未 done，covered="all" ⇒ 返回空、无错
func TestStepsUncoveredByCoveredAll(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{
		{N: 1, Done: false, Do: "a"},
		{N: 2, Done: false, Do: "b"},
	}}
	got, err := stepsUncoveredBy(d, "all")
	if err != nil {
		t.Fatalf("covered=all 不应报错: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("covered=all 应返回空，实得 %v", got)
	}
}

// 2. 步 1 未 done、步 2 done，covered="2" ⇒ 返回 [1]（少报一步要能点名）
func TestStepsUncoveredByCoveredPartial(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{
		{N: 1, Done: false, Do: "a"},
		{N: 2, Done: true, Do: "b"},
	}}
	got, err := stepsUncoveredBy(d, "2")
	if err != nil {
		t.Fatalf("covered=2 不应报错: %v", err)
	}
	if len(got) != 1 || got[0] != 1 {
		t.Fatalf("应点名未覆盖步 [1]，实得 %v", got)
	}
}

// 3. 步 1 未 done，covered="abc" ⇒ 返回错（非法步号）
func TestStepsUncoveredByInvalidStep(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{{N: 1, Done: false, Do: "a"}}}
	if _, err := stepsUncoveredBy(d, "abc"); err == nil {
		t.Fatal("covered=abc 应报错（非法步号）")
	}
}

// 4. 步 1 未 done，covered="" ⇒ 返回错（空申报不算覆盖）
func TestStepsUncoveredByEmptyCovered(t *testing.T) {
	d := taskStepsDoc{Steps: []taskStep{{N: 1, Done: false, Do: "a"}}}
	if _, err := stepsUncoveredBy(d, ""); err == nil {
		t.Fatal("covered=空 应报错（空申报不算覆盖）")
	}
}
