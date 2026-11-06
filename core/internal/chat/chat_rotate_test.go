package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ─────────── P95 会话自动换血（task-1793899372328337000）用例 ───────────
//
// 五条判据各一例：
//   A 阈值内零副作用（★ 硬约束「不得改变现有单会话行为」）
//   B 真换血：新会话同 model/machine + 交接头全文有来源 + 旧会话末尾一行 + 审计行
//   C 负控：建会话失败 ⇒ **不切**、就地继续、审计 result=failed
//   D 幂等：同一会话只换一次（客户端还拿旧 id 时不许每轮再开一个）
//   E 边界：读数 == 阈值 ⇒ 不换（严格大于才换）

func rotStore(t *testing.T) *ChatStore {
	t.Helper()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开隔离库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func rotSeedSession(t *testing.T, st *ChatStore) string {
	t.Helper()
	se, err := st.CreateSessionPinned("deepseek-flash", "desktop", "", "T31 换血", "Mr2109")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	return se.ID
}

// rotSeedMsgs — 5 条消息：含两条 `cmd=/rc=/reading=` 证据行 + 末轮末行（原样交接用）。
func rotSeedMsgs(t *testing.T, st *ChatStore, sid string) {
	t.Helper()
	body := []struct{ role, text string }{
		{"user", "把 T31 会话换血做完：阈值触发 + 结构交接 + 失败不切 + 审计"},
		{"assistant", "先跑一遍现状核验。\ncmd=go test -C core ./internal/chat · rc=1 · reading=FAIL TestRotate\n下一步：补实现"},
		{"user", "继续"},
		{"assistant", "补完再核验。\ncmd=go build ./... · rc=0 · reading=ok\n下一步：跑齐五条判据"},
		{"assistant", "收尾。"},
	}
	base := float64(time.Now().UnixNano()) / 1e9
	for i, m := range body {
		if _, err := st.AddMessage(&Message{
			SessionID: sid, Role: m.role, Content: m.text, Active: true,
			Timestamp: base + float64(i)/1000,
		}); err != nil {
			t.Fatalf("写消息 %d 失败: %v", i, err)
		}
	}
}

// rotAuditLines — 读换血审计账（最后一行给断言用）。
func rotAuditLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读换血审计失败: %v", err)
	}
	var out []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("审计行不是 JSON（%q）: %v", ln, err)
		}
		out = append(out, m)
	}
	return out
}

// A —— 阈值内零副作用：不建会话、不写消息、不落审计。
func TestRotate_BelowThresholdNoSideEffect(t *testing.T) {
	st := rotStore(t)
	sid := rotSeedSession(t, st)
	rotSeedMsgs(t, st, sid)
	beforeMsgs, beforeBytes, _ := st.Footprint(sid)

	r := NewRotator(st)
	auditPath := filepath.Join(t.TempDir(), "rotate_audit.jsonl")
	r.AuditPath = func() string { return auditPath }

	rot, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: 200, MaxBytes: 4 << 20})
	if err != nil || rot != nil {
		t.Fatalf("阈值内不许换血：rot=%v err=%v", rot, err)
	}
	afterMsgs, afterBytes, _ := st.Footprint(sid)
	if afterMsgs != beforeMsgs || afterBytes != beforeBytes {
		t.Fatalf("阈值内改了会话：之前 %d/%d 之后 %d/%d", beforeMsgs, beforeBytes, afterMsgs, afterBytes)
	}
	if n := len(rotSessions(t, st)); n != 1 {
		t.Fatalf("阈值内多出了会话：共 %d 个", n)
	}
	if _, err := os.Stat(auditPath); !os.IsNotExist(err) {
		t.Fatalf("阈值内落了审计行（应当零副作用）：%v", err)
	}
}

