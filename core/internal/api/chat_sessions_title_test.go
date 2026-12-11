// chat_sessions_title_test.go — 数据契约：会话列表必须带 title（侧栏看不见别名＝接口丢了字段）
package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// TestListSessionsCarriesTitle 钉住三条判据：
// 1. 隔离库建会话，标题 "R3Z"
// 2. 列表处理器响应 JSON 里该会话 title == "R3Z"（不是空串）
// 3. 标题为空的会话 ⇒ title 字段缺或空串，不许填假值
func TestListSessionsCarriesTitle(t *testing.T) {
	// 隔离库（绝不碰真机 ~/.zerg-chat/chat.db）
	dir := t.TempDir()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(dir, "chat.db"))
	t.Setenv("ZERG_STATE_DIR", dir)
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开隔离库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	// 建两个会话：一个有标题 "R3Z"，一个无标题
	se1, err := st.CreateSessionPinned("deepseek-flash", "desktop", "", "R3Z", "Mr2109")
	if err != nil {
		t.Fatalf("建会话1失败: %v", err)
	}
	se2, err := st.CreateSessionPinned("deepseek-flash", "desktop", "", "", "Mr2109")
	if err != nil {
		t.Fatalf("建会话2失败: %v", err)
	}

	// 直接调 handler（绕开 auth 中间件）
	h := &ChatHandlers{store: st}
	req := httptest.NewRequest("GET", "/api/chat/sessions", nil)
	w := httptest.NewRecorder()
	h.ListSessions(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("ListSessions 返回 %d，期望 200", w.Code)
	}

	var resp struct {
		Sessions []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	// 判据 2：有标题的会话 ⇒ title == "R3Z"
	found1 := false
	for _, s := range resp.Sessions {
		if s.ID == se1.ID {
			found1 = true
			if s.Title != "R3Z" {
				t.Errorf("会话 %s 的 title = %q，期望 \"R3Z\"", se1.ID, s.Title)
			}
		}
	}
	if !found1 {
		t.Errorf("列表里找不到会话 %s", se1.ID)
	}

	// 判据 3：无标题的会话 ⇒ title 缺或空串，不许填假值
	found2 := false
	for _, s := range resp.Sessions {
		if s.ID == se2.ID {
			found2 = true
			if s.Title != "" {
				t.Errorf("会话 %s 的 title = %q，期望空串（不许填假值）", se2.ID, s.Title)
			}
		}
	}
	if !found2 {
		t.Errorf("列表里找不到会话 %s", se2.ID)
	}
}
