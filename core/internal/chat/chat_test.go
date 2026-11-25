package chat

import (
	dbsql "database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestChatCompact — 压缩布局与阈值（C4a · 2026-10-25 触发口径改 ctx×50%）
func TestChatCompact(t *testing.T) {
	// 构造 40 条长消息（每条 ~500 token——超 gemma-12B 的 4096 触发阈值）
	msgs := make([]Message, 40)
	longContent := strings.Repeat("这是一段比较长的对话内容用于触发上下文压缩阈值测试。", 20)
	for i := range msgs {
		msgs[i] = Message{ID: int64(i + 1), Role: "user", Content: longContent, Active: true}
	}
	if !ShouldCompact(msgs, "gemma-12B") {
		t.Fatal("40 条消息应触发压缩")
	}
	sumSrc, ids := CompactMessages(msgs)
	if len(sumSrc) != 40-CompactProtectFirstN-CompactProtectLastN {
		t.Fatalf("中间段数量错误: %d（期望 %d）", len(sumSrc), 40-CompactProtectFirstN-CompactProtectLastN)
	}
	if len(ids) != len(sumSrc) {
		t.Fatal("ids 与摘要源数量不一致")
	}
	// 小会话不压缩
	small := make([]Message, 10)
	for i := range small {
		small[i] = Message{ID: int64(i + 1), Content: "x"}
	}
	if ShouldCompact(small, "gemma-12B") {
		t.Fatal("10 条消息不应触发压缩")
	}
}

// TestCompactTriggerTokens — P4-39 三档阈值（压缩·02 后 = 降级路径：可用窗口 × 50%）
func TestCompactTriggerTokens(t *testing.T) {
	// 不带参 = 降级路径：system 取保守下限 5,120；tools 取真工具面；out/余量按 ctx 取真值。
	// ★ 2026-11-24：本用例要用「小窗口」夹具（gemma-12B=8192），必须**自己注册**。
	//   原来靠 chat_abatch_test.go 里那条用例的副作用 ⇒ 单跑本用例时注册不存在，
	//   ctx 掉到适配器镜像 131072，判据假红（用例之间不许有隐式顺序依赖）。
	RegisterModelCtx("gemma-12B", 8192)
	tools := estimateTokens(CompactFixedOverheadToolsJSON())
	cases := []struct {
		model string
		ctx   int
	}{
		{"example-35b-v2", 262144},
		// ★ 2026-11-24：按部署注册表（~/agent/agent_models.yaml 的 `-c 262144`）纠正，
		//   旧值 32768 是过期部署残留（窗口记小 ⇒ 压缩过早触发）。
		{"Qwen3.8-27B", 262144},
		{"gemma-12B", 8192},
		{"unknown-model", 262144}, // 未注册 ⇒ 默认 262144（带 ⚠️）
	}
	for _, c := range cases {
		ctx, _ := compactCtxFor(c.model)
		if ctx != c.ctx {
			t.Fatalf("%s: ctx %d（期望 %d）", c.model, ctx, c.ctx)
		}
		want := wantThreshold(c.ctx, CompactUnknownSystemFloor, tools)
		if got := CompactTriggerTokens(c.model); got != want {
			t.Errorf("%s: 阈值 %d（期望 %d）", c.model, got, want)
		}
		// 压缩·02 的验收位：新阈值必须严格小于旧口径 ctx×50%
		if old := c.ctx / 2; CompactTriggerTokens(c.model) >= old {
			t.Errorf("%s: 新阈值 %d 未小于旧口径 %d", c.model, CompactTriggerTokens(c.model), old)
		}
	}
}

// TestChatStore — C1 验收：建会话→发消息→读消息→搜索→清理
func TestChatStore(t *testing.T) {
	// ★ 每趟一枚私有临时目录：✗ 不用 `os.TempDir()/zerg-chat-test` 这种**固定名** ——
	//   并发的另一路（门禁 12 路分片 / 人同时手跑整包）会对同一路径 RemoveAll ＋ 重建，
	//   本路随后就在空目录或半成品上判读数（假红与假绿同源）。t.TempDir 由 testing 兜底清理。
	// ★ 用 t.Setenv：t.Cleanup 会精确还原「原值 / 原本不存在」，裸 os.Setenv 不还原
	//   ⇒ 同包后跑的用例读到本用例的 ZERG_CHAT_DIR（整包跑红、单跑绿的老病根）。
	dir := t.TempDir()
	t.Setenv("ZERG_CHAT_DIR", dir)

	// 直接测 store（OpenChatStore 用固定路径——这里手动构造）
	db, err := openTestStore(dir)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	defer db.Close()

	// 1. 建会话
	se, err := db.CreateSession("example-35b-v2", "desktop", "", "")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	if se.ID == "" {
		t.Fatal("会话 id 为空")
	}

	// 2. 发消息（user + assistant 含 reasoning）
	uid, err := db.AddMessage(&Message{
		SessionID: se.ID, Role: "user", Content: "你好", Active: true, Timestamp: now(),
	})
	if err != nil {
		t.Fatalf("写用户消息失败: %v", err)
	}
	if uid == 0 {
		t.Fatal("消息 id 为 0")
	}
	_, err = db.AddMessage(&Message{
		SessionID: se.ID, Role: "assistant", Content: "你好！", Reasoning: "用户打招呼", Active: true, Timestamp: now(),
	})
	if err != nil {
		t.Fatalf("写助手消息失败: %v", err)
	}

	// 3. 读消息
	msgs, err := db.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("消息数应为 2，实际 %d", len(msgs))
	}
	if msgs[1].Reasoning != "用户打招呼" {
		t.Fatalf("reasoning 分离存储失败: %q", msgs[1].Reasoning)
	}

	// 4. 会话活动更新（token 统计）
	if err := db.TouchSession(se.ID, 100, 50, 30); err != nil {
		t.Fatalf("活动更新失败: %v", err)
	}
	se2, _ := db.GetSession(se.ID)
	if se2.InputTokens != 100 || se2.OutputTokens != 50 || se2.ReasoningTokens != 30 {
		t.Fatalf("token 统计失败: %+v", se2)
	}

	// 5. 搜索（FTS5）
	res, err := db.SearchMessages("你好", 10)
	if err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	if len(res) == 0 {
		t.Fatal("搜索无结果")
	}

	// 6. 会话列表
	list, err := db.ListSessions(10)
	if err != nil || len(list) != 1 {
		t.Fatalf("会话列表失败: %v (n=%d)", err, len(list))
	}

	// 7. 90 天清理（构造过期会话——先写消息再改旧时间，否则 TouchSession 会刷新活动）
	oldID := "chat_old"
	_, err = db.db.Exec("INSERT INTO sessions(id, created_at, last_activity_at) VALUES (?, 1, 1)", oldID)
	if err != nil {
		t.Fatalf("插旧会话失败: %v", err)
	}
	_, err = db.AddMessage(&Message{SessionID: oldID, Role: "user", Content: "旧", Active: true, Timestamp: 1})
	if err != nil {
		t.Fatalf("插旧消息失败: %v", err)
	}
	// 改回旧活动时间（模拟 90 天前）
	_, err = db.db.Exec("UPDATE sessions SET last_activity_at = 1 WHERE id = ?", oldID)
	if err != nil {
		t.Fatalf("改旧时间失败: %v", err)
	}
	n, err := db.DeleteOldSessions(float64(time.Now().Unix()) - 100)
	if err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("应清 1 个过期会话，实际 %d", n)
	}
	// 旧会话消息也删了
	oldMsgs, _ := db.ListMessages(oldID)
	if len(oldMsgs) != 0 {
		t.Fatal("旧会话消息未删干净")
	}

	// 8. 硬删会话
	if err := db.DeleteSession(se.ID); err != nil {
		t.Fatalf("删会话失败: %v", err)
	}
	if _, err := db.GetSession(se.ID); err == nil {
		t.Fatal("删除后会话仍存在")
	}

	t.Log("C1 全部验收通过 ✅")
}

