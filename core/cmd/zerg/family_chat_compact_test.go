package main

// family_chat_compact_test.go — 【压缩·15】`zerg chat compact` 的四组验收测试（2026-11-05）
//
// 这四组测的是**同一件事的两面**：
//
//	① 干跑零写 —— 计划面跑完，库里的 active/pruned/content 一个字节都不许动；
//	② 真压只动发送面 —— 发送面变短（active 条数↓、发送文本字节↓），
//	   而**原消息的 content 逐字节不变**（用原始 SQL 直接比，不信命令自己的回执）；
//	③ 会话不存在 ⇒ 8（blocked），✗ 不许读成「无需压缩」的假绿；
//	④ 无需压缩 ⇒ 0 且明确提示，✗ 不许假装压过。
//
// 真服务端：用真 `chat.ChatStore`（临时库）+ 真 `api.ChatHandlers` + chi 路由起 httptest，
// 摘要器指向一枚只回固定六段摘要的桩网关 —— 走的是**生产同一条** handler/MaybeCompact 路径。
import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/api"
	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/go-chi/chi/v5"
)

const ccSIDMissing = "chat_20260101_000000_000000"

// ccSetup — 真库 + 真 handler + httptest 主控；返回 store / 会话 id / 库文件路径。
func ccSetup(t *testing.T, n int, model string, body string) (*chat.ChatStore, string, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "chat.db")
	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)
	t.Setenv("ZERG_STATE_DIR", dir)
	// ★ 2026-11-17：ctx 现在有注册表/适配器兜底（gemma-12B 会拿到 131072）⇒ 压缩阈值被抬高，
	// 40 条夹具不再越线。本文件测的是压缩预览逻辑，故显式钉一个小窗口（env 最高档，结果确定）。
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "8192")
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	se, err := st.CreateSession(model, "desktop", "", "compact 测试会话")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}
	for i := 0; i < n; i++ {
		text := body
		if text == "" {
			text = fmt.Sprintf("第 %d 条：%s", i, strings.Repeat("这段是待压缩的旧对话正文，用来把 token 顶过阈值。", 12))
		}
		if _, err := st.AddMessage(&chat.Message{
			SessionID: se.ID, Role: "user", Content: text,
			Active: true, Timestamp: float64(time.Now().Unix()),
		}); err != nil {
			t.Fatalf("写第 %d 条失败：%v", i, err)
		}
	}

	// 摘要桩：只回一条形状合法的六段摘要（MaybeCompact 的摘要面就在这条路上）。
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		sum := "【历史摘要】\n目标：把这条会话的中段旧对话折成一条可用摘要，供后续轮次接着干。\n" +
			"决定：保留首尾保护段，中段只写摘要，不把任何打了指针的版本写回库。\n" +
			"进展：已完成待压缩对话的分段读取与摘要草稿；原文逐条留在 messages.content。\n" +
			"未决：摘要长度、约束保留与发送面剥除三处的口径以今晚三路改动为准。\n" +
			"约束：只影响发送面视图；不动存储面；不新增第二个压缩入口。\n" +
			"下一步：按需复核首尾保护段是否完整，再继续本轮任务。"
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": sum}}}})
		_, _ = w.Write(b)
	}))
	t.Cleanup(gw.Close)

	h := api.NewChatHandlers(st, chat.NewChatInfer(gw.URL, ""))
	mux := chi.NewRouter()
	h.RegisterChatRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("解析 httptest 地址失败：%v", err)
	}
	t.Setenv("ZERG_PORT", u.Port())
	return st, se.ID, dbPath
}

