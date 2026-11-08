// output_claims_verify.go — GAP-20261018-01 第二半（续）：正文硬断言的**分级核**收口到
// 「引文是否真在所指的那一行」＋「软核读数的取证分级」。
//
// ── 前情（现读，逐条）──
//
//	· `claims_numbers.go` 的 `VerifyNumericClaims` 已落三档：硬 `rc=N`（紧跟命令的那个数与该命令真实回执
//	  的 rc 逐字比）、硬 `文件:行`（件是否存在 ∧ 行号是否超界）、软 其它计数（只记 `SoftNotes`，不判红）。
//	  它把「该行内容对不对」**明确留给了另一层**（该件文件头逐字：「后者是语义判断…本批不做（留在语义
//	  核查那一层）」）—— 本文件就是那一层。
//
// ── 本文件补的三格（✗ 不新开第五态、✗ 不另立判据）──
//
//	① B 类 ③「引文要在那一行」：一句话里用**反引号**点了符号名，且这处引文**紧贴**一处 `件:行` 引用
//	   ⇒ 该符号必须出现在**那一行**的正文里；不在 ⇒ send_back。
//	   判据落到「行证据」上，而不是新造状态：把那一行的原文当作一份回执（ID = `line:<件>:<行>`），
//	   主张片段 = 那个引文 ⇒ **既有** `VerifyClaims` 的判据「片段必须能在指定回执原文里找到」自然给出
//	   keep（行上有这句）/ send_back（行在、但行上没这句）。★ 没有第五条判据，也没有第五个状态名。
//
//	② A 类补同义形态 `退出码 N`：第一版只认 `rc=N`；「退出码 0」这类同义写法同样是**硬**断言 ——
//	   紧跟命令的那个数必须与该命令真实回执的 rc 逐字相同，不符 ⇒ 引用该回执 ⇒ send_back。
//
//	③ C 类取证分级：其它计数（件数 / 行数 / 条数 / 字节 / 百分比）在**本轮回执原文**里找得到 ⇒ 标
//	   「已取证」；找不到 ⇒ 标「未取证」并进 warning（`output_claim_soft` 事件）。**恒不判红、恒不进正文**：
//	   这类数常引自缺口账 / 上下文 / 门的历史读数，一律判红会逼模型不敢报数（比漏判更坏）。
//
//	④ D 类「声称已核但无回执」（GAP-20261107-01）：句子里**明确声称做过核验动作**（`已定位` / `已读取` /
//	   `已核对` / `逐字核对` / `已取证` …）＋ 一处具体的 `件:行`（该行真读得到）＋ **没有**紧贴的反引号引文
//	   ＋ 本轮**无回执兜底**（无任何回执原文含这一行 / 句子没点真实回执 id）⇒ 一条 **revise** 级主张
//	   （「未取证 · 缺回执」）。✗ **不判 retract / send_back**：那不是「假回执」，也不是「同一行内容不符」，
//	   判红会把整轮降级；这里只是把「说了已核、其实没核」从**文本上看不出来**变成**看得出来的观测项**。
//	   ★ 实测病灶（chat_20261108 那一类）：正文写「已定位 CHANGELOG.md:104（已用 zerg code show 逐字取证）」，
//	   而本轮根本没有 `code show` 的回执 —— 上一版判据只在有反引号符号时核「符号是否在这一行」，
//	   纯自然语言的「我核过了」一路走到 `return false` 静默放过。
//
// ── 保守边界（全部「拿不准就不判」；误杀的代价比漏判严重得多）──
//
//	· 引文只认**标识符形态**：`DeriveClaims` / `pkg.Fn` / `Fn(args)`。反引号里是命令（`zerg …`）、
//	  路径、URL、文件名的 ⇒ 不判；含中文 / 空白的散文 ⇒ 不判（那是行文强调，判它必误杀真话）。
//	· 引文必须**紧贴**引用（同一句内，与 `件:行` 的间距 ≤ `numericQuoteWindow` 个字符）：
//	  一句话里另有远处的反引号（「…，它还调用了 `splitClaimSentences`」）不算对这一行的断言 ⇒ 不判。
//	· 同句带否定 / 疑问 / 假设词（`numericNonAssertiveWords`，沿用 GAP-20261018-04 口径）⇒ 不判。
//	· 件不存在 / 行号超界 ⇒ **本文件不判**（归 `claims_numbers.go` 的假引用那一格，免得同一条出两票）。
//	· 引用是**行区间**（`x.go:44-55`）⇒ 不判：区间不是「这一行」，按起始行核必误杀（见 `isLineRangeRef`）。
//	· 件读不了 / 不是普通件 / `root` 空 ⇒ 不判（判不出来就不猜）。
//	· ④ 只认**明确声称动作**的词（`lineVerifyActionWords`）；`见` / `参见` / `详见` / `参阅` / `参考` 这类
//	  **引用**词不认 —— 那是指路，不是「我核过」。动词前紧贴否定字（`未` / `没` / `不` / `别`）⇒ 不判
//	  （「未逐字核对」是在说实话，不是在声称）。动词与引用之间夹引用词（`已定位 3 处，详见 x.go:12`）⇒ 不判。
//	· ④ 有回执兜底 ⇒ 不判：任一回执原文含这一行原文 / 句子点了**真实**回执 id（`回执 7` / `#x-…`）/
//	  这一行本身太短（`}`、空行）判不出「读没读过」⇒ 一律按「有据」放过。
//	· 软核**恒不碰产出正文**：只进结构体与事件载荷，谁都不许把它写进 `res.Content`。
package loopcore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// NumericGranularCheck — 分级核的**增量**结果（硬核判红 ＋ 软核取证分级）。
//
//	HardFailed   — 硬核判红的条目（与 `NumericClaimCheck.HardFailed` 同一闭集 {retract, send_back}，
//	               同一结果类型 `ClaimVerdictResult`；调用方用既有 `mergeNumericClaims` 并进同一批）。
//	SoftBacked   — 软核：在本轮回执原文里**找得到**的读数（「已取证」）。
//	SoftUnbacked — 软核：回执里**找不到**的读数（「未取证」⇒ 只进 warning，✗ 不判红）。
//	UnverifiedLines — ④ D 类：**声称已核但无回执**的 `件:行` 主张（裁决恒为 revise，✗ 不进 `HardFailed`）。
//	                  只进 warning 事件（低基数：条数 + 引用串），✗ 不进正文、✗ 不降级。
type NumericGranularCheck struct {
	HardFailed      []ClaimVerdictResult
	SoftBacked      []string
	SoftUnbacked    []string
	UnverifiedLines []ClaimVerdictResult
}

