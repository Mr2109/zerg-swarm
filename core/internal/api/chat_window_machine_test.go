// chat_window_machine_test.go —— 窗口端点必须回报**会话钉机**（`machine`）。
//
// 为什么有这一格：`chat show --window <mid> --json machine` 的 `machine` 取自窗口回包；
// 窗口端点原先只回一块渲染正文（`text`）⇒ 钉了机的会话在窗口档那一格恒空（「说空其实有」）。
// 本格钉住：回包里 `machine` 与 `sessions.machine` 逐字相同；不钉机 ⇒ 空串（键在，✗ 不写 null）。
package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// winMachineGet —— 经 chi 路由真打一次窗口端点（`chi.URLParam` 只在路由上下文里取值）。
func winMachineGet(t *testing.T, h *ChatHandlers, sid string) map[string]any {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/api/chat/sessions/{id}/window", h.ChatWindowHandler)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/chat/sessions/" + sid + "/window?around_id=1&limit=5")
	if err != nil {
		t.Fatalf("打窗口端点失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("窗口端点 rc=%d（want 200）", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("窗口回包不是合法 JSON: %v", err)
	}
	return out
}

// TestChatWindowHandlerReportsMachine —— ① 钉了机 ⇒ 回包 `machine` 逐字等于库里的值。
func TestChatWindowHandlerReportsMachine(t *testing.T) {
	st := rotWireStore(t)
	sid := rotWireSeed(t, st, 3) // 建会话时钉的就是 Mr2109
	se, err := st.GetSession(sid)
	if err != nil || se == nil {
		t.Fatalf("回读会话失败: %v", err)
	}
	if se.Machine != "Mr2109" {
		t.Fatalf("夹具会话 machine = %q（want Mr2109）", se.Machine)
	}
	got, ok := winMachineGet(t, &ChatHandlers{store: st}, sid)["machine"]
	if !ok {
		t.Fatalf("窗口回包**没有 machine 键**（钉了机却说不出钉在哪台）· 回包=%v", winMachineGet(t, &ChatHandlers{store: st}, sid))
	}
	if s, _ := got.(string); s != se.Machine {
		t.Fatalf("窗口回包 machine = %q，库里是 %q（两处各说一套）", got, se.Machine)
	}
}

// TestChatWindowHandlerMachineEmptyWhenUnpinned —— ② 不钉机 ⇒ 键在、值空串。
func TestChatWindowHandlerMachineEmptyWhenUnpinned(t *testing.T) {
	st := rotWireStore(t)
	se, err := st.CreateSession("", "cli", "", "不钉机")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMessage(&chat.Message{SessionID: se.ID, Role: "user", Content: "正文", Active: true}); err != nil {
		t.Fatal(err)
	}
	got, ok := winMachineGet(t, &ChatHandlers{store: st}, se.ID)["machine"]
	if !ok {
		t.Fatalf("窗口回包**没有 machine 键**（未钉机也得给空串）")
	}
	if s, _ := got.(string); s != "" {
		t.Fatalf("未钉机的会话 machine = %q（want 空串）", got)
	}
}
