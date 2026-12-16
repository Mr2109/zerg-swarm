package codeopt

import (
	"testing"
)

func fullCriteria() map[string]string {
	m := make(map[string]string, 12)
	for i := 1; i <= 12; i++ {
		m["C"+itoa(i)] = "pass"
	}
	return m
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// R2 审阅 #5：applied/rejected 是终态，Next() 绝不能再返回。
func TestNextExcludesApplied(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenPool(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	hi := Candidate{
		ID: "CO-HI", UnitKey: "a.go@x", File: "a.go", Symbol: "Hi",
		PatchPath: "patches/CO-HI.patch", Status: "pooled", ValueScore: 99, Criteria: fullCriteria(),
		CreatedAt: "2026-12-11T00:00:00Z",
		Rollback:  Rollback{File: "a.go", SHA256: "abc", Line: 1},
	}
	lo := Candidate{
		ID: "CO-LO", UnitKey: "b.go@y", File: "b.go", Symbol: "Lo",
		PatchPath: "patches/CO-LO.patch", Status: "pooled", ValueScore: 10, Criteria: fullCriteria(),
		CreatedAt: "2026-12-11T00:00:01Z",
		Rollback:  Rollback{File: "b.go", SHA256: "def", Line: 2},
	}
	for _, c := range []Candidate{hi, lo} {
		if ok, reason, err := p.Put(c); err != nil || !ok {
			t.Fatalf("Put(%s) failed: ok=%v reason=%s err=%v", c.ID, ok, reason, err)
		}
	}

	got, ok, err := p.Next()
	if err != nil || !ok || got.ID != "CO-HI" {
		t.Fatalf("Next() 应先给最高分 CO-HI，得 %q ok=%v err=%v", got.ID, ok, err)
	}
	if err := p.MarkApplied("CO-HI", "deadbeef"); err != nil {
		t.Fatal(err)
	}
	got, ok, err = p.Next()
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.ID != "CO-LO" {
		t.Fatalf("已 applied 的不能被再领；应得 CO-LO，得 %q ok=%v", got.ID, ok)
	}
	if err := p.MarkRejected("CO-LO", "test_red"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := p.Next(); ok {
		t.Fatal("全部终态后 Next() 应返回 ok=false")
	}
}

// R2 审阅 #4：调用方漏归一化（传 >1）不得算出 >100。
func TestComputeValueScoreClamp(t *testing.T) {
	if got := ComputeValueScore(2, 2, 2); got != 100 {
		t.Fatalf("超界输入应钳到 100，得 %d", got)
	}
	if got := ComputeValueScore(-1, -1, -1); got != 0 {
		t.Fatalf("负输入应钳到 0，得 %d", got)
	}
	if got := ComputeValueScore(1, 1, 1); got != 100 {
		t.Fatalf("全 1 应 100，得 %d", got)
	}
}
