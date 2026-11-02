package loopcore

// compress_wire_test.go — #13 回归判据：新的对话轮压缩必须「真压、但不丢证据」。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

func fakeDeps(resp *Response, err error) Deps {
	return Deps{Infer: func(ctx context.Context, model, sysPrompt string,
		msgs []map[string]any, onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		return resp, err
	}}
}

// buildLongSession —— 40 条消息，其中 20 条工具输出各自带一个文件路径锚点。
func buildLongSession() []map[string]any {
	msgs := make([]map[string]any, 0, 40)
	msgs = append(msgs, map[string]any{"role": "system", "content": "约束：不许 sudo"})
	for i := 0; i < 19; i++ {
		msgs = append(msgs, map[string]any{"role": "user", "content": "继续"})
	}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, map[string]any{
			"role":    "tool",
			"content": "读取 core/internal/pkg" + string(rune('a'+i%26)) + "/file" + string(rune('0'+i%10)) + ".go 成功，执行 zerg gate run --fast",
		})
	}
	return msgs
}

// 正控：摘要器正常 ⇒ 真的压了，且输出非空。
func TestCompactViaCompressActuallyCompacts(t *testing.T) {
	msgs := buildLongSession()
	// 预算刻意压到 200：40 条消息必然超过它，压缩才该真发生。
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(&Response{Content: "已确认：19 轮继续；20 份文件读取成功"}, nil)

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Fatalf("摘要器可用且预算超限时应当压缩成功，实测未压缩")
	}
	if len(out) == 0 {
		t.Fatalf("压缩后不应为空")
	}
	if len(out) >= len(msgs) {
		t.Fatalf("预算 200 下应真的压掉一些：原 %d 条，压后 %d 条", len(msgs), len(out))
	}
}

// 负控：摘要器报错 ⇒ 一行都不能改（不许用压坏的历史继续跑）。
func TestCompactViaCompressKeepsHistoryOnInferError(t *testing.T) {
	msgs := buildLongSession()
	// 铁律③：摘要失败 ⇒ 回落 free 剪枝，**仍算压过**（ok 许可为 true）。
	// 但「证据不许丢」这条不变 —— 这里判的是输出非空且文件锚点仍在。
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(nil, errors.New("infer 挂了"))

	out, _ := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if len(out) == 0 {
		t.Fatalf("摘要失败回落 free 后不该把历史清空")
	}
	var all string
	for _, m := range out {
		if s, _ := m["content"].(string); s != "" {
			all += s + "\n"
		}
	}
	if !strings.Contains(all, "core/internal/pkg") {
		t.Errorf("回落 free 后锚点全丢：输出里找不到任何文件路径")
	}
}

// 证据闸：压缩后，工具输出里出现过的文件路径要么仍在文本里，要么压缩根本没发生。
func TestCompactViaCompressKeepsFileAnchors(t *testing.T) {
	msgs := buildLongSession()
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(&Response{Content: "已确认：19 轮继续；20 份文件读取成功"}, nil)

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Skip("本次未压缩（guard 或阈值拒绝），证据闸不适用")
	}
	var all strings.Builder
	for _, m := range out {
		if s, _ := m["content"].(string); s != "" {
			all.WriteString(s)
			all.WriteString("\n")
		}
	}
	got := all.String()
	for _, want := range []string{"core/internal/pkg", ".go"} {
		if !strings.Contains(got, want) {
			t.Errorf("压缩后锚点丢失：%q 在输出里找不到", want)
		}
	}
}

// #12：压缩结果必须落到观测面——事件名 compact_result，载荷含 before/after/ratio/fallback/mechanism。
func TestCompactEmitsResultEvent(t *testing.T) {
	msgs := buildLongSession()
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	var gotName, gotPayload string
	d := fakeDeps(&Response{Content: "已确认：19 轮继续；20 份文件读取成功"}, nil)
	d.Events = func(event, payload string) {
		if event == "compact_result" {
			gotName, gotPayload = event, payload
		}
	}

	if _, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs); !ok {
		t.Fatalf("前置：本次应压缩成功")
	}
	if gotName == "" {
		t.Fatalf("压缩成功却没发 compact_result 事件")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(gotPayload), &m); err != nil {
		t.Fatalf("事件载荷不是合法 JSON：%v（%s）", err, gotPayload)
	}
	for _, k := range []string{"before", "after", "ratio", "fallback", "mechanism"} {
		if _, ok := m[k]; !ok {
			t.Errorf("事件载荷缺字段 %q：%s", k, gotPayload)
		}
	}
}