const (
	// claimLineEvidencePrefix — 「行证据回执」的合成 ID 前缀。
	// 真实回执 ID 来自 `Trace.CallID`（短号），不可能以此前缀开头 ⇒ 两者不会撞号。
	claimLineEvidencePrefix = "line:"
	// numericQuoteWindow — 引文与 `件:行` 的**最大间距**（字节；ASCII 引文 ≈ 字符）。
	// 只判紧贴的那处引文：一句里远处的另一个反引号不是对这一行的断言。
	numericQuoteWindow = 40
	// numericQuotedMaxRunes — 单处引文长度上限（超过就不像符号名，像整段散文）。
	numericQuotedMaxRunes = 80
	// numericSoftWarnTokens — warning 载荷里每类最多带几个读数（低基数：warning 是观察面，不是判据面）。
	numericSoftWarnTokens = 8
	// numericSoftMaxTokens — 软核扫出的读数条数上限（防随正文长度膨胀；与 numericMaxSoftNotes 同量级）。
	numericSoftMaxTokens = 32
	// lineVerifyWindow — ④ 核验动词与 `件:行` 的**最大间距**（字符）：动词只管得住它身边的这处引用。
	// 一句里「已核对 136 件（详见某某:12）」那种远处的引用不归它管 ⇒ 不判（误杀防线）。
	lineVerifyWindow = 60
	// lineEvidenceMinRunes — ④ 被判的那一行**至少要有这么多字**才算「能判读没读过」。
	// `}` / 空行 / `}` 这种短行在任何回执里都能"找到"，拿它判「没读过」必误杀 ⇒ 直接按有据放过。
	lineEvidenceMinRunes = 8
)

