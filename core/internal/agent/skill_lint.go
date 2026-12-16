package agent

// skill_lint.go — 技能正文的**内容闸**（L8 = T9）：写入正门之前的硬判据。
//
// 背景：`zerg skill ls/show` 能读、`new/edit/rm` 能写，但**写得进什么**没有判据 ——
// 一条没有「何时用」段的技能会照样进系统提示（等于没有触发器），
// 一条把 README / CHANGELOG / install.sh / .env / .gitignore 当正文的技能会把
// 「仓里随手翻到的文件」固化进技能库。本件把判据收成**一枚纯函数**：
// 命令面（`zerg skill save`）只负责点名与不写盘，判据全在这里。
//
// 五条规则（与 Hermes 技能口径对齐；一档一码，机器面好断言）：
//
//	① name              —— `^[a-z0-9][a-z0-9-]{1,63}$`（**阻断**）。名同时是目录名与
//	   `skill_load` 的钥匙：大写/空格/`_`/`.` 一律不收，`..` 也过不了这条正则。
//	② when-to-use       —— 正文须有一行 Markdown 标题含「When to Use」/「何时使用」/「何时用」
//	   （**阻断**）。只认标题行（`#` 起头）：正文里顺嘴提一句不算「段」。
//	③ forbidden-file    —— README / CHANGELOG / install.sh / .env / .gitignore
//	   作为文件（或小节标题）出现即**阻断**：技能正文只该写做法，不该把仓务件当内容。
//	   判定按**词边界**（`myREADME.md` / `process.env` 不算），命中哪一行就点哪一行。
//	④ size              —— 正文 > 24000 字符 ⇒ **警告**（不阻断）。技能是要进上下文的，
//	   超长等于把「加载一次」变成「烧一轮预算」。
//	⑤ event-density     —— 形如 `PR #123` / `#123` / `2026-10-17` 的事件引用，
//	   每千字符 > 0.5 条 ⇒ **警告**（不阻断）。技能是做法沉淀，不是一叠日期。
//	   `PR #123` 只计 **1** 次（组合正则先吃掉整段，不让 `#\d+` 再数一遍）。
//
// 口径：本件**只判不写**、不读盘、不读环境 —— 同输入必同输出（命令面据此「不写盘」）。

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// 问题级别（闭集两档：阻断 ⇒ 调用方不许写盘；警告 ⇒ 照写、点名）。
const (
	SkillLintBlock = "block"
	SkillLintWarn  = "warn"
)

// 规则号（闭集五档；机器面/人面都按它点名，不写自由文本当规则）。
const (
	SkillLintRuleName         = "name"
	SkillLintRuleWhenToUse    = "when-to-use"
	SkillLintRuleForbidden    = "forbidden-file"
	SkillLintRuleSize         = "size"
	SkillLintRuleEventDensity = "event-density"
)

// 软预算与密度阈值（写死在判据里：改口径必须改这一处 + 单测）。
const (
	// SkillLintSizeBudget — 正文字符软预算（超 ⇒ 警告）
	SkillLintSizeBudget = 24000
	// SkillLintEventDensityPerK — 事件引用密度阈值（每千字符条数，超 ⇒ 警告）
	SkillLintEventDensityPerK = 0.5
)

// SkillLintIssue — 一条判据读数。Level ∈ {block, warn}；Line 0 = 通篇（无具体行）。
type SkillLintIssue struct {
	Level  string `json:"level"`  // block | warn
	Rule   string `json:"rule"`   // name | when-to-use | forbidden-file | size | event-density
	Detail string `json:"detail"` // 人面一句话（点名该改什么）
	Line   int    `json:"line,omitempty"`
}

// String — 人面一行（命令面直接逐条打出来，不必再造措辞）。
func (i SkillLintIssue) String() string {
	lvl := "警告"
	if i.Level == SkillLintBlock {
		lvl = "阻断"
	}
	if i.Line > 0 {
		return fmt.Sprintf("%s · %s · 第 %d 行：%s", lvl, i.Rule, i.Line, i.Detail)
	}
	return fmt.Sprintf("%s · %s：%s", lvl, i.Rule, i.Detail)
}

// Blocking — 这一条是否阻断写盘。
func (i SkillLintIssue) Blocking() bool { return i.Level == SkillLintBlock }

