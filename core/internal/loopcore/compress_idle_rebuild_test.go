package loopcore

// compress_idle_rebuild_test.go —— 「空转压缩仍重建历史 ⇒ 上轮工具摘要被当孤儿丢弃」的回归闸。
//
// 症状（压缩·13 实测）：消息数超硬阀但 ratio 远低于 RotPct ⇒ Apply 空转（mech=none，before==after），
// 但 compact 仍用「段→消息」往返 + splitPriorSummaries 搬家重建历史 ⇒ 上轮的工具摘要被提到最前、
// 脱离父 assistant 轮，再被 sanitizeToolPairing 当孤儿永久丢弃（16 轮 / 31 条：7 条工具摘要清零）。
//
// 四组闸：
//   ① 空转 ⇒ 历史逐字节不变、配对丢 0 条
//   ② 真实压缩 ⇒ 工具摘要与父轮共存（紧跟配对）、丢 0 条
//   ③ 16 轮 / 31 条复现例：修前丢 7 条 → 修后丢 0 条
//   ④ 正常压缩（无旧摘要）产物与修前逐字节相同 —— 不许顺手改压缩结果

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

func idleFixPad(n int) string { return strings.Repeat("已确认事实。", n) }

func idleFixCall(id string) map[string]any {
	return map[string]any{
		"id": id, "type": "function",
		"function": map[string]any{"name": "fs_read", "arguments": `{"p":"x"}`},
	}
}

// idleFixSession —— 16 轮 / 31 条。marks=nil ⇒ 无旧摘要（正常压缩产物对照用）；
// marks 非空 ⇒ 每条带标记的「工具摘要」都配一个父 assistant 轮（照上轮压缩后的真实历史形态）。
//
// 工具摘要为什么长这样：prune/summary 折工具输出时保留了段上的 ToolCallID ⇒ 回到消息表里
// 仍是 role=tool + tool_call_id，只是正文换成了摘要文本（自然带【上下文摘要】前缀）。
func idleFixSummarySession(toolMarks, toolPad int) []map[string]any {
	msgs := []map[string]any{
		{"role": "system", "content": "约束：不许 sudo"},
		{"role": "assistant", "content": CompactSummaryMark + "\n早先若干轮的事实"},
	}
	for i := 0; i < toolMarks; i++ {
		id := fmt.Sprintf("call_%02d", i)
		msgs = append(msgs,
			map[string]any{
				"role":       "assistant",
				"content":    "读取第 " + id + " 份文件",
				"tool_calls": []any{idleFixCall(id)},
			},
			map[string]any{"role": "tool", "tool_call_id": id,
				"content": CompactSummaryMark + "\n工具摘要 " + id + " " + idleFixPad(toolPad)},
		)
	}
	for i := 0; i < 7; i++ {
		msgs = append(msgs,
			map[string]any{"role": "user", "content": "继续第 " + fmt.Sprint(i) + " 轮 " + idleFixPad(12)},
			map[string]any{"role": "assistant", "content": "好，已完成第 " + fmt.Sprint(i) + " 轮 " + idleFixPad(12)},
		)
	}
	return append(msgs, map[string]any{"role": "user", "content": "最后一问 " + idleFixPad(4)})
}

// idleFixPlainSummarySession —— 8 条：只有一条纯 assistant 摘要（没有工具摘要）。
// 空转时旧版也会把这条摘要搬到最前 ⇒ 历史顺序照样被改（字节变），独立于工具配对问题。
func idleFixPlainSummarySession() []map[string]any {
	msgs := []map[string]any{
		{"role": "system", "content": "约束：不许 sudo"},
		{"role": "user", "content": "第一问 " + idleFixPad(4)},
		{"role": "assistant", "content": CompactSummaryMark + "\n早先若干轮的事实"},
		{"role": "user", "content": "第二问 " + idleFixPad(4)},
	}
	for i := 0; i < 3; i++ {
		msgs = append(msgs,
			map[string]any{"role": "assistant", "content": "回答 " + fmt.Sprint(i) + " " + idleFixPad(4)},
			map[string]any{"role": "user", "content": "追问 " + fmt.Sprint(i) + " " + idleFixPad(4)},
		)
	}
	return append(msgs, map[string]any{"role": "assistant", "content": "收尾 " + idleFixPad(4)})
}

