// family_chat_model_test.go —— `GAP-20261028-01` 补笔的回归牙：`zerg chat model` 的三态。
//
// 为什么非要有这一格：修前 `chat model <id> <假名>` 的**第二格位置参数被整个丢掉**
// ⇒ 回 0、打印「当前模型 = …」、盘上会话一字未改 = **静默成功**（比报错更坏：
// 脚本以为切了模型，下一轮 `/send` 还在老模型上跑）。本件按四条硬约束各钉一格：
//
//	① 只读报 model/machine/updated_at/可路由（一次写请求都不发）；
//	② 改真模型 ⇒ rc=0 且**盘上会话记录**（桩状态）已变；
//	③ 改假名 ⇒ rc=1 + 服务端 suggestion 逐字带出，且记录**未变**；
//	④ 缺 `--yes` ⇒ rc=2，且**写请求一个都没发**（不是「发了被拒」）。
//
// 桩主控按真端点形状回包：`GET /api/chat/sessions/{id}`（`{session,messages}`）、
// `POST …/{id}/model`（未知名 ⇒ 400 `{error,suggestion,known_models,models_source}`）、
// `GET /api/fleet/status`（`machines.<机>.{models,resident[]}`）。
package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	cmodSid      = "chat_20261104_231004_2a3131"
	cmodModelA   = "example-35b-v2"
	cmodModelB   = "gemma-4-26B"
	cmodBogus    = "example-35b-v2b"
	cmodMachine  = "Mr2109"
	cmodFleetYML = `models:
  example-35b-v2:
    - host: Mr2109
      backend: llama-server
      file: /tmp/example-35b-v2.gguf
      mem_gb: 21
    - host: edge-node
      backend: llama-server
      file: /data/example-35b-v2.gguf
      mem_gb: 21
  gemma-4-26B:
    - host: Mr2109
      backend: llama-server
      file: /tmp/gemma.gguf
      mem_gb: 12
  edge-node-only-model:
    - host: edge-node
      backend: llama-server
      file: /data/edge-node.gguf
      mem_gb: 6
`
)

// cmodStub —— 桩主控 + 路由表 + 会话状态的**同一份真值**（读回校验读的就是它）。
type cmodStub struct {
	mu      sync.Mutex
	model   string
	posts   int
	lastVal string
	srv     *httptest.Server
}

func cmodStart(t *testing.T) *cmodStub {
	t.Helper()
	st := &cmodStub{model: cmodModelA}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/chat/sessions/")
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(rest, "/model") && r.Method == http.MethodPost {
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			st.mu.Lock()
			st.posts++
			st.lastVal = req.Model
			st.mu.Unlock()
			// 校验顺序照服务端：先**名字**（400）后**会话存在**（404）。
			if req.Model != cmodModelA && req.Model != cmodModelB {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":         `chat: 未知模型名 "` + req.Model + `"（不在权威集合 的路由表 models:+aliases: 的 3 个名字里）`,
					"suggestion":    cmodModelA,
					"known_models":  3,
					"models_source": "路由表 " + filepath.Join(t.TempDir(), "fleet.yaml") + " 的 models:+aliases:",
				})
				return
			}
			if rest != cmodSid+"/model" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"chat: 会话不存在"}`))
				return
			}
			st.mu.Lock()
			st.model = req.Model
			st.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "model": req.Model})
			return
		}
		if rest != cmodSid {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"chat: 会话不存在"}`))
			return
		}
		st.mu.Lock()
		cur := st.model
		st.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session": map[string]any{
				"id": cmodSid, "title": "gap-20261028-01", "model": cur,
				"machine": cmodMachine, "last_activity_at": 1793805126.5,
			},
			"messages": []map[string]any{},
		})
	})
	mux.HandleFunc("/api/fleet/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"machines": map[string]any{
				cmodMachine: map[string]any{
					"models":   []string{cmodModelA},
					"resident": []map[string]any{{"alias": cmodModelA, "state": "idle_armed"}},
				},
				"edge-node": map[string]any{
					"models":   []string{},
					"resident": []map[string]any{},
				},
			},
		})
	})
	st.srv = httptest.NewServer(mux)
	t.Cleanup(st.srv.Close)
	port := st.srv.Listener.Addr().(*net.TCPAddr).Port
	t.Setenv("ZERG_PORT", strconv.Itoa(port))

	fleet := filepath.Join(t.TempDir(), "fleet.yaml")
	if err := os.WriteFile(fleet, []byte(cmodFleetYML), 0o644); err != nil {
		t.Fatalf("写路由表桩失败：%v", err)
	}
	t.Setenv("ZERG_FLEET_YAML", fleet)
	return st
}

func (st *cmodStub) current() (string, int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.model, st.posts
}

// cmodRun —— 按命令行同一组“旗标”直调 `cmdChatModel`。
func cmodRun(t *testing.T, args []string, modelFlag string, yes bool, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "model"}, args: args, kv: map[string][]string{}}
	inv.yes = yes
	inv.modelWant = modelFlag
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatModel(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

func cmodJSONRow(t *testing.T, stdout string) map[string]string {
	t.Helper()
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &env); err != nil {
		t.Fatalf("`--json` 输出不是合法 JSON：%v\n原文：%q", err, stdout)
	}
	if len(env.Items) != 1 {
		t.Fatalf("`--json` 应恰有一行，实得 %d 行：%q", len(env.Items), stdout)
	}
	return env.Items[0]
}

