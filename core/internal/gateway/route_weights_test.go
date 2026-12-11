package gateway

import (
	"os"
	"path/filepath"
	"testing"
)

// 缺省：文件不存在 ⇒ 回退编译期默认（零回归）
func TestLoadRouteWeights_MissingFile(t *testing.T) {
	cfg := LoadRouteWeights(t.TempDir())
	if cfg.Weights == nil || cfg.Ledger == nil {
		t.Fatalf("Weights/Ledger 不应为 nil，实得 %+v", cfg)
	}
	if cfg.Weights.Resident != 8 || cfg.Weights.FullLoad != -8 {
		t.Fatalf("缺省值应与硬编码一致（resident=8/full_load=-8），实得 %+v", cfg.Weights)
	}
}

// 字段缺失：保留默认，不静默退 0
func TestLoadRouteWeights_MissingFieldKeepsDefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatalf("建 config 目录失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, routeWeightsPath),
		[]byte("weights:\n  resident: 0\n"), 0o644); err != nil {
		t.Fatalf("写配置失败：%v", err)
	}
	cfg := LoadRouteWeights(dir)
	if cfg.Weights.Resident != 0 {
		t.Fatalf("resident 应被覆盖为 0，实得 %d", cfg.Weights.Resident)
	}
	if cfg.Weights.Healthy != 1 {
		t.Fatalf("healthy 缺失应保留默认 1，实得 %d", cfg.Weights.Healthy)
	}
}

// 校验：非零但荒谬的值也要拦住
func TestValidateRouteWeights_Rejects(t *testing.T) {
	bad := RouteWeightsConfig{
		Weights: &RouteWeight{Resident: 0, Healthy: 100, FullLoad: 5},
		Ledger:  DefaultRouteWeights(),
	}
	iss := ValidateRouteWeights(bad)
	if len(iss) < 3 {
		t.Fatalf("应拦截 3 条（resident=0 / healthy=100 / full_load=5），实得 %d 条：%v", len(iss), iss)
	}
}

// 校验：默认值必须全部通过
func TestValidateRouteWeights_DefaultsPass(t *testing.T) {
	if iss := ValidateRouteWeights(RouteWeightsConfig{
		Weights: DefaultRouteWeights(),
		Ledger:  DefaultRouteWeights(),
	}); len(iss) != 0 {
		t.Fatalf("默认值应通过校验，实得 %v", iss)
	}
}