// ccRun — 直打命令函数（与 CLI 派发同一条路）。
func ccRun(t *testing.T, sid string, dryRun, yes bool, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "compact"}, args: []string{sid}, kv: map[string][]string{}}
	inv.dryRun = dryRun
	inv.yes = yes
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatCompact(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// ccDump — 绕过命令、直接读原始表：id → {content, pruned, active}。
func ccDump(t *testing.T, dbPath string) map[string]map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("直连测试库失败：%v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, content, COALESCE(pruned_content,''), active, compacted FROM messages`)
	if err != nil {
		t.Fatalf("读 messages 失败：%v", err)
	}
	defer rows.Close()
	out := map[string]map[string]string{}
	for rows.Next() {
		var id int64
		var content, pruned string
		var active, compacted int
		if err := rows.Scan(&id, &content, &pruned, &active, &compacted); err != nil {
			t.Fatalf("扫行失败：%v", err)
		}
		out[strconv.FormatInt(id, 10)] = map[string]string{
			"content": content, "pruned": pruned,
			"active": strconv.Itoa(active), "compacted": strconv.Itoa(compacted),
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历 messages 失败：%v", err)
	}
	return out
}

func ccEqual(t *testing.T, a, b map[string]map[string]string) {
	t.Helper()
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if !bytes.Equal(ja, jb) {
		t.Fatalf("库内状态不一致（干跑本应零写）\n before=%s\n after =%s", ja, jb)
	}
}

// ① 干跑零写：计划件照出，库里 active/pruned/content 一个字节不动。
func TestChatCompactDryRunZeroWrite(t *testing.T) {
	_, sid, dbPath := ccSetup(t, 40, "gemma-12B", "")
	before := ccDump(t, dbPath)

	rc, out, errOut := ccRun(t, sid, true, false, nil)
	if rc != 0 {
		t.Fatalf("干跑应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	t.Logf("干跑读数：%s", strings.TrimSpace(out))
	if !strings.Contains(out, "预计压到") || !strings.Contains(out, "释放 ≈") {
		t.Fatalf("干跑人面应报「原 N 条 / 预计压到 M 条 / 释放 ≈ T tokens」，实得：%q", out)
	}
	if strings.Contains(out, "无需压缩") {
		t.Fatalf("40 条长正文应判为可压，实得：%q", out)
	}
	ccEqual(t, before, ccDump(t, dbPath))
}

// ② 真压：发送面变短（active 条数↓ + 发送文本字节↓），原消息 content 逐字节不变。
func TestChatCompactYesOnlyTouchesSendFace(t *testing.T) {
	st, sid, dbPath := ccSetup(t, 40, "gemma-12B", "")
	before := ccDump(t, dbPath)
	sendBefore := ccSendFace(t, st, sid)

	rc, out, errOut := ccRun(t, sid, false, true, nil)
	if rc != 0 {
		t.Fatalf("真压应 rc=0，实得 %d\nstdout=%s\nstderr=%s", rc, out, errOut)
	}
	if !strings.Contains(errOut, "原文逐字节未动") {
		t.Fatalf("真压后应打抽检结论，实得 stderr=%q", errOut)
	}
	sendAfter := ccSendFace(t, st, sid)
	t.Logf("发送面：%d 条/%d 字节 → %d 条/%d 字节；人面=%s stderr=%s",
		sendBefore.count, sendBefore.bytes, sendAfter.count, sendAfter.bytes, strings.TrimSpace(out), strings.TrimSpace(errOut))
	if sendAfter.count >= sendBefore.count {
		t.Fatalf("发送面条数没变短：%d → %d", sendBefore.count, sendAfter.count)
	}
	if sendAfter.bytes >= sendBefore.bytes {
		t.Fatalf("发送面字节没变短：%d → %d", sendBefore.bytes, sendAfter.bytes)
	}

	after := ccDump(t, dbPath)
	for id, b := range before {
		a, ok := after[id]
		if !ok {
			t.Fatalf("原消息 #%s 被删除了（压缩只许软归档）", id)
		}
		if a["content"] != b["content"] {
			t.Fatalf("原消息 #%s 的 content 被改写（存储面不该动）\n before=%q\n after =%q", id, b["content"], a["content"])
		}
	}
}

// ③ 会话不存在 ⇒ 8。
func TestChatCompactSessionNotFound(t *testing.T) {
	_, _, _ = ccSetup(t, 8, "gemma-12B", "短句")
	rc, out, errOut := ccRun(t, ccSIDMissing, true, false, nil)
	if rc != 8 {
		t.Fatalf("会话不存在应 rc=8，实得 %d\nstdout=%s\nstderr=%s", rc, out, errOut)
	}
}

// ④ 无需压缩 ⇒ 0 且明确提示（干跑与真压两档都要说清楚）。
func TestChatCompactNothingToDo(t *testing.T) {
	_, sid, dbPath := ccSetup(t, 8, "gemma-12B", "短句")
	before := ccDump(t, dbPath)

	rc, out, errOut := ccRun(t, sid, true, false, nil)
	if rc != 0 {
		t.Fatalf("无需压缩应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	if !strings.Contains(out, "无需压缩") {
		t.Fatalf("应明确提示无需压缩，实得：%q", out)
	}
	ccEqual(t, before, ccDump(t, dbPath))

	rc, out, errOut = ccRun(t, sid, false, true, nil)
	if rc != 0 {
		t.Fatalf("真压档下「无需压缩」也应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	if !strings.Contains(out, "无需压缩") {
		t.Fatalf("真压档应明确提示无需压缩，实得：%q", out)
	}
}

// 缺 --yes（也没 --dry-run）⇒ 2：fail-closed，✗ 不拿「啥都没说」当默许真写。
func TestChatCompactYesRequired(t *testing.T) {
	_, sid, dbPath := ccSetup(t, 40, "gemma-12B", "")
	before := ccDump(t, dbPath)
	rc, _, errOut := ccRun(t, sid, false, false, nil)
	if rc != 2 {
		t.Fatalf("缺 --yes 应 rc=2，实得 %d\nstderr=%s", rc, errOut)
	}
	ccEqual(t, before, ccDump(t, dbPath))
}

type ccFace struct {
	count int
	bytes int
}

// ccSendFace — 发送面（active 消息里 pruned 优先于 content，与 historyMsg 同口径）。
func ccSendFace(t *testing.T, st *chat.ChatStore, sid string) ccFace {
	t.Helper()
	msgs, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("读 active 消息失败：%v", err)
	}
	f := ccFace{count: len(msgs)}
	for _, m := range msgs {
		if m.Pruned != "" {
			f.bytes += len(m.Pruned)
		} else {
			f.bytes += len(m.Content)
		}
	}
	return f
}
