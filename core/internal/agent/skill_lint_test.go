// skill_lint_test.go —— `skill_lint.go` 的定向单测（L8 = T9 内容闸）。
//
// 六格（每格都取**规则号**断言，不靠人面措辞）：
//
//	① 合规件零读数；② 「何时用段」缺失 ⇒ 阻断（且正文顺嘴提一句不算段）；③ 禁用件五种全阻断，
//	嵌在词里的不算（`myREADME.md` / `process.env`）；④ 体量 24000 恰好过、24001 警告不阻断；
//	⑤ 事件引用非重叠计数 + 每千字符 0.5 条阈值；⑥ 名 2..64 的闭集。
package agent

import (
	"strings"
	"testing"
)

// lintTIssue — 按规则号取读数（没有 ⇒ 空切片）。
func lintTIssues(issues []SkillLintIssue, rule string) []SkillLintIssue {
	out := []SkillLintIssue{}
	for _, i := range issues {
		if i.Rule == rule {
			out = append(out, i)
		}
	}
	return out
}

// lintTBody — 一段最小合规正文（可再拼尾巴）。
func lintTBody(extra string) string {
	return "---\nname: ok-skill\ndescription: 触发器\n---\n\n# ok-skill\n\n## When to Use\n\n任务匹配时加载。\n" + extra
}

func TestSkillLintClean(t *testing.T) {
	issues := LintSkill("ok-skill", lintTBody(""))
	if len(issues) != 0 {
		t.Fatalf("合规正文应零读数，实得 %d 条：%v", len(issues), issues)
	}
	if b := SkillLintBlockers(issues); len(b) != 0 {
		t.Fatalf("合规正文不应有阻断项：%v", b)
	}
	// 中文标题同样算「何时用段」
	zh := "---\nname: cn-skill\n---\n\n## 何时使用\n\n任务匹配时加载。\n"
	for _, i := range LintSkill("cn-skill", zh) {
		if i.Rule == SkillLintRuleWhenToUse {
			t.Fatalf("`## 何时使用` 应被认成何时用段，实得：%v", i)
		}
	}
}

func TestSkillLintWhenToUse(t *testing.T) {
	// 缺段 ⇒ 阻断
	noSection := "---\nname: x-skill\n---\n\n# x\n\n正文一段。\n"
	got := lintTIssues(LintSkill("x-skill", noSection), SkillLintRuleWhenToUse)
	if len(got) != 1 || !got[0].Blocking() {
		t.Fatalf("缺「何时用」段应恰好 1 条阻断，实得：%v", got)
	}
	// 正文顺嘴提一句 ≠ 段（只认标题行）
	prose := "---\nname: x-skill\n---\n\n# x\n\n本节不谈 When to Use 这件事。\n"
	if got := lintTIssues(LintSkill("x-skill", prose), SkillLintRuleWhenToUse); len(got) != 1 {
		t.Fatalf("非标题行提到 When to Use 不应算段，实得：%v", got)
	}
	// 一级标题也认
	h1 := "# When to Use\n\n任务匹配时加载。\n"
	if got := lintTIssues(LintSkill("x-skill", h1), SkillLintRuleWhenToUse); len(got) != 0 {
		t.Fatalf("`# When to Use` 应被认成段，实得：%v", got)
	}
}

func TestSkillLintForbiddenFiles(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"README.md", "见 README.md 第 3 节", true},
		{"README 裸名", "先读 README", true},
		{"CHANGELOG.md", "变更写进 CHANGELOG.md", true},
		{"install.sh", "运行 install.sh 即可", true},
		{"dotenv", "复制 .env 再填", true},
		{"dotenv 带后缀", "复制 .env.local 再填", true},
		{"gitignore", "加进 .gitignore", true},
		{"小节标题", "## README\n\n正文", true},
		{"嵌在词里", "myREADME.md 与 process.env 不算", false},
		{"复数不是件名", "READMES 不是文件名", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := lintTIssues(LintSkill("x-skill", lintTBody(c.body)), SkillLintRuleForbidden)
			if c.want && (len(got) != 1 || !got[0].Blocking()) {
				t.Fatalf("%q 应恰好 1 条阻断，实得：%v", c.body, got)
			}
			if !c.want && len(got) != 0 {
				t.Fatalf("%q 不该命中禁用件，实得：%v", c.body, got)
			}
			if c.want && got[0].Line == 0 {
				t.Fatalf("%q 的阻断项应点名行号，实得 Line=0", c.body)
			}
		})
	}
	// 同一件在整篇只点首次出现的那一行；一行两件合成一条
	body := lintTBody("见 README.md\n\n再说一次 README.md\n\n.env 与 CHANGELOG.md\n")
	got := lintTIssues(LintSkill("x-skill", body), SkillLintRuleForbidden)
	if len(got) != 2 {
		t.Fatalf("同一件应只点首次（README 一条 + 同行两件一条），实得 %d 条：%v", len(got), got)
	}
	if !strings.Contains(got[1].Detail, ".env") || !strings.Contains(got[1].Detail, "CHANGELOG.md") {
		t.Fatalf("同行两件应合成一条并点名全部，实得：%v", got[1])
	}
}

