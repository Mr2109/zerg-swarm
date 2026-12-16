// chat_strip_reasoning_early_exit_test.go — 2026-11-04：`stripReasoningFromContent` 取消「reasoning 非空即早退」。
//
// 实测病（~/.zerg-chat/chat.db · 2026-11-04 盘点）：42 条 assistant 消息 `reasoning` 非空而 `content`
// 里仍带 `<tool_call>`（思考泄漏进正文）；另有一批 content 以英文思考开头再转中文。
// 改前 `if msgReasoning != "" { return msgContent, msgReasoning }` 把后面两步剥离全跳过，
// 而下一轮回灌历史走 `chat.SplitReasoningForHistory`（会清洗）⇒ 同一行消息两个面两套口径。
//
// 早退的**正当理由**是防重复剥离 ⇒ 本件四组用例守的就是「剥得干净、且不误伤」：
// ① 分层干净 ② tool_call + reasoning ③ 纯中文零误伤 ④ 空正文仍空（另附两条回归）。
package api

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// ① 正文与 reasoning 分层干净：上游已给 reasoning，正文里**还**残留一对 <think> ⇒
// 标签段并进 reasoning，正文只留答案。早退取消前这里正文会原样带标签。
func TestStripReasoningLayeredClean(t *testing.T) {
	got, gotR := stripReasoningFromContent(&chat.InferResult{
		Content:   "<think>先看 chat_store.go 的列，再决定改哪。</think>改好了：三处已落件。",
		Reasoning: "上游给的思考",
	})
	if strings.Contains(got, "<think>") || strings.Contains(got, "</think>") {
		t.Fatalf("正文仍带思考标签：%q", got)
	}
	if strings.TrimSpace(got) != "改好了：三处已落件。" {
		t.Fatalf("正文应只剩答案：%q", got)
	}
	if !strings.Contains(gotR, "上游给的思考") {
		t.Fatalf("上游 reasoning 丢了：%q", gotR)
	}
	if !strings.Contains(gotR, "先看 chat_store.go 的列") {
		t.Fatalf("从正文剥下来的思考没并进 reasoning（一字不许丢）：%q", gotR)
	}
}

// ② 正文含 <tool_call> 而 reasoning 也非空 —— 改前的早退让 <tool_call> 与它前面的英文思考原样落库。
func TestStripReasoningToolCallWithReasoning(t *testing.T) {
	got, gotR := stripReasoningFromContent(&chat.InferResult{
		Content:   "Let me check the gate script first, then write the file.\n<tool_call>{\"name\":\"fs_write\",\"arguments\":{}}</tool_call>",
		Reasoning: "上游思考：这一轮要写文件",
	})
	if strings.Contains(got, "<tool_call>") || strings.Contains(got, "fs_write") {
		t.Fatalf("正文仍带 <tool_call>：%q", got)
	}
	if strings.TrimSpace(got) != "" {
		t.Fatalf("工具轮：<tool_call> 前那段是思考、应进 reasoning，正文不该留它：%q", got)
	}
	for _, want := range []string{"上游思考：这一轮要写文件", "Let me check the gate script first"} {
		if !strings.Contains(gotR, want) {
			t.Fatalf("reasoning 缺 %q：%q", want, gotR)
		}
	}
}

// ③ 纯中文正文零误伤 —— reasoning 非空时取消早退，最怕的就是顺手把正常正文切走。
// 五个形态（方案正文 / 短英文起头 / 含反引号代码词 / 首字前缀不足 20 字 / 全英文无汉字）都必须逐字节不变。
func TestStripReasoningChineseNoHarm(t *testing.T) {
	cases := []string{
		"落盘成功：三个文件已改，sha 一致。",
		"OK，已修好并复核。",
		"用 splitReasoning 剥掉标签即可，无需改读面。",
		"改：正文不再残留思考。",
		"The gate rejected the write because the parent process was bash, so I re-dispatched it through chat.",
	}
	for _, c := range cases {
		got, gotR := stripReasoningFromContent(&chat.InferResult{Content: c, Reasoning: "上游思考"})
		if got != c {
			t.Fatalf("正常正文被误伤：\n give %q\n got  %q", c, got)
		}
		if gotR != "上游思考" {
			t.Fatalf("正文没可剥段时 reasoning 不许被改写：%q", gotR)
		}
	}
}

