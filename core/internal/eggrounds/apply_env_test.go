package eggrounds

import (
	"reflect"
	"testing"
)

func TestApplyEggRootEnv(t *testing.T) {
	// 1. env 为空 ⇒ 传入 cfg 原样返回（EggRoots 与 Source 都不变）
	t.Run("empty_env_returns_cfg_unchanged", func(t *testing.T) {
		t.Setenv("ZERG_EGG_ROOT", "")
		cfg := Config{
			EggRoots: []string{"/a", "/b"},
			MntRoot:  "/mnt",
			Source:   "default",
		}
		got := applyEggRootEnv(cfg)
		if !reflect.DeepEqual(got.EggRoots, cfg.EggRoots) {
			t.Errorf("EggRoots = %v, want %v", got.EggRoots, cfg.EggRoots)
		}
		if got.Source != cfg.Source {
			t.Errorf("Source = %q, want %q", got.Source, cfg.Source)
		}
	})

	// 2. env="/tmp/zz" ⇒ EggRoots 恰为 []string{"/tmp/zz"}、Source=="env:ZERG_EGG_ROOT"，MntRoot 保持传入值不变
	t.Run("env_set_overrides_roots_and_source", func(t *testing.T) {
		t.Setenv("ZERG_EGG_ROOT", "/tmp/zz")
		cfg := Config{
			EggRoots: []string{"/a", "/b"},
			MntRoot:  "/mnt",
			Source:   "default",
		}
		got := applyEggRootEnv(cfg)
		want := []string{"/tmp/zz"}
		if !reflect.DeepEqual(got.EggRoots, want) {
			t.Errorf("EggRoots = %v, want %v", got.EggRoots, want)
		}
		if got.Source != "env:ZERG_EGG_ROOT" {
			t.Errorf("Source = %q, want %q", got.Source, "env:ZERG_EGG_ROOT")
		}
		if got.MntRoot != cfg.MntRoot {
			t.Errorf("MntRoot = %q, want %q", got.MntRoot, cfg.MntRoot)
		}
	})

	// 3. 传入 cfg 已有 3 个根 + env 非空 ⇒ 结果只剩 1 个根（env 单根覆盖）
	t.Run("three_roots_collapsed_to_env_single_root", func(t *testing.T) {
		t.Setenv("ZERG_EGG_ROOT", "/tmp/zz")
		cfg := Config{
			EggRoots: []string{"/a", "/b", "/c"},
			MntRoot:  "/mnt",
			Source:   "default",
		}
		got := applyEggRootEnv(cfg)
		if len(got.EggRoots) != 1 {
			t.Fatalf("len(EggRoots) = %d, want 1 (got %v)", len(got.EggRoots), got.EggRoots)
		}
		if got.EggRoots[0] != "/tmp/zz" {
			t.Errorf("EggRoots[0] = %q, want %q", got.EggRoots[0], "/tmp/zz")
		}
	})
}
