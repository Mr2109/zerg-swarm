// chat_skill_usage_wire_test.go — L22 / T8 接线的验收判据。
//
// 钉死四条（各自可变异自证）：
//
//	① `zerg skill show foo` rc=0 ⇒ view_count(foo) 恰好 +1，use_count 不动，全局那一格不出现。
//	   变异：把 RecordSkillView 换成 RecordSkillUse / 把记账挪到 rc 判定之前 ⇒ 必红。
//	② 同一命令 rc≠0 ⇒ 台账**一个字节都不变**（失败不记）。变异：去掉 `if rc != 0` ⇒ 必红。
//	③ `zerg skill ls` rc=0 ⇒ **只动全局那一格**，台账里不出现任何技能名（不逐名摊）。
//	   变异：改成遍历清单逐个 RecordSkillView（虚高口径）⇒ 必红。
//	④ 台账损坏时命令结果不受影响：坏 JSON 在盘上，ChatZergCommand 照样回 rc=0 的完整回包，
//	   且坏账**不被覆盖**（agent 侧「坏账不写」）。变异：记账把错误 return 给调用方 ⇒ 必红。
//
// 隔离纪律：ZERG_STATE_DIR 一律指 t.TempDir()（本包 TestMain 已兜底重执行，见 main_test.go）。
package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// skillWireTestState — 每例独立状态目录 + 断言「首启空账」。
func skillWireTestState(t *testing.T) {
	t.Helper()
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	l, err := agent.LoadSkillUsage()
	if err != nil {
		t.Fatalf("首启 Load 不该报错：%v", err)
	}
	if len(l.Skills) != 0 {
		t.Fatalf("首启应为空账，实得 %d 条", len(l.Skills))
	}
}

func skillWireLoad(t *testing.T) agent.SkillUsageLedger {
	t.Helper()
	l, err := agent.LoadSkillUsage()
	if err != nil {
		t.Fatalf("读台账失败：%v", err)
	}
	return l
}

// TestRecordSkillCommandUsage_ShowOKBumpsViewOnly — ① show 成功 ⇒ 只 +1 view。
func TestRecordSkillCommandUsage_ShowOKBumpsViewOnly(t *testing.T) {
	skillWireTestState(t)

	RecordSkillCommandUsage([]string{"zerg", "skill", "show", "foo"}, 0)

	l := skillWireLoad(t)
	u, ok := l.Skills["foo"]
	if !ok {
		t.Fatalf("`zerg skill show foo` rc=0 之后台账里没有 foo（记账没接上）：%+v", l.Skills)
	}
	if u.ViewCount != 1 {
		t.Errorf("view_count 应恰好 1，实得 %d", u.ViewCount)
	}
	if u.UseCount != 0 {
		t.Errorf("看正文不是「用上」：use_count 应 0，实得 %d", u.UseCount)
	}
	if _, hit := l.Skills[skillUsageGlobalName]; hit {
		t.Errorf("show 不该动全局那一格（%q 出现在台账里）", skillUsageGlobalName)
	}

	// 再看一次 ⇒ 2（不是覆盖写、不是幂等去重）
	RecordSkillCommandUsage([]string{"zerg", "skill", "show", "foo"}, 0)
	if got := skillWireLoad(t).Skills["foo"].ViewCount; got != 2 {
		t.Errorf("第二次 show 之后 view_count 应 2，实得 %d", got)
	}
}

// TestRecordSkillCommandUsage_ShowFailRcNoRecord — ② rc≠0 ⇒ 一个字节都不写。
func TestRecordSkillCommandUsage_ShowFailRcNoRecord(t *testing.T) {
	skillWireTestState(t)
	path := agent.SkillUsagePath()

	for _, rc := range []int{1, 2, 8, 14} {
		RecordSkillCommandUsage([]string{"zerg", "skill", "show", "foo"}, rc)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("rc≠0 的命令不该建台账（%s 已存在）：%+v", path, skillWireLoad(t).Skills)
	}
	if l := skillWireLoad(t); len(l.Skills) != 0 {
		t.Fatalf("rc≠0 不该记任何一条，实得 %+v", l.Skills)
	}
}