// ④ 空正文仍空（且不许凭空造 reasoning）。
func TestStripReasoningEmptyBody(t *testing.T) {
	got, gotR := stripReasoningFromContent(&chat.InferResult{Content: "", Reasoning: "只有思考"})
	if strings.TrimSpace(got) != "" {
		t.Fatalf("空正文被写进了内容：%q", got)
	}
	if gotR != "只有思考" {
		t.Fatalf("空正文时 reasoning 应原样：%q", gotR)
	}
	if got2, gotR2 := stripReasoningFromContent(&chat.InferResult{Content: "   \n\t", Reasoning: ""}); strings.TrimSpace(got2) != "" || gotR2 != "" {
		t.Fatalf("纯空白正文应仍为空：%q / %q", got2, gotR2)
	}
}

// ⑤ 回归：reasoning 为空时旧行为一字不变（首个汉字前的长英文段 ⇒ 正文取汉字段、思考取英文段）。
func TestStripReasoningEmptyReasoningLegacy(t *testing.T) {
	got, gotR := stripReasoningFromContent(&chat.InferResult{
		Content: "Now I understand the problem and will fix it.\n\n问题在早退那一行。",
	})
	if strings.TrimSpace(got) != "问题在早退那一行。" {
		t.Fatalf("收尾轮英文前缀未被剥离：%q", got)
	}
	if !strings.Contains(gotR, "Now I understand the problem") {
		t.Fatalf("剥下来的英文段丢了：%q", gotR)
	}
}

// ⑥ 回归：剥下来的段与上游 reasoning 重复时不重复记（mergeReasoning 去重）。
func TestStripReasoningNoDuplicateReasoning(t *testing.T) {
	pre := "Now I understand the problem and will fix it."
	_, gotR := stripReasoningFromContent(&chat.InferResult{
		Content:   pre + "\n\n问题在早退那一行。",
		Reasoning: pre,
	})
	if n := strings.Count(gotR, pre); n != 1 {
		t.Fatalf("同一段思考进了 %d 次（应恰 1 次）：%q", n, gotR)
	}
}

// ── 压缩·01：坏格式轮痕迹在**发送面**被剥、存储面原文不变 ──────────────────────
//
// 与 chat 包的 stripReasoning 用例分工：那边钉剥除算法本身（三种痕迹、零误伤、幂等），
// 这里钉 api 层两个发送面拼装口 —— historyMsg（工具轮）与 chatMessageToReq（流式轮）——
// 并且用真库来回读一遍，证明「发送面剥了、库里一个字没动」。

// 真样（chat.db · id 3281 · chat_20261104_203855_976a26，逐字抄）：
// `<parameter=command>` 没闭合，值一路拖到执行回执。
const badFmtSampleUnclosed = "<tool_call>\n<function=zerg>\n<parameter=command>zerg fs write core/cmd/zerg/family_registry_sync_test.go --replace /Users/ms01/.hermes/cache/scratch/zerg-keyset/registry.patch.json --by\n[EXEC 句柄 x-8418868d] / 已写 core/cmd/zerg/family_registry_sync_test.go · 7282 字节 · rc=0"

// 真样（chat.db · id 3249 · chat_20261104_203028_3cafa4）：`<tool_call>` 连吐 45 次。
const badFmtSampleRepeated = "<tool_call>\n<tool_call>\n<tool_call>\n<tool_call>\n<tool_call>\n\n新会话"