// openTestStore — 用指定目录打开测试 store（绕过固定路径）
func openTestStore(dir string) (*ChatStore, error) {
	path := filepath.Join(dir, "chat.db")
	db, err := openRaw(path)
	if err != nil {
		return nil, err
	}
	s := &ChatStore{db: db}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// openRaw — 打开 sqlite（WAL 模式）
func openRaw(path string) (*dbsql.DB, error) {
	db, err := dbsql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// TestParseToolArgs — P4-34 双重转义 arguments 解析
func TestParseToolArgs(t *testing.T) {
	// 正常单层 JSON
	got := parseToolArgs(`{"command":"ls -la"}`)
	if got["command"] != "ls -la" {
		t.Errorf("单层解析失败: %v", got)
	}
	// 双重转义（llama-server 流式——arguments 带字面反斜杠 \"——实测真实格式）
	got2 := parseToolArgs(`{\"command\":\"ls -la\"}`)
	if got2["command"] != "ls -la" {
		t.Errorf("双重转义解析失败: %v", got2)
	}
	// 空参数
	got3 := parseToolArgs("")
	if len(got3) != 0 {
		t.Errorf("空参数应返回空 map: %v", got3)
	}
}

// TestParseXMLToolCalls — P4-45 example-35b-v2 XML 工具调用解析（训练格式——适配器原则）
func TestParseXMLToolCalls(t *testing.T) {
	// 单工具
	xml1 := `<tool_call>
<function=bash>
<parameter=command>
ls -la /tmp
</parameter>
</function>
</tool_call>`
	calls := parseXMLToolCalls(xml1)
	if len(calls) != 1 {
		t.Fatalf("单工具解析失败: %d（期望 1）", len(calls))
	}
	if calls[0].Name != "bash" {
		t.Errorf("工具名错误: %s", calls[0].Name)
	}
	cmd, _ := calls[0].Args["command"].(string)
	if !strings.Contains(cmd, "ls -la") {
		t.Errorf("command 提取错误: %q", cmd)
	}
	// 多工具（工具调用前有思考文字）
	xml2 := `我先看一下目录。
<tool_call>
<function=ls>
<parameter=path>
core
</parameter>
</function>
</tool_call>
然后继续。`
	calls2 := parseXMLToolCalls(xml2)
	if len(calls2) != 1 || calls2[0].Name != "ls" {
		t.Fatalf("多工具/带文字解析失败: %d", len(calls2))
	}
	// strip 测试
	stripped := stripXMLToolCalls(xml2)
	if strings.Contains(stripped, "<tool_call>") {
		t.Errorf("strip 未清除 XML: %q", stripped)
	}
	if !strings.Contains(stripped, "我先看一下目录") {
		t.Errorf("strip 丢失正文: %q", stripped)
	}
}

// TestChatStoreConcurrentWritersDoNotBusy —— **多任务并行**的存储面牙（2026-10-17 本枚）：
// 两条任务线同时写同一个对话库（建会话 / 写消息）⇒ 一条都不许 `SQLITE_BUSY`。
//
// 变异（必红）：把 `chatDSN` 换回裸 `path`（不挂 `busy_timeout`）⇒ WAL 只允许一个写者，
// 第二个写者**立刻**拿到 `database is locked (5)` ⇒ 下面 errs 非空、用例当场红。
// 实测：修前 `zerg chat ask` 两路并发 3/3 复现 500 `SQLITE_BUSY`（建会话与写消息各一次）。
func TestChatStoreConcurrentWritersDoNotBusy(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	store, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开对话库失败：%v", err)
	}
	defer store.Close()

	// 两条任务线各建一个会话 —— 并发写同一张 sessions 表。
	type res struct {
		id  string
		err error
	}
	outs := make([]res, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			se, err := store.CreateSession("test-model", "test", "", "")
			if err != nil {
				outs[i].err = err
				return
			}
			// 再并发写消息（第二个写面）
			if _, err := store.AddMessage(&Message{
				SessionID: se.ID, Role: "assistant", Content: "并发写", Model: "test-model",
				Active: true, Timestamp: float64(time.Now().Unix()),
			}); err != nil {
				outs[i].err = err
				return
			}
			outs[i].id = se.ID
		}(i)
	}
	wg.Wait()
	for i, o := range outs {
		if o.err != nil {
			t.Fatalf("第 %d 路并发写撞锁（缺 busy_timeout ⇒ 多任务并行必有一条 500）：%v", i+1, o.err)
		}
		if o.id == "" {
			t.Fatalf("第 %d 路没建出会话", i+1)
		}
	}
	if outs[0].id == outs[1].id {
		t.Fatalf("两路会话 id 相同：%q", outs[0].id)
	}
}
