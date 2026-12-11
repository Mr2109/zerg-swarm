package chat

// content_write_guard_test.go — 【压缩·03】「拒写原文」两道闸的判据。
//
// 三格（每格都有正控 + 负控，负控必须真红）：
//
//	① 软闸：GuardOriginalContentWrite 认得出 `UPDATE messages SET content`，
//	   且**不误伤**发送面写点（pruned_content）与布局写点（active/compacted/suspect）。
//	② 硬闸（库层面）：装好触发器的库上，改 assistant / tool 行原文 → 报 `❌ 拒绝回写原文`，
//	   且该行 content 逐字节未变；同样的语句改 pruned_content → 通；用户点编辑（role='user'）→ 通。
//	③ 端到端：压缩（剪枝 + 摘要 + 软归档）在**装好硬闸的库**上整套跑完 ——
//	   它若在中途 UPDATE 了原文，会被触发器当场 ABORT。跑完逐行 sha 不变。
//	   这一格就是「修后同一路径不再 UPDATE 原文」的**动态**证据（不是 grep 出来的）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// gwOpen — 隔离库（绝不碰真机 ~/.zerg-chat/chat.db）
func gwOpen(t *testing.T) *ChatStore {
	t.Helper()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开隔离库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// gwSHA — 一行原文的指纹（逐字段带长度前缀，任何一字节变化都换 sha）。
func gwSHA(m *Message) string {
	h := sha256.New()
	for _, f := range []string{m.Content, m.Reasoning, m.ToolCalls, m.ToolName} {
		fmt.Fprintf(h, "%d:%s|", len(f), f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestGuardSoftRejectsOriginalRewrite(t *testing.T) {
	// 负控（必须拒）：各种写法的原文回写
	mustReject := []string{
		"UPDATE messages SET content = ? WHERE id = ? AND session_id = ?",
		"update messages set content='[旧工具输出已清空以节省上下文]' where id=1",
		"UPDATE messages SET tool_calls = '', content = ? WHERE id = ?", // content 不在首位
		"UPDATE OR REPLACE messages SET content=? WHERE id=?",           // OR REPLACE 也认
		"  update   \"messages\"  set  content = ?  ",                   // 引号表名 + 多空格
	}
	for _, q := range mustReject {
		err := GuardOriginalContentWrite(q)
		if err == nil {
			t.Fatalf("负控失守：这条该被拒却放行了 → %q", q)
		}
		if !strings.Contains(err.Error(), OriginalRewriteRejected) {
			t.Fatalf("拒执报错没带固定串 %q：%v", OriginalRewriteRejected, err)
		}
	}

	// 正控（必须放行）：发送面 / 布局 / 其它表的写点，一条都不许被误伤
	mustAllow := []string{
		"UPDATE messages SET pruned_content = ? WHERE id = ? AND session_id = ?",
		"UPDATE messages SET active = 0, compacted = 1 WHERE id = ? AND session_id = ?",
		"UPDATE messages SET active = 1, compacted = 0 WHERE id = ? AND session_id = ?",
		"UPDATE messages SET suspect = ? WHERE id = ?",
		"INSERT INTO messages(session_id, role, content) VALUES (?, 'user', ?)",
		"UPDATE sessions SET title = ? WHERE id = ?",
		"UPDATE messages SET pruned_content = ? WHERE id = ? AND content LIKE 'x%'", // WHERE 里的 content 不算改写
	}
	for _, q := range mustAllow {
		if err := GuardOriginalContentWrite(q); err != nil {
			t.Fatalf("正控被误伤：这条该放行却拒了 → %q\n%v", q, err)
		}
	}
}

func TestGuardTriggerRefusesOriginalRewrite(t *testing.T) {
	st := gwOpen(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "守卫判据")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	asstID, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "assistant", Content: "原始回答：ZKEEP 原文不许被改",
		Active: true, Timestamp: 1757500000,
	})
	if err != nil {
		t.Fatalf("写 assistant 失败: %v", err)
	}
	toolID, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "tool", ToolName: "zerg", Content: strings.Repeat("工具原文", 100),
		Active: true, Timestamp: 1757500001,
	})
	if err != nil {
		t.Fatalf("写 tool 失败: %v", err)
	}
	userID, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "user", Content: "用户原话",
		Active: true, Timestamp: 1757500002,
	})
	if err != nil {
		t.Fatalf("写 user 失败: %v", err)
	}
	before := map[int64]string{}
	rows, err := st.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	for _, m := range rows {
		before[m.ID] = gwSHA(m)
	}

	// ① 硬闸负控：绕过一切 Go 代码，直接在库上改原文 → 必须被触发器 ABORT
	for _, id := range []int64{asstID, toolID} {
		_, uerr := st.db.Exec("UPDATE messages SET content = '回写偷跑' WHERE id = ?", id)
		if uerr == nil {
			t.Fatalf("硬闸失守：库层面改写 #%d 原文竟然成功", id)
		}
		if !strings.Contains(uerr.Error(), "拒绝回写原文") {
			t.Fatalf("#%d 拒执报错没带固定串：%v", id, uerr)
		}
	}

	// ② 原文逐字节未变（拒执是真的没落盘，不是报错但写进去了）
	rows, err = st.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("二次读消息失败: %v", err)
	}
	for _, m := range rows {
		if want, ok := before[m.ID]; ok && gwSHA(m) != want {
			t.Fatalf("拒执后 #%d 原文被改了（sha 前 %s 后 %s）", m.ID, want[:12], gwSHA(m)[:12])
		}
	}

	// ③ 硬闸正控 a：发送面写点照常可用
	if _, err := st.db.Exec("UPDATE messages SET pruned_content = '[旧工具输出已清空以节省上下文]' WHERE id = ?", toolID); err != nil {
		t.Fatalf("发送面写点被误伤（pruned_content 应放行）：%v", err)
	}
	// ④ 硬闸正控 b：用户点编辑照常可用（唯一例外）
	if err := st.UpdateMessageContent(se.ID, userID, "用户改过的原话"); err != nil {
		t.Fatalf("用户点编辑被误伤（role='user' 应放行）：%v", err)
	}
}