var (
	// lineVerifyActionWords — ④ 的**动词表**（全仓唯一一份；GAP-20261107-01）。
	//
	// 只收**明确声称做过核验动作**的词：说这话的人是在主张「我已经看过/核过这一行」。
	// ✗ **不收** `见` / `参见` / `详见` / `参阅` / `参考` 这类**引用**词 —— 「详见 x.go:12」只是指路，
	// 没有声称任何动作，收进来会把一切正常引用判成未取证（实测那类句子占绝大多数）。
	// ★ 只增不减要慎重：每加一个词，就多一类句子被判 revise（见文件头「保守边界」）。
	lineVerifyActionWords = []string{
		"已定位", "已读取", "已读", "已查阅", "已查看", "已看过", "已打开",
		"已核对", "已核验", "已核实", "已核",
		"逐字核对", "逐字取证", "已取证", "已比对",
		"查过了", "已查过", "已查", "已扫过", "已扫", "已抽查",
	}
	// lineCiteOnlyWords — 动词与引用之间夹了这些词 ⇒ 那处引用是**指路**（不是动词的宾语）⇒ 不判。
	lineCiteOnlyWords = []string{"详见", "参见", "参阅", "参考", "引用"}
	// lineVerbNegation — 动词前**紧贴**这些字 ⇒ 否定（`未逐字核对` / `没核对过`）⇒ 不判。
	lineVerbNegation = "未没不别勿"
	// lineReceiptIDTag — ④ 句子里的「回执 id」写法（`回执 7` / `凭据 #x-22790dc0` / `receipt: 12`）。
	lineReceiptIDTag = regexp.MustCompile(`(?:回执|凭据|receipt|Receipt)\s*[#：:]?\s*([0-9A-Za-z_][0-9A-Za-z_.-]*)`)
	// lineReceiptIDHash — ④ 句子里的 `#<id>` 写法（`回执见 #x-22790dc0` / `#12`）。
	lineReceiptIDHash = regexp.MustCompile(`#\s*((?:x-|call_)?[0-9A-Za-z][0-9A-Za-z_.-]*)`)
)

var (
	// numericExitWordAssert — A 类的同义形态：`退出码 0`（`rc=N` 由 claims_numbers.go 那一腿管）。
	numericExitWordAssert = regexp.MustCompile(`退出码\s*([0-9]+)`)
	// numericQuotedSymbol — 引文形态一：标识符 / 点号限定名（`DeriveClaims` / `pkg.Fn`）。
	numericQuotedSymbol = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)
	// numericQuotedCall — 引文形态二：调用形态（`Fn(args)`）；只核括号前的名字。
	numericQuotedCall = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*\([^()]*\)$`)
	// numericSoftToken — 软核：`<数字> + 计数单位`（含字节 / 百分比，补齐第一版单位表）。
	numericSoftToken = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?\s*(?:字节|断言|件|条|行|个|项|处|次|张|份|步|门|秒|KB|MB|GB|%)`)
	// numericSoftLabelToken — 软核：`<计数标签> + 数字`（`陈旧 7` / `剩余 12`）。
	numericSoftLabelToken = regexp.MustCompile(`(?:陈旧|新增|命中|失败|覆盖|缺口|待办|剩余|未登记|已登记|已解)\s*[0-9]+`)
	// numericDigits — 从读数里取数字部分（回执里常写成 `136`、`136件`、`136 件` 三种形态）。
	numericDigits = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)
)

// VerifyNumericGranular — 分级核的增量入口（纯函数：不写盘、不改 traces、不改正文）。
//
// 硬核两腿都只**造主张**，裁决一律交既有 `VerifyClaims`；软核只分类取证状态。全空 ⇒ 调用方行为与接线前
// 逐字节一致（run.go 只把 `HardFailed` 并进派生那一批、把软核写进 warning 事件）。
func VerifyNumericGranular(content string, traces []Trace, root string) NumericGranularCheck {
	var out NumericGranularCheck
	if strings.TrimSpace(content) == "" {
		return out
	}
	claims := exitWordClaims(content, traces)
	quoted, lineReceipts := quotedLineClaims(content, root, traces)
	claims = append(claims, quoted...)
	if len(claims) > 0 {
		receipts := MemberReceipts(traces)
		receipts = append(receipts, lineReceipts...)
		for _, r := range VerifyClaims(claims, receipts) {
			switch r.Verdict {
			case VerdictRetract, VerdictSendBack:
				out.HardFailed = append(out.HardFailed, r)
			case VerdictRevise:
				// ④「声称已核但无回执」：缺的是**回执**（不是假回执、也不是片段对不上）⇒ 只记观测项。
				// ✗ 不进 HardFailed：判红的代价是整轮降级，而这类句子可能只是没贴回执 id。
				out.UnverifiedLines = append(out.UnverifiedLines, r)
			}
		}
	}
	out.SoftBacked, out.SoftUnbacked = classifySoftTokens(content, MemberReceipts(traces))
	return out
}

// ── ① A 类同义形态 `退出码 N` ────────────────────────────────────────────────

