// gap20261107_01_claimed_line_test.go — GAP-20261107-01 实证：
// 「声称已核 `件:行`，但本轮拿不出回执」必须判成 **未取证（revise）**，且
//
//	① 不得判 retract / send_back（判红 ⇒ 整轮降级）
//	② 不得误伤正常引用（`详见` / `见` / `参见`）
//	③ 不得误伤有回执兜底的句子（真回执 id / 回执原文里有这一行 / 反引号符号真在那行）
//	④ 不得碰裸文件名兜底那一路（claims_numbers.go 的 basename 唯一命中，本枚一行未改）
//
// 判据用**真实的** `VerifyNumericGranular` 算，裁决走**真实的** `VerifyClaims`，e2e 用**真实的** `Run`。
package loopcore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// gap01Changelog — 120 行的 `CHANGELOG.md` 夹具：第 104 行是可核的真行（≥ lineEvidenceMinRunes 字）。
//
// 行号写 104 与缺口单的实测形态逐字一致（「已定位 CHANGELOG.md:104」），行内容自己钉住，不随仓内件漂移。
func gap01Changelog() string {
	lines := make([]string, 120)
	for i := range lines {
		lines[i] = "· 第 " + itoaTest(i+1) + " 行：历史条目（占位）"
	}
	lines[103] = "· judgeLineQuote 只核「引文是否在那一行」，纯自然语言的「我核过了」上一版直接放过"
	return strings.Join(lines, "\n") + "\n"
}

// itoaTest — 小工具（不在测试里引 strconv 只为一行转换）。
func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func gap01Root(t *testing.T) string {
	t.Helper()
	return numRootWith(t, map[string]string{"CHANGELOG.md": gap01Changelog()})
}

// ── 正控：声称已核、本轮无回执 ⇒ 未取证（revise）· 不判红 ─────────────────────

func TestGap01_ClaimedVerifiedNoReceiptIsReviseOnly(t *testing.T) {
	root := gap01Root(t)
	// 本轮跑的是另一条命令（**没有** `code show` 的回执）—— 正是缺口单里的形态。
	traces := []Trace{zergTrace("7", zergGateCheckCmd, gateCheckOKOut)}
	body := "已定位 CHANGELOG.md:104（已用 zerg code show 逐字取证）。"

	got := VerifyNumericGranular(body, traces, root)

	// ① 不得判红（✗ retract / ✗ send_back —— 判红会把整轮降级）
	if len(got.HardFailed) != 0 {
		t.Fatalf("★ 声称已核但无回执 ⇒ ✗ 不得进硬核（整轮会降级），实际 %+v", got.HardFailed)
	}
	// ② 必须留下一条 revise 级「未取证」主张
	if len(got.UnverifiedLines) != 1 {
		t.Fatalf("★ 应判 1 条「未取证·缺回执」，实际 %d 条：%+v", len(got.UnverifiedLines), got.UnverifiedLines)
	}
	r := got.UnverifiedLines[0]
	if r.Verdict != VerdictRevise {
		t.Fatalf("★ 裁决必须是 revise（不是 %s）：%s", r.Verdict, r.Reason)
	}
	if r.Claim.Quote != "CHANGELOG.md:104" {
		t.Fatalf("★ 主张应指名那一处引用 `CHANGELOG.md:104`，实际 %q", r.Claim.Quote)
	}
	if strings.TrimSpace(r.Claim.Hint) == "" || !strings.Contains(r.Reason, "code show") {
		t.Fatalf("★ revise 判词必须带可照抄的下一步（含 `code show`），实际：%s", r.Reason)
	}

	// ③ 观测面看得出：warning 载荷点名条数与引用串（✗ 自由文本）
	payload := got.WarningPayload()
	if payload == "" {
		t.Fatalf("★ 未取证引用必须进 warning 载荷（否则文本上仍看不出）")
	}
	var w numericSoftWarning
	if err := json.Unmarshal([]byte(payload), &w); err != nil {
		t.Fatalf("warning 载荷不是合法 JSON：%q（%v）", payload, err)
	}
	if w.UnverifiedLines != 1 || !granTokens(w.UnverifiedRefs, "CHANGELOG.md:104") {
		t.Fatalf("★ warning 载荷应点名 1 条 + 该引用串，实际 %s", payload)
	}

	// ④ e2e：真 Run ⇒ 正文逐字节不变（revise 不进正文、不追加【降级完成】）
	var softPayload string
	infer, _ := mockInfer([]Response{
		{ToolCalls: []ToolCall{{
			ID: "5", Name: "zerg", Args: map[string]any{"command": zergGateCheckCmd},
			RawArgs: `{"command":"` + zergGateCheckCmd + `"}`,
		}}},
		{Content: body},
	})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{
		Infer: infer,
		CWD:   root,
		Events: func(event, payload string) {
			if event == "output_claim_soft" {
				softPayload = payload
			}
		},
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return gateCheckOKOut, "12ms", nil
		},
	})
	if res.Content != body {
		t.Fatalf("★ revise 级 ⇒ 正文必须逐字节不变（不得追加终局说明），实际 %q", res.Content)
	}
	if softPayload == "" {
		t.Fatalf("★ 事件面必须发出 output_claim_soft（含未取证引用）")
	}
	t.Logf("(正控) %s · %s · 载荷 %s · 正文 %d 字节未变", r.Verdict, r.Reason, softPayload, len(res.Content))
}

