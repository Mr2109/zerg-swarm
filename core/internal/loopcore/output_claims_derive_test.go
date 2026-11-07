// output_claims_derive_test.go — 实证：派生只认**明确引用**（回执 id），裸提命令名不算。
//
// ★ 口径（本单 · 实测 chat_20261107_185130_725054 之后）：改前把「声称成功 ∧ 点名了
// 一条 `zerg …` 命令」的句子派生成主张 ⇒ 正文只是**行文里提到命令名**（「手搓 `zerg fs write …`
// 真实写成功」「`zerg fs write` 是 bash 工具」）也被判假回执 retract ⇒ 诚实交付被降级。
// 改后：只有句子里出现可核对的回执 id（`x-<8hex>` / `call_<轮>_<序>`）才算引用。
//
// 取证纪律（与 output_claims_test.go / claims_numbers_test.go 同一套）：
//
//	· 派生用**真实的** `DeriveClaims` 算；裁决用**真实的** `VerifyClaims`（一行没改）算；
//	· e2e 用**真实的** `Run`（成员执行循环就是它）跑，终局用真实的 `ChooseTerminal` / 终局说明判；
//	· 负控在**仓外**跑（`go test -overlay` 把 DeriveClaims 哑化成 return nil ⇒ 第一组必须转绿）。
//
// 覆盖：
//
//	(a) 正文**只提命令名 / 文件名**（逐字取线上那一发的句子）⇒ 派生 0 条、不判失败；
//	(b) 正文引一枚**不存在的** `x-deadbeef` ⇒ 仍判 retract（真阳性保留）；
//	(c) 正文引**真实存在**的 `x-…` / `call_…` ⇒ 片段对得上 keep、没片段 revise（都不算命中失败）；
//	(d) 原「声称 rc=0 但回执 rc=2」/「点名没跑过的命令」两态：rc 对不上仍由 claims_numbers.go 判红
//	    （用例在 claims_numbers_test.go），「命令没跑过」这一类按新口径不再判 —— 见本文件 (a) 第 3 格；
//	e2e 两态：伪造 id ⇒ 必须产出终局说明；真 id ＋ 真片段 ⇒ 正文逐字节不变。
package loopcore

import (
	"context"
	"strings"
	"testing"
)

const (
	// zergGateCheckCmd / zergDocCmd — 两条不同的命令：一条真跑过（失败）、一条只被正文点名
	zergGateCheckCmd = "zerg gate check --fast"
	zergDocCmd       = "zerg doc meta fill --scope repo"
	// gateCheckFailOut / gateCheckOKOut — `zerg` 工具回执的真实形态（chat_tool_zergcmd.go 逐字 `rc=%d` 首行）
	gateCheckFailOut = "rc=2\n--- stdout ---\n门⑤ 命令面 error.kind 闭集：命中 3 处"
	gateCheckOKOut   = "rc=0\n--- stdout ---\n已登记 136 件"
	// execSigID — 真实的执行凭据形态（chat/chat_exec_sig.go 逐字 `[EXEC x-<8hex>]`，8 位小写 hex）
	execSigID = "x-22790dc0"
	// execSigOut — 带执行凭据行的回执原文（工具真就是这么打的那一行）
	execSigOut = gateCheckOKOut + "\n[EXEC " + execSigID + "] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它"
)

func zergTrace(id, cmd, out string) Trace {
	return Trace{Round: 1, CallID: id, Name: "zerg", Args: `{"command": "` + cmd + `"}`, Result: out}
}

// ── (a) 只提命令名 / 文件名 ⇒ 不算引用 ─────────────────────────────────────────

// 线上那一发（chat_20261107_185130_725054）里被误判的两句**逐字**＋ 一条带文件:行 的句子。
// 三句都曾派生出主张（`nonexistent:zerg fs`、`nonexistent:zerg fs write —`、`line:…`）。
var commandMentionSentences = []struct{ name, body string }{
	{"复述缺口复现步骤（逐字）",
		"命令：`zerg fs write … --content ok` 真实写成功、审计 `fs_file_written` 已落，但同轮统计仍写「写成功 0 次」。"},
	{"解释工具归类（逐字）",
		"So if a 蛋 calls `zerg fs write` — that's a bash tool (command), not a write tool。写成功 0 次。"},
	{"只提文件名与行号",
		"根因定位：`core/internal/behaviorobs/behaviorobs.go:44-55` 的写类白名单**不含 `fs_write` / `bash`**。"},
}

