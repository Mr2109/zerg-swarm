// cli_chat_suggest_t61_test.go —— T61「壳侧采集」的机检三格（设计稿 §3②）。
//
// 全部合成盘面（`t.TempDir()` 当状态目录）+ 合成主控（`httptest` 冒充 `POST /api/chat/sessions/<id>/send`
// ⇒ 一帧 `done`，正文即「落库那一份」）· 跑的是当前源码（`zerg.RunForTest`）· **不碰真 `~/.zerg/state`**。
//
// 三格：① 真跑一轮含「建议1/2/3」的桩对话 ⇒ 池 +3 行且 `origin=<会话>#<消息>`；
// ② 格式改成解析不了 ⇒ 回合照旧 rc=0、正文一字不变、错误件 +1 行；
// ③ 蛋显式 `gap idea add` 同内容 ⇒ 池仍只一行且 `trusted=true`（不产生重复行）。
package main_test

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

const (
	t61Sid = "chat_20261106_120000_a61a0b"
	t61Msg = "msg_t61_1"
)

// t61Fake —— 合成主控：`/send` 回一帧 `done`（正文 = `content`，即服务端落库那一份）。
type t61Fake struct {
	mu      sync.Mutex
	content string
	sends   int
}

func (f *t61Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	content := f.content
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(r.URL.Path, "/send") {
		f.mu.Lock()
		f.sends++
		f.mu.Unlock()
		done, _ := json.Marshal(map[string]any{
			"message_id": t61Msg, "title": "t61", "content": content,
			"input_tokens": 1, "output_tokens": 2,
		})
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: done\ndata: " + string(done) + "\n\n"))
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"session":  map[string]any{"id": t61Sid, "title": "t61", "model": "stub", "machine": "Mr2109"},
		"messages": []map[string]any{},
	})
}

// t61Env —— 合成状态目录 + 合成主控端口（`ZERG_PORT` ⇒ `newClient()` 打到这里）。
func t61Env(t *testing.T, content string) (state string, f *t61Fake) {
	t.Helper()
	f = &t61Fake{content: content}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("合成主控 URL 解不开：%v", err)
	}
	_, port, _ := net.SplitHostPort(u.Host)
	state = t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_PORT", port)
	t.Setenv("ZERG_BY", "合成夹具")
	t.Setenv("ZERG_TOKEN", "") // 合成主控不看令牌；别让真令牌从环境漏进来
	return state, f
}

func t61Run(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := zerg.RunForTest(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

func t61Send(t *testing.T, prompt string) (int, string, string) {
	t.Helper()
	return t61Run(t, "chat", "send", "--session", t61Sid, prompt)
}

func t61Pool(t *testing.T, state string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "zerg-cli-gap-candidates.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读不了池件：%v", err)
	}
	rows := []map[string]any{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if uerr := json.Unmarshal([]byte(ln), &m); uerr != nil {
			t.Fatalf("池行不是 JSON：%v · %s", uerr, ln)
		}
		rows = append(rows, m)
	}
	return rows
}

func t61ErrLines(t *testing.T, state string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "chat-suggest-errors", t61Sid+".jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读不了错误件：%v", err)
	}
	rows := []map[string]any{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if uerr := json.Unmarshal([]byte(ln), &m); uerr != nil {
			t.Fatalf("错误件那一行不是 JSON：%v · %s", uerr, ln)
		}
		rows = append(rows, m)
	}
	return rows
}

// ★ 2026-12-10（IDEA-0B · Mr2109 拍「记意见只能是缺陷和优化」）：
//
//	采集口从「建议N」换成「障碍：」——**夹具换、验证意图不变**（三条真障碍仍要落三行、origin 仍要回指）。
//	旧的「建议N」不再进主池，只落旁路件（另有用例 TestIdea0B_SuggestionGoesToBypass 锁死这一点）。
const t61Body = `先看现状，还有三处障碍：
障碍：把建议入池改成显式调用
障碍: 壳侧解析兜底也要留着
障碍 ：池行加 origin 回指
以上。`