// E —— 读数「等于」阈值不换（严格大于才换）。
func TestRotate_EqualThresholdDoesNotRotate(t *testing.T) {
	st := rotStore(t)
	sid := rotSeedSession(t, st)
	rotSeedMsgs(t, st, sid)
	msgs, bytes, _ := st.Footprint(sid)

	r := NewRotator(st)
	r.AuditPath = func() string { return filepath.Join(t.TempDir(), "a.jsonl") }
	if rot, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: msgs, MaxBytes: bytes}); rot != nil || err != nil {
		t.Fatalf("等于阈值不该换：rot=%v err=%v", rot, err)
	}
	// 两条轴各自 +1 才换（此处只验 msgs 轴：bytes 轴关掉）
	if rot, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: msgs, MaxBytes: 0}); rot != nil || err != nil {
		t.Fatalf("msgs 等于阈值不该换：rot=%v err=%v", rot, err)
	}
}

// B —— 真换血：同 model/machine、交接头有来源、旧会话末尾一行、审计行齐全。
func TestRotate_RealRotation(t *testing.T) {
	st := rotStore(t)
	sid := rotSeedSession(t, st)
	rotSeedMsgs(t, st, sid)

	// 关键件的唯一来源：写审计账（session 列 = 本会话）。
	dir := t.TempDir()
	code := filepath.Join(dir, "rotate_probe.go")
	if err := os.WriteFile(code, []byte("package x\n\nfunc a() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editAudit := filepath.Join(dir, "edit_audit.jsonl")
	line := fmt.Sprintf(`{"at":"2026-11-06T07:00:00Z","event":"fs_file_written","session":%q,"fs_path":%q}`+"\n", sid, code)
	if err := os.WriteFile(editAudit, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewRotator(st)
	auditPath := filepath.Join(dir, "chat_rotate_audit.jsonl")
	r.AuditPath = func() string { return auditPath }
	r.EditAuditPath = func() string { return editAudit }

	rot, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: 4, MaxBytes: 0})
	if err != nil || rot == nil {
		t.Fatalf("应当换血：rot=%v err=%v", rot, err)
	}

	// 新会话：同 model / 同 machine / 父会话 = 旧会话。
	ns, err := st.GetSession(rot.To)
	if err != nil {
		t.Fatalf("新会话读不到: %v", err)
	}
	if ns.Model != "deepseek-flash" || ns.Machine != "Mr2109" {
		t.Fatalf("新会话没继承 model/machine：%+v", ns)
	}
	if ns.ParentSessionID != sid {
		t.Fatalf("新会话没挂父会话：%q", ns.ParentSessionID)
	}

	// 交接头：结构齐 + 每格有来源（证据原文 / 审计路径 / 件:行 / 原目标）。
	nmsgs, _ := st.ListMessages(rot.To)
	if len(nmsgs) == 0 {
		t.Fatal("新会话没有首条消息")
	}
	h := nmsgs[0].Content
	for _, want := range []string{
		"【自动换血交接】", "✔ 已完成", "✗ 未完成", "关键件:行", "下一步：", "【继续】原目标：",
		"cmd=go test -C core ./internal/chat · rc=1 · reading=FAIL TestRotate",
		"cmd=go build ./... · rc=0 · reading=ok",
	} {
		if !strings.Contains(h, want) {
			t.Fatalf("交接头缺 %q：\n%s", want, h)
		}
	}
	if !strings.Contains(h, "原目标：把 T31 会话换血做完") {
		t.Fatalf("交接头没带上原目标：\n%s", h)
	}
	if !strings.Contains(h, "末轮状态：收尾。") {
		t.Fatalf("交接头没带末轮状态：\n%s", h)
	}
	if !strings.Contains(h, code+":3 行") {
		t.Fatalf("交接头关键件没带「件:行」（现读盘上 3 行）：\n%s", h)
	}

	// 旧会话末尾一行（Active=false ⇒ 永不进上下文）。
	old, _ := st.ListMessages(sid)
	last := old[len(old)-1]
	if !strings.HasPrefix(last.Content, RotateMarkerPrefix) || !strings.Contains(last.Content, rot.To) {
		t.Fatalf("旧会话末尾没落标记：%q", last.Content)
	}
	if last.Active {
		t.Fatal("标记行不该是 active（会污染上下文）")
	}
	if !st.AlreadyRotated(sid) {
		t.Fatal("AlreadyRotated 没认出标记")
	}

	// 审计行：旧 id / 新 id / 触发原因 / 阈值读数。
	lines := rotAuditLines(t, auditPath)
	if len(lines) != 1 {
		t.Fatalf("审计行数不唯一：%d", len(lines))
	}
	a := lines[0]
	if a["from_session_id"] != sid || a["to_session_id"] != rot.To || a["result"] != "ok" {
		t.Fatalf("审计行字段不对：%+v", a)
	}
	if a["reason"] != "msgs 5 > 4" {
		t.Fatalf("触发原因不对：%v", a["reason"])
	}
	if a["msgs"].(float64) != 5 || a["limit_msgs"].(float64) != 4 {
		t.Fatalf("阈值读数不对：%+v", a)
	}
}

// C —— 负控：建会话失败 ⇒ 不切、就地继续、审计 result=failed。
func TestRotate_CreateFailsNoSwitch(t *testing.T) {
	st := rotStore(t)
	sid := rotSeedSession(t, st)
	rotSeedMsgs(t, st, sid)
	beforeMsgs, beforeBytes, _ := st.Footprint(sid)

	r := NewRotator(st)
	auditPath := filepath.Join(t.TempDir(), "rotate_audit.jsonl")
	r.AuditPath = func() string { return auditPath }
	r.CreateSession = func(model, source, parentID, title, machine string) (*Session, error) {
		return nil, errors.New("boom: 建会话失败")
	}

	rot, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: 4, MaxBytes: 0})
	if rot != nil || err == nil {
		t.Fatalf("建会话失败时必须不切并报错：rot=%v err=%v", rot, err)
	}
	if !strings.Contains(err.Error(), "未切、就地继续") {
		t.Fatalf("错误没说清「未切」：%v", err)
	}
	afterMsgs, afterBytes, _ := st.Footprint(sid)
	if afterMsgs != beforeMsgs || afterBytes != beforeBytes {
		t.Fatalf("失败却动了旧会话：之前 %d/%d 之后 %d/%d", beforeMsgs, beforeBytes, afterMsgs, afterBytes)
	}
	if n := len(rotSessions(t, st)); n != 1 {
		t.Fatalf("失败却多出了会话：共 %d 个", n)
	}
	if st.AlreadyRotated(sid) {
		t.Fatal("失败却落了换血标记（会话会被永久判成已换）")
	}
	lines := rotAuditLines(t, auditPath)
	if len(lines) != 1 || lines[0]["result"] != "failed" || lines[0]["to_session_id"] != nil {
		t.Fatalf("失败审计行不对：%+v", lines)
	}
	if !strings.Contains(fmt.Sprint(lines[0]["error"]), "建新会话") {
		t.Fatalf("失败审计行没点名阶段：%+v", lines[0])
	}
}

