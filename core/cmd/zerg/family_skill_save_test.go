// family_skill_save_test.go —— `zerg skill save` 的定向测试（L8 = T9 写入正门）。
//
// 落点：`package main`（内部测试 —— 直调 `cmdSkillSave`）。
// 夹具全在 `t.TempDir()`：`ZERG_SKILLS_DIR` 与 `ZERG_STATE_DIR` 都指过去
// ⇒ ✗ 不碰真技能根、✗ 不碰真状态目录（审计行也落在夹具里）。
//
// 六格（每格都取**退码 + 盘面**，不只看措辞）：
//
//	① 缺「何时用」段 ⇒ rc=1 · 一个字节都不写；② 禁用件（README.md）⇒ rc=1 · 不写；
//	③ 名不合规 ⇒ rc=2 · 不写；④ 合规 ⇒ rc=0 · 落盘字节逐字等于来源 + 人面「写后回读 N 字节」；
//	⑤ 同名已存在 ⇒ 缺 `--replace` rc=14 且现件不变；给了 `--replace` ⇒ rc=0 且覆盖；
//	⑥ 只有警告（事件引用密度）⇒ rc=0 照写（警告不阻断）。
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const skillSaveTGood = "---\nname: ok-skill\ndescription: 触发器\n---\n\n# ok-skill\n\n## When to Use\n\n任务匹配时加载这条技能。\n"

// skillSaveTEnv —— 合成技能根 + 状态目录（都指到 t.TempDir()）。
func skillSaveTEnv(t *testing.T) (root, state string) {
	t.Helper()
	root, state = t.TempDir(), t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", root)
	t.Setenv("ZERG_STATE_DIR", state)
	return root, state
}

// skillSaveTSrc —— 写一件来源（返回路径）。
func skillSaveTSrc(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "src.md")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// skillSaveTInv —— 最小 invocation（写面直调：`--yes` 由参数决定）。
func skillSaveTInv(name, file string, yes bool, kv map[string][]string) *invocation {
	inv := &invocation{path: []string{"skill", "save"}, args: []string{name}, yes: yes, kv: map[string][]string{}}
	if file != "" {
		inv.kv["--file"] = []string{file}
	}
	for k, v := range kv {
		inv.kv[k] = v
	}
	return inv
}