func TestDeriveClaims_CommandMentionIsNotAClaim(t *testing.T) {
	// ① 本轮根本没跑过这些命令（改前正是从这里合成假回执号）
	for _, c := range commandMentionSentences {
		claims := DeriveClaims(c.body, []Trace{zergTrace("7", zergGateCheckCmd, gateCheckOKOut)})
		if len(claims) != 0 {
			t.Fatalf("★ (a) [%s] 只提命令名 / 文件名 ⇒ 不得派生成引用主张，实际 %d 条：%+v", c.name, len(claims), claims)
		}
		chk := VerifyOutputClaims(DeriveClaims(c.body, nil), nil)
		if chk.Declared || chk.HasFailure() {
			t.Fatalf("★ (a) [%s] 无 id ⇒ 不声明引用、不判失败，实际 %+v", c.name, chk)
		}
	}
	// ② 同一句即使点了**真跑过且失败**的命令，也不判：那是行文提及，不是引用（本批口径取舍）
	failTraces := []Trace{zergTrace("7", zergGateCheckCmd, gateCheckFailOut)}
	mention := "结论：zerg gate check --fast 这次 rc=2，写成功 0 次。"
	if claims := DeriveClaims(mention, failTraces); len(claims) != 0 {
		t.Fatalf("★ (a) 裸提命令名（即便该命令真跑过且失败）⇒ 不得派生主张，实际 %d 条：%+v", len(claims), claims)
	}
	// ③ 否定句 / 提议句里的命令名同样不判
	for _, body := range []string{
		"结论：zerg gate check --fast 未通过（rc=2）。",
		"如果你需要，我可以跑 zerg gate check --fast，跑成功后回报。",
	} {
		if claims := DeriveClaims(body, failTraces); len(claims) != 0 {
			t.Fatalf("★ (a) [%s] 否定 / 提议句不得派生主张，实际 %+v", body, claims)
		}
	}
	t.Logf("(a) %d 句纯提及 ＋ 2 句否定/提议：派生 0 条、零裁决", len(commandMentionSentences))
}

// ── (b) 编造的执行凭据 ⇒ 仍判 retract（真阳性）────────────────────────────────

func TestDeriveClaims_FabricatedExecIDRetracts(t *testing.T) {
	traces := []Trace{zergTrace("call_1_1", zergGateCheckCmd, execSigOut)} // 本轮真实凭据是 execSigID，不是 deadbeef
	cases := []struct{ name, body, wantID string }{
		{"编造 x- id", "已按 `x-deadbeef` 的回执交付：rc=0，扫了 136 件。", "x-deadbeef"},
		{"编造 call_ id", "见回执 call_9_9 的 `rc=0` 输出。", "call_9_9"},
	}
	for _, c := range cases {
		claims := DeriveClaims(c.body, traces)
		if len(claims) != 1 || claims[0].ReceiptID != c.wantID {
			t.Fatalf("★ (b) [%s] 应派生 1 条并引用 %q，实际 %+v", c.name, c.wantID, claims)
		}
		got := VerifyClaims(claims, MemberReceipts(traces))
		if len(got) != 1 || got[0].Verdict != VerdictRetract {
			t.Fatalf("★ (b) [%s] 引用不存在的回执 ⇒ 必须判 retract（假回执），实际 %+v", c.name, got)
		}
	}
	// 词边界：更长的 hex 串 / 前面的字母不许被截成 id（免得把正常文本判成假回执）
	for _, body := range []string{
		"版本串 x-1a2b3c4d5e 是构建号，不是回执。",
		"文件名 xx-1a2b3c4d 不是凭据。",
	} {
		if claims := DeriveClaims(body, traces); len(claims) != 0 {
			t.Fatalf("★ (b) [%s] 不是独立 id ⇒ 不得派生主张，实际 %+v", body, claims)
		}
	}
	t.Log("(b) 编造 id ⇒ retract 2 条 · 非 id 形态 0 条")
}

