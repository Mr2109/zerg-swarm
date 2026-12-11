package prioqueue

// report_test.go —— 把"数值 + 曲线"打成可粘进文档的表（读数面，不是判据面）。
//
// 只跑本件：cd core && go test ./internal/prioqueue/ -run '^TestReport' -v -count=1

import (
	"testing"
	"time"
)

func TestReportWeightsAndAging(t *testing.T) {
	p := New(DefaultConfig())
	cfg := p.Config()

	t.Logf("三档权重（越高越先）：interactive=%d  cocoon=%d  batch=%d",
		WeightInteractive, WeightCocoon, WeightBatch)
	t.Logf("档差：interactive−cocoon=%d  cocoon−batch=%d  ⇒ 最小档差=%d",
		WeightInteractive-WeightCocoon, WeightCocoon-WeightBatch, WeightCocoon-WeightBatch)
	t.Logf("老化：单位=%v 单步=+%d 封顶=+%d（%d 格饱和）",
		cfg.AgingUnit, cfg.AgingStep, cfg.AgingCap, cfg.AgingCap/cfg.AgingStep)
	t.Logf("保留位：N=%d（低档至少 1/%d 容量）· 门槛等待=%v · 记账单位=%s",
		cfg.ReserveN, cfg.ReserveN, cfg.ReserveMinWait, ledgerUnit(cfg))
	t.Logf("粘性：命中=+%d 不命中=+0（无负分）· TTL=%v", cfg.AffinityBonus, cfg.AffinityTTL)
	t.Logf("%-10s %-6s %-10s %-10s", "wait", "aging", "batch_eff", "cocoon_eff")
	for _, w := range []time.Duration{0, 15 * time.Second, 30 * time.Second, 45 * time.Second, 60 * time.Second, 90 * time.Second, 120 * time.Second, 150 * time.Second, 180 * time.Second} {
		a := p.AgingScore(w)
		t.Logf("%-10v +%-5d %-10d %-10d", w, a, WeightBatch+a, WeightCocoon+a)
	}
	t.Logf("边界（含粘性命中）：batch 饱和=%d < cocoon 新到=%d；cocoon 饱和=%d < interactive 新到=%d",
		WeightBatch+cfg.AgingCap+cfg.AffinityBonus, WeightCocoon,
		WeightCocoon+cfg.AgingCap+cfg.AffinityBonus, WeightInteractive)
	t.Logf("配置自检：%v", cfg.Check())
}

func ledgerUnit(c Config) string {
	if c.ReserveByCount {
		return "派发次数（仅对照实验）"
	}
	return "槽位秒（缺省）"
}
