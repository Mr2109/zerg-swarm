package gateway

import (
	"testing"
	"time"
)

// GAP-20261212-12（2026-12-13）：实测速率要有**样本条数**门槛。
// 病：短生成时一两样本就把 Σtok/Σns 放大，面板冒出与自报并排的偏高数字（实测 68.3 vs 67.3）。
// ★ 关键：门槛必须数"样本条数"，不是数"桶数"（桶宽 10s / 60s 窗口最多 7 桶 ⇒ 数桶永远不到 30）。
func TestRateWindowMinSamples(t *testing.T) {
	w := &RateWindow{hosts: map[string]*hostRate{}}
	const host = "h1"

	// ① 样本不足（5 条）⇒ 不出数
	for i := 0; i < 5; i++ {
		w.AddMeasuredOut(host, 100, 100*time.Millisecond)
	}
	if r, ok := w.SampleMeasuredOut(host, time.Minute); ok || r != 0 {
		t.Fatalf("样本 5 条 < 门槛 30 ⇒ 应不出数，实际 rate=%.2f ok=%v", r, ok)
	}

	// ② 样本攒够（再 40 条）⇒ 出数，且量级正确（100 token / 0.1s = 1000 tok/s）
	for i := 0; i < 40; i++ {
		w.AddMeasuredOut(host, 100, 100*time.Millisecond)
	}
	r, ok := w.SampleMeasuredOut(host, time.Minute)
	if !ok {
		t.Fatalf("样本 45 条 ≥ 门槛 ⇒ 应出数")
	}
	if r < 900 || r > 1100 {
		t.Fatalf("速率应为 ~1000 tok/s，实际 %.1f", r)
	}
}

// 空窗口（没有样本）⇒ 不出数（旧行为不许回归）。
func TestRateWindowNoSamples(t *testing.T) {
	w := &RateWindow{hosts: map[string]*hostRate{}}
	if r, ok := w.SampleMeasuredOut("nobody", time.Minute); ok || r != 0 {
		t.Fatalf("无样本应 ok=false、rate=0，实际 rate=%.2f ok=%v", r, ok)
	}
}
