package api

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// 端到端判据（2026-11-24 · 设计-主对话树 v0.6 I2）：
// 脑派发 ⇒ **真建出一条 kind=sub 会话，且 parent 指向那条主对话**；三条闸各拒一次。
//
// 为什么必须真建库：这条链的坑全在"库里的 parent 到底写成什么"——
// 用假 hook 只能证明参数透传，证明不了落库形状。
func TestDispatchHookEndToEnd(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开库失败: %v", err)
	}
	defer st.Close()
	installChatDispatchHook(st)

	main, err := st.CreateSessionKind("Nemotron-3.5-Super-VL-120B-A12B", "test", "", "方向A", "Mr2109", "main")
	if err != nil {
		t.Fatalf("建主对话失败: %v", err)
	}

	// 正控：派一路 ⇒ 库里应出现一条 kind=sub、parent=main 的会话
	out, err := chat.ExecuteChatDispatch(map[string]any{
		"_session_id": main.ID, "goal": "调研界面", "slice": "P60-UI",
	})
	if err != nil {
		t.Fatalf("应派成功: %v", err)
	}
	if !strings.Contains(out, "已派出子对话") {
		t.Fatalf("回执不像派发回执: %q", out)
	}
	n, err := st.CountChildSessions(main.ID)
	if err != nil {
		t.Fatalf("数子对话失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("应派出 1 路，实得 %d", n)
	}
	kids, err := st.ListChildSessions(main.ID)
	if err != nil {
		t.Fatalf("列子对话失败: %v", err)
	}
	if len(kids) != 1 || kids[0].Kind != "sub" {
		t.Fatalf("子对话形状不对: %+v", kids)
	}
	// ★ 2026-11-24 实测：子对话 machine 留空 ⇒ 路由器挑到"模型未驻留"的机器 ⇒ 注入 502 白投。
	//   口径：子对话**继承派它的主对话所在机器**。
	if kids[0].Machine != "Mr2109" {
		t.Fatalf("子对话应继承主对话的机器 Mr2109，实得 %q", kids[0].Machine)
	}
	if kids[0].ParentSessionID != main.ID {
		t.Fatalf("子对话 parent 应指向主对话 %s，实得 %q", main.ID, kids[0].ParentSessionID)
	}

	// 闸②：上限 3 路
	for i := 0; i < 2; i++ {
		if _, err := chat.ExecuteChatDispatch(map[string]any{
			"_session_id": main.ID, "goal": "再来一路", "slice": "P60-UI",
		}); err != nil {
			t.Fatalf("第 %d 路应可派: %v", i+2, err)
		}
	}
	// ★ 2026-11-24 语义修正：上限判「同时在飞」，不判历史累计。
	//   ⇒ 历史已 3 路但都没在跑时，第 4 路必须能派（否则主对话“继续派”被自己的账卡死）。
	if _, err := chat.ExecuteChatDispatch(map[string]any{
		"_session_id": main.ID, "goal": "第四路", "slice": "P60-UI",
	}); err != nil {
		t.Fatalf("历史 3 路都已收工 ⇒ 第 4 路应可派，却被拒: %v", err)
	}
	// 真的把 3 路标成在飞 ⇒ 此时必须拒
	all, _ := st.ListChildSessions(main.ID)
	var held []*turnLease
	for _, k := range all[:3] {
		if l, ok := acquireTurnLease(k.ID); ok {
			held = append(held, l)
		}
	}
	if _, err := chat.ExecuteChatDispatch(map[string]any{
		"_session_id": main.ID, "goal": "第五路", "slice": "P60-UI",
	}); err == nil {
		t.Fatal("3 路在飞时应拒派")
	}
	for _, l := range held {
		l.release()
	}

	// 闸①：子对话不能再派子对话
	if _, err := chat.ExecuteChatDispatch(map[string]any{
		"_session_id": kids[0].ID, "goal": "孙对话", "slice": "P60-UI",
	}); err == nil {
		t.Fatal("非主对话（sub）派发应被拒")
	}
}

// 判据（2026-11-24）：派发上限判的是**同时在飞**，不是历史累计。
// 现场：一条主对话派满 3 路后（那 3 路早已收工）再派被拒 ⇒ 主对话“继续派”的能力被自己的账卡死。
func TestDispatchLimitCountsInflightNotHistory(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开库失败: %v", err)
	}
	defer st.Close()
	main, err := st.CreateSessionKind("m", "test", "", "方向", "Mr2109", "main")
	if err != nil {
		t.Fatal(err)
	}
	installChatDispatchHook(st)

	// ① 历史累计超 3，但没有一路在跑 ⇒ 必须照样能派
	for i := 0; i < 5; i++ {
		if _, err := chat.ExecuteChatDispatch(map[string]any{
			"_session_id": main.ID, "goal": "小事一件", "slice": "验收",
		}); err != nil {
			t.Fatalf("第 %d 派被拒（上限不该按历史累计）: %v", i+1, err)
		}
	}

	// ② 让其中 3 路「在跑」⇒ 第 4 派必须拒
	kids, err := st.ListChildSessions(main.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) < 3 {
		t.Fatalf("应至少有 3 路子对话，实得 %d", len(kids))
	}
	var held2 []*turnLease
	for _, k := range kids[:3] {
		if l, ok := acquireTurnLease(k.ID); ok {
			held2 = append(held2, l)
		}
	}
	defer func() {
		for _, l := range held2 {
			l.release()
		}
	}()
	if _, err := chat.ExecuteChatDispatch(map[string]any{
		"_session_id": main.ID, "goal": "再派一路", "slice": "验收",
	}); err == nil {
		t.Fatal("3 路在飞时第 4 派应被拒，却派成功了")
	}
}
