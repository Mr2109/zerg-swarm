package agent

// skill_archive_test.go — 技能库归档/回滚（L10 = T10）用例。
//
// 钉死六格（每格都能被变异打红）：
//  ① **只选该归档的**：pinned 的不进计划（哪怕 state=archived）；闲置到期的、人显式归档的进计划；
//     盘上没有对应目录的台账条目跳过。
//     ★ pin 豁免刻意留了**两处**（`PlanArchiveAt` 的候选面 + `effectiveSkillState` 的呈现面），
//     单去一处测试仍绿——已实测。所以本格的变异要「两处一起去掉」才红；写成一条是为了说明
//     这是双保险而不是重复劳动（任一处被后代改坏，钉住的件都不会被搬走）。
//  ② **dryRun 一个字节都不动**：回报条数 = 计划条数，目录原样。变异：dryRun 走到 moveSkillDirNoClobber
//     ⇒ 目录被移走，②必红。
//  ③ **真移 + 无损回滚**：原位置消失、.archive 下有、内容哈希与挪之前**逐件相同**；
//     RestoreArchive 挪回后哈希仍相同且台账置回 active。变异：恢复不置 active ⇒ 下一趟又归档，③的台账断言红。
//  ④ **不覆盖**：技能根已有同名件 ⇒ RestoreArchive 报错，两边都不动。
//    变异：os.Rename 直接覆盖 ⇒ 同名件的标记文件被毁，④必红。
//  ⑤ **越界被拒**：台账名 `../evil`、计划项 From/To 指到技能根外、符号链接指到根外、技能根解析不出来
//     —— 四条都报错且盘上无变化。变异：只做 filepath.Join 不做 realpath 包含判断 ⇒ 符号链接那条必红。
//  ⑥ **跨卷原语的校验是真的校验**：copySkillTree + verifySkillTree 全等；副本改一个字节 / 少一个件 ⇒ 报错。
//     变异：verifySkillTree 恒返 nil ⇒ ⑥必红（跨卷「复制→校验→删源」的安全阀就没了）。
//
// 隔离纪律：ZERG_STATE_DIR 与 ZERG_SKILLS_DIR 一律指 t.TempDir()，不碰真机台账与真技能目录。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// skillArchiveSetup — 造一个临时技能根：old-skill（旧）、pinned-skill（钉住）、fresh-skill（活跃）。
// 每个技能都是一个真目录（SKILL.md + refs/note.txt 两层），这样「复制/校验」不是空树也能验。
func skillArchiveSetup(t *testing.T) string {
	t.Helper()
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	root := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", root)
	for _, name := range []string{"old-skill", "pinned-skill", "fresh-skill"} {
		mkSkillDirForArchiveTest(t, filepath.Join(root, name), name)
	}
	return root
}

func mkSkillDirForArchiveTest(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "refs"), 0o755); err != nil {
		t.Fatalf("建技能目录失败：%v", err)
	}
	body := "---\nname: " + name + "\ndescription: 测试用触发器\n---\n\n# " + name + "\n\n## When to Use\n\n任务匹配时加载。\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatalf("写 SKILL.md 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "refs", "note.txt"), []byte("note-of-"+name+"\n"), 0o644); err != nil {
		t.Fatalf("写 refs/note.txt 失败：%v", err)
	}
}

// skillArchiveSeed — 播一本台账（旧=40 天没动；pinned=显式归档且钉住；fresh=1 小时前动过）。
func skillArchiveSeed(t *testing.T, now time.Time) {
	t.Helper()
	seed := SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{
		"old-skill":    {State: SkillStateActive, LastActivityAt: now.Add(-40 * 24 * time.Hour)},
		"pinned-skill": {State: SkillStateArchived, Pinned: true, LastActivityAt: now.Add(-400 * 24 * time.Hour)},
		"fresh-skill":  {State: SkillStateActive, LastActivityAt: now.Add(-time.Hour)},
		"gone-skill":   {State: SkillStateArchived}, // 台账有、盘上没有目录 ⇒ 没东西可移，必须跳过
	}}
	if err := SaveSkillUsage(seed); err != nil {
		t.Fatalf("Save: %v", err)
	}
}

