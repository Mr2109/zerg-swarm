// reasoning_split.go — 思考与正文分离（Mr2109 定：**思考不能关，只能分开**）
//
// 事故背景（2026-09-17 实测）：
//
//	回灌历史时 assistant 消息只带 `content`（把思考也塞在里面），从不带 `reasoning_content`。
//	Qwen3 官方模板对 assistant 段的逻辑是：若 `reasoning_content` 不是字符串 ⇒ 去找 `</think>` 标签剥离思考。
//	我们两条都没满足（不传字段 ✗、无标签 ✗）⇒ **模板只能把整段当正文** ⇒ 下一轮模型照抄该口吻 ⇒ 正文污染、复读。
//	证据：实际请求体转储里历史 assistant 的键恒为 ['content','role']（27/27 条）。
//
// 借鉴 Hermes（`ui-tui/src/lib/reasoning.ts`）两条纪律：
//
//	① 成对标签 `<tag>…</tag>` ⇒ 抽出思考、从正文移除；
//	② **未闭合标签只从"消息开头"锚定** —— 正文中间出现的字面 `<think>`（模型引用该词、代码块含标签）
//	   不得吃掉其后段落；真实的未闭合思考块总是位于消息开头（推理模型就是这么流的）。
package chat

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// reasoningTags — 与 Hermes 保持一致的标签表（少即是多：只认业界在用的这几个）
var reasoningTags = []string{"think", "reasoning", "thinking", "thought", "REASONING_SCRATCHPAD"}

// reasoningPairs —— 每枚标签的「开/闭」标记对（2026-10-24 扩：ASCII / 半角 channel / 全角 channel）。
//
// 为什么加后两种：Nemotron 系模型在**带 tools 的请求路径**下把思考写进正文，用的是
// `<｜thinking｜>…<｜end▁of▁thinking｜>`（全角竖线 U+FF5C、`▁` U+2581）；旧实现只认 ASCII `<think>`
// ⇒ 思考原样留在 content、reasoning 恒空（实测 `chat show --json content,reasoning` 可见）。
func reasoningPairs() [][2]string {
	var out [][2]string
	for _, tag := range reasoningTags {
		out = append(out,
			[2]string{"<" + tag + ">", "</" + tag + ">"},
			[2]string{"<|" + tag + "|>", "<|/" + tag + "|>"},
			[2]string{"<\uff5c" + tag + "\uff5c>", "<\uff5cend\u2581of\u2581" + tag + "\uff5c>"},
			[2]string{"<\uff5c" + tag + "\uff5c>", "<\uff5c/" + tag + "\uff5c>"},
		)
	}
	return out
}

// splitReasoning — 把一段文本切成（思考, 正文）。
// 先按成对标签切，再按"开头的未闭合标签"切；都没有则思考为空、正文原样返回。
func splitReasoning(content string) (string, string) {
	text := content
	var parts []string
	pairs := reasoningPairs()
	// ① 先把所有**成对**片段剥掉（逐形态；某种形态找不到闭合不影响别的形态）
	for _, pr := range pairs {
		open, close := pr[0], pr[1]
		for {
			i := strings.Index(text, open)
			if i < 0 {
				break
			}
			j := strings.Index(text[i:], close)
			if j < 0 {
				break
			}
			if inner := strings.TrimSpace(text[i+len(open) : i+j]); inner != "" {
				parts = append(parts, inner)
			}
			text = text[:i] + text[i+j+len(close):]
		}
	}
	// ② 未闭合：**只从开头锚定**（防误伤正文中段的字面标签）—— 放在所有形态试完之后统一判，
	//    否则「全角 end▁of▁」形态找不到闭合时会把 `<｜/thinking｜>` 那一形态要吃的正文整段吞掉。
	t := strings.TrimLeft(text, " \t\r\n")
	for _, pr := range pairs {
		if strings.HasPrefix(t, pr[0]) {
			if inner := strings.TrimSpace(t[len(pr[0]):]); inner != "" {
				parts = append(parts, inner)
			}
			text = ""
			break
		}
	}
	return strings.Join(parts, "\n\n"), strings.TrimSpace(text)
}

