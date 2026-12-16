// family_skill_lifecycle_test.go —— L19 = T10（CLI 面）的牙。
//
//	① `skill ls` 不带新旗标 ⇒ 人面**逐字不变**（`TestSkillCmdLsVerbatimOld` 拿改动前抓的原文整体对拍）
//	② `--usage` 两列在、且数字随**一次** `RecordSkillUse` 变化（`TestSkillCmdLsUsage`）
//	③ `--state stale` 只出旧的（判据 = agent 台账的 EffectiveState · 本层不自己算天数）
//	④ `archive --dry-run` 不动盘 · 缺 `--yes` ⇒ 2 · `archive --yes` 后目录进 `.archive`
//	⑤ `restore` 能把它挪回来（且台账回 active）
//
// 夹具一律落 `t.TempDir()`（`ZERG_SKILLS_DIR` + `ZERG_STATE_DIR` 两处都隔离）⇒ 不碰真技能根、不碰真台账。
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// skillTInvAt —— 造一枚带旗标的最小 invocation（`--dry-run` / `--yes` 除了进 kv，还要置那两枚真字段：
// `writeGuardYes` 读的是 `inv.dryRun` / `inv.yes`，不是 kv ⇒ 测试里漏置就会拿不到 D2 放行）。
func skillTInvAt(path, args []string, kv map[string]string) *invocation {
	inv := &invocation{path: path, args: args}
	for k, v := range kv {
		inv.kvSet(k, v)
		switch k {
		case "--dry-run":
			inv.dryRun = true
		case "--yes":
			inv.yes = true
		}
	}
	return inv
}

// skillTLedgerSeed —— 整本覆盖写台账（测试要精确控制「闲置多久 / 显式归档」）。
func skillTLedgerSeed(t *testing.T, skills map[string]agent.SkillUsage) {
	t.Helper()
	if err := agent.SaveSkillUsage(agent.SkillUsageLedger{Version: 1, Skills: skills}); err != nil {
		t.Fatalf("种台账失败：%v", err)
	}
}

// skillTTwoSkills —— 两件 `ok` 档技能（`ok-skill` / `cold-skill`），根与状态目录都隔离。
func skillTTwoSkills(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", root)
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	for _, n := range []string{"ok-skill", "cold-skill"} {
		skillTWrite(t, filepath.Join(root, n, "SKILL.md"),
			"---\nname: "+n+"\ndescription: "+n+" 的触发器\n---\n\n# "+n+"\n\n正文。\n")
	}
	return root
}

// skillTTable —— 把 `listCmd` 的非 tty 输出（TSV）拆成表头 + 行，并按名字取行。
func skillTTable(t *testing.T, out string) ([]string, map[string]map[string]string) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatalf("stdout 是空的：%q", out)
	}
	hdr := strings.Split(lines[0], "\t")
	rows := map[string]map[string]string{}
	for _, ln := range lines[1:] {
		if ln == "" {
			continue
		}
		cell := strings.Split(ln, "\t")
		if len(cell) != len(hdr) {
			t.Fatalf("行列数 %d ≠ 表头 %d：%q", len(cell), len(hdr), ln)
		}
		m := map[string]string{}
		for i, h := range hdr {
			m[h] = cell[i]
		}
		if name := m["name"]; name != "" {
			rows[name] = m
		}
	}
	return hdr, rows
}