// exitWordClaims — 逐句核 `退出码 N`（只认**紧跟**在一条 `zerg …` 命令之后的那个数）。
func exitWordClaims(content string, traces []Trace) []Claim {
	if !strings.Contains(content, "退出码") {
		return nil
	}
	cs := make([]claimCand, 0, len(traces))
	for _, t := range traces {
		if cmd := traceZergCommand(t); cmd != "" {
			cs = append(cs, claimCand{cmd: cmd, t: t})
		}
	}
	if len(cs) == 0 {
		return nil
	}
	var out []Claim
	seen := make(map[string]bool, 4)
	for _, raw := range splitClaimSentences(content) {
		s := strings.TrimSpace(raw)
		if s == "" || !strings.Contains(s, "退出码") {
			continue
		}
		c, ok := exitWordClaim(s, cs)
		if !ok || seen[c.ReceiptID+"|"+c.Quote] {
			continue
		}
		seen[c.ReceiptID+"|"+c.Quote] = true
		out = append(out, c)
	}
	return out
}

// exitWordClaim — 单句核 `退出码 N`：返回 (主张, 是否判红)。
//
// 真话（N == 真实 rc）/ 判不出来 / 命令本轮没跑过 / 同句另有 `rc=N`（那一腿已判，免得同一条出两票）
// ⇒ false（不判）。
func exitWordClaim(sentence string, cs []claimCand) (Claim, bool) {
	if strings.Contains(sentence, "rc=") {
		return Claim{}, false // `rc=N` 由 claims_numbers.go 那一腿管
	}
	named := zergCommandInSentence(sentence)
	if named == "" {
		return Claim{}, false
	}
	idx := strings.Index(sentence, named)
	if idx < 0 {
		return Claim{}, false
	}
	rest := sentence[idx+len(named):]
	m := numericExitWordAssert.FindStringSubmatchIndex(rest)
	if m == nil {
		return Claim{}, false
	}
	// 「紧跟」：命令与断言之间只许排版符 / 标点（夹了实词就不是「这条命令的读数」）。
	for _, r := range rest[:m[0]] {
		if !strings.ContainsRune(numericRCGapAllowed, r) {
			return Claim{}, false
		}
	}
	want, err := strconv.Atoi(rest[m[2]:m[3]])
	if err != nil {
		return Claim{}, false
	}
	ns, nn := normalizeForMatch(sentence), normalizeForMatch(named)
	hitID := ""
	for _, c := range cs {
		if !traceCommandHit(ns, nn, normalizeForMatch(c.cmd)) {
			continue
		}
		real, ok := traceExitCode(c.t)
		if !ok {
			continue // 回执里判不出 rc ⇒ 不猜
		}
		if real == want {
			return Claim{}, false // 真话：正文读数与回执一致 ⇒ 不判
		}
		if hitID == "" && strings.TrimSpace(c.t.CallID) != "" {
			hitID = c.t.CallID
		}
	}
	if hitID == "" {
		return Claim{}, false // 该命令本轮没有可引用的回执 ⇒ 交第一半（不在此重复判）
	}
	return Claim{Text: sentence, ReceiptID: hitID, Quote: rest[m[0]:m[1]]}, true
}

// ── ② B 类 ③ 引文必须在所指的那一行 ──────────────────────────────────────────

// quotedLineClaims — 逐处 `件:行` 判「同句紧贴的引文是否真在那一行」，以及「是否声称已核却拿不出回执」。
//
// 返回 (主张集, 行证据回执集)：回执集只含**真被判红的那几行**的原文（不在行上才需要它去对片段）。
// 主张集里混有两档：引文对不上 ⇒ send_back（带真回执）；④ 声称已核但无回执 ⇒ revise（无回执）。
// ★ 入口**不再**要求正文含反引号：④ 那一格判的正是**纯自然语言**的「我核过了」，它一个反引号都没有。
func quotedLineClaims(content, root string, traces []Trace) ([]Claim, []Receipt) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	var claims []Claim
	var receipts []Receipt
	seenClaim := make(map[string]bool, 4)
	seenReceipt := make(map[string]bool, 4)
	for _, hit := range scanFileLineRefs(content) {
		c, rec, ok := judgeLineQuote(hit, root, traces)
		if !ok {
			continue
		}
		key := c.ReceiptID + "|" + c.Quote
		if seenClaim[key] {
			continue
		}
		seenClaim[key] = true
		claims = append(claims, c)
		if !seenReceipt[rec.ID] {
			seenReceipt[rec.ID] = true
			receipts = append(receipts, rec)
		}
	}
	return claims, receipts
}