func openBadFmtStore(t *testing.T) *chat.ChatStore {
	t.Helper()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	t.Setenv("ZERG_STATE_DIR", filepath.Join(t.TempDir(), "state"))
	store, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开临时对话库失败：%v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func badFmtNow() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// ① 残缺 `<tool_call` 的轮 ⇒ 两个发送面都剥干净且落一行标记。
func TestSendSurfaceStripsBadFormatTrace(t *testing.T) {
	m := &chat.Message{Role: "assistant", Content: badFmtSampleUnclosed, Timestamp: badFmtNow()}

	for _, tc := range []struct {
		name string
		got  map[string]any
	}{
		{"historyMsg（工具轮）", historyMsg(m)},
		{"chatMessageToReq（流式轮）", chatMessageToReq(m, false)},
	} {
		content, _ := tc.got["content"].(string)
		if strings.Contains(content, "<tool_call") || strings.Contains(content, "<function=") {
			t.Fatalf("%s：发送面仍带残片 ⇒ %q", tc.name, content)
		}
		if !strings.Contains(content, chat.BadFormatStripNote) {
			t.Fatalf("%s：缺标记行 ⇒ %q", tc.name, content)
		}
		if strings.Count(content, chat.BadFormatStripNote) != 1 {
			t.Fatalf("%s：标记不止一行 ⇒ %q", tc.name, content)
		}
	}
}

// ② 存储面原文不变：落库 → 回读 → 走发送面剥掉 → 再回读，库里仍是原文（含残片）。
func TestSendSurfaceStripLeavesStorageByteIdentical(t *testing.T) {
	store := openBadFmtStore(t)
	sess, err := store.CreateSession("gemma-4-12B", "test", "", "坏格式剥除")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}
	if _, err := store.AddMessage(&chat.Message{
		SessionID: sess.ID, Role: "assistant", Content: badFmtSampleUnclosed,
		Active: true, Timestamp: badFmtNow(),
	}); err != nil {
		t.Fatalf("落库失败：%v", err)
	}

	before, err := store.GetActiveMessages(sess.ID)
	if err != nil || len(before) != 1 {
		t.Fatalf("回读失败：%v（%d 条）", err, len(before))
	}
	if before[0].Content != badFmtSampleUnclosed {
		t.Fatalf("落库即已变形，夹具不成立 ⇒ %q", before[0].Content)
	}

	// 发送面（这是唯一该被剥的地方）
	content, _ := historyMsg(before[0])["content"].(string)
	if !strings.Contains(content, chat.BadFormatStripNote) || strings.Contains(content, "<tool_call") {
		t.Fatalf("发送面没剥干净 ⇒ %q", content)
	}
	// 发送面也不许把剥后的文本回写到内存对象上
	if before[0].Content != badFmtSampleUnclosed {
		t.Fatalf("发送面回写了消息对象（存储面被污染）⇒ %q", before[0].Content)
	}

	// 再回读一遍库：字节级不变
	after, err := store.GetActiveMessages(sess.ID)
	if err != nil || len(after) != 1 {
		t.Fatalf("二次回读失败：%v（%d 条）", err, len(after))
	}
	if after[0].Content != badFmtSampleUnclosed {
		t.Fatalf("库里原文被改了 ⇒ 前 %q / 后 %q", badFmtSampleUnclosed, after[0].Content)
	}
	if !strings.Contains(after[0].Content, "<tool_call") {
		t.Fatal("库里也该留着残片（存储/发送分离）—— 现在连取证样本都没了")
	}
}

// ③ 正常轮零回归：干净轮过两个发送面后原样出去、不加标记。
func TestSendSurfaceNormalTurnUntouched(t *testing.T) {
	const clean = "已核过三件，build rc=0。\n<tool_call>\n<function=zerg>\n<parameter=command>zerg help</parameter>\n</function>\n</tool_call>"
	m := &chat.Message{Role: "assistant", Content: clean, Timestamp: badFmtNow()}
	for name, got := range map[string]map[string]any{
		"historyMsg":       historyMsg(m),
		"chatMessageToReq": chatMessageToReq(m, false),
	} {
		content, _ := got["content"].(string)
		if content != clean {
			t.Fatalf("%s：正常轮被改动 ⇒ 前 %q / 后 %q", name, clean, content)
		}
		if strings.Contains(content, chat.BadFormatStripNote) {
			t.Fatalf("%s：正常轮被加了标记 ⇒ %q", name, content)
		}
	}
}

// ④ 连续两轮坏格式不叠加：两条坏轮各自只带一行标记；同一条反复拼装结果恒定。
func TestSendSurfaceConsecutiveBadTurnsDoNotStack(t *testing.T) {
	turns := []*chat.Message{
		{Role: "assistant", Content: badFmtSampleUnclosed, Timestamp: badFmtNow()},
		{Role: "assistant", Content: badFmtSampleRepeated, Timestamp: badFmtNow() + 1},
	}
	for i, m := range turns {
		first, _ := historyMsg(m)["content"].(string)
		second, _ := historyMsg(m)["content"].(string)
		if first != second {
			t.Fatalf("第 %d 轮：重复拼装结果不一致（在叠加）⇒ 一次 %q / 二次 %q", i+1, first, second)
		}
		if strings.Count(first, chat.BadFormatStripNote) != 1 {
			t.Fatalf("第 %d 轮：标记不止一行 ⇒ %q", i+1, first)
		}
		if strings.Contains(first, "<tool_call") {
			t.Fatalf("第 %d 轮：残片没剥干净 ⇒ %q", i+1, first)
		}
	}
}
