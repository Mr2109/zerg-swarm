// chat_refine_exec.go — 「回顾」的**执行体**：调模型（可注入）→ 解析产出 → 落记忆/技能。
//
// 分工（与三件已有件的关系，改本件前先读）：
//   - chat_refine.go        判定/单飞/记录（纯逻辑）—— 本件只读它的 RefineRun/newRefineRunID；
//   - chat_refine_prompt.go 提示词与净化 —— 本件**不改**它，只调用 BuildRefinePrompt/SanitizeSource；
//   - chat_refine_wire.go   RefineRunner 类型与触发点 —— 本件产出满足该类型的实现。
//
// 三条口径：
//  1. **不建 HTTP 客户端**：模型调用是 `ModelCall`（ctx + prompt → 文本），由外层（cmd 层）注入。
//     本件既不读 endpoint、也不读 key——执行体的可测性全押在这一层注入上。
//  2. **解析严格**：输出格式是 refinePromptOutput 定的（USER:/MEMORY:/SKILL-ID+SKILL-BODY:/无）。
//     认不出的行 = 格式错 ⇒ 返回 error 且**一个字节都不写盘**（半懂不懂地猜，会把模型的口水写成长期记忆）。
//     旧的单行 `SKILL: 名 — 流程` 仍认（老会话的提示词可能还在用），但新提示词只产多行形态
//     —— 单行形态过不了 LintSkill 的「何时使用」段。
//  3. **写入不覆盖**：技能只新增目录；同名已存在 ⇒ 跳过并记日志（✗ 改写别人的 SKILL.md——
//     回顾是后台任务，覆盖是最难追溯的破坏）。
//
// wrote_memory / wrote_skill 是**已落盘**的事实（不是「模型说了」），skipped_reason 只在本次
// 什么都没写时置位（与 chat_refine.go 的口径一致：两者不可同时成立）。
package chat

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/memory"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ModelCall — 一次模型调用（prompt → 文本）。由外层注入（✗ 本包自建 HTTP 客户端）。
type ModelCall func(ctx context.Context, prompt string) (string, error)

var (
	refineModelCallMu sync.RWMutex
	refineModelCall   ModelCall
)

// SetRefineModelCall — 注入模型调用（传 nil = 摘掉）。与 SetRefineRunner 同形：
// 接线在启动期、测试在并发场景，读写都必须 race-free。
func SetRefineModelCall(fn ModelCall) {
	refineModelCallMu.Lock()
	refineModelCall = fn
	refineModelCallMu.Unlock()
}

// currentRefineModelCall — 取当前注入的快照（goroutine 里用快照，避免执行期被换掉）。
func currentRefineModelCall() ModelCall {
	refineModelCallMu.RLock()
	defer refineModelCallMu.RUnlock()
	return refineModelCall
}

// MemoryOp — 一条待落库的记忆事实（target 决定进 MEMORY.md 还是 USER.md）。
//
// 为什么带 target 而不是只有字符串：提示词（refinePromptOutput）要求按店分开写，
// 把 USER 事实写进 MEMORY 会让「换个用户还用得上吗」这条判据失效。
type MemoryOp struct {
	Target  memory.Target
	Content string
}

// RefineSkill — 技能产物（名 + 整篇正文）。
type RefineSkill struct {
	Name string
	Body string
}

// RefineParsed — 解析后的完整产出（ParseRefineOutput 的带名形态）。
type RefineParsed struct {
	Memory []MemoryOp
	Skill  RefineSkill // Name 为空 ⇒ 没有技能产物
}

// Nothing 标记（大小写不敏感；末尾标点先剥掉）——「没有值得留下的」。
// 认多个写法是因为模型会在 `无` / `NOTHING` / `none` 之间摇摆，而这三种都只有一个含义。
var refineNothingMarkers = map[string]bool{
	"无": true, "無": true, "没有": true, "没有可写的": true,
	"nothing": true, "nothing_to_save": true, "none": true, "n/a": true,
}

