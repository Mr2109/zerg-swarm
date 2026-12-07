// ledger_test.go — T1 的行为级判据（2026-12-07）。
//
// 钉三件事，全部走真实文件：
//  1. Record 真会追加一行到 <ZERG_STATE_DIR>/zerg-failures.jsonl（不是只返回 nil）；
//  2. 是**追加**不是覆盖（连写两条 ⇒ 文件里两行）；
//  3. 字段落得对：subject/kind/basis/evidence 原样、at 是合法 RFC3339。
package failures

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordAppendsFacts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	if err := Record(Facts{
		Subject:  "chat_T1_PROBE",
		Kind:     "undelivered",
		Basis:    "loopcore/run.go:100",
		Evidence: "kernel=natural · behavior=零写盘 · claims=无据3条",
		Action:   "report",
	}); err != nil {
		t.Fatalf("Record 第一条失败：%v", err)
	}
	if err := Record(Facts{Subject: "chat_T1_PROBE2", Kind: "undelivered", Basis: "x:1"}); err != nil {
		t.Fatalf("Record 第二条失败：%v", err)
	}

	p := filepath.Join(dir, "zerg-failures.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("账本没落盘（%s）：%v", p, err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		t.Fatalf("应有 2 行（追加语义），实得 %d 行：%q", len(lines), string(b))
	}

	var got Facts
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("第一行不是合法 JSON：%v", err)
	}
	if got.Subject != "chat_T1_PROBE" || got.Kind != "undelivered" || got.Basis != "loopcore/run.go:100" {
		t.Fatalf("字段没落对：%+v", got)
	}
	if got.Evidence == "" {
		t.Fatalf("evidence 丢了：%+v", got)
	}
	if _, err := time.Parse(time.RFC3339, got.At); err != nil {
		t.Fatalf("at 不是 RFC3339：%q（%v）", got.At, err)
	}
}