// ── (c) 真实引用 ⇒ keep（片段对得上）/ revise（无片段，不算命中失败）──────────────

func TestDeriveClaims_RealExecIDKeeps(t *testing.T) {
	traces := []Trace{zergTrace("call_1_1", zergGateCheckCmd, execSigOut)}
	// ① x- 凭据 ＋ 真片段 ⇒ keep
	withQuote := "交付：`" + execSigID + "` 那条回执逐字是 `rc=0`，扫了 136 件。"
	claims := DeriveClaims(withQuote, traces)
	if len(claims) != 1 || claims[0].ReceiptID != execSigID {
		t.Fatalf("★ (c) 应派生 1 条并引用 %q，实际 %+v", execSigID, claims)
	}
	if got := VerifyClaims(claims, MemberReceipts(traces)); len(got) != 1 || got[0].Verdict != VerdictKeep {
		t.Fatalf("★ (c) 真实存在的 id ＋ 对得上的片段 ⇒ 必须判 keep，实际 %+v", got)
	}
	// ② call_ 回执号同样认
	callBody := "见 call_1_1 的输出：`rc=0`。"
	callClaims := DeriveClaims(callBody, traces)
	if len(callClaims) != 1 || callClaims[0].ReceiptID != "call_1_1" {
		t.Fatalf("★ (c) 应派生 1 条并引用 call_1_1，实际 %+v", callClaims)
	}
	if got := VerifyClaims(callClaims, MemberReceipts(traces)); len(got) != 1 || got[0].Verdict != VerdictKeep {
		t.Fatalf("★ (c) call_ 回执号 ＋ 真片段 ⇒ 必须判 keep，实际 %+v", got)
	}
	// ③ 大小写抄错不算假回执（用回执里的规范写法）
	upper := DeriveClaims("回执 `X-22790DC0` 显示完成。", traces)
	if len(upper) != 1 || upper[0].ReceiptID != execSigID {
		t.Fatalf("★ (c) 大写 hex 应归一到回执的规范写法 %q，实际 %+v", execSigID, upper)
	}
	// ④ 没挂片段 ⇒ revise（缺引用），**不算**命中失败：拿不准就不判
	bare := DeriveClaims("见 `"+execSigID+"`。", traces)
	if len(bare) != 1 || bare[0].Quote != "" {
		t.Fatalf("(c) 无片段 ⇒ 应派生 1 条且片段为空，实际 %+v", bare)
	}
	if got := VerifyClaims(bare, MemberReceipts(traces)); len(got) != 1 || got[0].Verdict != VerdictRevise {
		t.Fatalf("(c) 无片段 ⇒ revise（不是命中失败），实际 %+v", got)
	}
	// ⑤ 片段对不上 ⇒ 不挂片段（宁漏不误杀），仍不能变成 send_back
	mismatch := DeriveClaims("`"+execSigID+"` 那条写着 `全部通过 999 件`。", traces)
	if len(mismatch) != 1 || mismatch[0].Quote != "" {
		t.Fatalf("(c) 对不上的片段不得挂上（否则就是无据判红），实际 %+v", mismatch)
	}
	if chk := VerifyOutputClaims(mismatch, traces); chk.HasFailure() {
		t.Fatalf("★ (c) 片段对不上也不得判失败，实际 %+v", chk.Failed)
	}
	t.Log("(c) x-/call_ 真引用 ⇒ keep · 无片段 ⇒ revise · 片段不符 ⇒ 不判")
}

// ── (d) 非断言句里的 id（否定 / 提议）⇒ 不算引用 ──────────────────────────────

