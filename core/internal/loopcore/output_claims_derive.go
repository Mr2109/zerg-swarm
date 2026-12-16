// output_claims_derive.go — 从正文派生「引用主张」：**只认明确引用**（回执 id），裸提命令名不算。
//
// 接线面（本文件只负责造主张，裁决一律交既有 `VerifyClaims`，一行不改）：run.go 顶部那道 defer
// 调 `VerifyOutputClaims(DeriveClaims(正文, traces), traces)` ⇒ 命中失败 ⇒ `ApplyOutputClaimFacts`
// ＋ `ChooseTerminal` ＋ `AppendTerminalNote`。
//
// ── 口径（引用校验误伤修复单 · 实测 chat_20261107_185130_725054 之后改）──
//
//	★ 只有**明确引用**才算 claim：句子里出现可核对的回执 id（闭集，见 `claimCitedReceiptID`）
//	  ——`x-<8 位 hex>`（工具回执自打的执行凭据）/ `call_<轮>_<序>`（内核回执号）。
//	**裸提命令名 / 文件名不构成引用**：改前把「声称成功 ∧ 点名了一条 `zerg …` 命令」的句子派生成
//	`Claim{ReceiptID: "nonexistent:"+命令串}`（命令本轮没跑过）或引用该命令的回执（rc≠0）；而那类
//	句子常常只是**行文里提到命令名**，并没有声称引用任何一条回执。实测那一发 3 条命中失败里 2 条
//	全是这一形态（`nonexistent:zerg fs`、`nonexistent:zerg fs write —`：正文在复述缺口复现步骤
//	「手搓 `zerg fs write …` 真实写成功」/ 解释「`zerg fs write` 是 bash 工具」）⇒ 诚实交付被降级。
//
//	① 逐句扫 id（句界见 `splitClaimSentences`）；同一枚 id 只判一次（大小写不敏感）。
//	② 否定 / 不存在 / 疑问 / 提议 / 将来 / 条件句里的 id **不算引用**（那是在说「这枚 id 不存在」
//	   或在提议，不是在引用）—— 见 `claimsCitedSentence`（沿用 GAP-20261018-03/04 两张词表）。
//	③ 回执集里有这枚 id ⇒ `Claim{回执ID: 该回执里的规范写法, Quote: 片段}`：
//	   · 片段**只在确实出现在该回执原文里**时才挂（同句反引号片段，见 `citedQuoteInReceipt`）；
//	     对不上就不挂 ⇒ `VerifyClaims` 落 **revise**（缺引用，不算命中失败）。宁漏不误杀：判「片段
//	     不符」等于断言模型在编引文，而正文里的反引号常常只是行文强调（命令名、文件名、路径）。
//	   · 片段对得上 ⇒ **keep**（有据）。
//	④ 回执集里没有这枚 id ⇒ `Claim{字面 id, 空片段}` ⇒ 判 **retract**（假回执）。编造一个不存在的
//	   `x-deadbeef` 照旧判红 —— 这是本批保留的真阳性。
//	⑤ 正文里没有回执 id ⇒ 返回 nil ⇒ `Declared=false` ⇒ 产出口行为与接线前**逐字节一致**（零回归；
//	   `output_claims_test.go` 的用例钉着这一条）。
//
// ── 不在本文件的两条腿（同一枚 `VerifyClaims`，各管一格）──
//
//	· `rc=N` / `退出码 N` 与真实 rc 对拍、`件:行` 的存在性与行号范围 ⇒ claims_numbers.go
//	  （「声称跑过一条没跑过的命令」这一类，本口径下不再由派生判 —— 取舍见回报）；
//	· 「引文是否真在所指的那一行」⇒ output_claims_verify.go。
package loopcore

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ClaimNonexistentPrefix — 「引用了仓库里/本轮根本不存在的东西」的合成回执号前缀。
//
// 只做标记用：真实回执 ID 来自 `Trace.CallID`（`call_<轮>_<序>`）或工具回执自打的 `x-<8hex>`，
// 都不可能以此前缀开头；而 `VerifyClaims` 只看「这个 ID 在不在回执集里」⇒ 合成号必然判 retract。
//
// ★ 引用校验误伤修复后只剩 `件:行` 那一腿在用（claims_numbers.go）：正文派生**不再**把
// 「点名了某条没跑过的命令」合成成假回执号（那会把纯提及当引用 ⇒ 误降级）。
const ClaimNonexistentPrefix = "nonexistent:"

