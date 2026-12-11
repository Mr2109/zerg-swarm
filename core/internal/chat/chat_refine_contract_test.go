// chat_refine_contract_test.go — L20 契约测试：**提示词模板 → 解析器 → LintSkill** 三段同形。
//
// 为什么要有本件：`refinePromptOutput`（提示词里的输出模板）与 `agent.LintSkill`
// （技能正文的内容闸，见 core/internal/agent/skill_lint.go）原来是两包各写各的口径。
// 模板少写「何时使用」段、或技能名给成大写真名时，解析器照收、闸门照拦，
// 而这条错位只有**真跑一次回顾**（调模型、落盘、再走技能通路）才暴露。
// 本件把整条链路压成纯函数断言，任一段形状变了就红：
//
//	① 从 `refinePromptOutput` 里**现取**示例块（不手抄一份：模板改名/改段 ⇒ 取不到 ⇒ 直接红）；
//	② 把示例块空占位填成合法内容 ⇒ `ParseRefineOutput` 必须解开（≥1 条记忆 + 技能名与正文）；
//	③ 解出的技能正文过 `agent.LintSkill` ⇒ **无阻断项**（模板产出的东西闸门一定收）；
//	④ 反例：把「何时使用」标题行删掉 ⇒ `LintSkill` 必须**按 when-to-use 规则阻断**
//	   （证明闸不是空转，也证明 ③ 的绿不是因为它什么都不判）。
//
// 字段名集中在下面五个常量里，并先断言模板确实含有它们：模板把这些前缀改名时，
// 本件第一步就红 —— 不会因为「按旧名切块切出空字符串」而静默通过。
package chat

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/memory"
)

// 契约字段名 —— 与 refineSplitPrefix 认的前缀同形（去掉了冒号的收尾行单独一条）。
// 本件所有取块/拼样都走这里：改模板必须同步改这里，改这里必须同步改模板。
const (
	contractFieldUser      = "USER:"
	contractFieldMemory    = "MEMORY:"
	contractFieldSkillID   = "SKILL-ID:"
	contractFieldSkillBody = "SKILL-BODY:"
	contractFieldSkillEnd  = "END-SKILL"
)

// contractSampleSkillID — 填进 `SKILL-ID: <...>` 的样例名（合法小写 slug：闸门 ① 与解析器都认）。
const contractSampleSkillID = "refine-contract-sample"

// contractPlaceholderRE — 模板里的空位写法 `<...>`（提示词用尖括号示意「这里填内容」）。
var contractPlaceholderRE = regexp.MustCompile(`<[^<>]*>`)

// contractSkillBlock — 切出模板里**成块**的技能示例：从 `SKILL-ID:` 行到 `END-SKILL` 行（含两端，去缩进）。
// 只取块而不取散落的提及：模板的说明文字里也出现 `SKILL-ID`，那不是可解析的样例。
func contractSkillBlock(tmpl string) []string {
	lines := strings.Split(tmpl, "\n")
	start := -1
	for i, raw := range lines {
		if !strings.HasPrefix(strings.TrimSpace(raw), contractFieldSkillID) {
			continue
		}
		start = i // 取第一处：说明文字里的提及不带冒号，切不进来
		break
	}
	if start < 0 {
		return nil
	}
	for j := start; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == contractFieldSkillEnd {
			out := make([]string, 0, j-start+1)
			for _, raw := range lines[start : j+1] {
				out = append(out, strings.TrimSpace(raw))
			}
			return out
		}
	}
	return nil // 没有 END-SKILL 收尾 ⇒ 不算块（模板口径要求成块，缺收尾就该红）
}

// contractExampleLines — 取模板里以给定字段名起头的**单行**示例（记忆两店各一条）。
func contractExampleLines(tmpl string, prefixes ...string) []string {
	out := []string{}
	for _, raw := range strings.Split(tmpl, "\n") {
		line := strings.TrimSpace(raw)
		for _, p := range prefixes {
			if strings.HasPrefix(line, p) {
				out = append(out, line)
				break
			}
		}
	}
	return out
}

// contractFillExample — 把示例块的空位填成合法内容（按所在小节选填法）。
//
// 填法刻意避开闸门的其它规则（不写 README/.env 一类文件名、不写 PR 号/日期）：
// 这样 ③ 若红了，只可能是形状错位，不是样例自己脏。
func contractFillExample(lines []string) []string {
	out := make([]string, 0, len(lines))
	section := "" // 最近的 Markdown 标题（技能块内决定「这个空位填什么」）
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			section = strings.ToLower(line)
		}
		filler := "本机 Go 在 /opt/homebrew/bin/go。" // 记忆一条事实
		switch {
		case strings.HasPrefix(line, contractFieldSkillID):
			filler = contractSampleSkillID
		case strings.Contains(section, "何时使用") || strings.Contains(section, "when to use"):
			filler = "任务需要把提示词与闸门的形状对齐时加载。"
		case strings.Contains(section, "步骤"):
			filler = "先取模板示例块，再跑解析器，最后过 LintSkill。"
		}
		out = append(out, contractPlaceholderRE.ReplaceAllString(line, filler))
	}
	return out
}