// ParseRefineOutput — 解析模型产出（对外形态：正文与技能名分开取由 parseRefineOutput 提供）。
//
// 只返回技能**正文**（skillBody），名在 parseRefineOutput 的 RefineSkill 里——
// 保持本函数签名稳定（解析三形态的判据就落在这里）。
func ParseRefineOutput(raw string) (memOps []MemoryOp, skillBody string, err error) {
	got, err := parseRefineOutput(raw)
	if err != nil {
		return nil, "", err
	}
	return got.Memory, got.Skill.Body, nil
}

// parseRefineOutput — 严格解析（带技能名）：认不出的非空行 ⇒ error（调用方据此不写盘）。
//
// 认的形态（见 refinePromptOutput）：
//
//	USER: <一句事实>
//	MEMORY: <一句事实>
//	SKILL-ID: <小写连字符名>   ← 多行技能块：必须跟 SKILL-BODY，以 END-SKILL 收尾
//	SKILL-BODY:
//	## 何时使用
//	…
//	END-SKILL
//
//	SKILL: <技能名> — <首段>   ← 旧单行形态（老会话的提示词可能还在用）：续行仍是正文
//	无 / NOTHING               ← 什么都没存
//
// 另外容忍两种模型常见的无害噪音：空行、``` 围栏行（只是包裹，不是内容）。
func parseRefineOutput(raw string) (RefineParsed, error) {
	var out RefineParsed
	seen := map[string]bool{} // target\x00content → 已收（同一条事实写两遍没有意义）
	var skillLines []string
	inSkill := false      // 正在收技能正文
	skillStarted := false // 已出现技能头（SKILL-ID 或旧形态 SKILL:）
	hasBody := false      // 已出现 SKILL-BODY: 行（多行形态必须显式给）
	idLine := ""          // 技能头原文（报错时回显，不臆造）

	flushSkill := func() {
		if !inSkill {
			return
		}
		inSkill = false
		out.Skill.Body = strings.TrimSpace(strings.Join(skillLines, "\n"))
		skillLines = nil
	}
	beginSkill := func(name, lineText string, lineNo int) error {
		if skillStarted {
			// 静默丢掉第二个技能等于丢知识：宁可整次报错、一个字节都不写。
			return fmt.Errorf("chat: 回顾产出第 %d 行出现了第二个技能块（一次只收一个技能）：%q", lineNo, truncateRunes(lineText, 80))
		}
		if name == "" {
			return fmt.Errorf("chat: 回顾产出第 %d 行的技能缺名字：%q", lineNo, truncateRunes(lineText, 80))
		}
		skillStarted = true
		idLine = lineText
		out.Skill.Name = name
		return nil
	}

	for i, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, "```") {
			continue // 空行/围栏：无害噪音（围栏行本身不是内容）
		}
		if strings.EqualFold(line, "END-SKILL") {
			// 技能块收尾（提示词里点名了这一行）；不在技能里出现时按噪音放过。
			flushSkill()
			continue
		}
		kind, rest, ok := refineSplitPrefix(line)
		if !ok {
			if inSkill {
				skillLines = append(skillLines, line) // SKILL 的续行
				continue
			}
			if _, isNothing := refineNormalizeNothing(line); isNothing {
				continue // 单独成行的「无」/「NOTHING」：合法的空产出标记，不是格式错
			}
			// 顶层出现认不出的行 ⇒ 格式错。猜测性跳过会把解释文字当事实写进记忆。
			return RefineParsed{}, fmt.Errorf("chat: 回顾产出第 %d 行认不出（须为 USER:/MEMORY:/SKILL-ID:/无）：%q", i+1, truncateRunes(line, 80))
		}

		switch kind {
		case "skill-id": // 多行技能的**头**：名字单独一行，正文等 SKILL-BODY
			flushSkill()
			if err := beginSkill(refineNormalizeSkillName(rest), line, i+1); err != nil {
				return RefineParsed{}, err
			}
			hasBody = false
		case "skill-body":
			if !skillStarted {
				return RefineParsed{}, fmt.Errorf("chat: 回顾产出第 %d 行有 SKILL-BODY 但没有前置 SKILL-ID：%q", i+1, truncateRunes(line, 80))
			}
			if hasBody {
				return RefineParsed{}, fmt.Errorf("chat: 回顾产出第 %d 行重复了 SKILL-BODY", i+1)
			}
			hasBody = true
			inSkill = true
			if rest != "" {
				skillLines = append(skillLines, rest) // 容忍 `SKILL-BODY: ## 何时使用` 写在同一行
			}
		case "skill": // 旧单行形态：名与首段同一行，续行仍是正文
			flushSkill()
			name, first := refineSplitSkillLine(rest)
			if err := beginSkill(name, line, i+1); err != nil {
				return RefineParsed{}, err
			}
			hasBody = true
			inSkill = true
			if first != "" {
				skillLines = append(skillLines, first)
			}
		default: // user / memory
			flushSkill()
			content, isNothing := refineNormalizeNothing(rest)
			if isNothing {
				continue
			}
			if content == "" {
				return RefineParsed{}, fmt.Errorf("chat: 回顾产出第 %d 行 %s: 后为空（一条事实不能是空串）", i+1, strings.ToUpper(kind))
			}
			target := memory.TargetMemory
			if kind == "user" {
				target = memory.TargetUser
			}
			key := string(target) + "\x00" + content
			if seen[key] {
				continue
			}
			seen[key] = true
			out.Memory = append(out.Memory, MemoryOp{Target: target, Content: content})
		}
	}
	flushSkill()

	if out.Skill.Name != "" {
		// 给了 SKILL-ID 却没给正文段：这是提示词/模型的结构错，不猜也不补。
		if !hasBody {
			return RefineParsed{}, fmt.Errorf("chat: 回顾产出给了技能名但缺 SKILL-BODY 段（技能必须带正文，故不写盘）：%q", truncateRunes(idLine, 80))
		}
		// 有名字但正文为空：拿不出可加载的技能，按格式错处理（正文是技能的唯一价值）。
		if strings.TrimSpace(out.Skill.Body) == "" {
			return RefineParsed{}, errors.New("chat: 回顾产出有 SKILL 名但没有正文")
		}
	}
	return out, nil
}

