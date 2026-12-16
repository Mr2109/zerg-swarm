package gateway

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTotalsThrottleNoLoss(t *testing.T) {
	// 判据1：连续100次AddSplit，节流不丢计数
	tmpDir := t.TempDir()
	totalsPath := filepath.Join(tmpDir, "t.json")

	w := &RateWindow{}
	w.SetTotalsPath(totalsPath)

	for i := 0; i < 100; i++ {
		w.AddSplit("h", 1, 0, 2, 0)
	}

	in, out, ok := w.TotalsSplit("h")
	if !ok {
		t.Fatal("TotalsSplit returned ok=false")
	}
	if in != 100 {
		t.Errorf("in = %d, want 100", in)
	}
	if out != 200 {
		t.Errorf("out = %d, want 200", out)
	}

	// 判据2：手动saveTotalsLocked后，新建RateWindow读同一件，计数仍在
	w.mu.Lock()
	w.saveTotalsLocked()
	w.mu.Unlock()

	w2 := &RateWindow{}
	w2.SetTotalsPath(totalsPath)
	in2, out2, ok2 := w2.TotalsSplit("h")
	if !ok2 {
		t.Fatal("TotalsSplit on new window returned ok=false")
	}
	if in2 != 100 {
		t.Errorf("after reload: in = %d, want 100", in2)
	}
	if out2 != 200 {
		t.Errorf("after reload: out = %d, want 200", out2)
	}

	// 判据3：SetTotalsPath("")不持久化，AddSplit不panic，计数照常
	w3 := &RateWindow{}
	w3.SetTotalsPath("")
	for i := 0; i < 10; i++ {
		w3.AddSplit("h", 1, 0, 2, 0)
	}
	in3, out3, ok3 := w3.TotalsSplit("h")
	if !ok3 {
		t.Fatal("TotalsSplit without persistence returned ok=false")
	}
	if in3 != 10 {
		t.Errorf("no-persist: in = %d, want 10", in3)
	}
	if out3 != 20 {
		t.Errorf("no-persist: out = %d, want 20", out3)
	}

	// 清理
	os.Remove(totalsPath)
}
