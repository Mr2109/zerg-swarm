package api

// content_write_guard_evidence_test.go — 【压缩·03】真库副本上的读数（只读真库，压缩只在副本上做）。
//
// 与 storage_send_separation_test.go 的区别：那份钉「四面判据」，这份只出**字节级读数** +
// 两道闸的动态证据：
//   ⓪ 副本上守卫触发器在不在（装不上 ⇒ 后面任何结论都不算数）；
//   ① 库层面直接改原文 ⇒ 必须报 `❌ 拒绝回写原文`（硬闸负控）；
//   ② 压缩整套跑完 ⇒ 若路径里还有 UPDATE 原文，触发器会当场 ABORT（硬闸对真实路径的限制）；
//   ③ 真实会话：库里原文总字节 vs 发送面实际字节，压缩前 / 后各一组。
//
// 用法：
//   sqlite3 "file:$HOME/.zerg-chat/chat.db?mode=ro" ".backup '<副本>.db'"
//   ZERG_EVIDENCE_CHAT_DB=<副本>.db go test ./internal/api -run TestContentWriteGuardRealSnapshot -v

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

func evCopy(src, dst string) error {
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

func evRowKey(m *chat.Message) string {
	h := sha256.New()
	for _, f := range []string{m.Content, m.Reasoning, m.ToolCalls, m.ToolName} {
		fmt.Fprintf(h, "%d:%s|", len(f), f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// evBytes — 两个面各自的**字节**读数（不是字符数）。
//
//	存储面 = 全部行（含非 active）的 content 字节和（原文，一个字节都不许少）
//	发送面 = active 行按 historyMsg 的路子渲染后的字节和（有 pruned 发 pruned）
func evBytes(t *testing.T, st *chat.ChatStore, sid string) (storedBytes, sendBytes, storedRows, sendRows int) {
	t.Helper()
	all, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("读全量失败: %v", err)
	}
	for _, m := range all {
		// 原文面 = 正文 + 思考（两列都是模型/用户吐出来的原样；tool_calls/tool_name 在 sha 里另算）
		storedBytes += len(m.Content) + len(m.Reasoning)
		storedRows++
	}
	act, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("读活动失败: %v", err)
	}
	for _, m := range act {
		msg := historyMsg(m)
		if c, ok := msg["content"].(string); ok {
			sendBytes += len(c)
		}
		if rc, ok := msg["reasoning_content"].(string); ok {
			sendBytes += len(rc)
		}
		sendRows++
	}
	return
}

func TestContentWriteGuardRealSnapshot(t *testing.T) {
	src := strings.TrimSpace(os.Getenv("ZERG_EVIDENCE_CHAT_DB"))
	if src == "" {
		t.Skip("未给 ZERG_EVIDENCE_CHAT_DB（真库一致性副本）⇒ 跳过；回归判据见 internal/chat 的 TestGuard*")
	}
	dst := filepath.Join(t.TempDir(), "chat.db")
	if err := evCopy(src, dst); err != nil {
		t.Fatalf("复制副本失败: %v", err)
	}
	t.Setenv("ZERG_CHAT_DB_PATH", dst)
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开副本失败: %v", err)
	}
	defer st.Close()

	// 原始 SQL 连接（同一副本文件）—— 用来看触发器、以及「绕过 Go 代码直接回写」的负控。
	raw, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatalf("打开副本原始连接失败: %v", err)
	}
	defer raw.Close()

	// ⓪ 硬闸在不在
	var trig string
	if err := raw.QueryRow("SELECT name FROM sqlite_master WHERE type='trigger' AND name='trg_guard_original_content'").Scan(&trig); err != nil {
		t.Fatalf("⓪ 守卫触发器没装上：%v（后面的读数都无意义）", err)
	}
	t.Logf("⓪ 副本上守卫触发器：%s", trig)

	// 挑一个「≥24 条活动消息且真会触发压缩」的会话（重的优先）
	var sid, model string
	best := 0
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
			if !chat.ShouldCompactPtr(msgs, se.Model) {
				continue
			}
			if _, b, _, _ := evBytes(t, st, se.ID); b > best {
				best, sid, model = b, se.ID, se.Model
			}
		}
	}
	if sid == "" {
		t.Skip("副本里没有「≥24 条活动消息且会触发压缩」的会话")
	}
	if model == "" {
		model = "gemma-12B"
	}

	// ① 硬闸负控：绕过 Go 代码直接在库上回写原文（取该会话第一条 assistant）
	var aid int64
	var acontent string
	if err := raw.QueryRow("SELECT id, content FROM messages WHERE session_id=? AND role='assistant' ORDER BY id LIMIT 1", sid).
		Scan(&aid, &acontent); err != nil {
		t.Fatalf("取 assistant 行失败: %v", err)
	}
	// 这条 **逐字** 是修前 PruneOldToolResults 的语句（589803300^ chat_message.go:327）——
	// 同一路径的同一句话，今天必须被拒。
	if _, uerr := raw.Exec("UPDATE messages SET content = '[旧工具输出已清空以节省上下文]' WHERE id = ? AND session_id = ?", aid, sid); uerr == nil {
		t.Fatalf("① 硬闸失守：#%d 原文被直接改写成功", aid)
	} else if !strings.Contains(uerr.Error(), "拒绝回写原文") {
		t.Fatalf("① 拒执报错没带固定串：%v", uerr)
	} else {
		t.Logf("① 硬闸负控：`UPDATE messages SET content` 被拒 → %v", uerr)
	}
	var acontentAfter string
	_ = raw.QueryRow("SELECT content FROM messages WHERE id=?", aid).Scan(&acontentAfter)
	if acontentAfter != acontent {
		t.Fatalf("① 拒执后原文仍被改了：#%d", aid)
	}

	// ③ 压缩前字节读数
	before := map[int64]string{}
	for _, m := range mustList(t, st, sid) {
		before[m.ID] = evRowKey(m)
	}
	storedB, sendB, storedN, sendN := evBytes(t, st, sid)
	t.Logf("③ 会话 %s（model=%s）压缩前：原文库 %d 字节 / %d 行 · 发送面 %d 字节 / %d 行 · 被裁 %d 字节（%.1f%%）",
		sid, model, storedB, storedN, sendB, sendN, storedB-sendB, 100*float64(storedB-sendB)/float64(storedB))

	// ② + ③：压缩整套跑完（硬闸在库上 ⇒ 路径里若有 UPDATE 原文会当场 ABORT）
	active, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("取活动消息失败: %v", err)
	}
	sum := func(context.Context, []map[string]any) (string, error) {
		return "实测摘要：中段已归档，原文在库", nil
	}
	did, cerr := st.MaybeCompact(context.Background(), sid, model, active, nil, sum, true)
	if cerr != nil || !did {
		t.Fatalf("② 压缩未成功（若报 ❌ 拒绝回写原文 ⇒ 压缩路径真在回写）: did=%v err=%v", did, cerr)
	}
	_, sendB2, _, sendN2 := evBytes(t, st, sid)
	// 原文库字节只对**压缩前就存在的那批 id** 求和：新插的摘要行不算「原文」，不该进这个读数。
	storedB2 := 0
	for _, m := range mustList(t, st, sid) {
		if _, ok := before[m.ID]; ok {
			storedB2 += len(m.Content) + len(m.Reasoning)
		}
	}
	t.Logf("③ 压缩后：原文库（压缩前那批行）%d 字节 · 发送面 %d 字节 / %d 行（另新增摘要 1 行，不入原文读数）",
		storedB2, sendB2, sendN2)

	// 原文逐字节不变（按行 sha）
	changed := 0
	for _, m := range mustList(t, st, sid) {
		if want, ok := before[m.ID]; ok && evRowKey(m) != want {
			changed++
		}
	}
	if changed != 0 {
		t.Fatalf("③ 原文被改行数 = %d（应为 0）", changed)
	}
	if storedB2 != storedB {
		t.Fatalf("③ 原文库字节数变了：前 %d 后 %d", storedB, storedB2)
	}
	if sendB2 >= sendB {
		t.Fatalf("③ 发送面未变短：前 %d 字节 后 %d 字节", sendB, sendB2)
	}
	t.Logf("②③ 结论：压缩在「硬闸已装」的库上跑完 ⇒ 该路径没有 UPDATE 原文；原文库 %d 字节逐字节不变（%d 行 sha 全等）；发送面 %d → %d 字节（-%d，行 %d → %d）",
		storedB, len(before), sendB, sendB2, sendB-sendB2, sendN, sendN2)
}