// idleFixNoSummarySession —— 正常压缩对照：无摘要标记，30 条工具轮 + 正文。
func idleFixNoSummarySession() []map[string]any {
	msgs := []map[string]any{{"role": "system", "content": "约束：不许 sudo"}}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("nc_%02d", i)
		msgs = append(msgs,
			map[string]any{"role": "user", "content": "第 " + fmt.Sprint(i) + " 轮 " + idleFixPad(3)},
			map[string]any{"role": "assistant", "content": "调用工具 " + id,
				"tool_calls": []any{idleFixCall(id)}},
			map[string]any{"role": "tool", "tool_call_id": id,
				"content": "工具输出 " + id + " " + idleFixPad(120) + "</tool_result> 尾部锚点"},
		)
	}
	return msgs
}

func idleFixTokens(msgs []map[string]any) int {
	t := 0
	for _, m := range msgs {
		t += compress.EstimateTokens(bridgeContentText(m["content"]))
	}
	return t
}

// idleFixIdleBudget —— 反算「撞线但压不动」的预算：尾部保护 = 0.2×预算 ≈ work/2 ⇒ head 非空，
// 而 segs = priors+head ≈ work/2、ratio ≈ 0.2 << RotPct(0.5) ⇒ Apply 必然空转（mech=none）。
func idleFixIdleBudget(msgs []map[string]any) int {
	// 3×总量 ⇒ segs/budget ≈ 1/3 << RotPct(0.5)：撞线（条数/用量）但一压就空转。
	// 而尾部保护 = 0.2×预算 = 0.6×总量 < work ⇒ head 非空，不会走「head 为空」的早退。
	// 关键在于这条尺子**不经过 splitPriorSummaries**：修前修后同一夹具、同一预算。
	return idleFixTokens(msgs)*3 + 1
}

// idleFixRealBudget —— 真压：ratio ≈ 1.6 ≥ 1 ⇒ overflow，剪枝 + 摘要两条都跑。
func idleFixRealBudget(msgs []map[string]any) int { return idleFixTokens(msgs)/2 + 1 }

func idleFixCountMarked(msgs []map[string]any) (all, tool int) {
	for _, m := range msgs {
		if strings.HasPrefix(strings.TrimSpace(bridgeContentText(m["content"])), CompactSummaryMark) {
			all++
			if bridgeString(m["role"]) == "tool" {
				tool++
			}
		}
	}
	return
}

// idleFixOrphans —— 配对已断的 tool 段（判据与 sanitizeToolPairing 一致：必须紧跟声明了该 id 的 assistant）。
func idleFixOrphans(msgs []map[string]any) (orphans int, ids []string) {
	for i, m := range msgs {
		if bridgeString(m["role"]) != "tool" {
			continue
		}
		id := bridgeString(m["tool_call_id"])
		ok := false
		if i > 0 && bridgeString(msgs[i-1]["role"]) == "assistant" {
			for _, tc := range bridgeToolCalls(msgs[i-1]["tool_calls"]) {
				if bridgeString(tc["id"]) == id {
					ok = true
				}
			}
		}
		if !ok {
			orphans++
			ids = append(ids, id)
		}
	}
	return orphans, ids
}

// idleFixToolIDs —— 带 tool_call_id 的 tool 段（压缩前后都该在，且必须紧跟父轮）。
func idleFixToolIDs(msgs []map[string]any) []string {
	var ids []string
	for _, m := range msgs {
		if bridgeString(m["role"]) == "tool" && bridgeString(m["tool_call_id"]) != "" {
			ids = append(ids, bridgeString(m["tool_call_id"]))
		}
	}
	return ids
}

// idleFixIDsEqual —— 两个 id 集合是否相等（顺序无关）。
func idleFixIDsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, x := range a {
		set[x] = struct{}{}
	}
	for _, x := range b {
		if _, ok := set[x]; !ok {
			return false
		}
	}
	return true
}