// judgeLineQuote — 判一处引用上紧贴的引文：行上真有 ⇒ 不判；行上没有 ⇒ 造一条 send_back 主张。
// 没有引文（纯自然语言）时再判 ④：**声称已核但本轮无回执** ⇒ 造一条 revise 主张。
//
// 件不存在 / 行号超界 / 读不了 / 同句非肯定引用 / 引用是**行区间**（`x.go:44-55`）⇒ false（不判）。
func judgeLineQuote(hit fileRefHit, root string, traces []Trace) (Claim, Receipt, bool) {
	if !numericRefIsAssertion(hit.sent, hit.ref) {
		return Claim{}, Receipt{}, false
	}
	if hit.ranged {
		// 行区间不是「这一行」：区间内任一行有这句引文即算有据，按起始行核必误杀（见 isLineRangeRef）。
		return Claim{}, Receipt{}, false
	}
	i := strings.LastIndex(hit.ref, ":")
	if i <= 0 {
		return Claim{}, Receipt{}, false
	}
	path, lineStr := hit.ref[:i], hit.ref[i+1:]
	lineNo, err := strconv.Atoi(lineStr)
	if err != nil || lineNo < 1 {
		return Claim{}, Receipt{}, false
	}
	if strings.Contains(path, "..") || strings.HasPrefix(path, "/") || filepath.IsAbs(path) {
		return Claim{}, Receipt{}, false
	}
	line, ok := readLineAt(filepath.Join(root, filepath.FromSlash(path)), lineNo)
	if !ok {
		return Claim{}, Receipt{}, false // 件不在 / 行超界 ⇒ 归 claims_numbers.go 的假引用那格
	}
	rec := Receipt{
		ID:     claimLineEvidencePrefix + path + ":" + strconv.Itoa(lineNo),
		Tool:   "file:line",
		Output: line,
	}
	frags := quotedCodeFragments(hit.sent, hit.ref)
	for _, frag := range frags {
		target := symbolTarget(frag)
		if target == "" || strings.Contains(line, target) {
			continue // 行上真有这个符号 ⇒ 有据，不判
		}
		return Claim{Text: hit.ctx, ReceiptID: rec.ID, Quote: frag}, rec, true
	}
	// ★ GAP-20261107-01：走到这里意味着**没有可核的引文**（纯自然语言的陈述）。上一版在此
	// `return false` 静默放过 ⇒「已定位 CHANGELOG.md:104（已用 code show 逐字取证）」这类
	// 「说了核过、其实没跑」的句子文本上看不出来。补这一道：声称动作 ∧ 无回执兜底 ⇒ revise。
	if len(frags) == 0 {
		if c, ok := claimedLineUnbacked(hit, line, traces); ok {
			return c, Receipt{}, true // ReceiptID 留空 ⇒ VerifyClaims 判 **revise**（✗ retract/send_back）
		}
	}
	return Claim{}, Receipt{}, false
}

// ── ④ 声称已核但无回执（GAP-20261107-01）─────────────────────────────────────

// claimedLineUnbacked — 「这一行，我核过了」但本轮拿不出回执 ⇒ 一条 **revise** 级主张。
//
// 三道闸全过才判（任一不过 ⇒ 不判，宁可漏判）：
//
//	① 句子含**明确声称动作**的动词（`lineVerifyActionWords`），且动词紧贴这处引用（间距 ≤ lineVerifyWindow）、
//	   动词前不紧贴否定字、动词与引用之间不夹引用词 —— 见 `lineVerifyVerb`；
//	② 本轮**没有**回执兜底 —— 见 `lineEvidenceBacked`（回执原文含这一行 / 句子点了真实回执 id）；
//	③ 主张带**可照抄的下一步**（Hint），revise 的判词才不是一句空话。
func claimedLineUnbacked(hit fileRefHit, line string, traces []Trace) (Claim, bool) {
	verb, ok := lineVerifyVerb(hit.sent, hit.ref)
	if !ok {
		return Claim{}, false
	}
	if lineEvidenceBacked(line, hit.sent, traces) {
		return Claim{}, false
	}
	path := hit.ref
	if i := strings.LastIndex(path, ":"); i > 0 {
		path = path[:i]
	}
	return Claim{
		Text:  hit.ctx,
		Quote: hit.ref, // 片段就填这处引用本身：没有可抄的引文（这是「缺回执」而不是「片段不符」）
		Hint: "本句声称已核（" + verb + "）" + hit.ref + " 但本轮没有对应回执 ⇒ 先跑 `zerg code show " + path +
			"`" + "（或 `zerg code find <正则> --path <目录>`）取回回执，再引用它的 id；" +
			"核不了就改成「未取证」（本条判 revise，✗ 不是假回执）",
	}, true
}

