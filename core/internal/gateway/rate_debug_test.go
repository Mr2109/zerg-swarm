package gateway

// rate_debug_test.go —— 速率插桩的两态（2026-12-07 · GAP-20261207-10）。
//
// 为什么钉它：面板 output 读数 2645 t/s 而引擎真值 45 t/s，读码已排除「没采到」，
// 只剩「采错了」——必须靠运行时那行 `branch=…` 才能分清走的是 timings 还是 usage 回退。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRateDebugWritesBranchWhenEnabled(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rate.log")
	t.Setenv("ZERG_RATE_DEBUG", p)

	g := &Gateway{rateWin: &RateWindow{}}
	body := []byte(`{"timings":{"prompt_n":10,"prompt_ms":100,"prompt_per_second":100,"predicted_n":20,"predicted_ms":200,"predicted_per_second":100}}`)
	g.recordRate("pc01", body, time.Second)

	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("开启开关后必须落一行取证：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "branch=timings") {
		t.Fatalf("应记 branch=timings，实得：%q", s)
	}
	if !strings.Contains(s, "outTok=20") {
		t.Fatalf("应记输出 token 数，实得：%q", s)
	}
}

// 负控位：开关不设 ⇒ **一个字节都不许落**（生产零开销，不是"写个小文件也无所谓"）。
func TestRateDebugSilentWhenDisabled(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rate-off.log")
	t.Setenv("ZERG_RATE_DEBUG", "")

	g := &Gateway{rateWin: &RateWindow{}}
	g.recordRate("pc01", []byte(`{"timings":{"prompt_n":1,"prompt_ms":1,"predicted_n":1,"predicted_ms":1}}`), time.Second)

	if _, err := os.Stat(p); err == nil {
		t.Fatalf("开关没设却落了取证文件（%s）⇒ 生产会被写满", p)
	}
}