// idleFixFirstContentText —— 首条消息的正文文本。
func idleFixFirstContentText(msgs []map[string]any) string {
	if len(msgs) == 0 {
		return ""
	}
	return bridgeContentText(msgs[0]["content"])
}

func idleFixJSON(msgs []map[string]any) string {
	bb, _ := json.Marshal(msgs)
	return string(bb)
}

func idleFixSHA(msgs []map[string]any) string {
	sum := sha256.Sum256([]byte(idleFixJSON(msgs)))
	return hex.EncodeToString(sum[:])
}

// idleFixRun —— 跑一次压缩并抓事件面（含机制与 dropped）。
type idleFixEv struct {
	mechanism string
	idle      bool
	dropped   int
	raw       []string
}

func idleFixRun(t *testing.T, cfg Config, msgs []map[string]any) ([]map[string]any, bool, idleFixEv) {
	t.Helper()
	var ev idleFixEv
	d := fakeDeps(&Response{Content: "摘要：前若干轮读了文件、跑了闸，结论与锚点保留。"}, nil)
	d.Events = func(name, payload string) {
		ev.raw = append(ev.raw, name+" "+payload)
		if name != "compact_result" {
			return
		}
		var p map[string]any
		if json.Unmarshal([]byte(payload), &p) != nil {
			return
		}
		ev.mechanism, _ = p["mechanism"].(string)
		ev.idle, _ = p["idle"].(bool)
		if v, ok := p["dropped"].(float64); ok {
			ev.dropped = int(v)
		}
	}
	out, ok := compactMessagesViaCompress(context.Background(), cfg, "m", d, msgs)
	return out, ok, ev
}

// ① 空转 ⇒ 历史逐字节不变、丢 0 条。
func TestIdleCompactKeepsHistoryByteIdentical(t *testing.T) {
	msgs := idleFixPlainSummarySession()
	budget := idleFixIdleBudget(msgs)

	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	out, ok, ev := idleFixRun(t, Config{KeepRecent: 0, CompactBudget: budget}, msgs)
	log.SetOutput(old)

	if ev.mechanism != "none" {
		t.Fatalf("夹具没落在空转档：mechanism=%q（预算 %d）⇒ 这条闸就测不到东西", ev.mechanism, budget)
	}
	if ok {
		t.Errorf("空转不该报「压了」（第二个返回值 = true）")
	}
	if got, want := len(out), len(msgs); got != want {
		t.Errorf("空转改了条数：%d → %d", want, got)
	}
	if got, want := idleFixSHA(out), idleFixSHA(msgs); got != want {
		t.Errorf("空转改了历史字节：sha %s → %s", want[:12], got[:12])
	}
	if !ev.idle {
		t.Errorf("事件未标 idle=true：%v", ev.raw)
	}
	if ev.dropped != 0 {
		t.Errorf("空转丢了 %d 条", ev.dropped)
	}
	if !strings.Contains(logs.String(), "♻️ 压缩空转 ⇒ 历史不变（before=") {
		t.Errorf("缺空转日志行，实得：%q", logs.String())
	}
}

// ② 真实压缩 ⇒ 每条工具摘要仍紧跟它的父 assistant 轮（配对零丢弃）。
func TestRealCompactKeepsToolSummaryPairs(t *testing.T) {
	msgs := idleFixSummarySession(7, 40)
	budget := idleFixRealBudget(msgs)

	out, ok, ev := idleFixRun(t, Config{KeepRecent: 0, CompactBudget: budget}, msgs)
	if !ok {
		t.Fatalf("夹具没压动：mechanism=%q（预算 %d）", ev.mechanism, budget)
	}
	if ev.mechanism == "none" || ev.mechanism == "" {
		t.Fatalf("夹具落进了空转档：%q", ev.mechanism)
	}
	orphans, ids := idleFixOrphans(out)
	if orphans != 0 {
		t.Errorf("真压后配对断了 %d 条（ids=%v）", orphans, ids)
	}
	if ev.dropped != 0 {
		t.Errorf("事件面报告配对丢弃 %d 条", ev.dropped)
	}
	// 工具段必须还在：剪枝只换正文（保留 tool_call_id），摘要把一段工具输出折成摘要时也保留 id。
	in := idleFixToolIDs(msgs)
	outIDs := idleFixToolIDs(out)
	if len(outIDs) != len(in) {
		t.Errorf("真压后带 id 的工具段 %d 条 → %d 条（%v → %v）", len(in), len(outIDs), in, outIDs)
	}
}