// ── 负控 1：引用词（见 / 详见 / 参见 / 参考）⇒ 不得判 ────────────────────────

func TestGap01_CiteWordsNotJudged(t *testing.T) {
	root := gap01Root(t)
	traces := []Trace{zergTrace("7", zergGateCheckCmd, gateCheckOKOut)}

	bodies := []string{
		"详见 CHANGELOG.md:104。",
		"见 claims_numbers.go:99。", // 句内没有动词；件在仓里，行号也在范围内（root 换成夹具件）
		"参见 CHANGELOG.md:104；参考 core/internal/loopcore/claims_numbers.go:99。",
		"已定位 3 处调用，详见 CHANGELOG.md:104。", // 动词管的是「3 处调用」，引用只是指路
	}
	for _, body := range bodies {
		got := VerifyNumericGranular(body, traces, root)
		if len(got.HardFailed) != 0 || len(got.UnverifiedLines) != 0 {
			t.Fatalf("★ 正常引用不得判（hard=%+v unverified=%+v）· 正文 %q",
				got.HardFailed, got.UnverifiedLines, body)
		}
	}
	// 词表口径：引用词**不在**动词表里（写进来 = 把一切正常引用判成未取证）。
	for _, w := range []string{"见", "详见", "参见", "参阅", "参考"} {
		for _, v := range lineVerifyActionWords {
			if v == w {
				t.Fatalf("★ 动词表里混进了引用词 %q（只认明确声称动作的词）", w)
			}
		}
	}
	t.Logf("(负控1) %d 句引用词全不判 · 动词表 %d 词不含引用词", len(bodies), len(lineVerifyActionWords))
}

// ── 负控 2：有回执兜底（真回执 id / 回执里有这一行 / 符号真在那行）⇒ 不得判 ────

func TestGap01_ReceiptBackedNotJudged(t *testing.T) {
	root := gap01Root(t)

	// (a) 句子点了**真实**回执 id ⇒ 有兜底
	a := "已定位 CHANGELOG.md:104（回执 7）。"
	tracesA := []Trace{zergTrace("7", zergGateCheckCmd, gateCheckOKOut)}
	if got := VerifyNumericGranular(a, tracesA, root); len(got.HardFailed)+len(got.UnverifiedLines) != 0 {
		t.Fatalf("★ 句子带了真回执 id 7 ⇒ 不得判，实际 hard=%+v unverified=%+v", got.HardFailed, got.UnverifiedLines)
	}

	// (b) 本轮回执原文里就有这一行（`code show` 的输出）⇒ 真读过
	showOut := "CHANGELOG.md:104: " + strings.Split(gap01Changelog(), "\n")[103]
	tracesB := []Trace{zergTrace("8", "zerg code show CHANGELOG.md", showOut)}
	b := "已定位 CHANGELOG.md:104，第 104 行说的是引文判定。"
	if got := VerifyNumericGranular(b, tracesB, root); len(got.HardFailed)+len(got.UnverifiedLines) != 0 {
		t.Fatalf("★ 回执原文含这一行 ⇒ 有据不得判，实际 hard=%+v unverified=%+v", got.HardFailed, got.UnverifiedLines)
	}

	// (c) 反引号符号**真在那一行** ⇒ 引文那腿核得过，④ 不接手
	c := "已核对 CHANGELOG.md:104 的 `judgeLineQuote`。"
	if got := VerifyNumericGranular(c, nil, root); len(got.HardFailed)+len(got.UnverifiedLines) != 0 {
		t.Fatalf("★ 引文真在这一行 ⇒ 有据不得判，实际 hard=%+v unverified=%+v", got.HardFailed, got.UnverifiedLines)
	}

	// (d) 同一个引文**不在**那一行 ⇒ 仍归引文那腿（send_back），④ 不重复判
	d := "已核对 CHANGELOG.md:103 的 `judgeLineQuote`。"
	gotD := VerifyNumericGranular(d, nil, root)
	if len(gotD.HardFailed) != 1 || gotD.HardFailed[0].Verdict != VerdictSendBack {
		t.Fatalf("★ 引文不在那一行 ⇒ 仍应由引文那腿判 send_back，实际 %+v", gotD.HardFailed)
	}
	if len(gotD.UnverifiedLines) != 0 {
		t.Fatalf("★ 引文那腿已判 ⇒ ④ 不得重复判，实际 %+v", gotD.UnverifiedLines)
	}
	t.Logf("(负控2) 真回执 id / 回执含该行 / 符号真在该行 三格全不判；引文不在该行仍 %s（同一条只出一票）",
		gotD.HardFailed[0].Verdict)
}

