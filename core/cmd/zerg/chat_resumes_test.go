package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestChatResumeLedger —— 续跑登记三件：①登记 ②结局写回**同一条** ③未登记不许无中生有。
//
// 病根（GAP-20261125-09）：续跑 `Start()` 后就脱管 —— 跑完/超时/被杀都无人知道。
// 这里守的就是「一条续跑 = 一份记录，结局写回同一份」。
func TestChatResumeLedger(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	const pid = 424242
	sid := "chat_TEST_RESUME"

	// ① 登记
	if err := chatResumeRegister(pid, sid, 1800*time.Second, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	p := chatResumeRecordPath(pid)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("登记件没落：%v", err)
	}
	if filepath.Base(p) != "424242.json" {
		t.Fatalf("记录件命名应为 <pid>.json，实得 %s", filepath.Base(p))
	}

	recs, bad := chatResumeList()
	if bad != 0 || len(recs) != 1 {
		t.Fatalf("应读到 1 条、坏 0，实得 %d/%d", len(recs), bad)
	}
	if recs[0].Outcome != chatResumeOutcomeRunning {
		t.Fatalf("刚登记应为 running，实得 %q", recs[0].Outcome)
	}
	if recs[0].TimeoutSec != 1800 || recs[0].ParentPid != os.Getpid() {
		t.Fatalf("登记字段不对：%+v", recs[0])
	}

	// ② 结局写回同一条（不是新开一条）
	if err := chatResumeMarkOutcome(pid, exitTimeout); err != nil {
		t.Fatal(err)
	}
	recs, _ = chatResumeList()
	if len(recs) != 1 {
		t.Fatalf("结局必须写回同一条，记录数不该变，实得 %d", len(recs))
	}
	if recs[0].Outcome != chatResumeOutcomeTimeout {
		t.Fatalf("rc=11 应记 timeout，实得 %q", recs[0].Outcome)
	}
	if recs[0].EndedAt == "" {
		t.Fatal("结局必须带结束时刻")
	}

	// 三态齐全
	if err := chatResumeMarkOutcome(pid, 0); err != nil {
		t.Fatal(err)
	}
	if recs, _ = chatResumeList(); recs[0].Outcome != chatResumeOutcomeNatural {
		t.Fatalf("rc=0 应记 natural，实得 %q", recs[0].Outcome)
	}
	if err := chatResumeMarkOutcome(pid, 9); err != nil {
		t.Fatal(err)
	}
	if recs, _ = chatResumeList(); recs[0].Outcome != chatResumeOutcomeError {
		t.Fatalf("rc=9 应记 error，实得 %q", recs[0].Outcome)
	}

	// ③ 没登记过的 pid ⇒ 拒绝写（✗ 无中生有）
	if err := chatResumeMarkOutcome(999999, 0); err == nil {
		t.Fatal("未登记的 pid 不该能被写结局")
	}
	if _, err := os.Stat(chatResumeRecordPath(999999)); !os.IsNotExist(err) {
		t.Fatal("未登记的 pid 不该凭空多出一份记录件")
	}
}

// TestChatResumeLedgerBadFile —— 坏记录只跳过并计数，不许让整表失败。
func TestChatResumeLedgerBadFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	if err := os.MkdirAll(chatResumesDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chatResumeRecordPath(1), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := chatResumeRegister(2, "chat_OK", 60*time.Second, 1); err != nil {
		t.Fatal(err)
	}
	recs, bad := chatResumeList()
	if len(recs) != 1 || bad != 1 {
		t.Fatalf("应 1 好 1 坏，实得 %d/%d", len(recs), bad)
	}
	if !strings.Contains(recs[0].Session, "chat_OK") {
		t.Fatalf("好记录读错：%+v", recs[0])
	}
}