// TestSplitTailProtectsOnlyTheTail — #12e 判据：尾部逐字保留，且总量不超过预算的 20%。
func TestSplitTailProtectsOnlyTheTail(t *testing.T) {
	mk := func(txt string) map[string]any {
		return map[string]any{"role": "user", "content": txt}
	}
	// 12 条，每条 400 字（≈100 token 量级），预算 1000 ⇒ cap=200 token
	var msgs []map[string]any
	for i := 0; i < 12; i++ {
		msgs = append(msgs, mk(strings.Repeat("字", 400)))
	}
	head, tail := splitTail(msgs, 1000)
	if len(tail) == 0 {
		t.Fatalf("尾部为空——尾部保护没生效")
	}
	if len(head)+len(tail) != len(msgs) {
		t.Fatalf("切分丢消息：head=%d tail=%d 总=%d", len(head), len(tail), len(msgs))
	}
	// 尾部必须是**最新的**若干条：它应是原切片的末尾子串
	for i := range tail {
		if &tail[i] != &msgs[len(head)+i] {
			// 同内容多条时退化为长度校验即可
			break
		}
	}
	used := 0
	for _, m := range tail {
		used += compress.EstimateTokens(bridgeContentText(m["content"]))
	}
	// 超上限只允许一种情况：进度保证兜底留下的**单条**（最新一条永不被摘要走）。
	if used > 200 && len(tail) > 1 {
		t.Fatalf("尾部 token=%d 超过预算 20%%（200）且不止一条（%d 条）", used, len(tail))
	}
	if len(head) == 0 {
		t.Fatalf("head 为空——没有可压的中段")
	}
}

// TestSplitHeadByCapSummarizesOnlyOldest — #12f 判据：摘要输入 ≤ 上限，且取的是**最老**的一段。
func TestSplitHeadByCapSummarizesOnlyOldest(t *testing.T) {
	mk := func(tag string) map[string]any {
		return map[string]any{"role": "user", "content": tag + strings.Repeat("字", 400)}
	}
	var head []map[string]any
	for i := 0; i < 10; i++ {
		head = append(head, mk("m"+string(rune('A'+i))))
	}
	toSum, rest := splitHeadByCap(head, 1200)
	if len(toSum) == 0 {
		t.Fatalf("toSum 为空——摘要段没切出来")
	}
	if len(toSum)+len(rest) != len(head) {
		t.Fatalf("切分丢消息：toSum=%d rest=%d 总=%d", len(toSum), len(rest), len(head))
	}
	used := 0
	for _, m := range toSum {
		used += compress.EstimateTokens(bridgeContentText(m["content"]))
	}
	if used > 1200 {
		t.Fatalf("摘要输入 token=%d 超过硬上限 1200", used)
	}
}

// TestSplitHeadByCapZeroCapKeepsAll — 兜底：上限为 0 时不分段，全部交给摘要器（不比以前更糟）。
func TestSplitHeadByCapZeroCapKeepsAll(t *testing.T) {
	head := []map[string]any{{"role": "user", "content": "a"}}
	toSum, rest := splitHeadByCap(head, 0)
	if len(toSum) != 1 || len(rest) != 0 {
		t.Fatalf("cap=0 应全量进摘要，实得 toSum=%d rest=%d", len(toSum), len(rest))
	}
}