func TestSkillLintSizeBudget(t *testing.T) {
	head := "## When to Use\n\n"
	// 恰好 24000 字符（含标题行）：不警告
	exact := head + strings.Repeat("a", SkillLintSizeBudget-len([]rune(head)))
	if n := len([]rune(exact)); n != SkillLintSizeBudget {
		t.Fatalf("夹具字符数应为 %d，实得 %d", SkillLintSizeBudget, n)
	}
	if got := lintTIssues(LintSkill("x-skill", exact), SkillLintRuleSize); len(got) != 0 {
		t.Fatalf("恰好 %d 字符不应警告，实得：%v", SkillLintSizeBudget, got)
	}
	// 24001 ⇒ 警告，且**不阻断**
	over := exact + "b"
	issues := LintSkill("x-skill", over)
	got := lintTIssues(issues, SkillLintRuleSize)
	if len(got) != 1 || got[0].Blocking() {
		t.Fatalf("超预算应恰好 1 条**警告**，实得：%v", got)
	}
	if len(SkillLintBlockers(issues)) != 0 {
		t.Fatalf("体量超预算不许阻断，实得阻断项：%v", SkillLintBlockers(issues))
	}
}

func TestSkillLintEventDensity(t *testing.T) {
	// 非重叠计数：`PR #12` 只算 1 条
	if n := skillLintEventRefCount("PR #12 · #13 · 2026-10-17 · PR#14"); n != 4 {
		t.Fatalf("事件引用应计 4 条（PR #12 / #13 / 2026-10-17 / PR#14），实得 %d", n)
	}
	if n := skillLintEventRefCount("没有事件引用"); n != 0 {
		t.Fatalf("无引用应计 0，实得 %d", n)
	}
	// 短正文 1 条 ⇒ 密度 5 条/千字符 ⇒ 警告（不阻断）
	short := "## When to Use\n\n修 #12 的时候。\n"
	issues := LintSkill("x-skill", short)
	got := lintTIssues(issues, SkillLintRuleEventDensity)
	if len(got) != 1 || got[0].Blocking() {
		t.Fatalf("短正文 1 条引用应 1 条**警告**，实得：%v", got)
	}
	// 长正文 1 条 ⇒ 0.25 条/千字符 ⇒ 不警告
	long := "## When to Use\n\n" + strings.Repeat("做法的做法。", 400) + " 只提一次 #12。\n"
	if got := lintTIssues(LintSkill("x-skill", long), SkillLintRuleEventDensity); len(got) != 0 {
		t.Fatalf("长正文单次引用不该警告（密度 %.2f），实得：%v",
			1/(float64(len([]rune(long)))/1000), got)
	}
}

func TestSkillLintNameRules(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{"ab", true},
		{"a-b", true},
		{"a--b", true},
		{"ok-skill", true},
		{strings.Repeat("a", 64), true},
		{"a", false},
		{"", false},
		{strings.Repeat("a", 65), false},
		{"A-ab", false},
		{"a_b", false},
		{"a.b", false},
		{"-ab", false},
		{"ab ", false},
		{"..", false},
	}
	for _, c := range cases {
		got := lintTIssues(LintSkill(c.name, lintTBody("")), SkillLintRuleName)
		if c.ok && len(got) != 0 {
			t.Fatalf("%q 应合规，实得：%v", c.name, got)
		}
		if !c.ok && (len(got) != 1 || !got[0].Blocking()) {
			t.Fatalf("%q 应被名规则阻断，实得：%v", c.name, got)
		}
	}
}