// SplitReasoningForHistory — 组装**历史**时的分离入口：
//   - 已存有独立 reasoning 字段 ⇒ 直接采用（源头分开，最好的一条路）
//   - 正文里带标签 ⇒ 按标签切分（兜底，覆盖"思考内联在正文里"的模型）
//   - 都没有 ⇒ 正文原样（不臆造思考 ✗）
//
// 返回（reasoning_content 值, 干净的 content 值）。
func SplitReasoningForHistory(content, storedReasoning string) (string, string) {
	tagReasoning, clean := splitReasoning(content)
	// 正文里切出了标签思考 ⇒ 以标签为准（它就长在正文里）
	if tagReasoning != "" {
		if storedReasoning != "" && !strings.Contains(storedReasoning, tagReasoning) {
			return storedReasoning + "\n\n" + tagReasoning, clean
		}
		return tagReasoning, clean
	}
	// 正文干净：若库里另有思考 ⇒ 思考归思考、正文归正文
	if strings.TrimSpace(storedReasoning) != "" {
		// ⚠ 兼容历史脏数据：早期版本可能把思考**同时**写进 content（正文以思考开头）。
		// 此时以"库里的 thinking 字段"为准，并把正文里重复的那段前缀去掉。
		if r := strings.TrimSpace(storedReasoning); strings.HasPrefix(clean, r) {
			clean = strings.TrimSpace(clean[len(r):])
		}
		return strings.TrimSpace(storedReasoning), clean
	}
	return "", clean
}

// ── 压缩·01：坏格式工具调用轮的正文残片（只在发送面剥）────────────────────────────
//
// 症状（2026-11-05 取证 · ~/.zerg-chat/chat.db 实样）：模型吐坏格式工具调用（判「工具调用格式无效」、
// 无 tool_calls）时，落库的 assistant 正文里留着残缺痕迹 —— `<tool_call>` 连吐 45 次
// （chat_20261104_203028_3cafa4）、`<tool_call><function=zerg><parameter=command>…` 参数没闭合直接接
// 执行回执（chat_20261104_203855_976a26）、`<tool_call>{"<thinking>"}` 半截 JSON 夹在正文中间
// （chat_20261104_160614_87665d）。这些痕迹下一轮回灌时会教模型照抄 ⇒ 接下来几轮持续变差。
//
// 为什么不删整轮：那一轮往往还带着进程叙述/结论，整轮删掉就丢上下文。
// 为什么必须在发送面做：库里存原文是铁律（存储/发送分离）—— 原文留给取证与重放，
// 只有**回灌给模型的那一份**要干净。本区段只被 api 层的 historyMsg / chatMessageToReq 调用，
// 不写库、不碰 reasoning、不碰预算与轮次。

// BadFormatStripNote — 剥掉坏片段后追加的那一行标记（逐字固定，勿改：测试与读回都按它判）。
const BadFormatStripNote = "（本格式无效片段已剥）"

// StripBadFormatTrace 剥掉一段 assistant 正文里的坏格式痕迹，返回（干净正文, 是否剥过）。
//
// 只认三种痕迹（都与「坏格式工具调用」同源，且在真实库样里都出现过）：
//  1. 重复前缀：同一个开标签连吐 ≥2 次（`<tool_call>` ×N）⇒ 压成一次；
//  2. 残缺标签：`<tool_call` / `<function=` 开了没有对应闭标签 ⇒ 整段残片剪掉（片段之外的正文保留）；
//  3. 未闭合 JSON：残片里的 `{` / `[` 没闭合 ⇒ 从该处剪到结尾。
//
// 幂等：已带标记的正文原样返回 ⇒ 连坏两轮不会叠出两行标记。
// 零误伤：没有可剥痕迹时**原样返回、不追加标记**（正常轮一个字节都不动）。
func StripBadFormatTrace(content string) (string, bool) {
	if strings.TrimSpace(content) == "" || strings.Contains(content, BadFormatStripNote) {
		return content, false
	}
	if !strings.Contains(content, "<tool_call") && !strings.Contains(content, "<function=") {
		return content, false
	}
	text, changed := collapseRepeatedOpeners(content)
	if frag, ok := stripBrokenFragments(text); ok {
		text, changed = frag, true
	}
	if !changed {
		return content, false
	}
	text = strings.TrimRight(text, " \t\r\n")
	if text == "" {
		return BadFormatStripNote, true
	}
	return text + "\n\n" + BadFormatStripNote, true
}

