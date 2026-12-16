package api

// storage_send_separation_test.go — 【压缩·03】存储面 / 发送面分离的回归钉。
//
// 铁规：chat.db 的 messages.content **永远存原文**；剪枝 / 摘要只改「发送面」。
// 两面在代码里的真身：
//   · 存储面：chat.AddMessage（INSERT content 原文）/ chat.ListMessages（SELECT content）
//     —— 压缩路径对它唯一的写是 PruneOldToolResults：`UPDATE messages SET pruned_content`
//     （不碰 content，见 chat_message.go）。
//   · 发送面：本包 historyMsg（有 pruned 发 pruned，原文仍留在 Content）+ GetActiveMessages
//     的 active 过滤；live 路还会走 loopcore.compress_wire 的纯内存压缩（不打开 chat.db）。
//
// 本文件把四组判据一次跑完（每个都带前后读数）：
//
//	① 压缩后逐行原文（content/reasoning/tool_calls/tool_name）sha256 逐字节不变；
//	② 同一份历史渲染给模型的发送面确实变短（含单条工具结果：发占位、库里原文不动）；
//	③ 压缩后仍能从库里读回原文（ListMessages + FTS 搜索）；
//	④ 二次压缩幂等：原文仍不变、已剪枝的发送版不被二次改写、仍只有一份活跃摘要。
//
// 另有一条真库快照实测（默认跳过）：设 ZERG_EVIDENCE_CHAT_DB=<chat.db 副本路径> 时，
// 在**副本**上跑真会话压缩，打印 ①② 的前后读数 —— 真库本身只读（快照由 sqlite3 .backup 生成）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// sepStore — 隔离库（绝不碰真机 ~/.zerg-chat/chat.db）
func sepStore(t *testing.T) *chat.ChatStore {
	t.Helper()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	// ★ 2026-11-17：产品注册表已按部署事实改写（gemma-12B 死常量 → gemma-4-26B=262144）。
	// 本文件的用例拿 gemma-12B 当「小窗口」夹具（要 8192 才测得动压缩）⇒ 测试内显式钉住窗口。
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "8192")
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开隔离库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// sepRowSHA — 存储面一行的原文指纹。
// 逐字段带长度前缀再拼 ⇒ 拼接无歧义，任何一字节变化都会换 sha（这就是「逐字节」口径）。
func sepRowSHA(m *chat.Message) string {
	h := sha256.New()
	for _, f := range []string{m.Content, m.Reasoning, m.ToolCalls, m.ToolName} {
		fmt.Fprintf(h, "%d:%s|", len(f), f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sepStoredSHAs — 全表按 id 取原文指纹（只读）
func sepStoredSHAs(t *testing.T, st *chat.ChatStore, sid string) map[int64]string {
	t.Helper()
	msgs, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	out := make(map[int64]string, len(msgs))
	for _, m := range msgs {
		out[m.ID] = sepRowSHA(m)
	}
	return out
}

// sepPruned — 已落库的「发送版」文本（按 id）
func sepPruned(t *testing.T, st *chat.ChatStore, sid string) map[int64]string {
	t.Helper()
	msgs, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	out := map[int64]string{}
	for _, m := range msgs {
		if m.Pruned != "" {
			out[m.ID] = m.Pruned
		}
	}
	return out
}

// sepSendLen — 对一份消息切片做发送面渲染后的字符数（选最重会话用）
func sepSendLen(msgs []*chat.Message) int {
	chars := 0
	for _, m := range msgs {
		msg := historyMsg(m)
		if c, ok := msg["content"].(string); ok {
			chars += len([]rune(c))
		}
		if rc, ok := msg["reasoning_content"].(string); ok {
			chars += len([]rune(rc))
		}
	}
	return chars
}

// sepSendFace — 发送面渲染：与 chat_handlers 拼请求同一条路（GetActiveMessages → historyMsg）。
// 返回渲染后的总字符数（正文 + 思考）与条数。
func sepSendFace(t *testing.T, st *chat.ChatStore, sid string) (chars, n int) {
	t.Helper()
	hist, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("读活动消息失败: %v", err)
	}
	return sepSendLen(hist), len(hist)
}

// sepSeed — 造一段真形态历史：40 条，中段夹 8 条「大工具结果」（>200 rune ⇒ 会被剪枝）。
// 每条内容带唯一记号 ZKEEPii，供 ③ 用 FTS 搜回原文。
func sepSeed(t *testing.T, st *chat.ChatStore, sid string, n int) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		content := fmt.Sprintf("ZKEEP%02d: %s", i, strings.Repeat("原文证据链", 60))
		toolName := ""
		if i%5 == 2 { // 0,5,10…: 工具轮
			role = "tool"
			toolName = "zerg"
			content = fmt.Sprintf("ZKEEP%02d: %s", i, strings.Repeat("工具输出原文", 120))
		}
		id, err := st.AddMessage(&chat.Message{
			SessionID: sid, Role: role, Content: content, ToolName: toolName,
			Active: true, Timestamp: 1757500000.0 + float64(i),
		})
		if err != nil {
			t.Fatalf("写消息失败(i=%d): %v", i, err)
		}
		ids = append(ids, id)
	}
	return ids
}