// TestSkillArchive_PlanSelectsOnlyUnpinnedArchived — ①。
func TestSkillArchive_PlanSelectsOnlyUnpinnedArchived(t *testing.T) {
	root := skillArchiveSetup(t)
	now := time.Now()
	skillArchiveSeed(t, now)

	plan, err := PlanArchiveAt(now)
	if err != nil {
		t.Fatalf("PlanArchiveAt: %v", err)
	}
	if len(plan) != 1 {
		names := make([]string, len(plan))
		for i, m := range plan {
			names[i] = m.Name
		}
		t.Fatalf("应只规划 1 件（old-skill），实得 %d 件：%v", len(plan), names)
	}
	m := plan[0]
	if m.Name != "old-skill" {
		t.Fatalf("应选 old-skill，实得 %q", m.Name)
	}
	if m.From != filepath.Join(root, "old-skill") {
		t.Fatalf("From 应为技能根下的原目录，实得 %q", m.From)
	}
	if want := filepath.Join(root, SkillArchiveSubdir, "old-skill"); m.To != want {
		t.Fatalf("To 应为 %s，实得 %q", want, m.To)
	}
	if !strings.Contains(m.Reason, SkillArchiveReasonAged) {
		t.Fatalf("闲置到期的理由应含 %q，实得 %q", SkillArchiveReasonAged, m.Reason)
	}
	// 计划不写盘：台账里的状态一个也没被改（老化是 ApplySkillAging 的事）
	if l, err := LoadSkillUsage(); err != nil {
		t.Fatalf("Load: %v", err)
	} else if l.Skills["old-skill"].State != SkillStateActive {
		t.Fatalf("PlanArchive 不该改台账，old-skill 的 state 被改成了 %q", l.Skills["old-skill"].State)
	}

	// 钉住 ⇒ 立刻退出候选（同一件技能，钉上就不再规划）
	if err := SetSkillPinned("old-skill", true); err != nil {
		t.Fatalf("SetSkillPinned: %v", err)
	}
	if plan, err = PlanArchiveAt(now); err != nil {
		t.Fatalf("PlanArchiveAt（全部钉住后）: %v", err)
	} else if len(plan) != 0 {
		t.Fatalf("pinned 不该进归档候选，实得 %d 件", len(plan))
	}

	// 显式归档（未钉）⇒ 进候选，理由走 state=archived 这条
	if err := MarkSkillState("fresh-skill", SkillStateArchived); err != nil {
		t.Fatalf("MarkSkillState: %v", err)
	}
	plan, err = PlanArchiveAt(now)
	if err != nil {
		t.Fatalf("PlanArchiveAt（显式归档后）: %v", err)
	}
	if len(plan) != 1 || plan[0].Name != "fresh-skill" {
		t.Fatalf("显式归档的 fresh-skill 应被规划，实得 %v", plan)
	}
	if !strings.Contains(plan[0].Reason, SkillArchiveReasonExplicit) {
		t.Fatalf("显式归档的理由应含 %q，实得 %q", SkillArchiveReasonExplicit, plan[0].Reason)
	}
}