// refineSplitPrefix — 拆出一行的店名/结构前缀（大小写不敏感）；不是已知前缀 ⇒ ok=false。
// SKILL-ID / SKILL-BODY 必须先于 SKILL: 匹配（两者都以 `SKILL` 开头，长的先认）。
func refineSplitPrefix(line string) (kind, rest string, ok bool) {
	for _, c := range []struct{ prefix, kind string }{
		{"USER:", "user"},
		{"MEMORY:", "memory"},
		{"SKILL-ID:", "skill-id"},
		{"SKILL-BODY:", "skill-body"},
		{"SKILL:", "skill"},
	} {
		if len(line) >= len(c.prefix) && strings.EqualFold(line[:len(c.prefix)], c.prefix) {
			return c.kind, strings.TrimSpace(line[len(c.prefix):]), true
		}
	}
	return "", "", false
}

// refineNormalizeNothing — 判断一段内容是不是「没有」标记；是则返回 ("", true)。
// 末尾标点（。.；; 等）先剥掉：「无。」与「无」同义。
func refineNormalizeNothing(s string) (string, bool) {
	t := strings.TrimSpace(s)
	key := strings.ToLower(strings.TrimRight(t, "。.！!；;，, \t"))
	if refineNothingMarkers[key] {
		return "", true
	}
	return t, false
}

// refineSplitSkillLine — 拆 `SKILL: <名> — <首段>`：分隔符认 ` — ` / ` - ` / `—` / `：` / `:`。
// 只取第一个分隔符（正文里再有破折号是正文的一部分）。
func refineSplitSkillLine(rest string) (name, first string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", ""
	}
	for _, sep := range []string{" — ", " —— ", " - ", "—", "：", ":"} {
		if i := strings.Index(rest, sep); i > 0 {
			return refineNormalizeSkillName(rest[:i]), strings.TrimSpace(rest[i+len(sep):])
		}
	}
	return refineNormalizeSkillName(rest), ""
}

// refineNormalizeSkillName — 轻规范：小写、空格/下划线→`-`、只留 [a-z0-9-]（技能名同时是目录名，
// 也是 skill_load 的钥匙）。规范不出合法名（例如模型给了中文名）⇒ 原样返回，让 LintSkill 拦。
func refineNormalizeSkillName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '_' || r == '.' || r == '/':
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	if out == "" {
		return s // 规范不出东西：交判定（LintSkill 的 name 规则会阻断），不臆造名字
	}
	return out
}