// lineVerifyVerb — 句子里有没有**紧贴这处引用**的核验动词；有 ⇒ (该词, true)。
//
// 只认「明确声称动作」的词；四条误杀防线（逐条见 `claimedLineUnbacked` 的 ①）。
func lineVerifyVerb(sent, ref string) (string, bool) {
	if sent == "" || ref == "" {
		return "", false
	}
	refAt := strings.Index(sent, ref)
	if refAt < 0 {
		return "", false // 定位不到这处引用 ⇒ 说不清动词管的是谁 ⇒ 不判
	}
	refEnd := refAt + len(ref)
	for _, w := range lineVerifyActionWords {
		for off := 0; off < len(sent); {
			i := strings.Index(sent[off:], w)
			if i < 0 {
				break
			}
			i += off
			off = i + len(w)
			if verbNegated(sent, i) {
				continue // `未逐字核对` / `没核对过` ⇒ 说实话，不是声称
			}
			var between string
			switch {
			case i+len(w) <= refAt:
				between = sent[i+len(w) : refAt]
			case refEnd <= i:
				between = sent[refEnd:i]
			default:
				between = "" // 动词与引用相交 ⇒ 0 间距
			}
			if utf8.RuneCountInString(between) > lineVerifyWindow {
				continue // 远处的动词管不着这处引用
			}
			if containsAny(between, lineCiteOnlyWords) {
				continue // `已定位 3 处，详见 x.go:12` ⇒ 这处引用只是指路
			}
			return w, true
		}
	}
	return "", false
}

// verbNegated — 动词前紧贴的字是不是否定字（`未` / `没` / `不` / `别`）。
func verbNegated(sent string, at int) bool {
	if at <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(sent[:at])
	return strings.ContainsRune(lineVerbNegation, r)
}

// containsAny — `s` 里是否含任一子串。
func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// lineEvidenceBacked — 这一行在本轮回执里有没有兜底（有 ⇒ 不算「没核」，不判）。
//
// 三条任一条成立即算有据：
//
//	① 句子点了**真实**回执 id（`回执 7` / `#x-22790dc0` / 逐字出现长 id）—— 模型真引了哪条回执；
//	② 任一回执原文含这一行的原文（`zerg code show` / `cat` / `rg` 的输出里就有这一行）—— 真读过；
//	③ 这一行本身太短（不足 lineEvidenceMinRunes 字）⇒ 判不出「读没读过」⇒ 按有据放过。
func lineEvidenceBacked(line, sent string, traces []Trace) bool {
	if len(traces) == 0 {
		return false // 本轮一条回执都没有 ⇒ 声称的动作无处可依
	}
	norm := normalizeForMatch(strings.TrimSpace(line))
	if utf8.RuneCountInString(norm) < lineEvidenceMinRunes {
		return true // ③ `}` / 空行：短到无法判读没读过
	}
	ids := lineReceiptIDsInText(sent)
	for _, t := range traces {
		id := strings.TrimSpace(t.CallID)
		if id != "" {
			if ids[id] {
				return true // ① 句子点的就是这条真回执
			}
			if utf8.RuneCountInString(id) >= 4 && strings.Contains(sent, id) {
				return true // ① 长 id 逐字出现（`x-22790dc0` / `call_3_1`）也就够指名了
			}
		}
		if strings.Contains(normalizeForMatch(t.Result), norm) {
			return true // ② 回执原文里就有这一行
		}
	}
	return false
}

// lineReceiptIDsInText — 句子里的「回执 id」候选集（两种写法；逐字，不做模糊匹配）。
func lineReceiptIDsInText(sent string) map[string]bool {
	out := make(map[string]bool, 4)
	for _, m := range lineReceiptIDTag.FindAllStringSubmatch(sent, -1) {
		out[m[1]] = true
	}
	for _, m := range lineReceiptIDHash.FindAllStringSubmatch(sent, -1) {
		out[m[1]] = true
	}
	return out
}