// sepActive — MaybeCompact 的真实入参形态
func sepActive(t *testing.T, st *chat.ChatStore, sid string) []*chat.Message {
	t.Helper()
	msgs, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("取活动消息失败: %v", err)
	}
	return msgs
}

// TestCompactionKeepsStoredOriginalAndShortensSendFace — ①~④ 主判据。
func TestCompactionKeepsStoredOriginalAndShortensSendFace(t *testing.T) {
	st := sepStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "存储面/发送面分离")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	sepSeed(t, st, se.ID, 40)

	beforeSHA := sepStoredSHAs(t, st, se.ID)
	beforeChars, beforeN := sepSendFace(t, st, se.ID)
	t.Logf("压缩前：DB 行=%d 发送面=%d 字符 / %d 条", len(beforeSHA), beforeChars, beforeN)

	sumCalls := 0
	sum := func(context.Context, []map[string]any) (string, error) {
		sumCalls++
		return "ZKEEP 摘要：中段已归档，原文在库", nil
	}

	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", sepActive(t, st, se.ID), nil, sum, true)
	if cerr != nil {
		t.Fatalf("压缩失败: %v", cerr)
	}
	if !did {
		t.Fatalf("40 条长消息应触发压缩（实际未触发）")
	}
	if sumCalls != 1 {
		t.Fatalf("应恰好调用摘要器 1 次，实得 %d", sumCalls)
	}

	// ① 原文逐字节不变
	afterSHA := sepStoredSHAs(t, st, se.ID)
	for id, sha := range beforeSHA {
		got, ok := afterSHA[id]
		if !ok {
			t.Fatalf("① 压缩后消息 #%d 消失了（存储面只该新增摘要行，不该删行）", id)
		}
		if got != sha {
			t.Fatalf("① 压缩改写了存储面 #%d：sha 前 %s 后 %s", id, sha[:12], got[:12])
		}
	}
	if len(afterSHA) != len(beforeSHA)+1 {
		t.Fatalf("① 压缩应只新增 1 条摘要行：前 %d 后 %d", len(beforeSHA), len(afterSHA))
	}

	// ② 发送面确实变短
	afterChars, afterN := sepSendFace(t, st, se.ID)
	if afterChars >= beforeChars {
		t.Fatalf("② 发送面未变短：前 %d 字符 / %d 条，后 %d 字符 / %d 条", beforeChars, beforeN, afterChars, afterN)
	}
	if afterN >= beforeN {
		t.Fatalf("② 发送面条数未减：前 %d 后 %d", beforeN, afterN)
	}
	// ②b 单条工具结果：发的是占位（短），库里仍是原文（长）
	pruned := sepPruned(t, st, se.ID)
	if len(pruned) == 0 {
		t.Fatalf("② 大工具结果应被剪成发送版（pruned_content 为空）")
	}
	for id, p := range pruned {
		rows, err := st.ListMessagesByID(id)
		if err != nil || len(rows) == 0 {
			t.Fatalf("② 回读 #%d 失败: %v", id, err)
		}
		sent, _ := historyMsg(rows[0])["content"].(string)
		if sent != p {
			t.Fatalf("② 发送面 #%d 应用发送版，实得前 40 字=%q", id, string([]rune(sent)[:min(len([]rune(sent)), 40)]))
		}
		if len([]rune(sent)) >= len([]rune(rows[0].Content)) {
			t.Fatalf("② 发送版没有变短：#%d 原文 %d 字，发送版 %d 字", id, len([]rune(rows[0].Content)), len([]rune(sent)))
		}
		t.Logf("② 单条证据：#%d 原文 %d 字 → 发送版 %d 字（库里原文原样）", id, len([]rune(rows[0].Content)), len([]rune(sent)))
	}

	// ③ 压缩后仍能读回原文（逐条 + FTS 搜索）
	full, err := st.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("③ 回读失败: %v", err)
	}
	for _, m := range full {
		if want, ok := beforeSHA[m.ID]; ok && sepRowSHA(m) != want {
			t.Fatalf("③ 回读 #%d 原文不一致", m.ID)
		}
	}
	hits, serr := st.SearchMessages("ZKEEP02", 20)
	if serr != nil {
		t.Fatalf("③ FTS 搜索失败: %v", serr)
	}
	found := false
	for _, h := range hits {
		if h.SessionID == se.ID && strings.Contains(h.Content, "ZKEEP02") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("③ FTS 搜不回被压缩段的原文（session_search 救不回 = 原文事实上丢了）")
	}

	t.Logf("① 原文 sha 全等：%d/%d 行；② 发送面 %d 字符 / %d 条 → %d 字符 / %d 条（-%.1f%%）",
		len(beforeSHA), len(beforeSHA), beforeChars, beforeN, afterChars, afterN,
		100*float64(beforeChars-afterChars)/float64(beforeChars))

	// ④ 二次压缩幂等
	prunedBefore := sepPruned(t, st, se.ID)
	did2, err2 := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", sepActive(t, st, se.ID), nil, sum, true)
	if err2 != nil {
		t.Fatalf("④ 二次压缩报错: %v", err2)
	}
	after2 := sepStoredSHAs(t, st, se.ID)
	for id := range after2 {
		if want, ok := beforeSHA[id]; ok && after2[id] != want {
			t.Fatalf("④ 二次压缩改写存储面 #%d", id)
		}
	}
	prunedAfter := sepPruned(t, st, se.ID)
	for id, want := range prunedBefore {
		if got, ok := prunedAfter[id]; !ok || got != want {
			t.Fatalf("④ 已剪枝的发送版被二次改写：#%d", id)
		}
	}
	sums := 0
	for _, m := range mustList(t, st, se.ID) {
		if m.Active && strings.HasPrefix(m.Content, "【历史摘要】") {
			sums++
		}
	}
	if sums != 1 {
		t.Fatalf("④ 活跃摘要应恒为 1 份，实得 %d 份", sums)
	}
	t.Logf("④ 二次压缩：did=%v，原文仍 0 改动，已剪枝 %d 条发送版未变，活跃摘要 1 份", did2, len(prunedBefore))
}

