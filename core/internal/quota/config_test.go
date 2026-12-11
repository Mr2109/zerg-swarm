package quota

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "quota.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("写临时配置失败: %v", err)
	}
	return p
}

// 判据 1：缺文件 ⇒ (nil, nil)
func TestLoadConfig_MissingFile(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join(t.TempDir(), "no-such.yaml"))
	if err != nil {
		t.Fatalf("缺文件应返回 err=nil，实际 %v", err)
	}
	if cfg != nil {
		t.Fatalf("缺文件应返回 cfg=nil，实际 %+v", cfg)
	}
}

// 判据 2：model@machine 精确优先于 model
func TestTierFor_ModelAtMachineBeatsModel(t *testing.T) {
	p := writeFile(t, `
timezone: Asia/Shanghai
tiers:
  heavy:
    daily: 100
  light:
    daily: 10
models:
  qwen38: light
  qwen38@gpu-a: heavy
`)
	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatalf("LoadConfig 失败: %v", err)
	}
	tier, hitRule, err := cfg.TierFor("qwen38", "gpu-a")
	if err != nil {
		t.Fatalf("TierFor 不应报错: %v", err)
	}
	if tier != "heavy" {
		t.Errorf("应取 @ 那条的 tier=heavy，实际 %q", tier)
	}
	if !strings.Contains(hitRule, "@") {
		t.Errorf("hitRule 应含 @，实际 %q", hitRule)
	}
}

// 判据 3：非法 YAML / limit=-1 / 未知顶层键 ⇒ 三者都返回 error
func TestLoadConfig_FailClosed(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"非法YAML", "tiers: [unclosed\n  bad: : :\n"},
		{"limit为负", "tiers:\n  heavy:\n    daily: -1\n"},
		{"未知顶层键", "foo: bar\ntiers:\n  heavy:\n    daily: 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := LoadConfig(writeFile(t, tc.content))
			if err == nil {
				t.Fatalf("应返回 error，实际 cfg=%+v err=nil", cfg)
			}
			if cfg != nil {
				t.Errorf("出错时应返回 nil cfg，实际 %+v", cfg)
			}
		})
	}
}