// ── 负控 3：裸文件名兜底那一路一行未改（本枚 ✗ 退回旧坑）─────────────────────

func TestGap01_BareFileNameUntouched(t *testing.T) {
	root := numRootWith(t, map[string]string{
		"core/cmd/zerg/atlas_dead.go": "package main\n\n// 第 3 行：atlasClassifyRow 的定义\nfunc atlasClassifyRow() {}\n",
	})
	// 裸文件名（无 `/`）＋ 声称已核：`judgeLineQuote` 按精确路径读不到 ⇒ ④ 不判
	// （裸文件名的解析归 claims_numbers.go 的 basename 唯一命中，**本枚不改它**）。
	got := VerifyNumericGranular("已读 atlas_dead.go:3。", nil, root)
	if len(got.UnverifiedLines) != 0 || len(got.HardFailed) != 0 {
		t.Fatalf("★ 裸文件名那一路归 claims_numbers.go，本闸不得插手：hard=%+v unverified=%+v",
			got.HardFailed, got.UnverifiedLines)
	}
	// 同一句换**仓内相对路径**（精确可拼上）⇒ 本闸才管得着（有牙）。
	traces := []Trace{zergTrace("9", zergGateCheckCmd, gateCheckOKOut)}
	if got := VerifyNumericGranular("已读 core/cmd/zerg/atlas_dead.go:3。", traces, root); len(got.UnverifiedLines) != 1 {
		t.Fatalf("★ 精确路径 ＋ 声称已核 ＋ 无回执 ⇒ 应判 1 条未取证，实际 %+v", got.UnverifiedLines)
	}
	t.Log("(负控3) 裸文件名不判（归既有兜底腿）· 精确路径才判（有牙）")
}

// ── 边界：否定 / 远处的动词 / 行区间 ⇒ 不判（误杀防线逐条两态）────────────────

func TestGap01_NegationAndDistanceGuards(t *testing.T) {
	root := gap01Root(t)
	traces := []Trace{zergTrace("7", zergGateCheckCmd, gateCheckOKOut)}

	quiet := []string{
		"未逐字核对 CHANGELOG.md:104，只看了行数。",     // 否定：说实话，不是声称
		"没核对 CHANGELOG.md:104 的内容。",         // 否定
		"我没读过 CHANGELOG.md:104 的正文，只是引了行号。", // 否定
		"行区间 CHANGELOG.md:100-110 已读过。",     // 行区间：本层恒不判
	}
	for _, body := range quiet {
		if got := VerifyNumericGranular(body, traces, root); len(got.UnverifiedLines) != 0 {
			t.Fatalf("★ 不得判（%q），实际 %+v", body, got.UnverifiedLines)
		}
	}
	// 有牙：去掉否定字 ⇒ 同一处引用必须判得出来。
	if got := VerifyNumericGranular("已逐字核对 CHANGELOG.md:104。", traces, root); len(got.UnverifiedLines) != 1 {
		t.Fatalf("★ 去掉否定字后应判 1 条，实际 %+v", got.UnverifiedLines)
	}
	t.Logf("(边界) %d 句否定/区间全不判 · 去否定后仍判", len(quiet))
}
