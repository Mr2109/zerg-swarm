package main_test

// gap_idea_l2_test.go —— IDEA-3a 片判据（2026-12-10）：`admit` 独立格 + L2 语义闸。
//
// 核心断言只有一句：**L2 只标注、不拒执**。
// 因为池子里 1355 条几乎全无判据，若 L2 拒执 ⇒ 采集侧反复重试同一句、池子一字不变 ⇒ 死循环。
//
// 另外锁两件事：
//  · `admit` **不进 `status`**（status 是门在读的闭集，塞进去全崩）；
//  · **fp 一字不动**（3a/3b 分治：改指纹必须走影子比对）。

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestIdea3a_DefectWithoutExpectFailIsNeedsInfo —— 缺陷有 expected 但缺判据命令 ⇒ 落行 + needs-info。
func TestIdea3a_DefectWithoutExpectFailIsNeedsInfo(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	rc, _, errb := t59Run(t, "gap", "idea", "add", "--kind", "缺陷", "--symptom", "某命令退 0 但应退 2", "--expected", "应退 2", "--yes")
	if rc != 0 {
		t.Fatalf("L2 不许拒执（只标注）：期望 rc=0，实得 %d\n%s", rc, errb)
	}
	rows := t59Pool(t, state)
	if len(rows) != 1 {
		t.Fatalf("应落 1 行，实得 %d", len(rows))
	}
	if got, _ := rows[0]["admit"].(string); got != "needs-info" {
		t.Fatalf("缺陷缺 expect-fail 应标 needs-info，实得 %q（整行 %v）", got, rows[0])
	}
}

// TestIdea3a_OptimizeHasNoAdmit —— 优化不要求判据 ⇒ 不标注（老行/新行都不该多出这一格）。
func TestIdea3a_OptimizeHasNoAdmit(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--kind", "优化", "--symptom", "这段循环可以少一次拷贝", "--yes"); rc != 0 {
		t.Fatalf("优化应 rc=0，实得 %d\n%s", rc, errb)
	}
	rows := t59Pool(t, state)
	if _, has := rows[0]["admit"]; has {
		t.Fatalf("优化不该带 admit（omitempty 要真的 omit），实得整行：%v", rows[0])
	}
}

// TestIdea3a_MissingKindKeepsRowByteCompatible —— 缺 kind ⇒ 不标注、不硬拒、行字节与旧行为一致。
// 这条是本片最容易写错的地方：一开始我给缺 kind 也标了 needs-info，`TestGapIdeaAddTTLDaysDefault7`
// 当场把行逐字节比红。教训：**"不拦"不等于"可以顺手补一格"** —— 老调用方的输出一个字节都不许动。
func TestIdea3a_MissingKindKeepsRowByteCompatible(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--symptom", "老写法的一句现象", "--yes"); rc != 0 {
		t.Fatalf("缺 kind 必须放行，实得 %d\n%s", rc, errb)
	}
	rows := t59Pool(t, state)
	if _, has := rows[0]["admit"]; has {
		t.Fatalf("缺 kind 不许加 admit 格（会让老调用方的池行变样），实得整行：%v", rows[0])
	}
	if st, _ := rows[0]["status"].(string); st != "pending" {
		t.Fatalf("status 必须仍是 pending，实得 %q", st)
	}
}

// TestIdea3a_CheckJSONCarriesAdmit —— 准入预判要能一次问全：末行 JSON 带 admit。
func TestIdea3a_CheckJSONCarriesAdmit(t *testing.T) {
	f := &t59Fake{}
	t59Env(t, f)
	rc, out, errb := t59Run(t, "gap", "idea", "add", "--check", "--json", "cid,source", "--kind", "缺陷", "--symptom", "只给期望不给判据", "--expected", "应退 2")
	if rc != 0 {
		t.Fatalf("--check 应 rc=0，实得 %d\n%s", rc, errb)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	var obj map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &obj); err != nil {
		t.Fatalf("末行应是 JSON：%q（%v）", lines[len(lines)-1], err)
	}
	if got, _ := obj["admit"].(string); got != "needs-info" {
		t.Fatalf("check 的 admit 应为 needs-info，实得 %v", obj["admit"])
	}
	if obj["preserved"] != true {
		t.Fatalf("check 必须零写盘（preserved=true），实得 %v", obj["preserved"])
	}
}