// refineMemoryApplier — 执行体对记忆层的**唯一依赖**（*memory.Store 满足它）。
//
// 为什么抽这一层：Store 侧的 source 归一规则（memory.normalizeSource）是本包看不见的实现细节，
// 抽成接口后测试可以直接看见执行体**到底传了什么**（Source = refine:<run_id>）；
// 落盘后 provenance.json 里是否留下同一个 run_id 由 memory 包自己的用例验。
type refineMemoryApplier interface {
	Apply(scope string, t memory.Target, ops []memory.Op) memory.Result
}

// NewRefineRunner — 造一个可注入的执行体（mem 可为 nil ⇒ 只解析不落记忆；call 为 nil ⇒
// 调用时取 SetRefineModelCall 注入的那个，仍未注入则报错，由接线侧记 skipped_reason=error）。
//
// 流程：SanitizeSource → BuildRefinePrompt → call → 解析 → 落记忆 → 落技能 → RefineRun。
func NewRefineRunner(mem *memory.Store, call ModelCall) RefineRunner {
	var ap refineMemoryApplier // 只在 mem 非 nil 时赋值：typed-nil 进接口会变成「非 nil 的 nil」
	if mem != nil {
		ap = mem
	}
	return newRefineRunner(ap, call)
}

// newRefineRunner — 真身（测试用它注入假 applier 观察 Source/Op）。
func newRefineRunner(ap refineMemoryApplier, call ModelCall) RefineRunner {
	return func(ctx context.Context, sessionID string, transcript string) (RefineRun, error) {
		run := RefineRun{RunID: newRefineRunID(), At: time.Now().Format(time.RFC3339)}

		if strings.TrimSpace(transcript) == "" {
			// 空正文没有可回顾的东西：不花一次模型调用（省下来的钱不会写进账，但省下的是真钱）。
			run.SkippedReason = "empty_transcript"
			return run, nil
		}
		if call == nil {
			call = currentRefineModelCall()
		}
		if call == nil {
			return run, errors.New("chat: 回顾执行体没有模型调用（未注入 ModelCall）")
		}
		if ctx == nil {
			ctx = context.Background()
		}

		// 净化在提示词之前单独做一次（BuildRefinePrompt 内也做，重复无害）：口径写死在
		// chat_refine_prompt.go，这里只保证「交给模型的是剥过零宽/bidi 的同一份数据」。
		prompt := BuildRefinePrompt(SanitizeSource(transcript))
		raw, err := call(ctx, prompt)
		if err != nil {
			return run, fmt.Errorf("chat: 回顾模型调用失败: %w", err)
		}

		parsed, err := parseRefineOutput(raw)
		if err != nil {
			return run, err // 解析失败 ⇒ 不写盘（error 让接线侧记 skipped_reason=error）
		}

		if len(parsed.Memory) == 0 && parsed.Skill.Name == "" {
			run.SkippedReason = "nothing"
			return run, nil
		}

		source := "refine:" + run.RunID
		applied, rejected := 0, 0
		for _, op := range parsed.Memory {
			if ap == nil {
				rejected++
				continue
			}
			// 逐条 Apply：一条被威胁扫描/预算拒掉，不该把整批已经合法的记忆一起拖下水。
			res := ap.Apply("global", op.Target, []memory.Op{{
				Action: "add", Content: op.Content, Source: source,
			}})
			if !res.Success {
				rejected++
				log.Printf("⚠️ chat_refine: 记忆未落库（target=%s, run=%s）：%s", op.Target, run.RunID, res.Error)
				continue
			}
			applied++
		}
		run.WroteMemory = applied > 0

		if parsed.Skill.Name != "" {
			if wrote, why := writeRefineSkill(parsed.Skill, run.RunID); wrote {
				run.WroteSkill = true
			} else {
				// 技能没写：不是本次运行的失败（记忆可能已经写了），只留日志取证。
				log.Printf("⚠️ chat_refine: 技能未落盘（name=%s, run=%s）：%s", parsed.Skill.Name, run.RunID, why)
			}
		}

		if !run.WroteMemory && !run.WroteSkill {
			// 解析出了东西但一条也没落盘 ⇒ 明确记「没写」，别让它看起来像「回顾过、没有可写的」。
			run.SkippedReason = "no_write"
			if applied == 0 && rejected > 0 {
				run.SkippedReason = "memory_rejected"
			}
		}
		return run, nil
	}
}

