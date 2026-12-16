package main

// cocoon_audit_test.go —— 茧生命周期审计的判据（2026-12-12 · 设计稿第 3 步）。
//
// 钉三件：① 一行一个 JSON（append-only 的前提）② 字段齐（ts/cocoon_id/event/from/to/why）
// ③ 只追加不改写（两次调用 ⇒ 两行，前一行逐字节不动）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCocoonAuditAppend(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	var e strings.Builder
	cocoonAuditAppend(&e, "open", "c1", "", "running", "cocoon open")
	cocoonAuditAppend(&e, "close", "c1", "running", "gone", "cocoon close --purge")
	if e.Len() != 0 {
		t.Fatalf("正常写审计不该报错，得 %q", e.String())
	}

	p := filepath.Join(dir, "cocoon-audit.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("审计件读不到：%v", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("两次调用应两行，得 %d 行：%q", len(lines), string(b))
	}
	for i, want := range []struct{ event, from, to string }{
		{"open", "", "running"},
		{"close", "running", "gone"},
	} {
		var rec map[string]string
		if err := json.Unmarshal([]byte(lines[i]), &rec); err != nil {
			t.Fatalf("第 %d 行不是合法 JSON：%v（%q）", i+1, err, lines[i])
		}
		if rec["event"] != want.event || rec["from"] != want.from || rec["to"] != want.to {
			t.Fatalf("第 %d 行事件面不对：%v", i+1, rec)
		}
		if rec["cocoon_id"] != "c1" || rec["ts"] == "" || rec["why"] == "" {
			t.Fatalf("第 %d 行字段不齐：%v", i+1, rec)
		}
	}

	// 只追加：第一行在追加前后必须逐字节相同。
	first := lines[0]
	cocoonAuditAppend(&e, "open", "c2", "", "running", "cocoon open")
	b2, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(b2), first+"\n") {
		t.Fatalf("追加把前面的行改了：前 %q / 后 %q", first, string(b2))
	}
}