// D —— 幂等：同一会话只换一次。
func TestRotate_Idempotent(t *testing.T) {
	st := rotStore(t)
	sid := rotSeedSession(t, st)
	rotSeedMsgs(t, st, sid)
	r := NewRotator(st)
	r.AuditPath = func() string { return filepath.Join(t.TempDir(), "a.jsonl") }
	r.EditAuditPath = func() string { return filepath.Join(t.TempDir(), "e.jsonl") }

	first, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: 4, MaxBytes: 0})
	if err != nil || first == nil {
		t.Fatalf("第一次应换：%v %v", first, err)
	}
	second, err := r.MaybeRotate(sid, RotatePolicy{MaxMsgs: 4, MaxBytes: 0})
	if err != nil || second != nil {
		t.Fatalf("第二次必须静默不换：%v %v", second, err)
	}
	if n := len(rotSessions(t, st)); n != 2 {
		t.Fatalf("幂等失败：会话数 %d（应为 2 = 旧 + 新）", n)
	}
}

// 环境变量覆盖 + 关轴。
func TestRotatePolicyFromEnv(t *testing.T) {
	t.Setenv("ZERG_CHAT_ROTATE_AT_MSGS", "")
	t.Setenv("ZERG_CHAT_ROTATE_AT_BYTES", "")
	if p := RotatePolicyFromEnv(); p.MaxMsgs != DefaultRotateAtMsgs || p.MaxBytes != DefaultRotateAtBytes || !p.Enabled() {
		t.Fatalf("缺省档不对：%+v", p)
	}
	t.Setenv("ZERG_CHAT_ROTATE_AT_MSGS", "3")
	t.Setenv("ZERG_CHAT_ROTATE_AT_BYTES", "0")
	if p := RotatePolicyFromEnv(); p.MaxMsgs != 3 || p.MaxBytes != 0 {
		t.Fatalf("覆盖没生效：%+v", p)
	}
	t.Setenv("ZERG_CHAT_ROTATE_AT_MSGS", "0")
	if p := RotatePolicyFromEnv(); p.Enabled() {
		t.Fatalf("两轴都 0 应当整体关闭：%+v", p)
	}
	t.Setenv("ZERG_CHAT_ROTATE_AT_MSGS", "不是数")
	if p := RotatePolicyFromEnv(); p.MaxMsgs != DefaultRotateAtMsgs {
		t.Fatalf("非法值应回落缺省：%+v", p)
	}
}