// TestChatModelReadReportsModelMachineUpdatedRoutable —— ① 只读四格 + 零写请求。
func TestChatModelReadReportsModelMachineUpdatedRoutable(t *testing.T) {
	st := cmodStart(t)
	rc, out, errOut := cmodRun(t, []string{cmodSid}, "",
		false, []string{"session_id", "model", "machine", "updated_at", "routable", "routable_reason", "route_hosts", "resident", "changed"})
	if rc != 0 {
		t.Fatalf("只读应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	row := cmodJSONRow(t, out)
	if row["model"] != cmodModelA || row["machine"] != cmodMachine {
		t.Fatalf("model/machine 读错：%+v", row)
	}
	if row["updated_at"] == "" || !strings.Contains(row["updated_at"], "-") {
		t.Fatalf("updated_at 应是非空 RFC3339，实得 %q", row["updated_at"])
	}
	if row["routable"] != "true" || row["resident"] != "true" {
		t.Fatalf("该模型在 Mr2109 有驻留证据，应 routable=true/resident=true：%+v", row)
	}
	if !strings.Contains(row["routable_reason"], "驻留") {
		t.Fatalf("可路由理由应写驻留证据，实得 %q", row["routable_reason"])
	}
	if _, posts := st.current(); posts != 0 {
		t.Fatalf("只读路径发了 %d 个写请求（应为 0）", posts)
	}

	// 人面同一份读数：四行都要在 stdout（缺口要的就是这四件事）。
	rc, human, errOut := cmodRun(t, []string{cmodSid}, "", false, nil)
	if rc != 0 {
		t.Fatalf("人面只读 rc=%d\nstderr=%s", rc, errOut)
	}
	for _, want := range []string{"model: " + cmodModelA, "machine: " + cmodMachine, "updated_at: ", "routable: true"} {
		if !strings.Contains(human, want) {
			t.Fatalf("人面缺 %q\nstdout=%s", want, human)
		}
	}
}

// TestChatModelSwitchRealModelWritesAndReadsBack —— ② 真模型：rc=0 且桩记录已变。
func TestChatModelSwitchRealModelWritesAndReadsBack(t *testing.T) {
	st := cmodStart(t)
	rc, out, errOut := cmodRun(t, []string{cmodSid}, cmodModelB, true, []string{"model", "previous_model", "changed"})
	if rc != 0 {
		t.Fatalf("改真模型应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	row := cmodJSONRow(t, out)
	if row["model"] != cmodModelB || row["previous_model"] != cmodModelA || row["changed"] != "true" {
		t.Fatalf("写面回执不对：%+v", row)
	}
	got, posts := st.current()
	if got != cmodModelB {
		t.Fatalf("盘上会话记录未变：要 %q 实得 %q", cmodModelB, got)
	}
	if posts != 1 {
		t.Fatalf("应恰好一次写请求，实得 %d", posts)
	}
	// `--json` 走机器面 ⇒ 人面那行「已切」不落 stderr（与其它写命令同口径）；
	// 读回确认的**证据**是 `changed=true` 与桩状态（上面已逐条断言）。
	_ = errOut
}

// TestChatModelRejectsUnknownNameWithSuggestion —— ③ 假名：rc=1 + suggestion + 记录未变。
func TestChatModelRejectsUnknownNameWithSuggestion(t *testing.T) {
	st := cmodStart(t)
	rc, _, errOut := cmodRun(t, []string{cmodSid}, cmodBogus, true, nil)
	if rc != 1 {
		t.Fatalf("假名应 rc=1（不是静默成功 0，也不是用法错 2），实得 %d\nstderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, cmodBogus) {
		t.Fatalf("报错要点名假名 %q，实得 %q", cmodBogus, errOut)
	}
	if !strings.Contains(errOut, "suggestion") || !strings.Contains(errOut, cmodModelA) {
		t.Fatalf("报错要带服务端 suggestion（%q），实得 %q", cmodModelA, errOut)
	}
	if !strings.Contains(errOut, "未改") {
		t.Fatalf("报错要明说记录未改，实得 %q", errOut)
	}
	got, posts := st.current()
	if got != cmodModelA {
		t.Fatalf("假名被写进去了：会话记录 = %q", got)
	}
	// ★ 假名必须在**发请求之前**被拒：服务端这一版不校验（实测会把假名落库），
	//   若这里 posts>0 就说明壳侧又把关交给了不可信的对端。
	if posts != 0 {
		t.Fatalf("假名仍发了 %d 个写请求（应零请求拒写）", posts)
	}
}

// TestChatModelMissingYesRefuses —— ④ 缺 `--yes`：rc=2，且一个写请求都不发。
func TestChatModelMissingYesRefuses(t *testing.T) {
	st := cmodStart(t)
	rc, _, errOut := cmodRun(t, []string{cmodSid}, cmodModelB, false, nil)
	if rc != 2 {
		t.Fatalf("缺 --yes 应 rc=2，实得 %d\nstderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "--yes") {
		t.Fatalf("报错要点名 --yes，实得 %q", errOut)
	}
	got, posts := st.current()
	if posts != 0 {
		t.Fatalf("缺 --yes 仍发了 %d 个写请求（应在发请求之前就退）", posts)
	}
	if got != cmodModelA {
		t.Fatalf("缺 --yes 却改了记录：%q", got)
	}
}

// TestChatModelMissingSessionIsBlocked —— 会话不存在 ⇒ 8（硬约束的第三态）。
func TestChatModelMissingSessionIsBlocked(t *testing.T) {
	cmodStart(t)
	rc, _, errOut := cmodRun(t, []string{"chat_20200101_000000_abcdef"}, "", false, nil)
	if rc != 8 {
		t.Fatalf("会话不存在应 rc=8，实得 %d\nstderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "会话不存在") {
		t.Fatalf("报错要点名会话不存在，实得 %q", errOut)
	}
}