// readLineAt — 读该件的第 lineNo 行（1 起）；件不在 / 行超界 / 读不了 ⇒ false。
//
// 行数口径与 `lineCountOf` 一致（`a\nb\n` = 2 行）：`lineNo > 换行符数` 即超界 —— 两者必须同口径，
// 否则同一条引用会被本文件与 claims_numbers.go 各判一票。
func readLineAt(path string, lineNo int) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	total := strings.Count(string(b), "\n")
	if len(b) > 0 && b[len(b)-1] != '\n' {
		total++
	}
	if lineNo < 1 || lineNo > total {
		return "", false
	}
	lines := strings.Split(string(b), "\n")
	if lineNo > len(lines) {
		return "", false
	}
	return lines[lineNo-1], true
}

// quotedCodeFragments — 从**同一句**里取「紧贴这处引用、且像符号名」的反引号引文（保序、去重）。
//
// 跳过：空串 / 含引用串本身的（引的就是这个路径）/ 不紧贴的 / 不像符号名的（命令 / 路径 / URL / 散文）。
func quotedCodeFragments(sentence, ref string) []string {
	var out []string
	seen := make(map[string]bool, 4)
	refAt := -1
	if ref != "" {
		refAt = strings.Index(sentence, ref)
	}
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
		span := strings.TrimSpace(sentence[open+1 : closeAt])
		i = closeAt + 1
		if span == "" || seen[span] {
			continue
		}
		if ref != "" && strings.Contains(span, ref) {
			continue // 引文就是这处引用本身
		}
		if !quotedSpanNearRef(sentence, open, closeAt, refAt, len(ref)) {
			continue // 远处的反引号不是对这一行的断言
		}
		if !isCitableSymbol(span) {
			continue
		}
		seen[span] = true
		out = append(out, span)
	}
	return out
}

// quotedSpanNearRef — 这处引文是否紧贴引用（间距 ≤ numericQuoteWindow **个字符**；相交/包住也算紧贴）。
//
// 间距按 rune 数算，不按字节：一句中文里「引用 与 引文 之间」常只隔十来个字，按字节算会把中文正文
// 整片判成「不紧贴」⇒ 该判的全漏（这里宁可按字算，语义上「紧贴」本来就是字符距离）。
func quotedSpanNearRef(sentence string, open, closeAt, refAt, refLen int) bool {
	if refAt < 0 {
		return false
	}
	switch {
	case closeAt < refAt:
		return utf8.RuneCountInString(sentence[closeAt+1:refAt]) <= numericQuoteWindow
	case open > refAt+refLen:
		return utf8.RuneCountInString(sentence[refAt+refLen:open]) <= numericQuoteWindow
	}
	return true
}

// isCitableSymbol — 这处引文是不是「可核的符号名」。
//
// 只认标识符形态（`DeriveClaims` / `pkg.Fn` / `Fn(args)`）：
// 命令（`zerg …`，总带空白）、路径（含 `/`）、URL、文件名（带已知后缀）、含中文或空白的散文一律不认 ——
// 那些是行文强调或命令本身，拿它们去核「这一行」必误杀真话。
func isCitableSymbol(span string) bool {
	if span == "" || utf8.RuneCountInString(span) > numericQuotedMaxRunes {
		return false
	}
	if strings.Contains(span, "://") || strings.Contains(span, "/") {
		return false
	}
	for _, suf := range []string{".go", ".md", ".json", ".yaml", ".yml", ".sh", ".tsv"} {
		if strings.HasSuffix(span, suf) {
			return false
		}
	}
	if numericQuotedSymbol.MatchString(span) {
		return true
	}
	return numericQuotedCall.MatchString(span)
}

// symbolTarget — 引文里真正要出现的那一段：调用形态只核括号前的名字（`Fn(a, b)` ⇒ `Fn`）。
func symbolTarget(span string) string {
	if i := strings.IndexByte(span, '('); i > 0 {
		return span[:i]
	}
	return span
}

// ── ③ C 类：软核取证分级 ────────────────────────────────────────────────────

// classifySoftTokens — 把正文里的其它计数分成「回执已取证」与「未取证（进 warning）」两档。
func classifySoftTokens(content string, receipts []Receipt) (backed, unbacked []string) {
	for _, tok := range softTokens(content) {
		if softTokenBacked(tok, receipts) {
			backed = append(backed, tok)
			continue
		}
		unbacked = append(unbacked, tok)
	}
	return backed, unbacked
}

