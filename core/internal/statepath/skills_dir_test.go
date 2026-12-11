package statepath

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolateHome — 把 HOME 指到临时目录（配置真源落 ~/.zerg/config.yaml ⇒ 测试必须隔离，
// 否则跑在有配置的机器上会拿到用户真配置，判据就不可复现）。
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// TestSkillsDir_EnvOverride — 环境变量优先（显式覆盖：测试/演练的逃生门）。
func TestSkillsDir_EnvOverride(t *testing.T) {
	isolateHome(t)
	t.Setenv("ZERG_SKILLS_DIR", "/tmp/some-skills")
	if got := SkillsDir(); got != "/tmp/some-skills" {
		t.Fatalf("ZERG_SKILLS_DIR 应优先生效，实得 %q", got)
	}
}

// TestSkillsDir_ResolvesRepoDir — 未设环境变量、无配置文件时解析到仓库内技能目录。
func TestSkillsDir_ResolvesRepoDir(t *testing.T) {
	isolateHome(t)
	t.Setenv("ZERG_SKILLS_DIR", "")
	d := SkillsDir()
	if d == "" {
		t.Fatal("未设 ZERG_SKILLS_DIR 时应能解析出仓库内技能目录（仓库根/core/internal/agent/skills）")
	}
	if !strings.HasSuffix(filepath.ToSlash(d), "core/internal/agent/skills") {
		t.Fatalf("解析结果不像技能目录：%s", d)
	}
	st, err := os.Stat(d)
	if err != nil || !st.IsDir() {
		t.Fatalf("解析出的目录不可用：%s (%v)", d, err)
	}
	for _, name := range []string{"code-optimization", "ca-troubleshooting"} {
		if _, err := os.Stat(filepath.Join(d, name, "SKILL.md")); err != nil {
			t.Errorf("技能 %s 应有 SKILL.md：%v", name, err)
		}
	}
}

// TestSkillsDir_NoGuessWhenMissing — 工作区指到空目录、无配置时返回空串（不猜、不假装有）。
func TestSkillsDir_NoGuessWhenMissing(t *testing.T) {
	isolateHome(t)
	t.Setenv("ZERG_SKILLS_DIR", "")
	t.Setenv("ZERG_WORKSPACE", t.TempDir())
	if got := SkillsDir(); got != "" {
		t.Fatalf("仓库内没有技能目录时应返回空串，实得 %q", got)
	}
}

// TestSkillsDir_FromConfig — 配置文件里的 skills_dir 生效（目录必须在，且在就赢过仓内默认）。
func TestSkillsDir_FromConfig(t *testing.T) {
	home := isolateHome(t)
	t.Setenv("ZERG_SKILLS_DIR", "")

	lib := filepath.Join(home, "mylib")
	if err := os.MkdirAll(filepath.Join(lib, "demo-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "demo-skill", "SKILL.md"), []byte("---\nname: demo-skill\ndescription: x\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".zerg"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "skills_dir: " + lib + "\n"
	if err := os.WriteFile(filepath.Join(home, ".zerg", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := SkillsDir(); got != lib {
		t.Fatalf("配置里的 skills_dir 应生效，want %q got %q", lib, got)
	}
}

// TestSkillsDir_ConfigTildeAndMissing — `~/` 前缀可展开；目录不存在 ⇒ 回落（不猜）。
func TestSkillsDir_ConfigTildeAndMissing(t *testing.T) {
	home := isolateHome(t)
	t.Setenv("ZERG_SKILLS_DIR", "")

	lib := filepath.Join(home, "tilde-lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".zerg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".zerg", "config.yaml"), []byte("skills_dir: ~/tilde-lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SkillsDir(); got != lib {
		t.Fatalf("~/ 前缀应展开为 %q，实得 %q", lib, got)
	}

	// 配了不存在的目录 ⇒ 回落仓内默认（不是空串、也不是那个不存在的路径）
	if err := os.WriteFile(filepath.Join(home, ".zerg", "config.yaml"), []byte("skills_dir: "+filepath.Join(home, "nope")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := SkillsDir()
	if got == filepath.Join(home, "nope") {
		t.Fatalf("配置指向不存在的目录时不该原样返回：%q", got)
	}
	if got != "" && !strings.HasSuffix(filepath.ToSlash(got), "core/internal/agent/skills") {
		t.Fatalf("应回落仓内默认或空串，实得 %q", got)
	}
}

// TestSkillsDir_EnvBeatsConfig — 环境变量 > 配置文件（显式覆盖）。
func TestSkillsDir_EnvBeatsConfig(t *testing.T) {
	home := isolateHome(t)
	cfgDir := filepath.Join(home, "cfg-lib")
	envDir := filepath.Join(home, "env-lib")
	for _, d := range []string{cfgDir, envDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, ".zerg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".zerg", "config.yaml"), []byte("skills_dir: "+cfgDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_SKILLS_DIR", envDir)
	if got := SkillsDir(); got != envDir {
		t.Fatalf("环境变量应覆盖配置，want %q got %q", envDir, got)
	}
}