// TestSkillArchive_DryRunDoesNotTouchDisk — ②。
func TestSkillArchive_DryRunDoesNotTouchDisk(t *testing.T) {
	root := skillArchiveSetup(t)
	now := time.Now()
	skillArchiveSeed(t, now)

	plan, err := PlanArchiveAt(now)
	if err != nil {
		t.Fatalf("PlanArchiveAt: %v", err)
	}
	before, err := skillTreeManifest(filepath.Join(root, "old-skill"))
	if err != nil {
		t.Fatalf("挪前清单: %v", err)
	}
	n, err := ApplyArchive(plan, true)
	if err != nil {
		t.Fatalf("dryRun 不该报错：%v", err)
	}
	if n != len(plan) {
		t.Fatalf("dryRun 应回报 %d 件，实得 %d", len(plan), n)
	}
	if _, err := os.Stat(filepath.Join(root, "old-skill", "SKILL.md")); err != nil {
		t.Fatalf("dryRun 后原位置必须还在：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, SkillArchiveSubdir, "old-skill")); !os.IsNotExist(err) {
		t.Fatalf("dryRun 后归档根不该出现该件（err=%v）", err)
	}
	after, err := skillTreeManifest(filepath.Join(root, "old-skill"))
	if err != nil {
		t.Fatalf("挪后清单: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("dryRun 改动了目录（%d 件 → %d 件）", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("dryRun 改动了 %s（%s → %s）", k, v, after[k])
		}
	}
}

// TestSkillArchive_ApplyMovesAndRestoreBringsBack — ③。
func TestSkillArchive_ApplyMovesAndRestoreBringsBack(t *testing.T) {
	root := skillArchiveSetup(t)
	now := time.Now()
	skillArchiveSeed(t, now)

	before, err := skillTreeManifest(filepath.Join(root, "old-skill"))
	if err != nil {
		t.Fatalf("挪前清单: %v", err)
	}
	plan, err := PlanArchiveAt(now)
	if err != nil {
		t.Fatalf("PlanArchiveAt: %v", err)
	}
	n, err := ApplyArchive(plan, false)
	if err != nil {
		t.Fatalf("ApplyArchive: %v", err)
	}
	if n != 1 {
		t.Fatalf("应移动 1 件，实得 %d", n)
	}
	if _, err := os.Stat(filepath.Join(root, "old-skill")); !os.IsNotExist(err) {
		t.Fatalf("真移后原位置必须消失（err=%v）", err)
	}
	if _, err := os.Stat(filepath.Join(root, SkillArchiveSubdir, "old-skill", "SKILL.md")); err != nil {
		t.Fatalf("归档根下应有 SKILL.md：%v", err)
	}
	inArchive, err := skillTreeManifest(filepath.Join(root, SkillArchiveSubdir, "old-skill"))
	if err != nil {
		t.Fatalf("归档后清单: %v", err)
	}
	if len(inArchive) != len(before) {
		t.Fatalf("归档后件数变了：%d → %d", len(before), len(inArchive))
	}
	for k, v := range before {
		if inArchive[k] != v {
			t.Fatalf("归档后 %s 不一致：%s → %s", k, v, inArchive[k])
		}
	}
	// 没被规划的件原地不动
	if _, err := os.Stat(filepath.Join(root, "pinned-skill", "SKILL.md")); err != nil {
		t.Fatalf("pinned-skill 不该被移走：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "fresh-skill", "SKILL.md")); err != nil {
		t.Fatalf("fresh-skill 不该被移走：%v", err)
	}

	// ③ 的另一半：挪回（内容与挪之前逐件相同才算「能回」）
	if err := RestoreArchive("old-skill"); err != nil {
		t.Fatalf("RestoreArchive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, SkillArchiveSubdir, "old-skill")); !os.IsNotExist(err) {
		t.Fatalf("恢复后归档根不该再有该件（err=%v）", err)
	}
	restored, err := skillTreeManifest(filepath.Join(root, "old-skill"))
	if err != nil {
		t.Fatalf("恢复后清单: %v", err)
	}
	if len(restored) != len(before) {
		t.Fatalf("恢复后件数变了：%d → %d", len(before), len(restored))
	}
	for k, v := range before {
		if restored[k] != v {
			t.Fatalf("恢复后 %s 不一致：%s → %s", k, v, restored[k])
		}
	}
	// 恢复即复活：台账必须置回 active，否则下一趟立刻又被规划
	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := l.Skills["old-skill"].State; got != SkillStateActive {
		t.Fatalf("恢复后台账应为 active，实得 %q", got)
	}
}

// TestSkillArchive_RestoreRefusesOverwrite — ④。
func TestSkillArchive_RestoreRefusesOverwrite(t *testing.T) {
	root := skillArchiveSetup(t)
	now := time.Now()
	skillArchiveSeed(t, now)
	// 显式归档（台账上真是 archived）——「恢复失败不改台账」这条断言才测的是台账真值
	if err := MarkSkillState("old-skill", SkillStateArchived); err != nil {
		t.Fatalf("MarkSkillState: %v", err)
	}

	plan, err := PlanArchiveAt(now)
	if err != nil {
		t.Fatalf("PlanArchiveAt: %v", err)
	}
	if _, err := ApplyArchive(plan, false); err != nil {
		t.Fatalf("ApplyArchive: %v", err)
	}

	// 有人在此期间手建了同名目录
	decoy := filepath.Join(root, "old-skill")
	if err := os.MkdirAll(decoy, 0o755); err != nil {
		t.Fatalf("建同名件: %v", err)
	}
	marker := filepath.Join(decoy, "keep.txt")
	if err := os.WriteFile(marker, []byte("人建的东西不能被我覆盖\n"), 0o644); err != nil {
		t.Fatalf("写标记: %v", err)
	}

	err = RestoreArchive("old-skill")
	if err == nil {
		t.Fatal("目标已存在时必须报错（不许覆盖）")
	}
	if !strings.Contains(err.Error(), "拒绝覆盖") && !strings.Contains(err.Error(), "同名") {
		t.Fatalf("错误信息应点明拒绝覆盖，实得：%v", err)
	}
	if b, err2 := os.ReadFile(marker); err2 != nil || !strings.Contains(string(b), "人建的东西") {
		t.Fatalf("同名件被破坏：%v / %q", err2, string(b))
	}
	if _, err := os.Stat(filepath.Join(root, SkillArchiveSubdir, "old-skill", "SKILL.md")); err != nil {
		t.Fatalf("失败后归档件必须原地不动：%v", err)
	}
	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := l.Skills["old-skill"].State; got != SkillStateArchived {
		t.Fatalf("没恢复成功就不该改台账，实得 %q", got)
	}
}

// TestSkillArchive_RejectsEscapeAndBadNames — ⑤（四条越界口子 + 不猜技能根）。
func TestSkillArchive_RejectsEscapeAndBadNames(t *testing.T) {
	t.Run("台账名带路径分隔符", func(t *testing.T) {
		skillArchiveSetup(t)
		now := time.Now()
		if err := SaveSkillUsage(SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{
			"../evil": {State: SkillStateArchived, LastActivityAt: now.Add(-40 * 24 * time.Hour)},
		}}); err != nil {
			t.Fatalf("Save: %v", err)
		}
		if _, err := PlanArchiveAt(now); err == nil {
			t.Fatal("台账里出现 ../evil 必须报错（不许拼出技能根之外的路径）")
		}
	})

	t.Run("计划项来源被改成技能根之外", func(t *testing.T) {
		root := skillArchiveSetup(t)
		outside := t.TempDir()
		mkSkillDirForArchiveTest(t, filepath.Join(outside, "outside-skill"), "outside-skill")
		n, err := ApplyArchive([]ArchiveMove{{
			Name: "outside-skill",
			From: filepath.Join(outside, "outside-skill"),
			To:   filepath.Join(root, SkillArchiveSubdir, "outside-skill"),
		}}, false)
		if err == nil {
			t.Fatal("来源不在技能根内必须报错")
		}
		if n != 0 {
			t.Fatalf("被拒的计划不该回报移动件数，实得 %d", n)
		}
		if _, err := os.Stat(filepath.Join(outside, "outside-skill", "SKILL.md")); err != nil {
			t.Fatalf("被拒后源目录必须原样存在：%v", err)
		}
	})

	t.Run("计划项去向被改成归档根之外", func(t *testing.T) {
		root := skillArchiveSetup(t)
		outside := t.TempDir()
		_, err := ApplyArchive([]ArchiveMove{{
			Name: "old-skill",
			From: filepath.Join(root, "old-skill"),
			To:   filepath.Join(outside, "old-skill"),
		}}, false)
		if err == nil {
			t.Fatal("去向不在归档根下必须报错")
		}
		if _, err := os.Stat(filepath.Join(root, "old-skill", "SKILL.md")); err != nil {
			t.Fatalf("被拒后源目录必须原地不动：%v", err)
		}
		if _, err := os.Stat(filepath.Join(outside, "old-skill")); !os.IsNotExist(err) {
			t.Fatalf("被拒后不该在归档根之外留下任何东西（err=%v）", err)
		}
	})

	t.Run("符号链接指到技能根之外", func(t *testing.T) {
		root := skillArchiveSetup(t)
		outside := t.TempDir()
		mkSkillDirForArchiveTest(t, filepath.Join(outside, "linked"), "linked")
		link := filepath.Join(root, "linked-skill")
		if err := os.Symlink(filepath.Join(outside, "linked"), link); err != nil {
			t.Skipf("本机不能建符号链接：%v", err)
		}
		now := time.Now()
		if err := SaveSkillUsage(SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{
			"linked-skill": {State: SkillStateArchived},
		}}); err != nil {
			t.Fatalf("Save: %v", err)
		}
		if _, err := PlanArchiveAt(now); err == nil {
			t.Fatal("realpath 后跑出技能根的条目必须被拒（只 Join 不 realpath 就会放过）")
		}
		// 同一个链接直接塞进计划项也得被 ApplyArchive 拦下
		if _, err := ApplyArchive([]ArchiveMove{{Name: "linked-skill"}}, false); err == nil {
			t.Fatal("ApplyArchive 必须独立再拦一次（计划项可能来自 CLI/JSON）")
		}
		if _, err := os.Stat(filepath.Join(outside, "linked", "SKILL.md")); err != nil {
			t.Fatalf("被拒后链接目标必须原样存在：%v", err)
		}
	})

	t.Run("技能根解析不出来", func(t *testing.T) {
		t.Setenv("ZERG_STATE_DIR", t.TempDir())
		t.Setenv("ZERG_SKILLS_DIR", "")
		t.Setenv("ZERG_WORKSPACE", t.TempDir()) // 空工作区 ⇒ statepath.SkillsDir() 返回空串（不猜）
		// ★ 2026-11-07：技能根新增「~/.zerg/config.yaml 的 skills_dir」这一层 ⇒ 必须把 HOME 也隔离，
		//   否则跑在有配置的机器上会解析出用户真技能库，本子用例就验不到「解析不出来」。
		t.Setenv("HOME", t.TempDir())
		if _, err := PlanArchive(); err == nil {
			t.Fatal("技能根解析不出来时必须报错，不许拿 cwd 之类猜一个根去动盘")
		}
		if n, err := ApplyArchive(nil, false); err == nil || n != 0 {
			t.Fatalf("无技能根时 ApplyArchive 应报错且回报 0，实得 n=%d err=%v", n, err)
		}
	})

	t.Run("非法名字一律拒", func(t *testing.T) {
		for _, name := range []string{"", ".", "..", ".hidden", "a/b", `a\b`, SkillArchiveSubdir} {
			if err := validateSkillArchiveName(name); err == nil {
				t.Fatalf("名字 %q 应被拒", name)
			}
		}
		for _, name := range []string{"old-skill", "code_optimization", "A1"} {
			if err := validateSkillArchiveName(name); err != nil {
				t.Fatalf("名字 %q 应放行：%v", name, err)
			}
		}
	})
}

// TestSkillArchive_RollbackMovesBack — ③的失败分支：本趟已移走的件必须能按逆序挪回原位。
// 直接打原语（真触发它要造「第一件成功、第二件失败」的盘态，只能靠不可写目录之类的外部条件，
// 那种用例在 CI 上脆；这里验的是回滚本身做得对不对）。
func TestSkillArchive_RollbackMovesBack(t *testing.T) {
	root := skillArchiveSetup(t)
	archiveDir := filepath.Join(root, SkillArchiveSubdir)
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		t.Fatalf("建归档根: %v", err)
	}
	// 模拟「已经移走两件」
	done := make([]archiveMove, 0, 2)
	for _, name := range []string{"old-skill", "fresh-skill"} {
		from := filepath.Join(root, name)
		to := filepath.Join(archiveDir, name)
		if err := moveSkillDirNoClobber(from, to); err != nil {
			t.Fatalf("前置移动 %s: %v", name, err)
		}
		done = append(done, archiveMove{name: name, from: from, to: to})
	}
	if err := rollbackArchiveMoves(done); err != nil {
		t.Fatalf("回滚应全程成功：%v", err)
	}
	for _, name := range []string{"old-skill", "fresh-skill"} {
		if _, err := os.Stat(filepath.Join(root, name, "SKILL.md")); err != nil {
			t.Fatalf("回滚后 %s 应回到技能根：%v", name, err)
		}
		if _, err := os.Stat(filepath.Join(archiveDir, name)); !os.IsNotExist(err) {
			t.Fatalf("回滚后 %s 不该留在归档根（err=%v）", name, err)
		}
	}
	// 回滚不许覆盖：原位置又长出同名件时，回滚必须报错而不是覆盖
	if err := moveSkillDirNoClobber(filepath.Join(root, "old-skill"), filepath.Join(archiveDir, "old-skill")); err != nil {
		t.Fatalf("再移一次: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "old-skill"), 0o755); err != nil {
		t.Fatalf("建同名件: %v", err)
	}
	if err := rollbackArchiveMoves([]archiveMove{{name: "old-skill", from: filepath.Join(root, "old-skill"), to: filepath.Join(archiveDir, "old-skill")}}); err == nil {
		t.Fatal("回滚遇到同名件必须报错（不覆盖）")
	}
}

// TestSkillArchive_CopyTreeVerified — ⑥（跨卷原语：复制保真 + 校验真的在校验）。
func TestSkillArchive_CopyTreeVerified(t *testing.T) {
	src := t.TempDir()
	mkSkillDirForArchiveTest(t, src, "cross-volume")
	if err := os.Symlink("SKILL.md", filepath.Join(src, "skill-link")); err != nil {
		t.Skipf("本机不能建符号链接：%v", err)
	}
	srcManifest, err := skillTreeManifest(src)
	if err != nil {
		t.Fatalf("源清单: %v", err)
	}

	dst := t.TempDir()
	if err := copySkillTree(src, dst); err != nil {
		t.Fatalf("copySkillTree: %v", err)
	}
	if err := verifySkillTree(src, dst); err != nil {
		t.Fatalf("刚复制完应校验通过：%v", err)
	}
	dstManifest, err := skillTreeManifest(dst)
	if err != nil {
		t.Fatalf("副本清单: %v", err)
	}
	for k, v := range srcManifest {
		if dstManifest[k] != v {
			t.Fatalf("副本 %s 与源不一致：%s vs %s", k, dstManifest[k], v)
		}
	}
	if len(dstManifest) != len(srcManifest) {
		t.Fatalf("副本件数 %d ≠ 源 %d", len(dstManifest), len(srcManifest))
	}

	// 改一个字节 ⇒ 校验必须红（否则跨卷「复制→校验→删源」就是空口号）
	if err := os.WriteFile(filepath.Join(dst, "refs", "note.txt"), []byte("被改过了\n"), 0o644); err != nil {
		t.Fatalf("写坏副本: %v", err)
	}
	if err := verifySkillTree(src, dst); err == nil {
		t.Fatal("内容被改后校验必须报错")
	}

	// 少一个件 ⇒ 校验必须红
	dst2 := t.TempDir()
	if err := copySkillTree(src, dst2); err != nil {
		t.Fatalf("copySkillTree(2): %v", err)
	}
	if err := os.Remove(filepath.Join(dst2, "refs", "note.txt")); err != nil {
		t.Fatalf("删副本件: %v", err)
	}
	if err := verifySkillTree(src, dst2); err == nil {
		t.Fatal("缺件后校验必须报错")
	}
}
