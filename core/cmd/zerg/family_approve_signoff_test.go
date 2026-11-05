// family_approve_signoff_test.go —— `approve signoff` / `approve waiver` 两张只增账的判据件。
//
// 判据（全部在 `t.TempDir()` 的合成状态目录里跑 · 真状态目录一个字节不碰）：
//
//	① 签核账：追加一行后同任务+同签核人+同范围 ⇒ 判「已签」（幂等复用的依据）；
//	   换范围 / 换签核人 ⇒ 判「未签」（不许把一次签核当成通用通行证）。
//	② 豁免账：未到期 ⇒ 判「有未到期豁免」（写面据此退 14 不覆盖旧账）；
//	   已到期 ⇒ 判「无」（到期即失效 · 不许把过期豁免当有效）。
//	③ 两账都只增不改：追加第二行后行数 +1、第一行逐字不变。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func withStateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	return dir
}

func TestApproveSignoffLedgerIdempotentKey(t *testing.T) {
	dir := withStateDir(t)
	rec := approveSignoffRec{TaskID: "task-1", Approver: "张三", SignedAt: time.Now().Format(time.RFC3339), Scope: "任务验收", Note: "验收通过", Kind: "signoff"}
	if err := approveLedgerAppend(approveSignoffLedger(), rec); err != nil {
		t.Fatalf("追加签核账失败：%v", err)
	}
	if _, ok := approveSignoffExists(approveSignoffLedger(), "task-1", "张三", "任务验收"); !ok {
		t.Fatalf("同任务+同签核人+同范围应判「已签」")
	}
	if _, ok := approveSignoffExists(approveSignoffLedger(), "task-1", "张三", "别的范围"); ok {
		t.Fatalf("换范围不许共用一次签核")
	}
	if _, ok := approveSignoffExists(approveSignoffLedger(), "task-1", "李四", "任务验收"); ok {
		t.Fatalf("换签核人不许共用一次签核")
	}
	// 只增不改：再来一行 ⇒ 行数 2，第一行逐字不变。
	first, err := os.ReadFile(filepath.Join(dir, "signoffs", "ledger.jsonl"))
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}
	if err := approveLedgerAppend(approveSignoffLedger(), approveSignoffRec{TaskID: "task-2", Approver: "张三", SignedAt: time.Now().Format(time.RFC3339), Scope: "任务验收", Note: "第二笔", Kind: "signoff"}); err != nil {
		t.Fatalf("追加第二笔失败：%v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, "signoffs", "ledger.jsonl"))
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(after)), "\n")
	if len(lines) != 2 {
		t.Fatalf("行数 = %d，want 2（只增账）", len(lines))
	}
	if !strings.HasPrefix(string(after), string(first)) {
		t.Fatalf("追加改动了旧行（不是只增账）")
	}
}

func TestApproveWaiverExpiryDecidesActive(t *testing.T) {
	withStateDir(t)
	now := time.Now()
	active := approveWaiverRec{Judge: "judge-x", Approver: "张三", Reason: "历史包袱", Scope: "判据放行",
		GrantedAt: now.Format(time.RFC3339), TTL: "24h0m0s", ExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339), Kind: "waiver"}
	if err := approveLedgerAppend(approveWaiverLedger(), active); err != nil {
		t.Fatalf("追加豁免账失败：%v", err)
	}
	if _, ok := approveWaiverActive(approveWaiverLedger(), "judge-x", now); !ok {
		t.Fatalf("未到期豁免应判「有」")
	}
	expired := approveWaiverRec{Judge: "judge-y", Approver: "张三", Reason: "过期", Scope: "判据放行",
		GrantedAt: now.Add(-48 * time.Hour).Format(time.RFC3339), TTL: "24h0m0s", ExpiresAt: now.Add(-24 * time.Hour).Format(time.RFC3339), Kind: "waiver"}
	if err := approveLedgerAppend(approveWaiverLedger(), expired); err != nil {
		t.Fatalf("追加过期豁免失败：%v", err)
	}
	if _, ok := approveWaiverActive(approveWaiverLedger(), "judge-y", now); ok {
		t.Fatalf("已到期豁免不许判「有」")
	}
	rows, err := approveWaiverRows()
	if err != nil {
		t.Fatalf("列豁免账失败：%v", err)
	}
	if len(rows) != 2 || rows[0]["judge"] != "judge-x" || rows[1]["judge"] != "judge-y" {
		t.Fatalf("豁免列账 = %v，want 判据名字典序两条", rows)
	}
	if rows[1]["expired"] != "true" || rows[1]["state"] != "已到期" {
		t.Fatalf("过期那条的显示 = %v，want expired=true / state=已到期", rows[1])
	}
}

func TestApproveSignoffFieldsClosedSet(t *testing.T) {
	has := func(fields []string, want string) bool {
		for _, f := range fields {
			if f == want {
				return true
			}
		}
		return false
	}
	for _, k := range []string{"task_id", "approver", "signed_at", "scope", "note", "state", "path"} {
		if !has(approveSignoffFields, k) {
			t.Fatalf("签核字段表缺 %q", k)
		}
	}
	for _, k := range []string{"judge", "approver", "reason", "ttl", "expires_at", "expired", "state", "path"} {
		if !has(approveWaiverFields, k) {
			t.Fatalf("豁免字段表缺 %q", k)
		}
	}
}