// ① 逐字不变：golden 是**改动前**跑 `cmdSkillLs` 抓下来的原文（见 L19=T10 的开工记录）。
// 只要有人给旧路径加了列 / 改了列序 / 动了排序，这条就红 —— 不用人眼比对。
func TestSkillCmdLsVerbatimOld(t *testing.T) {
	skillTRoot(t) // 五档夹具（ok / no-desc / no-fm / empty-dir / stray.md）· 顺序稳定
	t.Setenv("ZERG_STATE_DIR", t.TempDir())

	const want = "name\tdescription\tstate\n" +
		"empty-dir\t\tno-skill-md\n" +
		"no-desc\t\tno-description\n" +
		"no-fm\t\tno-frontmatter\n" +
		"ok-skill\t何时加载这条技能\tok\n" +
		"stray.md\t\tnot-a-dir\n"

	var out, errb bytes.Buffer
	if rc := cmdSkillLs(skillTInv(nil), &out, &errb); rc != exitOK {
		t.Fatalf("`skill ls` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if out.String() != want {
		t.Fatalf("不带新旗标时 `skill ls` 人面必须与改动前逐字相同\n实得：%q\n期望：%q", out.String(), want)
	}
	// 也不许多打列（`--usage` 那两列只属于给了旗标的档）
	if strings.Contains(out.String(), "use/view/patch") || strings.Contains(out.String(), "闲置天数") {
		t.Fatalf("不带 `--usage` 却打出了用量列：%q", out.String())
	}
}

// ② `--usage`：两列在；数字随**一次** RecordSkillUse 变化；台账里没有的件打 `-`。
func TestSkillCmdLsUsage(t *testing.T) {
	skillTTwoSkills(t)
	invPath := []string{"skill", "ls"}

	// 首跑：台账还没有这两件 ⇒ 两列都在，但取不到 ⇒ `-`（「没有」不许混成「是 0」）
	var out, errb bytes.Buffer
	if rc := cmdSkillLs(skillTInvAt(invPath, nil, map[string]string{"--usage": "true"}), &out, &errb); rc != exitOK {
		t.Fatalf("`skill ls --usage` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	hdr, rows := skillTTable(t, out.String())
	hasUV, hasIdle := false, false
	for _, h := range hdr {
		switch h {
		case "use/view/patch":
			hasUV = true
		case "闲置天数":
			hasIdle = true
		}
	}
	if !hasUV || !hasIdle {
		t.Fatalf("`--usage` 必须多两列 use/view/patch 与 闲置天数，实得表头 %v", hdr)
	}
	if got := rows["ok-skill"]["use/view/patch"]; got != "-" {
		t.Fatalf("台账里没有的件，use/view/patch 应为 `-`，实得 %q", got)
	}
	if got := rows["ok-skill"]["闲置天数"]; got != "-" {
		t.Fatalf("台账里没有的件，闲置天数应为 `-`，实得 %q", got)
	}

	// 记一次 use ⇒ 恰好 1/0/0（多 +1 都不许：证明读的是台账，不是拿别的数蒙）
	if err := agent.RecordSkillUse("ok-skill"); err != nil {
		t.Fatalf("RecordSkillUse 失败：%v", err)
	}
	out.Reset()
	errb.Reset()
	if rc := cmdSkillLs(skillTInvAt(invPath, nil, map[string]string{"--usage": "true"}), &out, &errb); rc != exitOK {
		t.Fatalf("`skill ls --usage` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	_, rows = skillTTable(t, out.String())
	if got := rows["ok-skill"]["use/view/patch"]; got != "1/0/0" {
		t.Fatalf("RecordSkillUse 一次后应为 1/0/0，实得 %q（stdout=%q）", got, out.String())
	}
	if got := rows["ok-skill"]["闲置天数"]; got != "0" {
		t.Fatalf("刚用过 ⇒ 闲置 0 天，实得 %q", got)
	}
	if got := rows["cold-skill"]["use/view/patch"]; got != "-" {
		t.Fatalf("没记过的件不该被连带记账，cold-skill 实得 %q", got)
	}

	// 再记一次 ⇒ 2/0/0（数字跟着台账走，不是快照）
	if err := agent.RecordSkillUse("ok-skill"); err != nil {
		t.Fatalf("RecordSkillUse 失败：%v", err)
	}
	out.Reset()
	errb.Reset()
	if rc := cmdSkillLs(skillTInvAt(invPath, nil, map[string]string{"--usage": "true"}), &out, &errb); rc != exitOK {
		t.Fatalf("`skill ls --usage` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	_, rows = skillTTable(t, out.String())
	if got := rows["ok-skill"]["use/view/patch"]; got != "2/0/0" {
		t.Fatalf("RecordSkillUse 两次后应为 2/0/0，实得 %q", got)
	}

	// `--json` 走可选字段层：use_count 点得出来，且值与人面同源
	out.Reset()
	errb.Reset()
	jinv := skillTInvAt(invPath, nil, map[string]string{"--usage": "true"})
	jinv.jsonGiven = true
	jinv.fields = []string{"name", "use_count"}
	if rc := cmdSkillLs(jinv, &out, &errb); rc != exitOK {
		t.Fatalf("`skill ls --usage --json name,use_count` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(out.String(), `"use_count":"2"`) {
		t.Fatalf("机器面 use_count 应为 2：%q", out.String())
	}
}

// ③ `--state stale` 只出旧的：判据取 agent 的 EffectiveState，本层零天数计算。
func TestSkillCmdLsState(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", root)
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	for _, n := range []string{"fresh-skill", "old-skill", "gone-skill"} {
		skillTWrite(t, filepath.Join(root, n, "SKILL.md"),
			"---\nname: "+n+"\ndescription: t\n---\n\n# "+n+"\n")
	}
	now := time.Now()
	skillTLedgerSeed(t, map[string]agent.SkillUsage{
		"fresh-skill": {LastActivityAt: now.Add(-1 * time.Hour), State: agent.SkillStateActive},
		"old-skill":   {LastActivityAt: now.Add(-20 * 24 * time.Hour), State: agent.SkillStateActive}, // 14d ≤ 闲置 < 30d ⇒ stale
		"gone-skill":  {LastActivityAt: now.Add(-40 * 24 * time.Hour), State: agent.SkillStateActive}, // ≥ 30d ⇒ archived
	})

	cases := []struct {
		state string
		want  []string
	}{
		{"stale", []string{"old-skill"}},
		{"active", []string{"fresh-skill"}},
		{"archived", []string{"gone-skill"}},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		inv := skillTInvAt([]string{"skill", "ls"}, nil, map[string]string{"--state": c.state})
		if rc := cmdSkillLs(inv, &out, &errb); rc != exitOK {
			t.Fatalf("`--state %s` 应 rc=0，实得 %d（stderr=%q）", c.state, rc, errb.String())
		}
		_, rows := skillTTable(t, out.String())
		if len(rows) != len(c.want) {
			t.Fatalf("`--state %s` 应只剩 %v，实得 %d 行：%q", c.state, c.want, len(rows), out.String())
		}
		for _, w := range c.want {
			if _, ok := rows[w]; !ok {
				t.Fatalf("`--state %s` 漏了 %q：%q", c.state, w, out.String())
			}
		}
	}

	// 闭集外 ⇒ 2（不猜、不退化「全出」）
	var out, errb bytes.Buffer
	rc := cmdSkillLs(skillTInvAt([]string{"skill", "ls"}, nil, map[string]string{"--state": "最近"}), &out, &errb)
	if rc != exitUsage {
		t.Fatalf("`--state 最近` 应 rc=2，实得 %d（stdout=%q stderr=%q）", rc, out.String(), errb.String())
	}
}

// ④-a `pin` / `--off`：写后回读，两态都核台账。
func TestSkillCmdPin(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", root)
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	skillTWrite(t, filepath.Join(root, "ok-skill", "SKILL.md"), "---\nname: ok-skill\ndescription: t\n---\n\n# ok\n")

	var out, errb bytes.Buffer
	if rc := cmdSkillPin(skillTInvAt([]string{"skill", "pin"}, []string{"ok-skill"}, nil), &out, &errb); rc != exitOK {
		t.Fatalf("`skill pin ok-skill` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if _, rows := skillTTable(t, out.String()); rows["ok-skill"]["pinned"] != "true" || rows["ok-skill"]["result"] != "pinned" {
		t.Fatalf("pin 回执不对：%q", out.String())
	}
	led, err := agent.LoadSkillUsage()
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := led.Skills["ok-skill"]; !ok || !u.Pinned {
		t.Fatalf("台账里 ok-skill 应 pinned=true，实得 %+v（ok=%t）", u, ok)
	}

	out.Reset()
	errb.Reset()
	if rc := cmdSkillPin(skillTInvAt([]string{"skill", "pin"}, []string{"ok-skill"}, map[string]string{"--off": "true"}), &out, &errb); rc != exitOK {
		t.Fatalf("`skill pin ok-skill --off` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if _, rows := skillTTable(t, out.String()); rows["ok-skill"]["pinned"] != "false" || rows["ok-skill"]["result"] != "unpinned" {
		t.Fatalf("--off 回执不对：%q", out.String())
	}
	if led, err = agent.LoadSkillUsage(); err != nil {
		t.Fatal(err)
	}
	if u := led.Skills["ok-skill"]; u.Pinned {
		t.Fatalf("--off 后台账应 pinned=false，实得 %+v", u)
	}

	// 名给错 ⇒ 2（不写账、不造幽灵条目）
	out.Reset()
	errb.Reset()
	if rc := cmdSkillPin(skillTInvAt([]string{"skill", "pin"}, []string{"zz-没有-zz"}, nil), &out, &errb); rc != exitUsage {
		t.Fatalf("未知技能名应 rc=2，实得 %d（stderr=%q）", rc, errb.String())
	}
}

// skillTArchFixture —— 一件「显式归档」的旧技能 + 一件现役技能（归档计划应只点名前者）。
func skillTArchFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", root)
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	skillTWrite(t, filepath.Join(root, "old-skill", "SKILL.md"), "---\nname: old-skill\ndescription: 旧\n---\n\n# old\n")
	skillTWrite(t, filepath.Join(root, "ok-skill", "SKILL.md"), "---\nname: ok-skill\ndescription: 新\n---\n\n# ok\n")
	skillTLedgerSeed(t, map[string]agent.SkillUsage{
		"old-skill": {State: agent.SkillStateArchived}, // 零活动 + 显式归档 ⇒ EffectiveState=archived
		"ok-skill":  {LastActivityAt: time.Now(), State: agent.SkillStateActive},
	})
	return root
}

// ④-b `--dry-run`：清单逐条打「名 + 原因」，但一个字节都不动（树 sha 前后同）。
func TestSkillCmdArchiveDryRun(t *testing.T) {
	root := skillTArchFixture(t)
	before := skillTTreeSHA(t, root)
	ledBefore, err := agent.LoadSkillUsage()
	if err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	inv := skillTInvAt([]string{"skill", "archive"}, nil, map[string]string{"--dry-run": "true"})
	if rc := cmdSkillArchive(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`archive --dry-run` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	if !strings.Contains(out.String(), "old-skill") || !strings.Contains(out.String(), agent.SkillArchiveReasonExplicit) {
		t.Fatalf("干跑清单应逐条打「名 + 原因」（old-skill / %s）：%q", agent.SkillArchiveReasonExplicit, out.String())
	}
	if strings.Contains(out.String(), "ok-skill") {
		t.Fatalf("干跑清单混进了不该归档的件：%q", out.String())
	}
	if _, serr := os.Stat(filepath.Join(root, agent.SkillArchiveSubdir)); !os.IsNotExist(serr) {
		t.Fatalf("干跑不许建归档根（%v）", serr)
	}
	if after := skillTTreeSHA(t, root); len(after) != len(before) || strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("干跑动了盘：前 %v / 后 %v", before, after)
	}
	ledAfter, err := agent.LoadSkillUsage()
	if err != nil {
		t.Fatal(err)
	}
	if ledAfter.Skills["ok-skill"].State != ledBefore.Skills["ok-skill"].State {
		t.Fatalf("干跑改了台账：%+v ⟷ %+v", ledBefore.Skills["ok-skill"], ledAfter.Skills["ok-skill"])
	}
}

// ④-c 缺 `--yes` ⇒ 2，且零写（D2 档的确认闸）。
func TestSkillCmdArchiveNeedsYes(t *testing.T) {
	root := skillTArchFixture(t)
	before := skillTTreeSHA(t, root)

	var out, errb bytes.Buffer
	if rc := cmdSkillArchive(skillTInvAt([]string{"skill", "archive"}, nil, nil), &out, &errb); rc != exitUsage {
		t.Fatalf("缺 `--yes` 应 rc=2，实得 %d（stdout=%q stderr=%q）", rc, out.String(), errb.String())
	}
	if _, serr := os.Stat(filepath.Join(root, agent.SkillArchiveSubdir)); !os.IsNotExist(serr) {
		t.Fatalf("缺 `--yes` 却动了盘（%v）", serr)
	}
	if after := skillTTreeSHA(t, root); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("缺 `--yes` 却改了盘")
	}
	if _, serr := os.Stat(filepath.Join(root, "old-skill", "SKILL.md")); serr != nil {
		t.Fatalf("缺 `--yes` 却把 old-skill 挪走了：%v", serr)
	}
}

// ④-d `archive --yes`：目录进 `.archive`，技能根里不再有；回执带移动条数。
// ⑤ 紧跟 `restore`：挪回来、`.archive` 清空、台账回 active。
func TestSkillCmdArchiveYesThenRestore(t *testing.T) {
	root := skillTArchFixture(t)

	var out, errb bytes.Buffer
	inv := skillTInvAt([]string{"skill", "archive"}, nil, map[string]string{"--yes": "true"})
	if rc := cmdSkillArchive(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`archive --yes` 应 rc=0，实得 %d（stderr=%q）", rc, errb.String())
	}
	archSKILL := filepath.Join(root, agent.SkillArchiveSubdir, "old-skill", "SKILL.md")
	if _, serr := os.Stat(archSKILL); serr != nil {
		t.Fatalf("归档后 `.archive/old-skill/SKILL.md` 应存在：%v（stdout=%q stderr=%q）", serr, out.String(), errb.String())
	}
	if _, serr := os.Stat(filepath.Join(root, "old-skill")); !os.IsNotExist(serr) {
		t.Fatalf("归档后技能根里不该再有 old-skill（%v）", serr)
	}
	if _, serr := os.Stat(filepath.Join(root, "ok-skill", "SKILL.md")); serr != nil {
		t.Fatalf("现役技能被误伤：%v", serr)
	}
	if !strings.Contains(errb.String(), "已归档 1 件") {
		t.Fatalf("回执应带移动条数（已归档 1 件）：%q", errb.String())
	}
	if !strings.Contains(out.String(), "archived") {
		t.Fatalf("机器面 result 应为 archived：%q", out.String())
	}

	// ⑤ restore：挪回技能根 + 台账回 active
	out.Reset()
	errb.Reset()
	if rc := cmdSkillRestore(skillTInvAt([]string{"skill", "restore"}, []string{"old-skill"}, nil), &out, &errb); rc != exitOK {
		t.Fatalf("`restore old-skill` 应 rc=0，实得 %d（stdout=%q stderr=%q）", rc, out.String(), errb.String())
	}
	back := filepath.Join(root, "old-skill", "SKILL.md")
	if _, serr := os.Stat(back); serr != nil {
		t.Fatalf("复原后 %s 应存在：%v", back, serr)
	}
	if _, serr := os.Stat(filepath.Join(root, agent.SkillArchiveSubdir, "old-skill")); !os.IsNotExist(serr) {
		t.Fatalf("复原后归档根里不该还有 old-skill（%v）", serr)
	}
	if !strings.Contains(out.String(), filepath.Join(root, "old-skill")) {
		t.Fatalf("复原回执应带目标路径 %s：%q", filepath.Join(root, "old-skill"), out.String())
	}
	led, err := agent.LoadSkillUsage()
	if err != nil {
		t.Fatal(err)
	}
	if u := led.Skills["old-skill"]; u.State != agent.SkillStateActive {
		t.Fatalf("复原后台账应置回 active，实得 %q", u.State)
	}

	// 归档根里没有的名 ⇒ 2（并给候选）
	out.Reset()
	errb.Reset()
	if rc := cmdSkillRestore(skillTInvAt([]string{"skill", "restore"}, []string{"zz-没有-zz"}, nil), &out, &errb); rc != exitUsage {
		t.Fatalf("restore 未知归档件应 rc=2，实得 %d（stderr=%q）", rc, errb.String())
	}
}
