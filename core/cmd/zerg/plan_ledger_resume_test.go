// plan_ledger_resume_test.go —— T5a「消费账键扩成 (plan_id, revision) + 续跑」的判据件（2026-11-09）。
//
// 病（T2 只读勘察实证）：消费账键是 plan_id 单列、一次性 ⇒ 同一计划第二次 plan run 一律被
// ④ 消费门判「已消费」⇒ 断点续跑根本跑不起来。
//
// 四格：
//
//	① 同键 + allowResume=false ⇒ 拒（already=true），账上**一个字节不加**
//	② 同键 + allowResume=true  ⇒ 放行，追加一行 kind=resume
//	③ 不同 revision 互不顶替（r1 消费过不影响 r2）
//	④ 老账兼容：没有 revision/kind 两键的旧行，哈希链仍能复算通过（✗ 要求重算历史账）
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func t5StateDir(t *testing.T) {
	t.Helper()
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
}

func t5LedgerLines(t *testing.T) []planLedgerRec {
	t.Helper()
	recs, err := planLedgerReadAll(planLedgerPath())
	if err != nil {
		t.Fatalf("账读不出来：%v", err)
	}
	return recs
}

// ① 同键、不允许续跑 ⇒ 拒，且不写账。
func TestPlanLedgerResume_RejectsWhenNotResumable(t *testing.T) {
	t5StateDir(t)
	if already, err := planLedgerConsume("PLAN-t5a-1", "", false, "sig1", "Mr2109", "fpr"); err != nil || already {
		t.Fatalf("首次该成：already=%v err=%v", already, err)
	}
	n1 := len(t5LedgerLines(t))

	already, err := planLedgerConsume("PLAN-t5a-1", "", false, "sig1", "Mr2109", "fpr")
	if err != nil {
		t.Fatalf("重复消费该照常返回 already：%v", err)
	}
	if !already {
		t.Fatalf("同键 + 不可续 ⇒ 该回 already=true")
	}
	if n2 := len(t5LedgerLines(t)); n2 != n1 {
		t.Fatalf("被拒时账**不许**加行：原 %d 行，现 %d 行", n1, n2)
	}
}

// ② 同键、允许续跑 ⇒ 放行并记 kind=resume。
func TestPlanLedgerResume_AllowsResume(t *testing.T) {
	t5StateDir(t)
	if _, err := planLedgerConsume("PLAN-t5a-2", "", false, "sig1", "Mr2109", "fpr"); err != nil {
		t.Fatalf("首次该成：%v", err)
	}

	already, err := planLedgerConsume("PLAN-t5a-2", "", true, "sig1", "Mr2109", "fpr")
	if err != nil {
		t.Fatalf("续跑记账失败：%v", err)
	}
	if already {
		t.Fatalf("可续时该放行（already=false）")
	}
	recs := t5LedgerLines(t)
	if len(recs) != 2 {
		t.Fatalf("续跑该再记一行（共 2 行），实得 %d", len(recs))
	}
	if recs[1].Kind != planLedgerKindResume {
		t.Fatalf("第二行 kind 该是 %q，实得 %q", planLedgerKindResume, recs[1].Kind)
	}
	if recs[0].Kind != planLedgerKindFirst {
		t.Fatalf("第一行 kind 该是首次（空串），实得 %q", recs[0].Kind)
	}
}

// ③ 不同 revision 互不顶替。
func TestPlanLedgerResume_RevisionIsolates(t *testing.T) {
	t5StateDir(t)
	if already, err := planLedgerConsume("PLAN-t5a-3", "r1", false, "sig1", "Mr2109", "fpr"); err != nil || already {
		t.Fatalf("r1 首次该成：already=%v err=%v", already, err)
	}
	already, err := planLedgerConsume("PLAN-t5a-3", "r2", false, "sig2", "Mr2109", "fpr")
	if err != nil {
		t.Fatalf("r2 记账失败：%v", err)
	}
	if already {
		t.Fatalf("不同 revision 该算首次（already=false），实得 true —— 两版会互相顶替")
	}
	recs := t5LedgerLines(t)
	if len(recs) != 2 || recs[1].Revision != "r2" {
		t.Fatalf("该有两行且第二行 revision=r2，实得 %+v", recs)
	}
}

// ④ 老账兼容：手写一条**没有 revision/kind** 的旧行，读回时哈希链必须仍然成立。
func TestPlanLedgerResume_LegacyLineStillVerifies(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	// 按旧形状构造（等价于本改动之前的 planLedgerConsume 写出的那一行）。
	old := planLedgerRec{
		TS:       "2026-11-01T00:00:00Z",
		PlanID:   "PLAN-legacy-1",
		SigSHA:   "sigold",
		Approver: "Mr2109",
		FPR:      "fpr",
		PrevSHA:  "",
	}
	old.SHA = planLedgerLineSHA("", old)
	b, err := json.Marshal(old)
	if err != nil {
		t.Fatalf("构造旧行失败：%v", err)
	}
	// 断言：这两格确实是 omitempty（旧行里不出现这两个键）。
	for _, k := range []string{`"revision"`, `"kind"`} {
		if strings.Contains(string(b), k) {
			t.Fatalf("空值不该落键 %s（omitempty 失效 ⇒ 老账哈希会变）：%s", k, b)
		}
	}
	if err := os.WriteFile(planLedgerPath(), append(b, '\n'), 0o644); err != nil {
		t.Fatalf("写旧账失败：%v", err)
	}
	recs, err := planLedgerReadAll(planLedgerPath())
	if err != nil {
		t.Fatalf("旧账该能读且哈希链成立，实得错误：%v", err)
	}
	if len(recs) != 1 || recs[0].PlanID != "PLAN-legacy-1" {
		t.Fatalf("旧账读错：%+v", recs)
	}
	// 旧行之后还能继续记账（链不断）。
	if _, err := planLedgerConsume("PLAN-legacy-2", "", false, "sig2", "Mr2109", "fpr"); err != nil {
		t.Fatalf("旧账之后追加失败（链断）：%v", err)
	}
}