var (
	// claimCitedReceiptID — 正文里**明确引用**的回执 id 形态（闭集，两种）：
	//
	//	· `x-<8 位 hex>` —— 工具回执正文自打的执行凭据（chat/chat_exec_sig.go 逐字
	//	  `^\ [EXEC (x-[0-9a-f]{8})\]`；chat/chat_tool_zergcmd.go 那一行「引用 rc / sha256 / 字节数 /
	//	  hunk 时请原样带上它」教模型引的就是它）。模型抄成大写 hex 也认（归一见 `citedClaim`），
	//	  免得一个大小写照抄差异变成假回执 retract。
	//	· `call_<轮>_<序>` —— 内核对内的回执号（run.go 逐字 `fmt.Sprintf("call_%d_%d", round, ti+1)`）。
	//
	// 命令名（`zerg fs write`）、文件名（`core/x/y.go`）、行号都**不是** id：它们没有唯一的对应回执，
	// 拿它们当引用键必然误判（本文件头 实测形态）。
	claimCitedReceiptID = regexp.MustCompile(`[xX]-[0-9a-fA-F]{8}|call_[0-9]+_[0-9]+`)

	// claimNonAssertiveMarkers — 提议 / 将来 / 条件 / 请求许可语气（GAP-20261018-03 闭集）。
	// 句内出现任一条 ⇒ 该句不是「已发生」的引用断言 ⇒ 不抽（除非同句另有完成时标记，见下）。
	// 只排除**非完成**语气：不列「已跑」「跑过」这类完成时词，否则会把真引用一起拔掉。
	claimNonAssertiveMarkers = []string{
		"如果你", "如果需要", "如需", "若要", "要我", "你是要", "要不要", "是否需要",
		"允许我", "我可以", "我立刻", "我可以立刻", "让我", "我这就",
		"建议你", "你可以", "你可以跑", "可以用", "可用",
		"将会", "将会执行", "下一步", "接下来我", "我打算", "我将",
	}
	// claimCompletionMarkers — 完成时语气（「已经真跑过」）：与非声称语气词**同句**出现时以它为准，
	// 免得「我已跑 … 引 `x-…`，接下来我…」这类真引用被一句里的提议词误伤。
	claimCompletionMarkers = []string{"已跑", "跑过", "已经跑", "已执行", "执行了", "已运行", "已完成"}

	// claimZergRC — `zerg` 工具回执的首行形态（chat_tool_zergcmd.go 逐字 `fmt.Fprintf(&b, "rc=%d\n", rc)`）。
	claimZergRC = regexp.MustCompile(`(?m)^rc=(\d+)\s*$`)
	// claimBashExitRC — `bash` 工具回执的元数据尾注形态（agent/bash_v101.go 逐字 `[exit_code] %d`）。
	claimBashExitRC = regexp.MustCompile(`\[exit_code\]\s+(\d+)`)
)

// commandStopPunct — token 里出现即视为「命令行到此结束」的字符（句读 / 引号 / 管道 / 重定向）。
// 反引号也在此：正文里常用反引号包命令，Trim 掉后 token 才是干净的命令词。
const commandStopPunct = "，。、；：（）()【】「」『』“”‘’\"'`|><&"

// splitClaimSentences — 把正文切成句子（换行与中英句读）。
//
// 只按**明确的句子边界**切：不按 ASCII 句点切（`xxx.md` / `--format json` 里都有点），
// 否则一条命令会被切成两半、命令串再也对不上回执。
func splitClaimSentences(content string) []string {
	return strings.FieldsFunc(content, func(r rune) bool {
		switch r {
		case '\n', '\r', '。', '！', '？', '；', ';', '!', '?':
			return true
		}
		return false
	})
}

// claimSentenceHas — 该句是否含闭集里的任一条（纯子串判，闭集都很短）。
func claimSentenceHas(sentence string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(sentence, m) {
			return true
		}
	}
	return false
}

// claimsNonAssertiveTone — 该句是「提议 / 将来 / 条件 / 请求许可」语气（而不是「已经发生」的声称）。
//
// 判面只在本句内：调用方 `DeriveClaims` 是**逐句**调 `claimsSuccess` 的 ⇒ 天然不跨句、不扫全文
// （上一句的「如果你需要…」不会把下一句的真回执判掉）。
//
// 分寸：命中非声称词 ＋ 同句**没有**完成时标记 ⇒ 判非声称；同句另有「已跑 / 跑过 / 已执行…」⇒
// **以完成时为准**，仍按声称成功处理 —— 「我已跑 `zerg gap export --out X --yes`，rc=0」这类真回执不得被误伤。
func claimsNonAssertiveTone(sentence string) bool {
	if !claimSentenceHas(sentence, claimNonAssertiveMarkers) {
		return false
	}
	return !claimSentenceHas(sentence, claimCompletionMarkers)
}