// skillSaveTRun —— 跑一次，返回 (rc, stdout, stderr)。
func skillSaveTRun(t *testing.T, inv *invocation) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := cmdSkillSave(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

func TestSkillSaveLintBlocksWithoutWriting(t *testing.T) {
	root, _ := skillSaveTEnv(t)

	// ① 缺「何时用」段
	rc, _, errb := skillSaveTRun(t, skillSaveTInv("ok-skill",
		skillSaveTSrc(t, "---\nname: ok-skill\n---\n\n# ok-skill\n\n正文。\n"), true, nil))
	if rc != exitFail {
		t.Fatalf("缺「何时用」段应 rc=1，实得 %d（stderr=%s）", rc, errb)
	}
	if !strings.Contains(errb, "when-to-use") {
		t.Fatalf("应点名规则 when-to-use，实得 stderr：%s", errb)
	}
	if _, err := os.Stat(filepath.Join(root, "ok-skill", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("阻断时**一个字节都不该写**，但 %s/SKILL.md 存在", filepath.Join(root, "ok-skill"))
	}

	// ② 禁用件 README.md
	rc, _, errb = skillSaveTRun(t, skillSaveTInv("ok-skill",
		skillSaveTSrc(t, skillSaveTGood+"\n详见 README.md。\n"), true, nil))
	if rc != exitFail || !strings.Contains(errb, "forbidden-file") {
		t.Fatalf("禁用件应 rc=1 且点名 forbidden-file，实得 rc=%d stderr=%s", rc, errb)
	}
	if _, err := os.Stat(filepath.Join(root, "ok-skill")); !os.IsNotExist(err) {
		t.Fatalf("阻断时不该建技能目录")
	}

	// ③ 名不合规 ⇒ 用法错 2
	rc, _, errb = skillSaveTRun(t, skillSaveTInv("Bad_Name",
		skillSaveTSrc(t, strings.ReplaceAll(skillSaveTGood, "ok-skill", "Bad_Name")), true, nil))
	if rc != exitUsage {
		t.Fatalf("名不合规应 rc=2，实得 %d（stderr=%s）", rc, errb)
	}
	if _, err := os.Stat(filepath.Join(root, "Bad_Name")); !os.IsNotExist(err) {
		t.Fatalf("名不合规时不该建目录")
	}

	// 缺 --yes ⇒ 2（writeGuardYes 第一句，先于任何盘面动作）
	rc, _, _ = skillSaveTRun(t, skillSaveTInv("ok-skill", skillSaveTSrc(t, skillSaveTGood), false, nil))
	if rc != exitUsage {
		t.Fatalf("缺 --yes 应 rc=2，实得 %d", rc)
	}
}

func TestSkillSaveWritesAndReadsBack(t *testing.T) {
	root, state := skillSaveTEnv(t)
	src := skillSaveTSrc(t, skillSaveTGood)

	rc, _, errb := skillSaveTRun(t, skillSaveTInv("ok-skill", src, true, nil))
	if rc != exitOK {
		t.Fatalf("合规正文应 rc=0，实得 %d（stderr=%s）", rc, errb)
	}
	doc := filepath.Join(root, "ok-skill", "SKILL.md")
	got, err := os.ReadFile(doc)
	if err != nil {
		t.Fatalf("应落到 %s：%v", doc, err)
	}
	if string(got) != skillSaveTGood {
		t.Fatalf("落盘字节应与来源逐字相同：\n got=%q\nwant=%q", string(got), skillSaveTGood)
	}
	if want := "写后回读 " + strconv.Itoa(len(got)) + " 字节"; !strings.Contains(errb, want) {
		t.Fatalf("人面应打「%s」，实得 stderr：%s", want, errb)
	}
	// 审计：写面必须留痕（先落盘再改件）
	ab, aerr := os.ReadFile(filepath.Join(state, "skill_audit.jsonl"))
	if aerr != nil || !strings.Contains(string(ab), "skill_save") {
		t.Fatalf("审计行应含 skill_save，实得 err=%v body=%s", aerr, string(ab))
	}
}

func TestSkillSaveReplaceGate(t *testing.T) {
	root, _ := skillSaveTEnv(t)
	if rc, _, errb := skillSaveTRun(t, skillSaveTInv("ok-skill",
		skillSaveTSrc(t, skillSaveTGood), true, nil)); rc != exitOK {
		t.Fatalf("首次写入应 rc=0，实得 %d（%s）", rc, errb)
	}
	doc := filepath.Join(root, "ok-skill", "SKILL.md")
	second := "---\nname: ok-skill\ndescription: 触发器\n---\n\n# ok-skill\n\n## When to Use\n\n第二版。\n"

	// 同名已存在 · 没给 --replace ⇒ 14 · 现件一字不动
	rc, _, errb := skillSaveTRun(t, skillSaveTInv("ok-skill", skillSaveTSrc(t, second), true, nil))
	if rc != exitConflict {
		t.Fatalf("同名已存在应 rc=14，实得 %d（stderr=%s）", rc, errb)
	}
	if !strings.Contains(errb, "--replace") {
		t.Fatalf("应点名 `--replace`，实得 stderr：%s", errb)
	}
	if b, _ := os.ReadFile(doc); string(b) != skillSaveTGood {
		t.Fatalf("被拒时现件不许变，实得：%q", string(b))
	}

	// 给了 --replace ⇒ 覆盖成功
	rc, _, errb = skillSaveTRun(t, skillSaveTInv("ok-skill", skillSaveTSrc(t, second), true,
		map[string][]string{"--replace": {"收紧口径"}}))
	if rc != exitOK {
		t.Fatalf("给了 --replace 应 rc=0，实得 %d（stderr=%s）", rc, errb)
	}
	if b, _ := os.ReadFile(doc); string(b) != second {
		t.Fatalf("覆盖后内容应为第二版，实得：%q", string(b))
	}
}

func TestSkillSaveWarnOnlyStillWrites(t *testing.T) {
	root, _ := skillSaveTEnv(t)
	// 短正文里 1 条事件引用 ⇒ 密度 > 0.5 条/千字符 ⇒ 只警告，照写
	body := "---\nname: ok-skill\n---\n\n## When to Use\n\n修 #12 时加载。\n"
	rc, _, errb := skillSaveTRun(t, skillSaveTInv("ok-skill", skillSaveTSrc(t, body), true, nil))
	if rc != exitOK {
		t.Fatalf("只有警告应照写 rc=0，实得 %d（stderr=%s）", rc, errb)
	}
	if !strings.Contains(errb, "警告 · event-density") {
		t.Fatalf("应点名警告 event-density，实得 stderr：%s", errb)
	}
	if _, err := os.Stat(filepath.Join(root, "ok-skill", "SKILL.md")); err != nil {
		t.Fatalf("警告不该阻断写盘：%v", err)
	}
}

func TestSkillSaveJSON(t *testing.T) {
	skillSaveTEnv(t)
	inv := skillSaveTInv("ok-skill", skillSaveTSrc(t, skillSaveTGood), true, nil)
	inv.jsonGiven = true
	inv.fields = []string{"result", "name", "bytes"}
	rc, out, errb := skillSaveTRun(t, inv)
	if rc != exitOK {
		t.Fatalf("--json 应 rc=0，实得 %d（%s）", rc, errb)
	}
	if !strings.Contains(out, "ok-skill") || !strings.Contains(out, "created") {
		t.Fatalf("--json 应出 result/name 两格，实得 stdout：%s", out)
	}
}