// TestRecordSkillCommandUsage_LsOnlyGlobalCount — ③ ls 成功 ⇒ 只动全局那一格。
func TestRecordSkillCommandUsage_LsOnlyGlobalCount(t *testing.T) {
	skillWireTestState(t)

	RecordSkillCommandUsage([]string{"zerg", "skill", "ls", "--usage", "--json", "name"}, 0)
	// 带带目录的首格（执行器拿绝对路径跑 bin 的形态）也要认
	RecordSkillCommandUsage([]string{"/opt/homebrew/bin/zerg", "skill", "ls"}, 0)

	l := skillWireLoad(t)
	if len(l.Skills) != 1 {
		t.Fatalf("ls 只能记**一格全局**，实得 %d 条：%+v", len(l.Skills), l.Skills)
	}
	g, ok := l.Skills[skillUsageGlobalName]
	if !ok {
		t.Fatalf("全局那一格 %q 没记上：%+v", skillUsageGlobalName, l.Skills)
	}
	if g.UseCount != 2 {
		t.Errorf("两次 ls ⇒ 全局 use_count 应 2，实得 %d", g.UseCount)
	}
	if g.ViewCount != 0 {
		t.Errorf("ls 不开 view_count：应 0，实得 %d", g.ViewCount)
	}

	// 负控：ls 的 rc≠0 不记（根不在盘上那种 8）
	RecordSkillCommandUsage([]string{"zerg", "skill", "ls"}, 8)
	if got := skillWireLoad(t).Skills[skillUsageGlobalName].UseCount; got != 2 {
		t.Errorf("ls rc=8 不该记账：全局 use_count 应仍 2，实得 %d", got)
	}
}

// TestRecordSkillCommandUsage_NonSkillAndBareIgnored — 别族命令 / 缺名 / 写面动作一律不记。
func TestRecordSkillCommandUsage_NonSkillAndBareIgnored(t *testing.T) {
	skillWireTestState(t)

	for _, argv := range [][]string{
		{"zerg", "gap", "ls"},                               // 别族
		{"zerg", "skill"},                                   // 没动作
		{"zerg", "skill", "show"},                           // 缺名
		{"zerg", "skill", "show", "--json"},                 // 只有旗标
		{"zerg", "skill", "new", "foo"},                     // 写面：自有 audit，本件不替它记账
		{"zerg", "skill", "pin", "foo"},                     // 写面
		{"notzerg", "skill", "show", "foo"},                 // 首格不是 zerg
		{"zerg", "skill", "show", "a b"},                    // 含空白的格 = 解析错，不落账
		{"zerg", "skill", "show", strings.Repeat("x", 200)}, // 超长 = 解析错
	} {
		RecordSkillCommandUsage(argv, 0)
	}
	if l := skillWireLoad(t); len(l.Skills) != 0 {
		t.Fatalf("这些命令都不该记账，实得 %+v", l.Skills)
	}
}

// TestRecordSkillCommandUsage_FlagValueNotTakenAsName — `--json name` 的值不能被当技能名。
func TestRecordSkillCommandUsage_FlagValueNotTakenAsName(t *testing.T) {
	skillWireTestState(t)

	RecordSkillCommandUsage([]string{"zerg", "skill", "show", "--json", "name", "foo"}, 0)
	l := skillWireLoad(t)
	if _, bad := l.Skills["name"]; bad {
		t.Fatalf("`--json` 的值 name 被误记成技能（旗标值未跳过）：%+v", l.Skills)
	}
	if u, ok := l.Skills["foo"]; !ok || u.ViewCount != 1 {
		t.Fatalf("真技能名 foo 应记 1 次 view，实得 %+v", l.Skills)
	}

	// 自带等号的形态
	RecordSkillCommandUsage([]string{"zerg", "skill", "show", "--json=name", "bar"}, 0)
	if u, ok := skillWireLoad(t).Skills["bar"]; !ok || u.ViewCount != 1 {
		t.Fatalf("`--json=name` 之后的 bar 应记 1 次 view：%+v", skillWireLoad(t).Skills)
	}
}

