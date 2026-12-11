package quota

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTempConfig 在临时目录写一份 YAML 并返回路径（不碰仓内文件）。
func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "quota.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("写临时配置失败: %v", err)
	}
	return p
}

// 判据 1：合法配置 ⇒ 无错，各字段按 YAML 落位。
func TestLoadConfig_Valid(t *testing.T) {
	p := writeTempConfig(t, `timezone: Asia/Shanghai
tiers:
  free: {daily: 0}
  expensive: {daily: 1000, monthly: 50000}
models:
  qwen4-35b: free
  qwen38-strata@pc01: expensive
wildcard:
  qwen38-*: expensive
`)
	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatalf("合法配置应无错，实得: %v", err)
	}
	if cfg == nil {
		t.Fatal("合法配置不应返回 nil")
	}
	if got := cfg.Tiers["expensive"].Daily; got != 1000 {
		t.Errorf("Tiers[expensive].Daily = %d, want 1000", got)
	}
	if got := cfg.Tiers["expensive"].Monthly; got != 50000 {
		t.Errorf("Tiers[expensive].Monthly = %d, want 50000", got)
	}
	if got := cfg.Models["qwen38-strata@pc01"]; got != "expensive" {
		t.Errorf("Models[qwen38-strata@pc01] = %q, want expensive", got)
	}
	if got := cfg.Wildcard["qwen38-*"]; got != "expensive" {
		t.Errorf("Wildcard[qwen38-*] = %q, want expensive", got)
	}
}

// 判据 2：缺 timezone ⇒ 落缺省值 Asia/Shanghai。
func TestLoadConfig_DefaultTimezone(t *testing.T) {
	p := writeTempConfig(t, `tiers:
  free: {daily: 0}
`)
	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatalf("缺 timezone 不应报错，实得: %v", err)
	}
	if cfg.Timezone != "Asia/Shanghai" {
		t.Errorf("Timezone = %q, want Asia/Shanghai", cfg.Timezone)
	}
}

// 判据 3：未知顶层键 ⇒ 返回 error（KnownFields 挡下）。
func TestLoadConfig_UnknownTopLevelKey(t *testing.T) {
	p := writeTempConfig(t, `timezone: Asia/Shanghai
bogus: 1
`)
	if _, err := LoadConfig(p); err == nil {
		t.Fatal("未知顶层键 bogus 应返回 error，实得 nil")
	}
}

// 判据 4：limit 为负 ⇒ 返回 error。
func TestLoadConfig_NegativeLimit(t *testing.T) {
	p := writeTempConfig(t, `tiers:
  bad: {daily: -1}
`)
	if _, err := LoadConfig(p); err == nil {
		t.Fatal("daily: -1 应返回 error，实得 nil")
	}
}
