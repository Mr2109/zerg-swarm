package gateway

import (
	"os"
	"path/filepath"
	"testing"
)

// 判据 1：写了就落盘，重启（新实例读同一件）累计还在
func TestRateWindowTotalsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "token_totals.json")

	w1 := &RateWindow{}
	w1.SetTotalsPath(p)
	w1.AddSplit("Mr2109", 100, 0, 200, 0)
	w1.mu.Lock()
	w1.saveTotalsLocked()
	w1.mu.Unlock()

	if _, err := os.Stat(p); err != nil {
		t.Fatalf("应已落盘：%v", err)
	}

	w2 := &RateWindow{}
	w2.SetTotalsPath(p) // 等价于「进程重启后读回」
	in, out, ok := w2.TotalsSplit("Mr2109")
	if !ok || in != 100 || out != 200 {
		t.Fatalf("重启后应保留：in=%d out=%d ok=%v want 100/200", in, out, ok)
	}
}

// 判据 2：读回后继续累加（不是覆盖）
func TestRateWindowTotalsKeepAccumulating(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "t.json")
	w1 := &RateWindow{}
	w1.SetTotalsPath(p)
	w1.AddSplit("Mr2109", 100, 0, 200, 0)
	w1.mu.Lock()
	w1.saveTotalsLocked()
	w1.mu.Unlock()

	w2 := &RateWindow{}
	w2.SetTotalsPath(p)
	w2.AddSplit("Mr2109", 50, 0, 25, 0)
	in, out, _ := w2.TotalsSplit("Mr2109")
	if in != 150 || out != 225 {
		t.Fatalf("应累加：in=%d out=%d want 150/225", in, out)
	}
}

// 判据 3：件损坏 ⇒ 不炸，按零起算（只告警）
func TestRateWindowTotalsCorruptFileTolerated(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(p, []byte("{不是 json"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &RateWindow{}
	w.SetTotalsPath(p) // 不应 panic
	w.AddSplit("Mr2109", 10, 0, 20, 0)
	in, out, _ := w.TotalsSplit("Mr2109")
	if in != 10 || out != 20 {
		t.Fatalf("坏件应清零起算：in=%d out=%d", in, out)
	}
}
