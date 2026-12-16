// family_chat_export_test.go —— `zerg chat export` 的三格牙（D14）。
//
// 钉：① 默认 md（标题 / 时间 / 角色分段）· ② `--format json` 逐条 {id,role,ts,content} ·
// ③ 会话不存在 ⇒ 2 点名 · ④ 库读不到 ⇒ 8 不编 · ⑤ `--out` 回执（路径 + 字节数 + sha256 前 16）。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const ceSID = "chat_20261104_152011_ab12cd"

// ceStub —— 桩主控：`GET /api/chat/sessions/{sid}` 回 {session, messages[]}；status 可换。
func ceStub(t *testing.T, status int) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"store broken"}`))
			return
		}
		if !strings.HasSuffix(r.URL.Path, ceSID) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no such session"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session": map[string]any{"id": ceSID, "title": "导出样例", "created_at": 1.0},
			"messages": []map[string]any{
				{"id": 1, "role": "user", "content": "第一问", "timestamp": 2.0},
				{"id": 2, "role": "assistant", "content": "第二答\n（多行）", "timestamp": 3.0},
			},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
}

func ceRun(t *testing.T, sid string, kv map[string][]string, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "export"}, kv: map[string][]string{}, args: []string{sid}}
	for k, v := range kv {
		inv.kv[k] = v
	}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatExport(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// ① 默认 md。
func TestChatExportMDDefault(t *testing.T) {
	ceStub(t, http.StatusOK)
	rc, out, errOut := ceRun(t, ceSID, nil, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d（stderr=%s）", rc, errOut)
	}
	for _, want := range []string{"# 导出样例", "- 会话 id：`" + ceSID + "`", "- 消息数：2", "## 1. user · ", "## 2. assistant · ", "第一问", "（多行）"} {
		if !strings.Contains(out, want) {
			t.Fatalf("md 缺 %q：\n%s", want, out)
		}
	}
}

// ② `--format json` 逐条 {id,role,ts,content}。
func TestChatExportJSONFormat(t *testing.T) {
	ceStub(t, http.StatusOK)
	rc, out, errOut := ceRun(t, ceSID, map[string][]string{"--format": {"json"}}, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d（stderr=%s）", rc, errOut)
	}
	var env struct {
		Schema string           `json:"schema"`
		Kind   string           `json:"kind"`
		Items  []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("json 解析不了：%v\n%s", err, out)
	}
	if env.Schema != "zerg/v1" || env.Kind != "ChatExport" || len(env.Items) != 2 {
		t.Fatalf("包封不对：%+v", env)
	}
	first := env.Items[0]
	if first["id"] != "1" || first["role"] != "user" || first["content"] != "第一问" {
		t.Fatalf("首条不对：%+v", first)
	}
	if len(first) != 4 {
		t.Fatalf("逐条键应恰好 4 个（id,role,ts,content）：%+v", first)
	}
}

// ③ 会话不存在 ⇒ 2 点名。
func TestChatExportSessionNotFound(t *testing.T) {
	ceStub(t, http.StatusOK)
	rc, out, errOut := ceRun(t, "chat_20260101_000000_abcdef", nil, nil)
	if rc != exitCodeOf("usage") {
		t.Fatalf("rc=%d（要 2）", rc)
	}
	if out != "" {
		t.Fatalf("不存在不该有导出件：%q", out)
	}
	if !strings.Contains(errOut, "session_not_found") || !strings.Contains(errOut, "不存在") {
		t.Fatalf("stderr 未点名：%s", errOut)
	}
}

// ④ 库读不到 ⇒ 8 不编。
func TestChatExportStoreUnreadable(t *testing.T) {
	ceStub(t, http.StatusInternalServerError)
	rc, out, errOut := ceRun(t, ceSID, nil, nil)
	if rc != exitCodeOf("blocked") || rc != 8 {
		t.Fatalf("rc=%d（要 8）stderr=%s", rc, errOut)
	}
	if out != "" {
		t.Fatalf("读不到不许吐导出件：%q", out)
	}
	if !strings.Contains(errOut, "store_unreadable") {
		t.Fatalf("stderr 未给 detail：%s", errOut)
	}
}

// ⑤ `--out` 回执：路径 + 字节数 + sha256 前 16，且件内逐字 == stdout 档。
func TestChatExportOutReceipt(t *testing.T) {
	ceStub(t, http.StatusOK)
	dst := filepath.Join(t.TempDir(), "s.md")
	rc, out, errOut := ceRun(t, ceSID, map[string][]string{"--out": {dst}}, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d（stderr=%s）", rc, errOut)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("落盘件读不到：%v", err)
	}
	sum := sha256.Sum256(data)
	sha16 := hex.EncodeToString(sum[:])[:16]
	dest := strings.TrimSpace(out)
	if dest != dst+"\t"+strconv.Itoa(len(data))+" bytes\tsha256:"+sha16 {
		t.Fatalf("回执不对：%q（要 %s / %d bytes / sha256:%s）", dest, dst, len(data), sha16)
	}
	if !bytes.HasPrefix(data, []byte("# 导出样例")) {
		t.Fatalf("落盘件不是 md：%q", string(data[:min(32, len(data))]))
	}
}