// TestRecordSkillCommandUsage_BrokenLedgerKeepsCommandResult — ④ 坏账不影响命令回包，也不被抹平。
func TestRecordSkillCommandUsage_BrokenLedgerKeepsCommandResult(t *testing.T) {
	skillWireTestState(t)

	path := agent.SkillUsagePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建状态目录失败：%v", err)
	}
	broken := []byte("{ 这不是 JSON —— 台账被写坏的现场\n")
	if err := os.WriteFile(path, broken, 0o644); err != nil {
		t.Fatalf("铺坏账失败：%v", err)
	}

	// 4-a 直接调：不 panic、不返回（本函数无返回值），也不覆盖坏账
	RecordSkillCommandUsage([]string{"zerg", "skill", "show", "foo"}, 0)
	RecordSkillCommandUsage([]string{"zerg", "skill", "ls"}, 0)
	if b, err := os.ReadFile(path); err != nil || string(b) != string(broken) {
		t.Fatalf("坏账被覆盖了（agent 口径是「坏账不装没事」）：err=%v 内容=%.120q", err, string(b))
	}

	// 4-b 端到端：真跑一次 `zerg skill show foo`（假 bin，exit 0）⇒ 回包照旧完整
	bin := filepath.Join(t.TempDir(), "zerg")
	script := "#!/bin/sh\nprintf 'SKILL-BODY|%s\\n' \"$3\"\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("写假 zerg 失败：%v", err)
	}
	t.Setenv("ZERG_BIN", bin)

	out, err := ChatZergCommand(map[string]any{"argv": []any{"zerg", "skill", "show", "foo"}}, t.TempDir())
	if err != nil {
		t.Fatalf("坏账不该让命令失败：%v", err)
	}
	if !strings.HasPrefix(out, "rc=0\n") {
		t.Fatalf("坏账下回包仍须以 rc=0 开头，实得：%.200q", out)
	}
	if !strings.Contains(out, "SKILL-BODY|show") && !strings.Contains(out, "SKILL-BODY|foo") {
		t.Errorf("坏账下 stdout 被吞了：%.300q", out)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != string(broken) {
		t.Fatalf("真跑之后坏账也被改了：err=%v 内容=%.120q", err, string(b))
	}
}

// TestRecordSkillCommandUsage_WiredIntoChatZergCommand — ⑤ 接线真的在 ChatZergCommand 里：
// 端到端跑一遍（假 bin），show rc=0 ⇒ 记 view；show rc=3 ⇒ 不记；ls rc=0 ⇒ 只记全局。
//
// 为什么必须端到端来一例：前四例直接调 RecordSkillCommandUsage，**证明不了**调用点存在
// （函数写得再对，没人调就还是空账 —— 本单的病灶正是这个）。
func TestRecordSkillCommandUsage_WiredIntoChatZergCommand(t *testing.T) {
	skillWireTestState(t)

	dir := t.TempDir()
	bin := filepath.Join(dir, "zerg")
	// 同一枚假 bin：`show` 走 0，`show boom` 走 3，`ls` 走 0 —— 用第一个位置参数分流
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = skill ] && [ \"$2\" = show ] && [ \"$3\" = boom ]; then echo '名不在册' >&2; exit 3; fi\n" +
		"if [ \"$1\" = skill ] && [ \"$2\" = ls ]; then echo 'foo  bar  active'; exit 0; fi\n" +
		"echo 'BODY'; exit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("写假 zerg 失败：%v", err)
	}
	t.Setenv("ZERG_BIN", bin)
	wd := t.TempDir()

	run := func(argv ...any) string {
		t.Helper()
		out, err := ChatZergCommand(map[string]any{"argv": argv}, wd)
		if err != nil {
			t.Fatalf("命令 %v 跑不起来：%v", argv, err)
		}
		return out
	}

	// show 成功 ⇒ view_count(foo)=1
	if out := run("zerg", "skill", "show", "foo"); !strings.HasPrefix(out, "rc=0\n") {
		t.Fatalf("show foo 应 rc=0，实得 %.160q", out)
	}
	if u, ok := skillWireLoad(t).Skills["foo"]; !ok || u.ViewCount != 1 {
		t.Fatalf("对话里跑 `zerg skill show foo` 之后 foo 应记 1 次 view（接线断了？）：%+v",
			skillWireLoad(t).Skills)
	}

	// show 失败 ⇒ 不记（boom 不许出现在台账里）
	if out := run("zerg", "skill", "show", "boom"); !strings.HasPrefix(out, "rc=3\n") {
		t.Fatalf("show boom 应 rc=3，实得 %.160q", out)
	}
	if _, hit := skillWireLoad(t).Skills["boom"]; hit {
		t.Fatalf("rc=3 的 show 被记了账：%+v", skillWireLoad(t).Skills)
	}

	// ls 成功 ⇒ 只多全局那一格，清单里的 foo **不**因 ls 再加一次 view
	if out := run("zerg", "skill", "ls"); !strings.HasPrefix(out, "rc=0\n") {
		t.Fatalf("ls 应 rc=0，实得 %.160q", out)
	}
	l := skillWireLoad(t)
	if g, ok := l.Skills[skillUsageGlobalName]; !ok || g.UseCount != 1 {
		t.Fatalf("ls 之后全局那一格应 use_count=1：%+v", l.Skills)
	}
	if got := l.Skills["foo"].ViewCount; got != 1 {
		t.Errorf("ls 不许给清单里的技能摊 view（foo 应仍 1，实得 %d）", got)
	}
}