// TestChatSuggestSweepWritesThreeRows —— ① 真跑一轮 ⇒ 池 +3 行，`origin` 指向这一轮的消息。
func TestChatSuggestSweepWritesThreeRows(t *testing.T) {
	state, _ := t61Env(t, t61Body)
	rc, out, errb := t61Send(t, "给三条建议")
	if rc != 0 {
		t.Fatalf("回合 rc=%d（want 0）· stderr=%s", rc, errb)
	}
	if want := t61Body + "\n"; out != want {
		t.Fatalf("正文被动了：\n 得=%q\n 期望=%q", out, want)
	}
	rows := t61Pool(t, state)
	if len(rows) != 3 {
		t.Fatalf("池行数 = %d（want 3）· %v", len(rows), rows)
	}
	wants := []string{"把建议入池改成显式调用", "壳侧解析兜底也要留着", "池行加 origin 回指"}
	for i, r := range rows {
		if r["source"] != "egg" || r["status"] != "pending" {
			t.Fatalf("第 %d 行 source/status 不对：%v", i+1, r)
		}
		if r["origin"] != t61Sid+"#"+t61Msg {
			t.Fatalf("第 %d 行 origin = %v（want %s#%s）", i+1, r["origin"], t61Sid, t61Msg)
		}
		if r["want"] != wants[i] {
			t.Fatalf("第 %d 行 want = %q（want %q）", i+1, r["want"], wants[i])
		}
		if raw, _ := r["raw"].(string); !strings.Contains(raw, "障碍") {
			t.Fatalf("第 %d 行 raw 不是原句：%q", i+1, raw)
		}
		if fp, _ := r["fp"].(string); len(fp) != 16 {
			t.Fatalf("第 %d 行 fp = %q（want 16 位 T59 指纹）", i+1, fp)
		}
		if cid, _ := r["cid"].(string); !strings.HasPrefix(cid, "CAND-") {
			t.Fatalf("第 %d 行 cid = %q（want CAND- 前缀）", i+1, cid)
		}
		if seen, _ := r["seen"].(float64); seen != 1 {
			t.Fatalf("第 %d 行 seen = %v（want 1）", i+1, r["seen"])
		}
		if _, has := r["trusted"]; has {
			t.Fatalf("第 %d 行不该带 trusted（只有蛋显式 add 过的才置真）", i+1)
		}
	}
	if n := len(t61ErrLines(t, state)); n != 0 {
		t.Fatalf("正常一轮不该有错误件行，实得 %d", n)
	}
}

// TestChatSuggestSweepUnparsableKeepsTurn —— ② 解析不了 ⇒ 回合照旧 rc=0 · 正文一字不变 · 错误件 +1。
func TestChatSuggestSweepUnparsableKeepsTurn(t *testing.T) {
	body := "结论：先按现有做法。\n建议2 这里缺了分隔符，解析不了\n（其余照旧）"
	state, _ := t61Env(t, body)
	rc, out, errb := t61Send(t, "随便问问")
	if rc != 0 {
		t.Fatalf("回合 rc=%d（want 0 · 采集失败绝不阻断）· stderr=%s", rc, errb)
	}
	if want := body + "\n"; out != want {
		t.Fatalf("正文被动了：\n 得=%q\n 期望=%q", out, want)
	}
	if rows := t61Pool(t, state); len(rows) != 0 {
		t.Fatalf("解析不了却落了池：%v", rows)
	}
	errs := t61ErrLines(t, state)
	if len(errs) != 1 {
		t.Fatalf("错误件行数 = %d（want 1）· %v", len(errs), errs)
	}
	reason, _ := errs[0]["reason"].(string)
	if !strings.Contains(reason, "解析不了") || errs[0]["message_id"] != t61Msg {
		t.Fatalf("错误件那一行没写清原因/消息 id：%v", errs[0])
	}
}

// TestChatSuggestSweepMergesTrustedWithExplicitAdd —— ③ 显式 add 已落一行 ⇒ 壳侧同句只置 `trusted=true`，不新增行。
func TestChatSuggestSweepMergesTrustedWithExplicitAdd(t *testing.T) {
	state, _ := t61Env(t, "障碍：把建议入池改成显式调用")
	if rc, _, errb := t61Run(t, "gap", "idea", "add", "--source", "egg",
		"--symptom", "蛋显式记的那一条", "--want", "把建议入池改成显式调用", "--yes"); rc != 0 {
		t.Fatalf("显式 add rc=%d（want 0）· stderr=%s", rc, errb)
	}
	if rows := t61Pool(t, state); len(rows) != 1 {
		t.Fatalf("add 后池行数 = %d（want 1）", len(rows))
	}
	rc, _, errb := t61Send(t, "再说一遍")
	if rc != 0 {
		t.Fatalf("回合 rc=%d（want 0）· stderr=%s", rc, errb)
	}
	rows := t61Pool(t, state)
	if len(rows) != 1 {
		t.Fatalf("同 fp 被写成重复行：池行数 = %d（want 1）· %v", len(rows), rows)
	}
	r := rows[0]
	if r["trusted"] != true {
		t.Fatalf("合并后 trusted = %v（want true）", r["trusted"])
	}
	if r["origin"] != t61Sid+"#"+t61Msg {
		t.Fatalf("合并后没补链 origin = %v（want %s#%s）", r["origin"], t61Sid, t61Msg)
	}
	if r["want"] != "把建议入池改成显式调用" {
		t.Fatalf("合并改动了蛋写的 want：%v", r["want"])
	}
	if seen, _ := r["seen"].(float64); seen != 2 {
		t.Fatalf("合并后 seen = %v（want 2：add 一次 + 壳侧一次）", r["seen"])
	}
}