// 读数口径：字节是 UTF-8 字节（不是字符数）——CJK 一个字符 3 字节。
func TestFootprintCountsBytesNotRunes(t *testing.T) {
	st := rotStore(t)
	sid := rotSeedSession(t, st)
	if _, err := st.AddMessage(&Message{SessionID: sid, Role: "user", Content: "汉字abc", Active: true, Timestamp: 1}); err != nil {
		t.Fatal(err)
	}
	msgs, bytes, err := st.Footprint(sid)
	if err != nil {
		t.Fatal(err)
	}
	if msgs != 1 || bytes != len("汉字abc") {
		t.Fatalf("体量口径不对：msgs=%d bytes=%d（应 %d）", msgs, bytes, len("汉字abc"))
	}
}

// 证据摘取：真库里工具回执的形态（rc= + [EXEC] + [SIG] argv=）必须能还原成 cmd/rc/reading 三格。
func TestEvidenceOf_KernelReceiptShape(t *testing.T) {
	content := `[成功·9636字] <tool_response>
{"name": "zerg", "content": "rc=0\n[EXEC x-a489e843] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它\n[SIG] sig_alg=hmac-sha256 tool=zerg rc=0 exec_id=x-a489e843 argv=[\"zerg\",\"code\",\"find\",\"fleet_logs\",\"--path\",\"core\"]\n--- stdout ---"}`
	ev, ok := evidenceOf(content)
	if !ok {
		t.Fatal("真库回执形态没被认成证据")
	}
	for _, want := range []string{"cmd=zerg code find fleet_logs --path core", "rc=0", "reading=EXEC x-a489e843"} {
		if !strings.Contains(ev, want) {
			t.Fatalf("证据还原缺 %q：%s", want, ev)
		}
	}
	// 只有 rc= 没有命令/凭据 ⇒ 宁缺勿造。
	if _, ok := evidenceOf("随便一句话 rc=0 没了"); ok {
		t.Fatal("只有 rc= 不算证据")
	}
}

func rotSessions(t *testing.T, st *ChatStore) []*Session {
	t.Helper()
	list, err := st.ListSessions(100)
	if err != nil {
		t.Fatalf("列会话失败: %v", err)
	}
	return list
}