// softTokens — 扫出软核读数（保序、去重、封顶）。
func softTokens(content string) []string {
	var out []string
	seen := make(map[string]bool, 8)
	add := func(s string) {
		if s == "" || seen[s] || len(out) >= numericSoftMaxTokens {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, m := range numericSoftToken.FindAllString(content, -1) {
		add(m)
	}
	for _, m := range numericSoftLabelToken.FindAllString(content, -1) {
		add(m)
	}
	return out
}

// softTokenBacked — 这个读数在本轮回执原文里找得到吗（「已取证」= 有据可对）。
//
// 两级匹配：① 归一化后的整串（`136 件` 对 `136 件` / `136\n件`）；② 数字本体 + 数字边界
// （回执写成 `136` 而正文写 `136 件` 也算 —— 单位是正文的叙述，不是第二个事实）。
func softTokenBacked(tok string, receipts []Receipt) bool {
	num := numericDigits.FindString(tok)
	nt := normalizeForMatch(tok)
	for _, r := range receipts {
		out := normalizeForMatch(r.Output)
		if nt != "" && strings.Contains(out, nt) {
			return true
		}
		if num != "" && numberBoundaryContains(out, num) {
			return true
		}
	}
	return false
}

// numberBoundaryContains — `num` 是否以**独立数字**形态出现在 `s` 里（`136` 不匹配 `1360` / `3.14`）。
func numberBoundaryContains(s, num string) bool {
	if num == "" {
		return false
	}
	for off := 0; off <= len(s); {
		i := strings.Index(s[off:], num)
		if i < 0 {
			return false
		}
		i += off
		end := i + len(num)
		leftOK := i == 0 || (!isASCIIDigit(s[i-1]) && s[i-1] != '.')
		rightOK := end >= len(s) || (!isASCIIDigit(s[end]) && s[end] != '.')
		if leftOK && rightOK {
			return true
		}
		off = i + 1
	}
	return false
}

// isASCIIDigit — ASCII 数字（不走 unicode：这里判的是回执原文里的数字边界）。
func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

// numericSoftWarning — `output_claim_soft` 事件的载荷（低基数：计数 + 少量读数串）。
//
// UnverifiedLines / UnverifiedRefs 是 ④「声称已核但无回执」的条数与**引用串**（`件:行`：机器标识，
// 无自由文本）⇒ 让「说了核过、其实没跑」在观测面上看得出来（GAP-20261107-01）。
type numericSoftWarning struct {
	Backed          int      `json:"soft_backed"`
	Unbacked        int      `json:"soft_unbacked"`
	BackedTokens    []string `json:"backed_tokens,omitempty"`
	UnbackedTokens  []string `json:"unbacked_tokens,omitempty"`
	UnverifiedLines int      `json:"unverified_line_claims,omitempty"`
	UnverifiedRefs  []string `json:"unverified_line_refs,omitempty"`
}

// WarningPayload — 软核 warning 的事件载荷（**没有未取证读数与未取证引用 ⇒ 空串** ⇒ 调用方不发事件）。
//
// 只在「回执里对不上」时报警：已取证的读数不必惊动人，真话成稿因此**一个事件都不发**
// （低基数 · 也免得每轮对话的机器面多出一格）。载荷带两类计数与少量读数串（都是 `数字+单位`，无自由文本）。
func (c NumericGranularCheck) WarningPayload() string {
	if len(c.SoftUnbacked) == 0 && len(c.UnverifiedLines) == 0 {
		return ""
	}
	w := numericSoftWarning{
		Backed:          len(c.SoftBacked),
		Unbacked:        len(c.SoftUnbacked),
		BackedTokens:    capTokens(c.SoftBacked),
		UnbackedTokens:  capTokens(c.SoftUnbacked),
		UnverifiedLines: len(c.UnverifiedLines),
		UnverifiedRefs:  capTokens(unverifiedLineRefs(c.UnverifiedLines)),
	}
	b, err := json.Marshal(w)
	if err != nil {
		return ""
	}
	return string(b)
}

// capTokens — 载荷里每类最多带 numericSoftWarnTokens 个读数。
func capTokens(in []string) []string {
	if len(in) <= numericSoftWarnTokens {
		return in
	}
	return in[:numericSoftWarnTokens]
}

// unverifiedLineRefs — ④ 的引用串（`件:行`）去重保序：载荷只列「哪几处被记为未取证」，不带自由文本。
func unverifiedLineRefs(in []ClaimVerdictResult) []string {
	var out []string
	seen := make(map[string]bool, len(in))
	for _, r := range in {
		q := strings.TrimSpace(r.Claim.Quote)
		if q == "" || seen[q] {
			continue
		}
		seen[q] = true
		out = append(out, q)
	}
	return out
}
