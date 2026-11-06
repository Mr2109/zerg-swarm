// family_chat_show_machine_test.go —— `chat show --json machine` 的回归牙（正门：字段在册 + 两档都真取值）。
//
// 为什么非要有这一格：`chatShowFields` 曾只有 `model` 没有 `machine` ⇒
// `zerg chat show <id> --json machine` 直接 `未知字段 "machine"`（rc=2）——
// 会话明明钉了机（`sessions.machine`），机器面却连读都读不到。
// 补表之后**还要**钉两件事，否则就是「表里有、row 里没填」⇒ 整键静默略去：
//
//	① 逐条消息档：`model` 与 `machine` 两格都**有键**，且值与 `chat ls --json` 同源同值
//	   （同一份会话元数据，两处不许各说一套）；
//	② `--window` 档：同一个字段清单也必须出 `machine` 键（扁表服务两种行型）。
package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

const cssMachineSid = "chat_20261106_120000_a1b2c3"

// cssMachineStub —— 桩：会话元数据（含钉机）+ 逐条消息 + 窗口块 + 会话列表（`chat ls`）。
func cssMachineStub(t *testing.T, machine string) {
	t.Helper()
	session := map[string]any{
		"id": cssMachineSid, "title": "钉机会话", "model": "claude-x", "source": "cli", "machine": machine,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": []map[string]any{session},
		})
	})
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/window") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session_id": cssMachineSid, "machine": machine,
				"around_id": 1000, "limit": 20, "text": "窗口块",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session": session,
			"messages": []map[string]any{
				{"id": 1000, "role": "user", "model": "claude-x", "content": "正文", "timestamp": 1.0, "active": true},
			},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
}

// cssMachineField —— 从 `items[0]` 取一格：**键在吗**与**值**分开报（缺键是最容易静默的病）。
func cssMachineField(t *testing.T, env cssShowEnvelope, where, key string) string {
	t.Helper()
	v, ok := env.Items[0][key]
	if !ok {
		t.Fatalf("[%s] items[0] **没有 %s 键**（表里在册、row 里没填 ⇒ 整键被略去）· 本格=%v",
			where, key, env.Items[0])
	}
	return v
}

// TestChatShowJSONMachineMatchesLs —— ① `--json model,machine` 两格都有键，且与 `chat ls` 同值。
func TestChatShowJSONMachineMatchesLs(t *testing.T) {
	const wantMachine = "edge-node"
	cssMachineStub(t, wantMachine)

	// `chat ls --json model,machine`：同一份会话元数据的另一出口。
	lsInv := &invocation{path: []string{"chat", "ls"}, kv: map[string][]string{}}
	lsInv.jsonGiven = true
	lsInv.fields = []string{"model", "machine"}
	var lsOut, lsErr bytes.Buffer
	if rc := cmdChatLs(lsInv, &lsOut, &lsErr); rc != exitOK {
		t.Fatalf("`chat ls --json model,machine` rc=%d（want %d）· stderr=%q", rc, exitOK, lsErr.String())
	}
	lsEnv := cssShowDecode(t, lsOut.String())
	if len(lsEnv.Items) != 1 {
		t.Fatalf("`chat ls` items=%d（want 1）· 原文=%q", len(lsEnv.Items), lsOut.String())
	}
	lsModel := cssMachineField(t, lsEnv, "chat ls", "model")
	lsMachine := cssMachineField(t, lsEnv, "chat ls", "machine")
	if lsMachine != wantMachine {
		t.Fatalf("`chat ls` machine = %q，期望 %q（桩里钉的就是它）", lsMachine, wantMachine)
	}

	// `chat show --json model,machine`：两档各跑一遍。
	// ★ 消息档的 `model` 是**本条消息**的 model 列（可与会话面不同 —— 换血后才分叉）；
	//   `--window` 档只有整块正文，没有消息级 model ⇒ 那一档只钉 `machine`。
	for _, mode := range []struct {
		name    string
		window  string
		wantMdl bool
	}{{"逐条消息档", "", true}, {"--window 档", "1000", false}} {
		rc, out, errOut := cssShowRun(t, cssMachineSid, false, mode.window, []string{"model", "machine"})
		if rc != exitOK {
			t.Fatalf("[%s] rc=%d（want %d）· stderr=%q", mode.name, rc, exitOK, errOut)
		}
		env := cssShowDecode(t, out)
		if len(env.Items) == 0 {
			t.Fatalf("[%s] items 为空 · 原文=%q", mode.name, out)
		}
		if got := cssMachineField(t, env, mode.name, "machine"); got != wantMachine {
			t.Fatalf("[%s] machine = %q，期望 %q（与 `chat ls` 同源）", mode.name, got, wantMachine)
		}
		if mode.wantMdl {
			if got := cssMachineField(t, env, mode.name, "model"); got != lsModel {
				t.Fatalf("[%s] model = %q，与 `chat ls` 的 %q 不一致（两处各说一套）", mode.name, got, lsModel)
			}
		}
	}
}

// TestChatShowJSONMachineEmptyWhenUnpinned —— ② 不钉机的会话：键在、值空串（✗ 不缺键、✗ 不写 null）。
func TestChatShowJSONMachineEmptyWhenUnpinned(t *testing.T) {
	cssMachineStub(t, "")
	rc, out, errOut := cssShowRun(t, cssMachineSid, false, "", []string{"machine"})
	if rc != exitOK {
		t.Fatalf("rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	env := cssShowDecode(t, out)
	if got := cssMachineField(t, env, "未钉机", "machine"); got != "" {
		t.Fatalf("未钉机的会话 machine = %q，期望空串", got)
	}
}