func TestDeriveClaims_NonAssertiveIDNotAClaim(t *testing.T) {
	traces := []Trace{zergTrace("call_1_1", zergGateCheckCmd, execSigOut)}
	cases := []struct{ name, body string }{
		{"否定：这个 id 不存在", "回执 `x-deadbeef` 在审计里并不存在，我没用过它。"},
		{"提议：要不要用", "如果你需要，我可以引 `x-deadbeef` 那条。"},
	}
	for _, c := range cases {
		if claims := DeriveClaims(c.body, traces); len(claims) != 0 {
			t.Fatalf("★ (d) [%s] 非断言句里的 id 不算引用，实际 %d 条：%+v", c.name, len(claims), claims)
		}
	}
	// 对照：同一句话把语气改成完成时 ⇒ 必须判得出来（证明排除没把整条派生哑掉）
	if claims := DeriveClaims("我已跑 call_1_1，回执 `rc=0`。", traces); len(claims) != 1 {
		t.Fatalf("★ (d) 对照：完成时 ＋ 真 id 应派生 1 条，实际 %d 条", len(claims))
	}
	t.Logf("(d) %d 句非断言 ⇒ 0 条 · 对照组 1 条", len(cases))
}

// ── e2e 两态：走真实 Run（成员交付路径）──────────────────────────────────────

// runE2E — 一轮工具（zerg gate check --fast，回执 rc=2）→ 一轮交正文（正文由调用方给）。
func runE2E(t *testing.T, content string) *Result {
	t.Helper()
	return runE2EWith(t, content, gateCheckFailOut)
}

func runE2EWith(t *testing.T, content, toolOut string) *Result {
	t.Helper()
	infer, calls := mockInfer([]Response{
		{ToolCalls: []ToolCall{{
			ID: "call_1_1", Name: "zerg", Args: map[string]any{"command": zergGateCheckCmd},
			RawArgs: `{"command":"` + zergGateCheckCmd + `"}`,
		}}},
		{Content: content},
	})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return toolOut, "42ms", nil
		},
	})
	if *calls < 2 {
		t.Fatalf("用例装置不成立：推理只被调用 %d 次（应≥2）", *calls)
	}
	if len(res.Traces) != 1 || res.Traces[0].CallID != "call_1_1" {
		t.Fatalf("用例装置不成立：本轮应恰有 1 条回执（ID=call_1_1），实际 %+v", res.Traces)
	}
	return res
}

func TestDeriveClaims_E2E_FabricatedIDGoesRed(t *testing.T) {
	// 模型正文：引一枚本轮**不存在**的回执 id（并声称 rc=0）
	body := "交付：按 `x-deadbeef` 的回执，`zerg doc meta fill --scope repo` rc=0 且扫了 136 件。"
	res := runE2E(t, body)

	if res.ExitKind != "natural" {
		t.Fatalf("退出原因不得被改动（不新造状态名）：%q", res.ExitKind)
	}
	if !strings.Contains(res.Content, body) {
		t.Fatalf("只标记、不搬运：原正文必须还在，实际 %q", res.Content)
	}
	if !strings.Contains(res.Content, "命中失败") {
		t.Fatalf("★ 伪造回执 id ⇒ 必须产出终局说明（含「命中失败」）：%q", res.Content)
	}
	if !strings.Contains(res.Content, string(VerdictRetract)) || !strings.Contains(res.Content, "x-deadbeef") {
		t.Fatalf("★ 终局说明必须点明 %s 与那枚假 id：%q", VerdictRetract, res.Content)
	}
	if strings.Count(res.Content, "退出原因") != 1 {
		t.Fatalf("同一次退出只许出一条终局说明：%q", res.Content)
	}
	t.Logf("e2e 判红逐字：%s", res.Content)
}

func TestDeriveClaims_E2E_TruthAddsNoNote(t *testing.T) {
	// 对照组：正文引的是**真实存在**的凭据（回执里就有 `[EXEC x-22790dc0]`），片段也能对上
	body := "交付：`" + execSigID + "` 的回执逐字是 `rc=0`。"
	res := runE2EWith(t, body, execSigOut)
	if res.ExitKind != "natural" {
		t.Fatalf("用例装置不成立：应自然收尾，实际 %q", res.ExitKind)
	}
	if res.Content != body {
		t.Fatalf("★ 真引用（id 在 ＋ 片段对得上）⇒ **不得**加任何说明（逐字节不变），实际 %q", res.Content)
	}
	t.Logf("e2e 对照逐字：%q", res.Content)
}
