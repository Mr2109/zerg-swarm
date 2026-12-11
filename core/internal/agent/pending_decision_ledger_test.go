package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAppendRejectsMissingField(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	path := pendingDecisionPath()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("文件应先不存在，err=%v", err)
	}
	p := &PendingDecision{ID: "x"} // 缺四段
	if err := AppendPendingDecision(p); err == nil {
		t.Fatal("缺字段应拒记，未报错")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("拒记后文件不应存在，err=%v", err)
	}
}

func TestAppendAndList(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	p := &PendingDecision{
		ID:     "GAP-1",
		Need:   "要什么",
		How:    "怎么做会怎样",
		Blocks: "阻塞谁",
		Due:    "2006-01-02",
	}
	if err := AppendPendingDecision(p); err != nil {
		t.Fatalf("落账失败: %v", err)
	}
	list, err := ListPendingDecisions()
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("期望 1 行，实际 %d", len(list))
	}
	got := list[0]
	if got.ID != "GAP-1" || got.Need != "要什么" || got.How != "怎么做会怎样" || got.Blocks != "阻塞谁" || got.Due != "2006-01-02" {
		t.Fatalf("读回值不匹配: %+v", got)
	}
	if got.State != "pending" {
		t.Fatalf("缺省 State 应 pending，实际 %q", got.State)
	}
	if got.At == "" {
		t.Fatal("At 应自动填")
	}
}

func TestOverdue(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	now := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	// 过期（昨天）
	if err := AppendPendingDecision(&PendingDecision{ID: "old", Need: "n", How: "h", Blocks: "b", Due: "2026-11-06"}); err != nil {
		t.Fatal(err)
	}
	// 未过期（明天）
	if err := AppendPendingDecision(&PendingDecision{ID: "future", Need: "n", How: "h", Blocks: "b", Due: "2026-11-08"}); err != nil {
		t.Fatal(err)
	}
	od, err := OverduePendingDecisions(now)
	if err != nil {
		t.Fatalf("overdue 失败: %v", err)
	}
	if len(od) != 1 || od[0].ID != "old" {
		t.Fatalf("期望仅 old 过期，实际 %+v", od)
	}
}

func TestListSkipsBadLine(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	path := pendingDecisionPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// 手工写一行坏 JSON
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{not valid json\n")
	_, _ = f.WriteString(`{"id":"good","need":"n","how":"h","blocks":"b","due":"2006-01-02"}` + "\n")
	f.Close()

	list, err := ListPendingDecisions()
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("期望跳过坏行返回 1 行，实际 %d", len(list))
	}
	if list[0].ID != "good" {
		t.Fatalf("应为 good，实际 %q", list[0].ID)
	}
}