// isCommandToken — 该 token 像不像命令词（命令名 / 旗标 / 路径）。
//
// 不像就说明命令行已经结束、后面是叙述：含中文的、含句读/引号/管道/重定向的、以及
// 「结论等式」形态（`rc=0` —— 含 `=` 且不是 `-` 开头的旗标）都不是命令词。
func isCommandToken(tok string) bool {
	if tok == "" {
		return false
	}
	for _, r := range tok {
		if unicode.Is(unicode.Han, r) || unicode.IsSpace(r) {
			return false
		}
		if strings.ContainsRune(commandStopPunct, r) {
			return false
		}
	}
	if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
		return false
	}
	return true
}

// zergCommandInSentence — 取该句**点名**的第一条 `zerg …` 命令串（没有 ⇒ 空串）。
//
// 从正文里第一个独立的 `zerg` 词起逐词收，遇「不像命令词的 token」即止 ⇒ 得到的是**命令本体**，
// 不含后面的叙述（例：`zerg doc xxx --format json` 在「…rc=0 且扫了 136 件」里会在 `rc=0` 前止住）。
// 不用 `strings.Fields` 从头找 `zerg` 词：中文正文里命令常紧跟在标点后（「结论：zerg …」），
// 整 token 是 `结论：zerg` ⇒ 按 token 相等判会漏掉（本单初版就栽在这里，实测派生恒 0 条）。
// 同一条命令串口径也用于读**回执侧**（trace 的 `command` 参数），两侧才能对上。
func zergCommandInSentence(s string) string {
	low := strings.ToLower(s)
	const kw = "zerg"
	for off := 0; off < len(low); {
		i := strings.Index(low[off:], kw)
		if i < 0 {
			return ""
		}
		i += off
		off = i + len(kw)
		// 词边界：前一个 rune 不许是 ASCII 字母/数字（`zzzerg` / `2zerg` 不是命令名；
		// 中文/空白/标点都可以是句子的一部分 —— 中文后直接写命令是常态）。
		if i > 0 {
			if r, _ := utf8.DecodeLastRuneInString(s[:i]); r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
				continue
			}
		}
		rest := s[i+len(kw):]
		if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			continue // 「zerg」后面必须紧跟空白才是命令形态（zerg_xxx / zerg.foo 不是）
		}
		out := []string{kw}
		for _, n := range strings.Fields(rest) {
			n = strings.Trim(n, commandStopPunct)
			if n == "" || !isCommandToken(n) {
				break
			}
			out = append(out, n)
		}
		if len(out) >= 2 {
			return strings.Join(out, " ")
		}
	}
	return ""
}

// traceZergCommand — 从一条工具轨迹里取出它**那次调用**点名的 `zerg …` 命令串。
//
// 参数口径：`zerg` 工具与 `bash` 工具的命令都在 `{"command": "…"}` 里（chat_tool_zergcmd.go、
// agent/exec.go 同此键名）⇒ 只认这一个键，键不在就是「这次调用没点名 zerg 命令」。
func traceZergCommand(t Trace) string {
	if strings.TrimSpace(t.Args) == "" {
		return ""
	}
	var args map[string]any
	if json.Unmarshal([]byte(t.Args), &args) != nil {
		return ""
	}
	raw, _ := args["command"].(string)
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return zergCommandInSentence(raw)
}

// traceExitCode — 该回执的退出码（`ok=false` = 判不出来，**不猜**）。
//
// `Error` 非空 ⇒ 执行侧自己报了错（该次调用不是成功）⇒ 当非零处理。
// 否则读回执原文里的机器可读锚点：`zerg` 工具的 `rc=N` / `bash` 工具的 `[exit_code] N`。
func traceExitCode(t Trace) (int, bool) {
	if strings.TrimSpace(t.Error) != "" {
		return 1, true
	}
	if m := claimZergRC.FindStringSubmatch(t.Result); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	if m := claimBashExitRC.FindStringSubmatch(t.Result); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	return 0, false
}

// traceCommandHit — 该回执是否就是正文点名的那条命令。
//
// 两种形态都算命中（都要求**词边界**，免得 `zerg doc` 撞上 `zerg docker`）：
//
//	· 正文里出现了这条回执的完整命令串（正文照抄了命令）；
//	· 正文点名的命令是这条回执命令串的**前缀**（正文把 `--fast` 这类尾巴省了）。
func traceCommandHit(normSentence, normNamed, normTraceCmd string) bool {
	if normTraceCmd == "" {
		return false
	}
	if strings.Contains(normSentence, normTraceCmd) {
		return true
	}
	return normTraceCmd == normNamed || strings.HasPrefix(normTraceCmd, normNamed+" ")
}

// claimCand — 一条可匹配的回执候选（命令串 + 轨迹本体）。
type claimCand struct {
	cmd string
	t   Trace
}