// contractDropWhenToUse — 反例：删掉「何时使用」**标题行**（正文里的字句保留）。
// 只删标题最能说明问题：闸门认的是「段」，不是顺嘴提一句。
func contractDropWhenToUse(body string) string {
	out := []string{}
	for _, line := range strings.Split(body, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "#") {
			low := strings.ToLower(l)
			if strings.Contains(low, "何时使用") || strings.Contains(low, "when to use") {
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// TestRefinePromptContract — 模板 → 解析器 → LintSkill 全链同形 + 闸门反例。
func TestRefinePromptContract(t *testing.T) {
	tmpl := refinePromptOutput

	// ① 字段名先在模板里点名：模板改名后按旧名切块会切空，必须先在这里红。
	for _, field := range []string{contractFieldUser, contractFieldMemory, contractFieldSkillID, contractFieldSkillBody, contractFieldSkillEnd} {
		if !strings.Contains(tmpl, field) {
			t.Fatalf("提示词模板里找不到字段名 %q —— 模板已改名，本契约测试必须同步（否则会静默通过）。模板全文：\n%s", field, tmpl)
		}
	}

	memLines := contractExampleLines(tmpl, contractFieldUser, contractFieldMemory)
	if len(memLines) == 0 {
		t.Fatalf("模板里没有 USER:/MEMORY: 的单行示例，取不到可解析样例。模板全文：\n%s", tmpl)
	}
	skillLines := contractSkillBlock(tmpl)
	if len(skillLines) == 0 {
		t.Fatalf("模板里没有从 %s 到 %s 的成块技能示例（缺收尾行也算没有）。模板全文：\n%s",
			contractFieldSkillID, contractFieldSkillEnd, tmpl)
	}

	raw := strings.Join(append(contractFillExample(memLines), contractFillExample(skillLines)...), "\n")

	// ② 示例块必须被**解析器**解开（两包形状的第一处接缝）。
	memOps, publicBody, err := ParseRefineOutput(raw)
	if err != nil {
		t.Fatalf("模板示例块应能被 ParseRefineOutput 解开，却报错：%v\n样例输出：\n%s", err, raw)
	}
	hasMemory := false
	for _, op := range memOps {
		if op.Target == memory.TargetMemory {
			hasMemory = true
		}
	}
	if !hasMemory {
		t.Fatalf("模板示例应至少解出一条 MEMORY 事实，实得 %d 条：%+v\n样例输出：\n%s", len(memOps), memOps, raw)
	}

	parsed, err := parseRefineOutput(raw) // 带名形态：技能名不在 ParseRefineOutput 的签名里
	if err != nil {
		t.Fatalf("带名解析同样应成功，却报错：%v\n样例输出：\n%s", err, raw)
	}
	name, body := parsed.Skill.Name, parsed.Skill.Body
	if name != contractSampleSkillID {
		t.Fatalf("技能名应原样取到 %q（模板的 SKILL-ID 行与解析器前缀必须同形），实得 %q\n样例输出：\n%s",
			contractSampleSkillID, name, raw)
	}
	if strings.TrimSpace(body) == "" {
		t.Fatalf("技能正文为空 —— SKILL-BODY 段没被收进正文。样例输出：\n%s", raw)
	}
	if strings.TrimSpace(publicBody) != body {
		t.Fatalf("ParseRefineOutput 与 parseRefineOutput 给出的正文不一致（同一份样例两种读法）：%q vs %q",
			publicBody, body)
	}

	// ③ 模板产出的正文必须过内容闸 —— 这就是那次真缺陷的接缝。
	blockers := agent.SkillLintBlockers(agent.LintSkill(name, body))
	if len(blockers) != 0 {
		t.Fatalf("模板示例技能过不了 LintSkill（提示词模板与闸门形状错位）：%v\n技能名：%q\n正文：\n%s", blockers, name, body)
	}

	// ④ 反例：闸真的会拦。删掉「何时使用」标题后必须按 when-to-use 阻断。
	noWhen := contractDropWhenToUse(body)
	if strings.TrimSpace(noWhen) == strings.TrimSpace(body) {
		t.Fatalf("反例构造失败：正文里找不到「何时使用」标题行，本测试的负向断言会变成空转。正文：\n%s", body)
	}
	negBlockers := agent.SkillLintBlockers(agent.LintSkill(name, noWhen))
	if len(negBlockers) == 0 {
		t.Fatalf("反例未阻断：删掉「何时使用」标题后 LintSkill 仍全过 —— 闸是空转的。正文：\n%s", noWhen)
	}
	hitWhen := false
	for _, b := range negBlockers {
		if b.Rule == agent.SkillLintRuleWhenToUse {
			hitWhen = true
		}
	}
	if !hitWhen {
		t.Fatalf("反例被拦的理由不是 when-to-use（说明是别的规则误拦，③ 的绿不可信）：%v", negBlockers)
	}
}
