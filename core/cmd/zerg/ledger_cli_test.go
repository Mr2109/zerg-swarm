package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestLedgerCLIAddList —— ledger 待签账 CLI 验收（add 拒记 / 记账 / list 排序与逾期标记）。
// 日期一律按「相对现在」生成，不硬钉日历日期，跨日可复跑。
func TestLedgerCLIAddList(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", tmp)

	now := time.Now()
	// 相对日期键 → 文本（YYYY-MM-DD）。库层按 2006-01-02 解析成当天 00:00，
	// 故「今天到期」= 今天 00:00 < now ⇒ 算逾期；未过期须严格在明天及之后。
	dy2 := now.AddDate(0, 0, -2).Format("2006-01-02") // 2 天前（过期）
	dy1 := now.AddDate(0, 0, -1).Format("2006-01-02") // 昨天（过期）
	dy1f := now.AddDate(0, 0, 1).Format("2006-01-02") // 明天（未过期）
	dy2f := now.AddDate(0, 0, 2).Format("2006-01-02") // 后天（未过期）

	// invForLedger —— 把 "flag","value" 成对拼进 inv.kv（flagVal 取末值）。
	invForLedger := func(args ...string) *invocation {
		inv := &invocation{path: []string{"ledger", "add"}, kv: map[string][]string{}}
		for i := 0; i+1 < len(args); i += 2 {
			inv.kvSet(args[i], args[i+1])
		}
		return inv
	}
	invNoArgs := func() *invocation {
		return &invocation{path: []string{"ledger", "list"}, kv: map[string][]string{}}
	}
	invOverdue := func() *invocation {
		return &invocation{path: []string{"ledger", "list"}, kv: map[string][]string{"--overdue": {"1"}}}
	}

	var stdout, stderr strings.Builder

	// ① 缺 --due ⇒ 退 2（usage 进 stderr）。
	stdout.Reset()
	stderr.Reset()
	if rc := cmdLedgerAdd(invForLedger("--need", "要 X", "--how", "做 Y", "--blocks", "挡 Z"), &stdout, &stderr); rc != 2 {
		t.Fatalf("缺 --due 期望 rc=2，得 rc=%d；stderr=%q", rc, stderr.String())
	}

	// ② 四条全给 ⇒ rc=0，且文件里能读到（读 ZERG_STATE_DIR/pending_decisions.jsonl）。
	type rec struct{ id, due string }
	recs := []rec{
		{"pd-c", dy2},  // 2 天前（过期）
		{"pd-a", dy1},  // 昨天（过期）
		{"pd-b", dy1f}, // 明天（未过期）
		{"pd-e", dy2f}, // 后天（未过期）
	}
	for _, r := range recs {
		stdout.Reset()
		stderr.Reset()
		if rc := cmdLedgerAdd(invForLedger("--need", "要"+r.id, "--how", "做"+r.id, "--blocks", "挡"+r.id, "--due", r.due, "--id", r.id), &stdout, &stderr); rc != 0 {
			t.Fatalf("记账 %s 期望 rc=0，得 rc=%d；stderr=%q", r.id, rc, stderr.String())
		}
	}

	raw, err := os.ReadFile(tmp + "/pending_decisions.jsonl")
	if err != nil {
		t.Fatalf("读落盘账失败: %v", err)
	}
	content := string(raw)
	for _, r := range recs {
		if !strings.Contains(content, r.id) {
			t.Fatalf("账文件里读不到 %s；原文=\n%s", r.id, content)
		}
	}

	// ③ list 默认按 Due 升序：pd-c(2天前) → pd-a(昨天) → pd-b(明天) → pd-e(后天)。
	stdout.Reset()
	stderr.Reset()
	if rc := cmdLedgerList(invNoArgs(), &stdout, &stderr); rc != 0 {
		t.Fatalf("list 期望 rc=0，得 rc=%d；stderr=%q", rc, stderr.String())
	}
	got := stdout.String()
	order := []string{"pd-c", "pd-a", "pd-b", "pd-e"}
	lastPos := -1
	for _, id := range order {
		pos := strings.Index(got, id)
		if pos == -1 {
			t.Fatalf("list 输出读不到 %s；原文=\n%s", id, got)
		}
		if pos < lastPos {
			t.Fatalf("list 未按 Due 升序：%s 在 %s 之前；原文=\n%s", id, order[0], got)
		}
		lastPos = pos
	}

	// ④ --overdue 只列过期的（pd-c、pd-a）；过期项标「逾期」；不含未过期的 pd-b、pd-e。
	stdout.Reset()
	stderr.Reset()
	if rc := cmdLedgerList(invOverdue(), &stdout, &stderr); rc != 0 {
		t.Fatalf("list --overdue 期望 rc=0，得 rc=%d；stderr=%q", rc, stderr.String())
	}
	over := stdout.String()
	for _, id := range []string{"pd-c", "pd-a"} {
		if !strings.Contains(over, id) {
			t.Fatalf("list --overdue 应含过期的 %s；原文=\n%s", id, over)
		}
	}
	if !strings.Contains(over, "逾期") {
		t.Fatalf("list --overdue 过期项应标『逾期』；原文=\n%s", over)
	}
	for _, id := range []string{"pd-b", "pd-e"} {
		if strings.Contains(over, id) {
			t.Fatalf("list --overdue 不应含未过期的 %s；原文=\n%s", id, over)
		}
	}
}
