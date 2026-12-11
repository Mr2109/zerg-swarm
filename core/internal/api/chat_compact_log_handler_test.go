// chat_compact_log_handler_test.go —— 压缩·04 只读端点的**真 handler**三态（③ 的服务端一侧）。
//
// 为什么非要有这一格：CLI 侧的桩是「我以为服务端会怎么回」；只有真 handler + 真 store 才钉得住
// 「会话不存在 ⇒ 404（不是空表）」这条 —— 否则「读不到」会被伪装成「没压过」，而那正是审计最忌的。
package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

type cclHTTPEnv struct {
	Items []chat.CompactSnapshot `json:"items"`
	Count int                    `json:"count"`
}

func cclHTTPServer(t *testing.T, st *chat.ChatStore) *httptest.Server {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/api/chat/sessions/{id}/compact-log", NewChatHandlers(st, nil).ChatCompactLogHandler)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func cclHTTPGet(t *testing.T, srv *httptest.Server, sid string) (int, cclHTTPEnv, string) {
	t.Helper()
	resp, err := http.Get(srv.URL + "/api/chat/sessions/" + sid + "/compact-log")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应失败: %v", err)
	}
	var out cclHTTPEnv
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, string(raw)
}

func TestChatCompactLogHandlerThreeStates(t *testing.T) {
	st := openG02Store(t)
	srv := cclHTTPServer(t, st)

	has, err := st.CreateSession("gemma-12B", "desktop", "", "有快照")
	if err != nil {
		t.Fatal(err)
	}
	empty, err := st.CreateSession("gemma-12B", "desktop", "", "没压过")
	if err != nil {
		t.Fatal(err)
	}

	// ① 有 1 行：端点数与字段一字不差
	if err := st.InsertCompactSnapshot(chat.CompactSnapshot{
		SessionID: has.ID, At: 1_800_000_000, TriggerReason: "token_budget",
		PreFingerprint: "fp-abc", PreMessageCount: 30,
		DroppedIDs: []int64{4, 5, 6}, KeptTailFromID: 7, SummaryRowID: 31,
		TokensUsed: 12960, TokensAvail: 2048,
	}); err != nil {
		t.Fatalf("写快照失败: %v", err)
	}
	code, env, raw := cclHTTPGet(t, srv, has.ID)
	if code != http.StatusOK {
		t.Fatalf("有快照应 200，实得 %d：%s", code, raw)
	}
	if env.Count != 1 || len(env.Items) != 1 {
		t.Fatalf("应有 1 行（count=%d · items=%d）：%s", env.Count, len(env.Items), raw)
	}
	got := env.Items[0]
	if got.ID == 0 || got.SummaryRowID != 31 || got.KeptTailFromID != 7 || got.PreFingerprint != "fp-abc" {
		t.Errorf("返回字段不齐：%+v", got)
	}
	if len(got.DroppedIDs) != 3 || got.DroppedIDs[2] != 6 {
		t.Errorf("dropped_ids 丢了：%+v", got.DroppedIDs)
	}

	// ② 有会话、0 行：200 + count 0 + **非 null 的 []**（机器面不许把空表写成 null）
	code, env, raw = cclHTTPGet(t, srv, empty.ID)
	if code != http.StatusOK {
		t.Fatalf("0 行应 200，实得 %d：%s", code, raw)
	}
	if env.Count != 0 || len(env.Items) != 0 {
		t.Fatalf("0 行应空表（count=%d · items=%d）", env.Count, len(env.Items))
	}
	if !strings.Contains(raw, `"items":[]`) {
		t.Errorf("items 必须是 []（不是 null）：%s", raw)
	}

	// ③ 会话不存在：404（**不是** 200 空表）
	code, _, raw = cclHTTPGet(t, srv, "chat_20260101_000000_abcdef")
	if code != http.StatusNotFound {
		t.Fatalf("会话不存在应 404，实得 %d：%s", code, raw)
	}
}

// TestChatCompactLogHandlerRedactInventoryMode — 第二模：`?redact-inventory=1`（压缩·07）。
//
// 钉四条：
//  1. **id 被忽略**：路径里给 `-`（不存在的会话）也必须 200 —— 盘点不针对会话；
//  2. **只出计数**：响应体里不许出现敏感原串（盘点自己不许成为泄漏面）；
//  3. **只数摘要行**：普通消息里的邮箱不进计数；
//  4. **逐类口径**：token/home/email 各 1 处 ⇒ total=3。
func TestChatCompactLogHandlerRedactInventoryMode(t *testing.T) {
	st := openG02Store(t)
	srv := cclHTTPServer(t, st)

	se, err := st.CreateSession("gemma-12B", "desktop", "", "盘点用例")
	if err != nil {
		t.Fatal(err)
	}
	const sha = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	if _, err := st.InsertSummary(se.ID, "【历史摘要】口令 api_key="+sha+" 落在 /Users/ms01/a.go，抄送 ops@zerg.internal", 1_800_000_000); err != nil {
		t.Fatalf("插摘要失败: %v", err)
	}
	if _, err := st.InsertSummary(se.ID, "【历史摘要】压缩阈值 0.6；sha256 "+sha+" 未变", 1_800_000_001); err != nil {
		t.Fatalf("插摘要失败: %v", err)
	}
	// 普通消息（不是摘要）：带同样的敏感串，**不许**计入
	if _, err := st.AddMessage(&chat.Message{
		SessionID: se.ID, Role: "user", Content: "ops@zerg.internal 与 /Users/ms01/a.go 只是正文",
	}); err != nil {
		t.Fatalf("插消息失败: %v", err)
	}

	resp, err := http.Get(srv.URL + "/api/chat/sessions/-/compact-log?redact-inventory=1")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	rawB, _ := io.ReadAll(resp.Body)
	raw := string(rawB)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("盘点应 200（id 必须被忽略），实得 %d：%s", resp.StatusCode, raw)
	}
	for _, leak := range []string{"ms01", "ops@zerg.internal", sha} {
		if strings.Contains(raw, leak) {
			t.Fatalf("响应体泄漏了原文 %q：%s", leak, raw)
		}
	}
	var out struct {
		Scanned   int            `json:"scanned"`
		Sessions  int            `json:"sessions"`
		HitRows   int            `json:"hit_rows"`
		CleanRows int            `json:"clean_rows"`
		Total     int            `json:"total"`
		Hits      map[string]int `json:"hits"`
	}
	if err := json.Unmarshal(rawB, &out); err != nil {
		t.Fatalf("解析失败: %v：%s", err, raw)
	}
	if out.Scanned != 2 || out.Sessions != 1 || out.HitRows != 1 || out.CleanRows != 1 {
		t.Fatalf("读数不对：%+v", out)
	}
	if out.Total != 3 || out.Hits["token"] != 1 || out.Hits["home"] != 1 || out.Hits["email"] != 1 {
		t.Fatalf("逐类读数不对：%+v", out)
	}
}