// citedReceiptIDs — 该句里出现的**回执 id**（保序、去重；带词边界）。
//
// 词边界：id 紧贴的字节不许是 ASCII 字母/数字 —— `xx-1a2b3c4d`（不是这枚 id）与
// `x-1a2b3c4d5e`（比 8 位长）都不算。
func citedReceiptIDs(sentence string) []string {
	var out []string
	seen := make(map[string]bool, 2)
	for _, m := range claimCitedReceiptID.FindAllStringIndex(sentence, -1) {
		if m[0] > 0 && isIDBoundaryByte(sentence[m[0]-1]) {
			continue
		}
		if m[1] < len(sentence) && isIDBoundaryByte(sentence[m[1]]) {
			continue
		}
		id := sentence[m[0]:m[1]]
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// isIDBoundaryByte — 该字节是否让紧邻的 id「不是一个独立的 id」（ASCII 字母 / 数字）。
func isIDBoundaryByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// claimsCitedSentence — 这一句里的 id 是否属**肯定引用**。
//
// 否定 / 不存在 / 疑问词（`numericNonAssertiveWords`）⇒ 不算：「回执 `x-…` 不存在」是在说 id 本身；
// 提议 / 将来 / 条件语气（`claimNonAssertiveTone`）⇒ 也不算：「要不要用 `x-…`」不是引用。
func claimsCitedSentence(s string) bool {
	if claimSentenceHas(s, numericNonAssertiveWords) {
		return false
	}
	return !claimsNonAssertiveTone(s)
}

// DeriveClaims — 从**定稿正文**里派生「引用主张」（返回 nil = 一条都没有 ⇒ 不判）。
//
// 只认**明确引用**（文件头口径）：句子里出现可核对的回执 id（`x-<8hex>` / `call_<轮>_<序>`），
// 且不是否定句 / 提议句。裸提命令名 / 文件名 ⇒ 一条都不造（这正是本批要治的误伤）。
//
// 纯函数：不读写任何全局状态、不改 traces。判定一律交既有 `VerifyClaims`（本函数只造两条入参字段）。
func DeriveClaims(content string, traces []Trace) []Claim {
	if strings.TrimSpace(content) == "" || !claimCitedReceiptID.MatchString(content) {
		return nil // 正文里一枚回执 id 都没有 ⇒ 没有引用载体 ⇒ 不造主张（零回归快路）
	}
	receipts := MemberReceipts(traces)
	seen := make(map[string]bool, 4)
	var out []Claim
	for _, raw := range splitClaimSentences(content) {
		s := strings.TrimSpace(raw)
		if s == "" || !claimsCitedSentence(s) {
			continue
		}
		for _, id := range citedReceiptIDs(s) {
			key := strings.ToLower(id)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, citedClaim(s, id, receipts))
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// citedClaim — 单枚 id ⇒ 一条主张。
//
// 回执集里有这枚 id（大小写不敏感：模型把 hex 抄成大写不算假回执）⇒ 用回执里的规范写法 ＋ 片段；
// 没有 ⇒ 字面 id ＋ 空片段 ⇒ `VerifyClaims` 判 retract（假回执）。
func citedClaim(sentence, id string, receipts []Receipt) Claim {
	c := Claim{Text: sentence, ReceiptID: id}
	for _, r := range receipts {
		if !strings.EqualFold(strings.TrimSpace(r.ID), id) {
			continue
		}
		c.ReceiptID = r.ID
		c.Quote = citedQuoteInReceipt(sentence, id, r.Output)
		break
	}
	return c
}

// citedQuoteInReceipt — 同句反引号片段里，**确实出现在该回执原文**的那一处（保序取第一；没有 ⇒ 空）。
//
// 为什么先验一遍再挂：片段一旦对不上就是 send_back（「无据」），而正文里的反引号常常只是行文强调
// （命令名 / 文件名 / 路径 / 结论式）。拿不准就不挂 ⇒ 落 revise（缺引用，不算命中失败）—— 与
// `numericNonAssertiveWords` 那条「宁可漏判，不可误杀诚实交付」同一条纪律。
func citedQuoteInReceipt(sentence, id, output string) string {
	out := normalizeForMatch(output)
	if out == "" {
		return ""
	}
	for _, span := range backtickedSpans(sentence) {
		if span == "" || strings.Contains(strings.ToLower(span), strings.ToLower(id)) {
			continue // 引文就是这枚 id 本身
		}
		if strings.Contains(out, normalizeForMatch(span)) {
			return span
		}
	}
	return ""
}

// backtickedSpans — 句子里所有反引号包起来的片段（保序；不配对的一律丢）。
func backtickedSpans(sentence string) []string {
	var out []string
	for i := 0; i < len(sentence); {
		j := strings.IndexByte(sentence[i:], '`')
		if j < 0 {
			break
		}
		open := i + j
		k := strings.IndexByte(sentence[open+1:], '`')
		if k < 0 {
			break
		}
		closeAt := open + 1 + k
		out = append(out, strings.TrimSpace(sentence[open+1:closeAt]))
		i = closeAt + 1
	}
	return out
}
