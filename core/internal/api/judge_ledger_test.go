package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeJudge 返回一个带副作用声明的判官声明。
func fakeJudge(id string, effects string) Judge {
	return Judge{ID: id, Name: id, Scope: "done-evidence", Evidence: "judge", SideEffects: effects}
}

func fakeAssertion(id string) Assertion {
	return Assertion{Kind: "step", TargetID: "task-1", ID: id, Anchor: "task-1"}
}

// TestJudgeLedgerIdempotent —— 同 (judge_id, assertion_id) 重复写只落 1 行。
//
// 为什么钉这条：账是 append-only 的判决流水，重放/重试会重复调用 RecordVerdict；
// 若不幂等，一条判决会被记成多条，"判过几次"就失去意义。
func TestJudgeLedgerIdempotent(t *testing.T) {
	dir := t.TempDir()
	g := newJudgeLedger(filepath.Join(dir, "judge-ledger.jsonl"))

	j, a := fakeJudge("j1", ""), fakeAssertion("a1")
	added, err := g.RecordVerdict(j, a, Verdict{Verdict: "pass"})
	if err != nil || !added {
		t.Fatalf("首写应新增：added=%v err=%v", added, err)
	}
	added, err = g.RecordVerdict(j, a, Verdict{Verdict: "fail"})
	if err != nil {
		t.Fatalf("重复写不该报错：%v", err)
	}
	if added {
		t.Fatalf("重复写不该新增行")
	}

	rows, err := g.ReadVerdicts()
	if err != nil {
		t.Fatalf("回放失败：%v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("幂等失效：账里 %d 行，应为 1 行", len(rows))
	}
	if rows[0].Verdict.Verdict != "pass" {
		t.Fatalf("先写的判决被改写：%q", rows[0].Verdict.Verdict)
	}
}

// TestJudgeLedgerAppendOnly —— 追加新判决不改动既有行字节。
//
// 为什么钉这条：账要能当证据；已有行被改写 ⇒ 事后审计无意义。
func TestJudgeLedgerAppendOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "judge-ledger.jsonl")
	g := newJudgeLedger(path)

	if _, err := g.RecordVerdict(fakeJudge("j1", ""), fakeAssertion("a1"), Verdict{Verdict: "pass"}); err != nil {
		t.Fatalf("首写失败：%v", err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}

	if _, err := g.RecordVerdict(fakeJudge("j1", ""), fakeAssertion("a2"), Verdict{Verdict: "fail"}); err != nil {
		t.Fatalf("次写失败：%v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}

	if !strings.HasPrefix(string(second), string(first)) {
		t.Fatalf("既有行被改写：\n首写=%q\n次写首个前缀=%q", first, second)
	}
	if len(second) <= len(first) {
		t.Fatalf("次写没有追加内容：首=%d 次=%d", len(first), len(second))
	}
}

// TestJudgeReplay —— 回放按 seq 升序给出完整两态（pass 与 fail 都在）。
func TestJudgeReplay(t *testing.T) {
	g := newJudgeLedger(filepath.Join(t.TempDir(), "judge-ledger.jsonl"))

	if _, err := g.RecordVerdict(fakeJudge("j1", ""), fakeAssertion("a1"), Verdict{Verdict: "pass", Detail: "baseline 红"}); err != nil {
		t.Fatalf("写 pass 失败：%v", err)
	}
	if _, err := g.RecordVerdict(fakeJudge("j1", ""), fakeAssertion("a2"), Verdict{Verdict: "fail", Detail: "at 绿"}); err != nil {
		t.Fatalf("写 fail 失败：%v", err)
	}

	rows, err := g.ReadVerdicts()
	if err != nil {
		t.Fatalf("回放失败：%v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("回放行数 %d，应为 2", len(rows))
	}
	if rows[0].Seq >= rows[1].Seq {
		t.Fatalf("回放未按 seq 升序：%d, %d", rows[0].Seq, rows[1].Seq)
	}
	if rows[0].Verdict.Verdict != "pass" || rows[1].Verdict.Verdict != "fail" {
		t.Fatalf("两态回放不对：%q, %q", rows[0].Verdict.Verdict, rows[1].Verdict.Verdict)
	}
	if rows[0].Assertion.Anchor == "" {
		t.Fatalf("回放丢了断言锚（判不了它断言的是谁）")
	}
}

// TestJudgeLedgerSideEffectsGate —— 未在 Judge 声明里登记的副作用必须硬拒，且不落行。
//
// 为什么钉这条：判官的副作用=它会改状态；未声明就能改 ⇒ 判官可越权写账本以外的世界。
func TestJudgeLedgerSideEffectsGate(t *testing.T) {
	g := newJudgeLedger(filepath.Join(t.TempDir(), "judge-ledger.jsonl"))

	_, err := g.RecordVerdict(
		fakeJudge("j1", "mark_done"), // 只声明了 mark_done
		fakeAssertion("a1"),
		Verdict{Verdict: "pass", SideEffects: []string{"delete_task"}}, // 请求了未声明的
	)
	if err == nil {
		t.Fatalf("未声明的副作用被放行（应硬拒）")
	}
	rows, _ := g.ReadVerdicts()
	if len(rows) != 0 {
		t.Fatalf("被拒的判决仍落了 %d 行", len(rows))
	}

	if _, err := g.RecordVerdict(
		fakeJudge("j1", "mark_done"), fakeAssertion("a2"),
		Verdict{Verdict: "pass", SideEffects: []string{"mark_done"}},
	); err != nil {
		t.Fatalf("已声明的副作用被误拒：%v", err)
	}
}

// TestJudgeLedgerWritePrivilege —— 判官层不得直接写任务状态。
//
// 为什么钉这条：设计稿 §16 C1/D1 —— 判官只读 + 写账，任务状态唯一执笔人是调度器。
// 这条用例直接扫源码：判官层出现 `task.Status =` 即失败。
func TestJudgeLedgerWritePrivilege(t *testing.T) {
	src, err := os.ReadFile("judge_ledger.go")
	if err != nil {
		t.Fatalf("读判官层源码失败：%v", err)
	}
	if strings.Contains(string(src), "task.Status =") || strings.Contains(string(src), "t.Status =") {
		t.Fatalf("判官层直接写了任务状态（应只写账，状态由调度器执笔）")
	}

	if _, err := os.Stat("judge_ledger.go"); err != nil {
		t.Fatalf("判官层源码不在预期位置：%v", err)
	}

	// 写入口必须只暴露 RecordVerdict（幂等追加），不存在"改状态"的导出函数。
	for _, banned := range []string{"func (g *JudgeLedger) SetTaskStatus", "func (g *JudgeLedger) MarkDone"} {
		if strings.Contains(string(src), banned) {
			t.Fatalf("判官层暴露了越权写入口：%s", banned)
		}
	}
}
