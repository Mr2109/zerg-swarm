package eggrounds

import (
	"path/filepath"
	"testing"
)

// GAP-20261208-04：Load 认 ZERG_EGG_ROOT —— 非空 ⇒ 单根覆盖、Source="env:ZERG_EGG_ROOT"（最高优先）。
func TestLoadZergEggRootEnv(t *testing.T) {
	home := t.TempDir()

	// 断言1：不设 env（空）⇒ 默认根 <home>/.zerg/eggs
	t.Run("no_env_default_root", func(t *testing.T) {
		t.Setenv("ZERG_EGG_ROOT", "") // 语义：非空 ⇒ 覆盖；空 = 未设
		cfg := Load(home)
		want := filepath.Join(home, ".zerg", "eggs")
		if len(cfg.EggRoots) != 1 || cfg.EggRoots[0] != want {
			t.Fatalf("EggRoots = %v, want [%s]", cfg.EggRoots, want)
		}
	})

	// 断言2：ZERG_EGG_ROOT 非空 ⇒ EggRoots 恰为 ["/tmp/zz-eggs"]（单根）且 Source 打标
	t.Run("env_override_single_root", func(t *testing.T) {
		t.Setenv("ZERG_EGG_ROOT", "/tmp/zz-eggs")
		cfg := Load(home)
		if len(cfg.EggRoots) != 1 || cfg.EggRoots[0] != "/tmp/zz-eggs" {
			t.Fatalf("EggRoots = %v, want [/tmp/zz-eggs]", cfg.EggRoots)
		}
		if cfg.Source != "env:ZERG_EGG_ROOT" {
			t.Fatalf("Source = %q, want %q", cfg.Source, "env:ZERG_EGG_ROOT")
		}
	})

	// 断言3：env 指向的路径不需要存在（只比字符串，不 stat）
	t.Run("env_path_need_not_exist", func(t *testing.T) {
		ghost := filepath.Join(home, "no-such-dir", "zz-eggs") // 必不存在
		t.Setenv("ZERG_EGG_ROOT", ghost)
		cfg := Load(home)
		if len(cfg.EggRoots) != 1 || cfg.EggRoots[0] != ghost {
			t.Fatalf("EggRoots = %v, want [%s]", cfg.EggRoots, ghost)
		}
	})
}