// refineSkillBodyMaxRunes — 写盘前对技能正文的硬上限（与 LintSkill 的软预算同量级）。
// 超限不截断而是拒写：截断后的技能会缺步骤，比没有更误导。
const refineSkillBodyMaxRunes = 24000

// writeRefineSkill — 把技能写到 `<SkillsDir>/<名>/SKILL.md`（新建，✗ 覆盖）。
//
// 返回 (是否已落盘, 未落盘原因)。三类不写：
//   - 技能根解析不出来（statepath 不猜）；
//   - LintSkill 有阻断项（名不合规 / 缺「何时使用」段 / 正文混入仓务件）；
//   - 同名目录已存在（后台任务覆盖别人的技能是最难追溯的破坏）。
func writeRefineSkill(sk RefineSkill, runID string) (bool, string) {
	dir := strings.TrimSpace(statepath.SkillsDir())
	if dir == "" {
		return false, "技能根解析不出来（statepath.SkillsDir() 为空）"
	}
	if utf8.RuneCountInString(sk.Body) > refineSkillBodyMaxRunes {
		return false, fmt.Sprintf("正文 %d 字符超上限 %d（截断会让技能缺步骤，故拒写）",
			utf8.RuneCountInString(sk.Body), refineSkillBodyMaxRunes)
	}
	if blockers := agent.SkillLintBlockers(agent.LintSkill(sk.Name, sk.Body)); len(blockers) > 0 {
		parts := make([]string, 0, len(blockers))
		for _, b := range blockers {
			parts = append(parts, b.String())
		}
		return false, "未过 LintSkill：" + strings.Join(parts, "；")
	}

	dst := filepath.Join(dir, sk.Name)
	if _, err := os.Stat(dst); err == nil {
		return false, "同名技能已存在（不覆盖）"
	} else if !os.IsNotExist(err) {
		return false, "同名技能不可判定存在性：" + err.Error()
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return false, "建目录失败：" + err.Error()
	}

	path := filepath.Join(dst, "SKILL.md")
	// O_EXCL：即使两个回顾并发，也只有一个能创建（另一个拿 EEXIST ⇒ 不覆盖）。
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		_ = os.Remove(dst) // 刚建的目录还空着，清掉不留半个技能
		return false, "创建 SKILL.md 失败：" + err.Error()
	}
	_, werr := f.WriteString(refineSkillFileText(sk, runID))
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(path)
		_ = os.Remove(dst)
		return false, fmt.Sprintf("写 SKILL.md 失败：%v %v", werr, cerr)
	}
	return true, ""
}

// refineSkillFileText — SKILL.md 全文：YAML frontmatter（name/description，见 agent.parseFrontmatter）
// + 正文。review 溯源写进 frontmatter 之外的注释行，不污染 description（description 会进系统提示）。
func refineSkillFileText(sk RefineSkill, runID string) string {
	var b strings.Builder
	b.WriteString("---\nname: ")
	b.WriteString(sk.Name)
	b.WriteString("\ndescription: ")
	b.WriteString(refineSkillDescription(sk.Body))
	b.WriteString("\n---\n\n")
	b.WriteString(sk.Body)
	b.WriteString("\n\n<!-- 由回顾自动生成（run_id: ")
	b.WriteString(runID)
	b.WriteString("） -->\n")
	return b.String()
}

// refineSkillDescription — 取正文第一行非标题非空行当 description（一行、≤200 字符）。
// 缺 description 的技能不会被系统提示点名（等于查不到），所以这里必须有兜底文案。
func refineSkillDescription(body string) string {
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return truncateRunes(refineOneLine(line), 200)
	}
	return "回顾自动生成的技能（正文未给摘要）"
}

// refineOneLine — 折掉换行/制表（frontmatter 是逐行解析的，值里带换行会把下一行顶出结构）。
func refineOneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