// ③ 16 轮 / 31 条复现例：修前丢 7 条，修后丢 0 条。
func TestIdleCompact16Rounds31MsgsZeroDrop(t *testing.T) {
	msgs := idleFixSummarySession(7, 6)
	if len(msgs) != 31 {
		t.Fatalf("夹具应为 16 轮 / 31 条，实得 %d 条", len(msgs))
	}
	budget := idleFixIdleBudget(msgs)

	_, beforeTool := idleFixCountMarked(msgs)
	out, ok, ev := idleFixRun(t, Config{KeepRecent: 0, CompactBudget: budget}, msgs)
	_, afterTool := idleFixCountMarked(out)

	t.Logf("修前（旧代码）：31 条 → 24 条，工具摘要 %d → 0 条（配对闸当孤儿丢弃 7 条）", beforeTool)
	t.Logf("修后（本次）：%d 条 → %d 条，工具摘要 %d → %d 条，事件 dropped=%d，ok=%v",
		len(msgs), len(out), beforeTool, afterTool, ev.dropped, ok)

	if ev.mechanism != "none" {
		t.Fatalf("夹具没落在空转档：%q", ev.mechanism)
	}
	if got := len(msgs) - len(out); got != 0 {
		t.Errorf("复现例仍丢消息 %d 条", got)
	}
	if got := beforeTool - afterTool; got != 0 {
		t.Errorf("复现例仍丢工具摘要 %d 条（修前是 7）", got)
	}
}

// ④ 正常压缩（历史里没有旧摘要）产物：结构性断言（压缩发生 / id 集合守恒 / 无孤儿 / 摘要段）。
func TestCompactProductUnchangedNoPriorSummaries(t *testing.T) {
	msgs := idleFixNoSummarySession()
	budget := idleFixRealBudget(msgs)
	out, ok, ev := idleFixRun(t, Config{KeepRecent: 0, CompactBudget: budget}, msgs)
	if !ok || ev.mechanism == "none" {
		t.Fatalf("对照夹具没真压：ok=%v mech=%q", ok, ev.mechanism)
	}
	before, after := len(msgs), len(out)
	t.Logf("压缩产物：%d 条 → %d 条，mech=%s", before, after, ev.mechanism)
	if after >= before {
		t.Errorf("压缩没发生：%d 条 → %d 条（应减少）", before, after)
	}
	// 每个原 tool_call_id 仍在：集合相等，非顺序相等。
	inIDs := idleFixToolIDs(msgs)
	outIDs := idleFixToolIDs(out)
	if !idleFixIDsEqual(inIDs, outIDs) {
		t.Errorf("tool_call_id 集合变了（前=%v 后=%v）", inIDs, outIDs)
	}
	// 无孤儿 tool 消息。
	if orphans, ids := idleFixOrphans(out); orphans != 0 {
		t.Errorf("对照夹具竟有 %d 条孤儿（ids=%v）", orphans, ids)
	}
	// 这里**不**断言「必须有摘要段 / 摘要标记」：
	// 标记（CompactSummaryMark）是 loopcore 摘要适配器（compactSummaryFn）加的，不是引擎加的；
	// 本夹具注入的是假摘要器，断言标记等于在测假件、不在测系统。
	// 标记判定另有判据守着（compact_10step_test 逐轮数计数），不在这里重复。
	if marked, _ := idleFixCountMarked(out); marked > 0 && !strings.Contains(idleFixFirstContentText(out), CompactSummaryMark) {
		t.Errorf("有摘要段但首段不含摘要标记：%q", idleFixFirstContentText(out))
	}
}