func TestCompactionNeverWritesBackOriginal(t *testing.T) {
	st := gwOpen(t)

	// 先确认硬闸真装在库上（装不上则本格证不了任何事）
	var n int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='trg_guard_original_content'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("守卫触发器未安装：n=%d err=%v", n, err)
	}

	se, err := st.CreateSession("gemma-12B", "desktop", "", "压缩不动原文")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	// 40 条真形态历史，中段夹 8 条大工具结果（>200 rune ⇒ 会被剪枝）
	for i := 0; i < 40; i++ {
		role, tool, content := "user", "", fmt.Sprintf("ZKEEP%02d: %s", i, strings.Repeat("原文证据链", 60))
		if i%2 == 1 {
			role = "assistant"
		}
		if i%5 == 2 {
			role, tool = "tool", "zerg"
			content = fmt.Sprintf("ZKEEP%02d: %s", i, strings.Repeat("工具输出原文", 120))
		}
		if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: role, ToolName: tool, Content: content,
			Active: true, Timestamp: 1757500000 + float64(i)}); err != nil {
			t.Fatalf("写消息失败(i=%d): %v", i, err)
		}
	}

	before := map[int64]string{}
	for _, m := range mustMsgs(t, st, se.ID) {
		before[m.ID] = gwSHA(m)
	}
	sum := func(context.Context, []map[string]any) (string, error) {
		return "ZKEEP 摘要（另起一行存）", nil
	}
	active, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatalf("取活动消息失败: %v", err)
	}
	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", active, nil, sum, true)
	if cerr != nil {
		t.Fatalf("压缩失败（若报 ❌ 拒绝回写原文 ⇒ 压缩路径真在回写原文）: %v", cerr)
	}
	if !did {
		t.Fatalf("40 条长消息应触发压缩")
	}

	// ① 逐行原文 sha 不变（含被剪枝的 tool 行）
	after := map[int64]string{}
	for _, m := range mustMsgs(t, st, se.ID) {
		after[m.ID] = gwSHA(m)
	}
	for id, want := range before {
		got, ok := after[id]
		if !ok {
			t.Fatalf("#%d 压缩后消失（存储面只该新增摘要行）", id)
		}
		if got != want {
			t.Fatalf("#%d 压缩改写了原文：sha 前 %s 后 %s", id, want[:12], got[:12])
		}
	}
	if len(after) != len(before)+1 {
		t.Fatalf("压缩应只新增 1 条摘要行：前 %d 后 %d", len(before), len(after))
	}
	// ② 发送面确实被裁（pruned_content 有值，原文仍在）
	pruned := 0
	for _, m := range mustMsgs(t, st, se.ID) {
		if m.Pruned != "" {
			pruned++
			if !strings.Contains(m.Content, "工具输出原文") {
				t.Fatalf("#%d 发送版落了库但原文没了", m.ID)
			}
		}
	}
	if pruned == 0 {
		t.Fatalf("大工具结果应被剪成发送版（pruned_content 全空）")
	}
	t.Logf("压缩后：原文 %d 行 sha 全等；发送版 %d 条；摘要新增 1 行", len(before), pruned)
}

func mustMsgs(t *testing.T, st *ChatStore, sid string) []*Message {
	t.Helper()
	msgs, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	return msgs
}