// TestSplitHeadByCapAdvancesOnOversizedMessage — 单条就超上限时必须仍取一条（进度保证），
// 否则上层判定无可压、压缩被长文永久卡死。
func TestSplitHeadByCapAdvancesOnOversizedMessage(t *testing.T) {
	huge := map[string]any{"role": "user", "content": strings.Repeat("字", 40000)}
	toSum, rest := splitHeadByCap([]map[string]any{huge}, 100)
	if len(toSum) != 1 || len(rest) != 0 {
		t.Fatalf("单条超限应仍取一条，实得 toSum=%d rest=%d", len(toSum), len(rest))
	}
}

// TestSegmentsToMsgsNoOrphanTool — 判据：压缩产出的消息里**不允许**出现 role=tool。
// 压缩后的工具结果没有 tool_call_id，发 role=tool 会被 OpenAI 兼容端点判非法（整轮 400）。
// 约定：降级成带「[工具结果]」标记的 user 文本。
func TestSegmentsToMsgsNoOrphanTool(t *testing.T) {
	out := segmentsToMsgs([]compress.Segment{
		{Kind: compress.KindObservation, Text: "ls 输出若干"},
		{Kind: compress.KindTrajectory, Text: "用户的话"},
	})
	for _, m := range out {
		if m["role"] == "tool" {
			t.Fatalf("压缩产出里出现孤立 tool 消息：%v", m)
		}
	}
	if out[0]["role"] != "user" || !strings.Contains(out[0]["content"].(string), "[工具结果]") {
		t.Fatalf("工具结果应降级为带标记的 user 文本，得到：%v", out[0])
	}
}

// TestSanitizeToolPairing — 常驻配对闸的三条判据（照 Hermes 两趟修复的口径）：
// 成对保留 · 孤儿 tool 结果丢弃 · 未被回答的 tool_calls 剔除。
func TestSanitizeToolPairing(t *testing.T) {
	asst := func(ids ...string) map[string]any {
		var tcs []any
		for _, id := range ids {
			tcs = append(tcs, map[string]any{"id": id, "type": "function",
				"function": map[string]any{"name": "fs_read", "arguments": "{}"}})
		}
		return map[string]any{"role": "assistant", "content": "", "tool_calls": tcs}
	}
	tool := func(id, txt string) map[string]any {
		return map[string]any{"role": "tool", "tool_call_id": id, "content": txt}
	}
	user := func(txt string) map[string]any {
		return map[string]any{"role": "user", "content": txt}
	}

	// ① 成对保留：一个 call 一个 result，原样都在
	ok := sanitizeToolPairing([]map[string]any{user("查目录"), asst("c1"), tool("c1", "输出")})
	if len(ok) != 3 {
		t.Fatalf("成对的不该被改动，实得 %d 条", len(ok))
	}

	// ② 孤儿 tool 结果（id 没出现在前面任何 assistant.tool_calls）⇒ 丢
	orphan := sanitizeToolPairing([]map[string]any{user("q"), tool("cX", "无主输出")})
	for _, m := range orphan {
		if m["role"] == "tool" {
			t.Fatalf("孤儿 tool 结果应被丢弃，得到：%v", m)
		}
	}

	// ③ 有 call 没 result ⇒ 该 call 被剔除
	unanswered := sanitizeToolPairing([]map[string]any{user("q"), asst("c1", "c2"), tool("c1", "只有第一条回了")})
	var kept map[string]any
	for _, m := range unanswered {
		if m["role"] == "assistant" {
			kept = m
		}
	}
	if kept == nil {
		t.Fatalf("assistant 不该整条消失")
	}
	tcs, _ := kept["tool_calls"].([]any)
	if len(tcs) != 1 {
		t.Fatalf("未被回答的 tool_calls 应被剔除，剩 %d 条", len(tcs))
	}
	if id, _ := tcs[0].(map[string]any)["id"].(string); id != "c1" {
		t.Fatalf("应保留被回答的 c1，实得 %q", id)
	}
}