// LintSkill — 判一件技能（名 + 整篇正文）。返回**全部**读数（阻断在前，同级按规则固定序），
// 空切片 = 全过。调用方先看 `SkillLintBlockers`，再决定写不写盘。
func LintSkill(name, body string) []SkillLintIssue {
	out := make([]SkillLintIssue, 0, 6)

	// ① 名
	if !skillLintNameRE.MatchString(name) {
		out = append(out, SkillLintIssue{Level: SkillLintBlock, Rule: SkillLintRuleName,
			Detail: fmt.Sprintf("名 %q 不合规（须 `^[a-z0-9][a-z0-9-]{1,63}$`：小写字母数字起头 · 只许 `-` · 2..64 字符）", name)})
	}

	// ② 何时用段
	if !skillLintHasWhenToUse(body) {
		out = append(out, SkillLintIssue{Level: SkillLintBlock, Rule: SkillLintRuleWhenToUse,
			Detail: "正文缺「When to Use」/「何时使用」段（须有一行 `#`/`##` 标题含该词组 —— 它就是「什么情况下该加载这条技能」的触发器）"})
	}

	// ③ 禁用文件/小节（逐行点名）
	for _, line := range skillLintForbiddenLines(body) {
		out = append(out, SkillLintIssue{Level: SkillLintBlock, Rule: SkillLintRuleForbidden, Line: line.no,
			Detail: fmt.Sprintf("正文出现禁用件 %s（技能里只写做法：README / CHANGELOG / install.sh / .env / .gitignore 一律不收）", line.tokens)})
	}

	// ④ 体量（警告，不阻断）
	chars := utf8.RuneCountInString(body)
	if chars > SkillLintSizeBudget {
		out = append(out, SkillLintIssue{Level: SkillLintWarn, Rule: SkillLintRuleSize,
			Detail: fmt.Sprintf("正文 %d 字符，超软预算 %d（超长技能每加载一次就烧一轮上下文 —— 建议拆成 references/ 子件）", chars, SkillLintSizeBudget)})
	}

	// ⑤ 事件引用密度（警告，不阻断）
	if chars > 0 {
		n := skillLintEventRefCount(body)
		if n > 0 {
			density := float64(n) / (float64(chars) / 1000)
			if density > SkillLintEventDensityPerK {
				out = append(out, SkillLintIssue{Level: SkillLintWarn, Rule: SkillLintRuleEventDensity,
					Detail: fmt.Sprintf("事件引用 %d 条 / %d 字符 = %.2f 条每千字符，超阈值 %.1f（技能沉淀做法，不堆事件号/日期）",
						n, chars, density, SkillLintEventDensityPerK)})
			}
		}
	}

	return out
}

// SkillLintBlockers — 只留阻断项（保序）。
func SkillLintBlockers(issues []SkillLintIssue) []SkillLintIssue {
	out := make([]SkillLintIssue, 0, len(issues))
	for _, i := range issues {
		if i.Blocking() {
			out = append(out, i)
		}
	}
	return out
}

// ───────────────────────── 内部判据（纯函数，可直测）─────────────────────────

var (
	// 名：2..64 字符（首字符另算）；`..` 过不了这条正则（不含 `.`）。
	skillLintNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)

	// 事件引用：`PR #123` 先吃掉整段（否则 `#\d+` 会再数一次），再认裸 `#123` 与 `YYYY-MM-DD`。
	skillLintEventRE = regexp.MustCompile(`(?i)PR\s*#\d+|#\d+|20\d\d-\d\d-\d\d`)
)

// skillLintWhenToUseAliases — 「何时用段」的认法（小写比对；中英各留最常用的写法）。
var skillLintWhenToUseAliases = []string{"when to use", "何时使用", "何时用"}

// skillLintHasWhenToUse — 有没有一个**标题行**点名「何时用」。
// 只认 Markdown 标题（`#` 起头，允许前置空白）：正文里顺嘴提一句不算段 ——
// 否则「本技能不谈 When to Use」也能过闸，判据就成了摆设。
func skillLintHasWhenToUse(body string) bool {
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "#") {
			continue
		}
		low := strings.ToLower(line)
		for _, alias := range skillLintWhenToUseAliases {
			if strings.Contains(low, alias) {
				return true
			}
		}
	}
	return false
}

// skillLintForbiddenHit — 一行的禁用件命中（tokens 已去重、按首次出现序）。
type skillLintForbiddenHit struct {
	no     int
	tokens string
}

// skillLintForbiddenLines — 逐行找禁用件。同一行命中多个 ⇒ 合成一条（点名全部），
// 同一件在整篇里只点**首次出现的那一行**（避免同一问题刷屏 20 行）。
//
// 认法：把行切成「名字串」（`[A-Za-z0-9._-]` 的极大段），再整串比对 ——
// 不走前缀/边界正则（Go RE2 没有 lookaround，用「吃掉一个分隔符」的写法会漏掉
// 紧邻的第二件，用 `\b` 又会在 `x.env` 里误命中）。整串比对天然带词边界：
// `myREADME.md` / `process.env` / `skill_load` 都不算禁用件。
func skillLintForbiddenLines(body string) []skillLintForbiddenHit {
	out := []skillLintForbiddenHit{}
	seen := map[string]bool{}
	for idx, raw := range strings.Split(body, "\n") {
		toks := make([]string, 0, 2)
		for _, tok := range skillLintTokens(raw) {
			if !skillLintIsForbiddenToken(tok) {
				continue
			}
			key := strings.ToLower(tok)
			if seen[key] {
				continue
			}
			seen[key] = true
			toks = append(toks, tok)
		}
		if len(toks) > 0 {
			out = append(out, skillLintForbiddenHit{no: idx + 1, tokens: strings.Join(toks, " / ")})
		}
	}
	return out
}

// skillLintTokens — 把一行切成名字串（非名字字符即分隔：空白/标点/中文/`/`/反引号）。
func skillLintTokens(line string) []string {
	out := []string{}
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, r := range line {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// skillLintIsForbiddenToken — 这一串是不是禁用件（`.env` 只放行一层后缀：`.env.local`）。
func skillLintIsForbiddenToken(tok string) bool {
	t := strings.ToLower(strings.TrimRight(tok, ".")) // 句末的 `.` 不算名字的一部分
	switch t {
	case "readme", "readme.md", "changelog", "changelog.md", "install.sh", ".env", ".gitignore":
		return true
	}
	if rest, ok := strings.CutPrefix(t, ".env."); ok {
		return rest != "" && !strings.Contains(rest, ".")
	}
	return false
}

// skillLintEventRefCount — 事件引用条数（非重叠计数：`PR #12` = 1 条）。
func skillLintEventRefCount(body string) int {
	return len(skillLintEventRE.FindAllStringIndex(body, -1))
}