// collapseRepeatedOpeners — 把「同一个开标签连续重复 ≥2 次」压成一次。
// 实测形态：连吐 45 个 `<tool_call>`（每行一个）。正常轮的多条调用之间隔着 `</tool_call>`，
// 不会被这条规则碰到。
func collapseRepeatedOpeners(s string) (string, bool) {
	var b strings.Builder
	b.Grow(len(s))
	changed := false
	for i := 0; i < len(s); {
		if tag, n, ok := openingTagAt(s[i:]); ok {
			j := i + n
			repeats := 1
			for {
				k := j
				for k < len(s) && (s[k] == ' ' || s[k] == '\t' || s[k] == '\r' || s[k] == '\n') {
					k++
				}
				tag2, n2, ok2 := openingTagAt(s[k:])
				if !ok2 || tag2 != tag {
					break
				}
				repeats++
				j = k + n2
			}
			if repeats > 1 {
				b.WriteString(tag)
				changed = true
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	if !changed {
		return s, false
	}
	return b.String(), true
}

// openingTagAt — 认一个开标签（含尖括号），返回标签原文与字节数。
// 只认三种：`<tool_call…>`、`<function=…>`、`<parameter=…>`（后两种是 Hermes 带 `=` 的形态）。
func openingTagAt(s string) (string, int, bool) {
	for _, prefix := range []string{"<tool_call", "<function=", "<parameter="} {
		if !strings.HasPrefix(s, prefix) {
			continue
		}
		k := strings.IndexByte(s, '>')
		if k < 0 {
			return "", 0, false
		}
		return s[:k+1], k + 1, true
	}
	return "", 0, false
}

// stripBrokenFragments — 逐段剪掉「开了没闭合」的残片，片段之外的头尾正文各自保留。
func stripBrokenFragments(s string) (string, bool) {
	changed := false
	// 一条正文里实测最多两段残片；留四轮富余，且每轮必剪掉至少一个字节 ⇒ 不会打转。
	for n := 0; n < 4; n++ {
		start, ok := findUnclosedOpener(s)
		if !ok {
			break
		}
		end := brokenFragmentEnd(s, start)
		if end <= start {
			end = start + 1
		}
		head := strings.TrimRight(s[:start], " \t\r\n")
		tail := dropLeadingStrayClosers(strings.TrimLeft(s[end:], " \t\r\n"))
		switch {
		case head == "":
			s = tail
		case tail == "":
			s = head
		default:
			s = head + "\n\n" + tail
		}
		changed = true
	}
	return s, changed
}

// findUnclosedOpener — 找第一处「开了没对应闭标签」的开标签字节位。
// 先看 `<tool_call`（有闭标签的整块算正常、跳过继续找）；整篇没有 `<tool_call` 时才看裸 `<function=`。
func findUnclosedOpener(s string) (int, bool) {
	sawToolCall := false
	for from := 0; ; {
		i := strings.Index(s[from:], "<tool_call")
		if i < 0 {
			break
		}
		i += from
		sawToolCall = true
		if !atLineStart(s, i) {
			// 正文里顺口提到这个标签（行中间、常带反引号）不是残片 —— 不动。
			from = i + len("<tool_call")
			continue
		}
		k := strings.IndexByte(s[i:], '>')
		if k < 0 {
			return i, true // 标签本身都没闭合
		}
		tagEnd := i + k + 1
		if c := strings.Index(s[tagEnd:], "</tool_call>"); c >= 0 {
			from = tagEnd + c + len("</tool_call>")
			continue
		}
		return i, true
	}
	if sawToolCall {
		// 有 `<tool_call` 且都闭合 ⇒ 其中的 `<function=` 属于正常块，别再动它。
		return 0, false
	}
	for from := 0; ; {
		i := strings.Index(s[from:], "<function=")
		if i < 0 {
			return 0, false
		}
		i += from
		if !atLineStart(s, i) {
			from = i + len("<function=")
			continue
		}
		k := strings.IndexByte(s[i:], '>')
		if k < 0 {
			return i, true
		}
		tagEnd := i + k + 1
		if c := strings.Index(s[tagEnd:], "</function>"); c >= 0 {
			from = tagEnd + c + len("</function>")
			continue
		}
		return i, true
	}
}

// brokenFragmentEnd — 算出从残片开头到哪一字节为止要剪掉。
//
// 判序即语义（都按实测形态定）：
//  1. 参数/参数块开了没闭合 ⇒ 值一路延续到结尾（`--by` 后面直接接执行回执那种）；
//  2. 紧跟 JSON ⇒ 闭合的剪到该 JSON 结束（半截 JSON 后面的正文保住），未闭合的剪到结尾；
//  3. 有闭标签 ⇒ 剪到第一个闭标签之后（尾巴上挂的散闭标签由 dropLeadingStrayClosers 收）；
//  4. 其余 ⇒ 只剪连续的标签行，第一个非标签行起就是正文。
func brokenFragmentEnd(s string, i int) int {
	k := strings.IndexByte(s[i:], '>')
	if k < 0 {
		return len(s)
	}
	j := i + k + 1
	rest := s[j:]
	trimmed := strings.TrimLeft(rest, " \t\r\n")
	base := j + len(rest) - len(trimmed)
	if unterminatedParam(trimmed) {
		return len(s)
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if e, ok := balancedJSONEnd(trimmed); ok {
			return base + e
		}
		return len(s)
	}
	if e, ok := firstClosingTagEnd(trimmed); ok {
		return base + e
	}
	end := base
	for base < len(s) {
		line, consumed := nextLine(s[base:])
		if t := strings.TrimSpace(line); t == "" || !strings.HasPrefix(t, "<") {
			break
		}
		base += consumed
		end = base
	}
	return end
}

// unterminatedParam — 残片里有没有「开了没闭合」的参数/参数块（值只能一直延续到结尾）。
func unterminatedParam(s string) bool {
	pairs := []struct{ open, close string }{
		{"<parameter", "</parameter>"},
		{"<arguments", "</arguments>"},
	}
	for _, p := range pairs {
		for from := 0; ; {
			i := strings.Index(s[from:], p.open)
			if i < 0 {
				break
			}
			i += from
			k := strings.IndexByte(s[i:], '>')
			if k < 0 {
				return true
			}
			tagEnd := i + k + 1
			c := strings.Index(s[tagEnd:], p.close)
			if c < 0 {
				return true
			}
			from = tagEnd + c + len(p.close)
		}
	}
	return false
}

// balancedJSONEnd — s 以 `{` 或 `[` 开头时，返回首个闭合括号之后的字节位。
func balancedJSONEnd(s string) (int, bool) {
	open := s[0]
	closer := byte('}')
	if open == '[' {
		closer = ']'
	}
	depth := 0
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case open:
			depth++
		case closer:
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}

// firstClosingTagEnd — 第一个闭标签之后的字节位（五种闭标签取最靠前的那个）。
func firstClosingTagEnd(s string) (int, bool) {
	best := -1
	for _, c := range []string{"</parameter>", "</arguments>", "</function>", "</invoke>", "</tool_call>"} {
		if i := strings.Index(s, c); i >= 0 && (best < 0 || i+len(c) < best) {
			best = i + len(c)
		}
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

// dropLeadingStrayClosers — 剪掉尾巴开头挂着的散闭标签（残片剪断处常见的 `</invoke>` 一类）。
func dropLeadingStrayClosers(s string) string {
	for strings.HasPrefix(s, "</") {
		k := strings.IndexByte(s, '>')
		if k < 0 {
			return ""
		}
		s = strings.TrimLeft(s[k+1:], " \t\r\n")
	}
	return s
}

// nextLine — 切出第一行（不含换行）与它连同换行占掉的字节数。
func nextLine(s string) (string, int) {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i], i + 1
	}
	return s, len(s)
}

// atLineStart — i 这一位是否在行首（前面只有空白）。判据：残片标签总是**另起一行**吐出来的；
// 行中间出现的 `<tool_call>` 多是正文在引用这个标签（常带反引号），剥了就是误伤正文。
func atLineStart(s string, i int) bool {
	for k := i - 1; k >= 0; k-- {
		switch s[k] {
		case '\n':
			return true
		case ' ', '	', '\r':
			continue
		default:
			return false
		}
	}
	return true
}

// ── 压缩·01：坏格式轮的机判特征（落库标记 / 发送面剥离 共用这一条判据）───────────────
//
// 定义（判的是**已经落库的那条消息**，不是运行时状态）：
//
//	role = assistant
//	∧ tool_calls 为空（解析侧一个调用都没产出 ⇒「声称调用工具，但没有可解析的调用」）
//	∧ 正文里存在**行首**工具调用信封（`<tool_call…` 或 `<function=…`）
//
// 三条缺一不可。只看「正文提到 <tool_call>」会把正常回答误判（在反引号/句中引用标签，实测
// chat_20261009_014217_74ab92 / chat_20261019_141826_c26312 两例）；只看「tool_calls 为空」
// 会把普通文本轮全判成坏轮。真库 44 条含 `<tool_call` 的 assistant 里，本条判出 14 条坏轮、
// 0 条误判（另 30 条 tool_calls 非空 ⇒ 第一道闸直接排除）。
//
// 与 loopcore 里 `strings.Contains(result.Content, "<tool_call>")` 的分工：那是**运行时**判据
// （连「正文里提到标签」也算坏），本条是**落库/回灌**判据 —— 它要能对着库里的历史消息独立重判，
// 所以只认「行首信封 + 零解析结果」，不改 loopcore 的阈值与行为。
const SuspectBadToolRound = "bad_tool_round"

// IsBadToolRound — 判一条消息是不是「坏格式轮」，第二返回值是可读原因（进 🧹 日志与 suspect 列）。
// toolCalls 传 messages.tool_calls 原文（空串 / "null" 都算「没解析出调用」）。
func IsBadToolRound(content, toolCalls string) (bool, string) {
	if tc := strings.TrimSpace(toolCalls); tc != "" && tc != "null" {
		return false, "" // 真解析出了调用 ⇒ 不是坏轮（模型在正文里多吐一份标签也不算）
	}
	if !hasLineStartEnvelope(content) {
		return false, "" // 只是正文提到标签（句中 / 反引号里）⇒ 不是坏轮
	}
	if allEnvelopesWellFormed(content) {
		return false, "" // 信封开闭齐全**且内里合法**（JSON 对象 / <function=…>+<parameter=…>）⇒ 格式没坏
	}
	open, closed := strings.Count(content, "<tool_call"), strings.Count(content, "</tool_call>")
	switch {
	case open >= 2 && closed <= 1:
		return true, fmt.Sprintf("工具调用信封连吐 %d 次（闭标签 %d 个）", open, closed)
	case open > 0 && closed == 0:
		return true, "工具调用信封开了没闭合（无闭标签）"
	case open != closed:
		return true, fmt.Sprintf("信封标签不配对（开 %d / 闭 %d）", open, closed)
	}
	return true, "信封形态非法（解析出 0 个调用）"
}

// hasLineStartEnvelope — 正文里有没有**行首**的调用信封（行中 / 反引号里的引用不算）。
func hasLineStartEnvelope(s string) bool {
	for _, tag := range []string{"<tool_call", "<function="} {
		for from := 0; ; {
			i := strings.Index(s[from:], tag)
			if i < 0 {
				break
			}
			i += from
			if atLineStart(s, i) {
				return true
			}
			from = i + len(tag)
		}
	}
	return false
}

// StripBadRound — 发送面专用：**只对 IsBadToolRound 判真的轮**调用（正常轮一个字节都别动）。
// 两道：① StripBadFormatTrace 认得的残片形态（连吐 / 未闭合）按既有剪法处理；
//
//	② 它认不出的「开闭齐全但形态非法」（真库 5 条，如拿 <command> 顶替 <parameter=…>）——
//	   把成对信封逐段摘除，信封之外的正文保留，末尾补剥除标记。
//
// 收口不变量：**返回内容里必定不再出现 `<tool_call`**（还残留就整段降级为标记）。原文永远只在库里。
func StripBadRound(content, toolCalls string) (string, bool) {
	// 自带闸：调用方忘了先判也不会误伤正常轮（这是上一版无闸直剥吃掉正常轮正文的根因）。
	if bad, _ := IsBadToolRound(content, toolCalls); !bad {
		return content, false
	}
	if out, ok := StripBadFormatTrace(content); ok {
		if !strings.Contains(out, "<tool_call") {
			return out, true
		}
		return BadFormatStripNote, true
	}
	if !strings.Contains(content, "<tool_call") {
		return content, false
	}
	var b strings.Builder
	rest, removed := content, false
	for {
		i := strings.Index(rest, "<tool_call")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		removed = true
		j := strings.Index(rest[i:], "</tool_call>")
		if j < 0 {
			break // 未闭合 ⇒ 从这里到末尾都算残片
		}
		rest = rest[i+j+len("</tool_call>"):]
	}
	if !removed {
		return content, false
	}
	out := strings.TrimSpace(b.String())
	if out == "" || strings.Contains(out, "<tool_call") {
		return BadFormatStripNote, true
	}
	return out + "\n\n" + BadFormatStripNote, true
}

// 信封内里的合法形态：① JSON 对象；② <function=…> 里只装 <parameter=…>…</parameter>。
// 两个都不满足才算「格式坏」（真库 5 条：拿 <command> 顶替 <parameter=…>、JSON 里夹正文、裸 key=value）。
var (
	reEnvelope = regexp.MustCompile(`(?s)<tool_call>(.*?)</tool_call>`)
	reFuncArgs = regexp.MustCompile(`(?s)^<function=[^>]+>\s*(?:<parameter=[^>]+>.*?</parameter>\s*)+</function>$`)
)

// allEnvelopesWellFormed — 正文里**每一段**完整信封都合法才返回 true（一段坏就算坏）。
// 没有完整信封（只有未闭合的）⇒ false，交给下游按残片判。
func allEnvelopesWellFormed(content string) bool {
	ms := reEnvelope.FindAllStringSubmatch(content, -1)
	if len(ms) == 0 {
		return false
	}
	for _, m := range ms {
		inner := strings.TrimSpace(m[1])
		if strings.HasPrefix(inner, "{") && json.Valid([]byte(inner)) {
			continue
		}
		if reFuncArgs.MatchString(inner) {
			continue
		}
		return false
	}
	return true
}

// StripBadReasoning — 坏轮专用：reasoning 回灌最毒（模型会把思考里的半截信封当范例照抄）。
// 先按 StripBadRound 剥；剥完还剩信封形态就整段降级为标记。只用于已判真的坏轮，原文仍在库。
func StripBadReasoning(rc string) string {
	if out, ok := StripBadRound(rc, ""); ok {
		rc = out
	}
	if strings.Contains(rc, "<tool_call") || strings.Contains(rc, "<function=") {
		return BadFormatStripNote
	}
	return rc
}