// TestCompactionRealDBSnapshotKeepsOriginal — 真会话实测（默认跳过）。
// 用法：ZERG_EVIDENCE_CHAT_DB=<chat.db 的一致性副本> go test ./internal/api -run TestCompactionRealDBSnapshotKeepsOriginal -v
// 只在**副本**上压缩：真库一字不写。
func TestCompactionRealDBSnapshotKeepsOriginal(t *testing.T) {
	src := strings.TrimSpace(os.Getenv("ZERG_EVIDENCE_CHAT_DB"))
	if src == "" {
		t.Skip("未给 ZERG_EVIDENCE_CHAT_DB（真库快照）⇒ 跳过实测；回归判据见 TestCompactionKeepsStoredOriginalAndShortensSendFace")
	}
	dst := filepath.Join(t.TempDir(), "chat.db")
	if err := sepCopyFile(src, dst); err != nil {
		t.Fatalf("复制快照失败: %v", err)
	}
	t.Setenv("ZERG_CHAT_DB_PATH", dst)
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开快照失败: %v", err)
	}
	defer st.Close()

	// 真库会话上千 ⇒ 分页扫全量（含已归档：老会话多半已归档）
	var sid, model string
	best := 0 // 以「压缩前发送面字符数」挑最重的一条（读数最有说服力）
	for offset := 0; ; offset += 500 {
		page, perr := st.ListSessionsArchived(500, offset, true)
		if perr != nil {
			t.Fatalf("列会话失败: %v", perr)
		}
		if len(page) == 0 {
			break
		}
		for _, se := range page {
			msgs, aerr := st.GetActiveMessages(se.ID)
			if aerr != nil || len(msgs) < 24 {
				continue
			}
			// 只挑「真的会触发压缩」的会话（阈值判据是真库自己的，不是我们编的）
			if !chat.ShouldCompactPtr(msgs, se.Model) {
				continue
			}
			if n := sepSendLen(msgs); n > best {
				best, sid, model = n, se.ID, se.Model
			}
		}
	}
	if sid == "" {
		t.Skip("快照里没有「≥24 条活动消息且真会触发压缩」的会话 ⇒ 无法实测（阈值判据未降低）")
	}
	if model == "" {
		model = "gemma-12B"
	}

	beforeSHA := sepStoredSHAs(t, st, sid)
	beforeChars, beforeN := sepSendFace(t, st, sid)
	t.Logf("实测会话 %s（model=%s）压缩前：DB 行=%d 活动=%d 发送面=%d 字符", sid, model, len(beforeSHA), beforeN, beforeChars)

	activeMsgs := sepActive(t, st, sid)
	t.Logf("压缩前读数：ShouldCompact=%v 触发阈值=%d token", chat.ShouldCompactPtr(activeMsgs, model), chat.CompactTriggerTokens(model))
	sum := func(context.Context, []map[string]any) (string, error) {
		return "实测摘要：中段已归档，原文在库", nil
	}
	did, cerr := st.MaybeCompact(context.Background(), sid, model, activeMsgs, nil, sum, true)
	if cerr != nil || !did {
		t.Fatalf("真快照压缩未成功: did=%v err=%v", did, cerr)
	}

	afterSHA := sepStoredSHAs(t, st, sid)
	changed := 0
	for id, sha := range beforeSHA {
		if got, ok := afterSHA[id]; !ok || got != sha {
			changed++
		}
	}
	afterChars, afterN := sepSendFace(t, st, sid)
	t.Logf("压缩后：DB 行=%d 活动=%d 发送面=%d 字符；原文被改行数=%d", len(afterSHA), afterN, afterChars, changed)
	t.Logf("① 原文逐字节不变：%d/%d 行；② 发送面 %d → %d 字符（-%d），条数 %d → %d",
		len(beforeSHA)-changed, len(beforeSHA), beforeChars, afterChars, beforeChars-afterChars, beforeN, afterN)

	if changed != 0 {
		t.Fatalf("① 真快照上有 %d 行原文被压缩改写", changed)
	}
	if afterChars >= beforeChars {
		t.Fatalf("② 真快照发送面未变短：%d → %d", beforeChars, afterChars)
	}
	full := mustList(t, st, sid)
	for _, m := range full {
		if want, ok := beforeSHA[m.ID]; ok && sepRowSHA(m) != want {
			t.Fatalf("③ 真快照原文读回不一致 #%d", m.ID)
		}
	}
}

func mustList(t *testing.T, st *chat.ChatStore, sid string) []*chat.Message {
	t.Helper()
	msgs, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	return msgs
}

func sepCopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
