package api

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// rotWireStore — 隔离库（绝不碰真机 ~/.zerg-chat/chat.db）。
func rotWireStore(t *testing.T) *chat.ChatStore {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(dir, "chat.db"))
	t.Setenv("ZERG_STATE_DIR", dir)
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开隔离库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func rotWireSeed(t *testing.T, st *chat.ChatStore, n int) string {
	t.Helper()
	se, err := st.CreateSessionPinned("deepseek-flash", "desktop", "", "T31 接线", "Mr2109")
	if err != nil {
		t.Fatal(err)
	}
	base := float64(time.Now().UnixNano())/1e9 - 100 // 落在过去，标记行才排得到后面
	for i := 0; i < n; i++ {
		role := "assistant"
		if i == 0 {
			role = "user"
		}
		if _, err := st.AddMessage(&chat.Message{
			SessionID: se.ID, Role: role, Timestamp: base + float64(i)/100,
			Content: fmt.Sprintf("第 %d 条\ncmd=go test ./... · rc=0 · reading=ok", i), Active: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return se.ID
}

// 轮次入口接线：阈值内 nil / 超阈值真换 / 建会话失败不切 / 重生成路径不换。
func TestRotateTurn_Wiring(t *testing.T) {
	st := rotWireStore(t)
	sid := rotWireSeed(t, st, 5)
	h := &ChatHandlers{store: st, rotator: chat.NewRotator(st)}

	// ① 阈值内（阈值 1000 > 5）⇒ 不换，零副作用。
	t.Setenv("ZERG_CHAT_ROTATE_AT_MSGS", "1000")
	t.Setenv("ZERG_CHAT_ROTATE_AT_BYTES", "0")
	if rot := h.rotateTurn(sid, false); rot != nil {
		t.Fatalf("阈值内不许换：%+v", rot)
	}
	if list, _ := st.ListSessions(100); len(list) != 1 {
		t.Fatalf("阈值内多出了会话：%d", len(list))
	}

	// ② 超阈值 ⇒ 真换：新会话挂父会话，交接头带【继续】。
	t.Setenv("ZERG_CHAT_ROTATE_AT_MSGS", "4")
	rot := h.rotateTurn(sid, false)
	if rot == nil || rot.To == "" || rot.To == sid {
		t.Fatalf("超阈值必须换：%+v", rot)
	}
	ns, err := st.GetSession(rot.To)
	if err != nil || ns.ParentSessionID != sid || ns.Model != "deepseek-flash" || ns.Machine != "Mr2109" {
		t.Fatalf("新会话没接对：%+v err=%v", ns, err)
	}
	if !strings.Contains(rot.Handoff, "【继续】原目标：") {
		t.Fatalf("交接头缺【继续】：\n%s", rot.Handoff)
	}

	// ③ 负控：建会话失败 ⇒ 返回 nil（调用方就地继续），原会话不动。
	sid2 := rotWireSeed(t, st, 5)
	before, _ := st.ListMessages(sid2)
	h.rotator.CreateSession = func(model, source, parentID, title, machine string) (*chat.Session, error) {
		return nil, errors.New("boom")
	}
	if rot := h.rotateTurn(sid2, false); rot != nil {
		t.Fatalf("建会话失败却切了：%+v", rot)
	}
	after, _ := st.ListMessages(sid2)
	if len(after) != len(before) {
		t.Fatalf("建会话失败却动了原会话：%d → %d 条", len(before), len(after))
	}
	if _, err := st.GetSession(sid2); err != nil {
		t.Fatalf("原会话没了（必须就地继续）: %v", err)
	}

	// ④ 重生成路径（reuse=true）永不换 —— 那条路径要复用既有 user 消息。
	h.rotator = chat.NewRotator(st)
	if rot := h.rotateTurn(sid2, true); rot != nil {
		t.Fatalf("reuse 路径不该换：%+v", rot)
	}
}