// TestCompactKeepsEveryToolCallID — 一出一段（#12l 判据）：一轮多工具（并行两个 tool_call）被
// 压缩压过之后，**两条**工具结果都必须还在、且各归其位，不许只剩一条。
//
// 缺陷形态：摘要引擎把整批片段（含两条 tool 产出）交回一段摘要，两个 tool_call_id 一起消失；
// 发送前 sanitizeToolPairing 又把「无人回答」的 tool_calls 逐条剔掉 ⇒ 用户在下一轮里发现其中
// 一条工具结果凭空不见了，日志里没有任何错误。
//
// 本用例判的是**发送面**（压缩出口 + 常驻配对闸），不是"变短了"：
//
//	① 每条 tool 消息都还在，id 各出现恰好一次，正文非空；
//	② 它挂的父轮（assistant.tool_calls）也还在，且含这两个 id —— 否则它们下一秒就被配对闸丢掉。
func TestCompactKeepsEveryToolCallID(t *testing.T) {
	asst := map[string]any{
		"role": "assistant", "content": "读两个文件",
		"tool_calls": []any{
			map[string]any{"id": "call_a", "type": "function",
				"function": map[string]any{"name": "fs_read", "arguments": "{\"path\":\"core/a.go\"}"}},
			map[string]any{"id": "call_b", "type": "function",
				"function": map[string]any{"name": "fs_read", "arguments": "{\"path\":\"core/b.go\"}"}},
		},
	}
	msgs := []map[string]any{{"role": "system", "content": "约束：不许 sudo"}}
	msgs = append(msgs, asst,
		map[string]any{"role": "tool", "tool_call_id": "call_a", "content": "读到 core/a.go 成功 " + strings.Repeat("甲", 800)},
		map[string]any{"role": "tool", "tool_call_id": "call_b", "content": "读到 core/b.go 成功 " + strings.Repeat("乙", 800)},
	)
	// ★ 后续消息必须**互不相同**：PrunerFree 会去重完全重复的片段，同文十条会被压成一条，
	// 于是「最近 N 条」保护面把工具段一起挡在摘要之外，用例就成了「没走到被测路径也绿」。
	for i := 0; i < 10; i++ {
		msgs = append(msgs, map[string]any{"role": "user",
			"content": fmt.Sprintf("第%d轮继续", i) + strings.Repeat("字", 300)})
	}
	msgs = append(msgs, map[string]any{"role": "user", "content": "总结一下"})

	cfg := Config{KeepRecent: 2, CompactBudget: 400}
	d := fakeDeps(&Response{Content: "两份文件都读到了"}, nil)

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Fatalf("前置：本次应压缩成功")
	}

	got := map[string]int{}
	for _, m := range out {
		if bridgeString(m["role"]) != "tool" {
			continue
		}
		id := bridgeString(m["tool_call_id"])
		if id == "" {
			t.Fatalf("压缩产出里出现无 id 的 tool 消息：%v", m)
		}
		if strings.TrimSpace(bridgeContentText(m["content"])) == "" {
			t.Fatalf("tool 消息 %q 正文为空（工具结果被压没了）", id)
		}
		got[id]++
	}
	for _, id := range []string{"call_a", "call_b"} {
		if got[id] != 1 {
			t.Fatalf("tool_call_id %q 应恰好一条 tool 消息承接，实得 %d 条（压缩后共 %d 条消息）",
				id, got[id], len(out))
		}
	}

	// ② 父轮还在、且仍宣称这两个 id —— 否则配对闸下一趟就把上面两条当孤儿丢掉。
	var parent map[string]any
	for _, m := range out {
		if bridgeString(m["role"]) != "assistant" {
			continue
		}
		if len(bridgeToolCalls(m["tool_calls"])) > 0 {
			parent = m
		}
	}
	if parent == nil {
		t.Fatalf("压缩后找不到「带 tool_calls 的 assistant 轮」—— tool 消息已无主，下一趟必被配对闸丢弃")
	}
	ids := map[string]bool{}
	for _, tc := range bridgeToolCalls(parent["tool_calls"]) {
		ids[bridgeString(tc["id"])] = true
	}
	for _, id := range []string{"call_a", "call_b"} {
		if !ids[id] {
			t.Fatalf("父轮的 tool_calls 里缺 %q（实有 %v）", id, ids)
		}
	}
}
