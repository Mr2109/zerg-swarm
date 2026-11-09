package main

// plan_ledger_test.go —— 一次性消费账的三态：首次 / 重复 / 哈希链连续（＋ 账被动过要拒读）。

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPlanLedgerFirstAndDuplicate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	already, err := planLedgerConsume("plan-t4a-a", "", false, "sigsha-aaa", "Mr2109", "fpr-1")
	if err != nil {
		t.Fatalf("首次消费该成：%v", err)
	}
	if already {
		t.Fatalf("首次消费不该回 already=true")
	}

	already, err = planLedgerConsume("plan-t4a-a", "", false, "sigsha-aaa", "Mr2109", "fpr-1")
	if err != nil {
		t.Fatalf("重复消费该照常返回 already：%v", err)
	}
	if !already {
		t.Fatalf("同一 plan_id 第二次该回 already=true")
	}

	// 另一份计划不受影响（一次性 ≠ 只许记一条）。
	already, err = planLedgerConsume("plan-t4a-b", "", false, "sigsha-bbb", "Mr2109", "fpr-2")
	if err != nil || already {
		t.Fatalf("另一份计划该记成首次：already=%v err=%v", already, err)
	}

	recs, err := planLedgerReadAll(planLedgerPath())
	if err != nil {
		t.Fatalf("账该读得出来：%v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("重复消费不该追加行：想要 2 行，实得 %d 行", len(recs))
	}
	if recs[0].PlanID != "plan-t4a-a" || recs[1].PlanID != "plan-t4a-b" {
		t.Fatalf("行序不对：%v", []string{recs[0].PlanID, recs[1].PlanID})
	}
	if recs[0].TS == "" || recs[0].SigSHA != "sigsha-aaa" || recs[0].Approver != "Mr2109" || recs[0].FPR != "fpr-1" {
		t.Fatalf("票据指纹没记全：%+v", recs[0])
	}
}

func TestPlanLedgerHashChain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	for _, id := range []string{"plan-c1", "plan-c2", "plan-c3"} {
		if _, err := planLedgerConsume(id, "", false, "sig-"+id, "Mr2109", "fpr-c"); err != nil {
			t.Fatalf("记账失败 %s：%v", id, err)
		}
	}

	raw, err := os.ReadFile(planLedgerPath())
	if err != nil {
		t.Fatalf("读账件：%v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("想要 3 行，实得 %d 行", len(lines))
	}
	prev := ""
	for i, line := range lines {
		var rec planLedgerRec
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("第 %d 行解析不了：%v", i+1, err)
		}
		if rec.PrevSHA != prev {
			t.Fatalf("第 %d 行 prev_sha=%q，要 %q（链没接上）", i+1, rec.PrevSHA, prev)
		}
		if want := planLedgerLineSHA(rec.PrevSHA, rec); rec.SHA != want {
			t.Fatalf("第 %d 行 sha 不符：记 %s，重算 %s", i+1, rec.SHA, want)
		}
		prev = rec.SHA
	}
	if prev == "" {
		t.Fatalf("末行 sha 为空")
	}

	// 改一行字（不动 sha）⇒ 整本账拒读（fail-closed，不许往坏账后面续写）。
	tampered := strings.Replace(lines[1], `"approver":"Mr2109"`, `"approver":"someone"`, 1)
	if tampered == lines[1] {
		t.Fatalf("篡改锚没命中，夹具失效")
	}
	lines[1] = tampered
	if err := os.WriteFile(planLedgerPath(), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("写回篡改账：%v", err)
	}
	if _, err := planLedgerReadAll(planLedgerPath()); err == nil {
		t.Fatalf("账被动过却读得过 —— 哈希链没牙")
	} else if !strings.Contains(err.Error(), "哈希对不上") {
		t.Fatalf("报话要点名哈希对不上，实得：%v", err)
	}
	if _, err := planLedgerConsume("plan-c4", "", false, "sig", "Mr2109", "fpr"); err == nil {
		t.Fatalf("坏账还在时不该允许续写")
	}
}

func TestPlanLedgerEmptyIDRejected(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	if _, err := planLedgerConsume("   ", "", false, "sig", "Mr2109", "fpr"); err == nil {
		t.Fatalf("空 plan id 该被拒（否则所有空 id 互相顶替）")
	}
	if _, err := os.Stat(planLedgerPath()); !os.IsNotExist(err) {
		t.Fatalf("空 id 被拒时不该留下账件：%v", err)
	}
}
