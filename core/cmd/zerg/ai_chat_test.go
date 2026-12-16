// ai_chat_test.go —— P2 · bridge-cli 判据件（`zerg ai chat` 单发 / 批量 / 退码）。
//
// 本件不 mock HTTP：起一个真 broker（unix socket ＋ 回环 TCP）＋ 假上游，
// 然后直接调 `cmdAIChat` 的命令体 —— 判据跑在真传输上，跑在假对象上不算数。
//
// 九格：
//
//	① 单发：stdout 只有正文（`zerg ai chat "…" > out.txt` 要能用），rc=0。
//	② 批量：N 条 = N 行 NDJSON，**只建一次连接**（dialed=1，reused=N-1）。
//	③ 批量部分失败：好行照旧打出来、坏行报错、rc=1（✗ 整批回滚）。
//	④ 没有端点 ⇒ rc=2 且点名缺哪个 env（配置错不是"请求失败"）。
//	⑤ `--stats`：逐跳表出现在 stderr（含 broker 那两跳；本端三跳）。
//	⑥ 逐条 id：件里给 `id` 用它、没给用序号；JSON 数组形态同收（本单判据）。
//	⑦ 同批 id 撞车 ⇒ rc=2（撞车的 id 等于没有 id）。
//	⑧ 单发 `--timeout`：到点即返回（✗ 等上游），rc=1 且点名超时。
//	⑨ 批量 `--timeout`：预算到点后**剩下的不再发**（逐条「未跑」），已跑的照打，rc=1。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// aiCliUpstream — 假上游：content="boom" 时回 500（造一条可预期的失败）。
func aiCliUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"cli-model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []cocoon.ChatMessage `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Messages) > 0 && strings.Contains(body.Messages[0].Content, "boom") {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"ok":false,"code":"upstream_unreachable"}`)
			return
		}
		// "slow"：真卡住 2s（或直到撤单）—— 「超时收得住」必须打在一条**真不回**的上游上：
		// 上游秒回的话，测到的是内存里的分支，不是取消。
		if len(body.Messages) > 0 && strings.Contains(body.Messages[0].Content, "slow") {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"model":"cli-model","choices":[{"message":{"content":"pong"}}]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// aiCliEnv — 起真 broker（socket ＋ TCP）并把 env 指向它；返回 token 件路径。
func aiCliEnv(t *testing.T) string {
	t.Helper()
	srv := aiCliUpstream(t)
	b := cocoon.NewBroker(nil)
	b.Ops = nil
	b.AIWarn = io_Discard{}
	if _, err := b.ListenHTTP(cocoon.BrokerHTTPOptions{Addr: "127.0.0.1:0", Upstream: srv.URL, Model: "cli-model"}); err != nil {
		t.Fatalf("ListenHTTP: %v", err)
	}
	dir, err := os.MkdirTemp("/tmp", "zc")
	if err != nil {
		t.Fatalf("短临时目录: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, cocoon.AISocketHostFileName)
	if _, err := b.ListenAIUnix(sock); err != nil {
		t.Fatalf("ListenAIUnix: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = b.ServeAIFaces(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Log("ServeAIFaces 收工超时")
		}
		_ = b.Close()
	})

	tokFile := filepath.Join(dir, "ai.token")
	if err := os.WriteFile(tokFile, []byte(cocoon.AITokenPlaceholder+"\n"), 0o444); err != nil {
		t.Fatalf("写占位符件: %v", err)
	}
	t.Setenv(cocoon.EnvAISocket, sock)
	t.Setenv(cocoon.EnvAIBase, "")
	t.Setenv(cocoon.EnvAITokenFile, tokFile)
	t.Setenv(cocoon.EnvAIModel, "cli-model")
	t.Setenv("ZERG_CHAT_DEFAULT_MODEL", "")
	return dir
}

type io_Discard struct{}

func (io_Discard) Write(p []byte) (int, error) { return len(p), nil }

// aiCliInv — 造一个 `ai chat …` 的 invocation（走真解析器，旗标口径与线上同源）。
//
// ★ `inv.path` / `inv.args` 由派发层给出（`parseInvocation` 把裸词收进 `path`），
//
//	所以这里显式补两格：判据要打的是**命令体**，不是命令树解析。
func aiCliInv(t *testing.T, argv ...string) *invocation {
	t.Helper()
	inv, err := parseInvocation(argv)
	if err != nil {
		t.Fatalf("parseInvocation(%v): %v", argv, err)
	}
	inv.path = []string{"ai", "chat"}
	inv.args = nil
	return inv
}

// ① 单发：stdout 只有正文。
func TestAIChatSingle(t *testing.T) {
	aiCliEnv(t)
	var out, errb bytes.Buffer
	inv := aiCliInv(t)
	inv.args = []string{"ping"} // 线上由派发层填（见 aiCliInv 注释）
	if rc := cmdAIChat(inv, &out, &errb); rc != exitOK {
		t.Fatalf("rc=%d stderr=%s", rc, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != "pong" {
		t.Fatalf("stdout=%q，want 只有正文 pong", got)
	}
}

// ② 批量：N 行 NDJSON，只建一次连接（这是"一次握手"的可数证据）。
func TestAIChatBatchReusesOneConnection(t *testing.T) {
	dir := aiCliEnv(t)
	reqFile := filepath.Join(dir, "req.jsonl")
	var lines []string
	for i := 0; i < 5; i++ {
		lines = append(lines, fmt.Sprintf(`{"prompt":"ping-%d"}`, i))
	}
	if err := os.WriteFile(reqFile, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("写批量件: %v", err)
	}
	var out, errb bytes.Buffer
	inv := aiCliInv(t, "--batch", reqFile)
	if rc := cmdAIChat(inv, &out, &errb); rc != exitOK {
		t.Fatalf("rc=%d stderr=%s", rc, errb.String())
	}
	outLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(outLines) != 5 {
		t.Fatalf("stdout 应 5 行 NDJSON，实得 %d 行：%q", len(outLines), out.String())
	}
	for i, ln := range outLines {
		var row struct {
			I     int    `json:"i"`
			OK    bool   `json:"ok"`
			Model string `json:"model"`
		}
		if err := json.Unmarshal([]byte(ln), &row); err != nil {
			t.Fatalf("第 %d 行不是 JSON：%q", i+1, ln)
		}
		if !row.OK || row.I != i+1 || row.Model != "cli-model" {
			t.Fatalf("第 %d 行读数不符：%+v", i+1, row)
		}
	}
	summary := errb.String()
	if !strings.Contains(summary, "建 1 / 复用 4") {
		t.Fatalf("批量档必须只握手一次（建 1 / 复用 4），实得摘要：%s", summary)
	}
}

// ③ 批量部分失败：好的照打、坏的报错、rc=1。
func TestAIChatBatchPartialFailure(t *testing.T) {
	dir := aiCliEnv(t)
	reqFile := filepath.Join(dir, "req.jsonl")
	body := `{"prompt":"ping-1"}
{"prompt":"boom"}
{"prompt":"ping-3"}
`
	if err := os.WriteFile(reqFile, []byte(body), 0o644); err != nil {
		t.Fatalf("写批量件: %v", err)
	}
	var out, errb bytes.Buffer
	inv := aiCliInv(t, "--batch", reqFile)
	if rc := cmdAIChat(inv, &out, &errb); rc != exitFail {
		t.Fatalf("有失败条目 ⇒ rc=1，实得 %d（stderr=%s）", rc, errb.String())
	}
	if !strings.Contains(out.String(), `"ok":true`) || !strings.Contains(out.String(), `"ok":false`) {
		t.Fatalf("成功行与失败行都要出现在 stdout：%q", out.String())
	}
	if !strings.Contains(errb.String(), "第 2 条失败") {
		t.Fatalf("stderr 要点名第几条失败，实得：%s", errb.String())
	}
}

// ④ 没有端点 ⇒ rc=2（配置错），且点名缺哪个 env。
func TestAIChatNoEndpointIsUsage(t *testing.T) {
	t.Setenv(cocoon.EnvAISocket, "")
	t.Setenv(cocoon.EnvAIBase, "")
	t.Setenv(cocoon.EnvAITokenFile, "")
	t.Setenv("ZERG_AI_UPSTREAM_TOKEN", "")
	var out, errb bytes.Buffer
	inv := aiCliInv(t)
	inv.args = []string{"ping"}
	if rc := cmdAIChat(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("没有端点 ⇒ rc=2，实得 %d（stderr=%s）", rc, errb.String())
	}
	if !strings.Contains(errb.String(), cocoon.EnvAISocket) || !strings.Contains(errb.String(), cocoon.EnvAIBase) {
		t.Fatalf("stderr 要点名两个端点旋钮，实得：%s", errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("用法错时 stdout 必须零字节，实得 %q", out.String())
	}
}

// ⑤ `--stats`：逐跳表（含 broker 那两跳）。
func TestAIChatStatsTable(t *testing.T) {
	dir := aiCliEnv(t)
	reqFile := filepath.Join(dir, "req.jsonl")
	if err := os.WriteFile(reqFile, []byte(`{"prompt":"a"}`+"\n"+`{"prompt":"b"}`+"\n"), 0o644); err != nil {
		t.Fatalf("写批量件: %v", err)
	}
	var out, errb bytes.Buffer
	inv := aiCliInv(t, "--batch", reqFile, "--stats")
	if rc := cmdAIChat(inv, &out, &errb); rc != exitOK {
		t.Fatalf("rc=%d stderr=%s", rc, errb.String())
	}
	table := errb.String()
	for _, want := range []string{"逐跳 p50/p95", "本端·建连", "本端·首字节", "broker·拨上游", "broker·读回包"} {
		if !strings.Contains(table, want) {
			t.Fatalf("逐跳表缺 %q：\n%s", want, table)
		}
	}
	// broker 那两跳必须是真数（不是「—」）：本判据钉的是"头真的带回来了"。
	if strings.Contains(table, "broker·拨上游              —") {
		t.Fatalf("broker·拨上游 报成「—」⇒ 逐跳头没带回来：\n%s", table)
	}
}

// aiCliRow — 批量档一行 NDJSON 的判据形状（id / skipped 是本单新加的判据格）。
type aiCliRow struct {
	I       int    `json:"i"`
	ID      string `json:"id"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped"`
	Error   string `json:"error"`
	Content string `json:"content"`
}

// aiCliParseRows — 把 stdout 的 NDJSON 面解成行（行数不符即 fail）。
func aiCliParseRows(t *testing.T, out string, want int) []aiCliRow {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != want {
		t.Fatalf("stdout 应 %d 行 NDJSON，实得 %d 行：%q", want, len(lines), out)
	}
	rows := make([]aiCliRow, 0, want)
	for i, ln := range lines {
		var r aiCliRow
		if err := json.Unmarshal([]byte(ln), &r); err != nil {
			t.Fatalf("第 %d 行不是 JSON：%q（%v）", i+1, ln, err)
		}
		rows = append(rows, r)
	}
	return rows
}

// ⑥ 逐条 id：给了 `id` 就用它（数组形态），没给用序号（NDJSON 形态）。
func TestAIChatBatchItemIDs(t *testing.T) {
	dir := aiCliEnv(t)

	// 数组形态 ＋ 显式 id：整件一个 `[…]`，逐条 id 原样带到输出行。
	arrFile := filepath.Join(dir, "req.json")
	arr := `[{"id":"alpha","prompt":"ping-a"},{"id":"beta","prompt":"ping-b"}]`
	if err := os.WriteFile(arrFile, []byte(arr), 0o644); err != nil {
		t.Fatalf("写数组件: %v", err)
	}
	var out, errb bytes.Buffer
	if rc := cmdAIChat(aiCliInv(t, "--batch", arrFile), &out, &errb); rc != exitOK {
		t.Fatalf("数组形态 rc=%d stderr=%s", rc, errb.String())
	}
	rows := aiCliParseRows(t, out.String(), 2)
	if rows[0].ID != "alpha" || rows[1].ID != "beta" {
		t.Fatalf("显式 id 没带到输出：%+v", rows)
	}

	// NDJSON 形态 ＋ 不给 id：缺省 = 序号 1..N（逐条 id 是判据 ⇒ 不许空着）。
	lineFile := filepath.Join(dir, "req.jsonl")
	if err := os.WriteFile(lineFile, []byte(`{"prompt":"ping-1"}`+"\n"+`{"prompt":"ping-2"}`+"\n"), 0o644); err != nil {
		t.Fatalf("写 NDJSON 件: %v", err)
	}
	out.Reset()
	errb.Reset()
	if rc := cmdAIChat(aiCliInv(t, "--batch", lineFile), &out, &errb); rc != exitOK {
		t.Fatalf("NDJSON 形态 rc=%d stderr=%s", rc, errb.String())
	}
	rows = aiCliParseRows(t, out.String(), 2)
	if rows[0].ID != "1" || rows[1].ID != "2" {
		t.Fatalf("缺省 id 应是序号 1/2：%+v", rows)
	}
}

// ⑦ 同批 id 撞车 ⇒ rc=2：撞车的 id 等于没有 id（"第几条失败"又回到数序号）。
func TestAIChatBatchDuplicateIDIsUsage(t *testing.T) {
	dir := aiCliEnv(t)
	reqFile := filepath.Join(dir, "dup.jsonl")
	body := `{"id":"same","prompt":"a"}` + "\n" + `{"id":"same","prompt":"b"}` + "\n"
	if err := os.WriteFile(reqFile, []byte(body), 0o644); err != nil {
		t.Fatalf("写批量件: %v", err)
	}
	var out, errb bytes.Buffer
	if rc := cmdAIChat(aiCliInv(t, "--batch", reqFile), &out, &errb); rc != exitUsage {
		t.Fatalf("id 撞车 ⇒ rc=2，实得 %d（stderr=%s）", rc, errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("用法错时 stdout 必须零字节，实得 %q", out.String())
	}
	if !strings.Contains(errb.String(), "重复") {
		t.Fatalf("stderr 要点明 id 重复：%s", errb.String())
	}
}

// ⑧ 单发 `--timeout`：到点即返回（✗ 等上游 2s），rc=1 且点名超时。
func TestAIChatSingleTimeout(t *testing.T) {
	aiCliEnv(t)
	var out, errb bytes.Buffer
	inv := aiCliInv(t, "--timeout", "300ms")
	inv.args = []string{"slow"}
	start := time.Now()
	rc := cmdAIChat(inv, &out, &errb)
	elapsed := time.Since(start)
	if rc != exitFail {
		t.Fatalf("超时 ⇒ rc=1，实得 %d（stderr=%s）", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "超时") {
		t.Fatalf("stderr 要点名超时（✗ 混成上游失败）：%s", errb.String())
	}
	// 上游 2s 才回；300ms 预算下还等满 ⇒ 取消没生效。
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("300ms 预算跑了 %v ⇒ 取消没生效（在等上游）", elapsed)
	}
	// ⑩ 单发也要钉住结论（`--timeout` 同时是全局墙钟旗标，两枚钟赛跑）。
	if code, why := wallclockPinnedVerdict(); code != exitFail || !strings.Contains(why, "超时") {
		t.Fatalf("单发超时没钉住结论：code=%d why=%q", code, why)
	}
	wallclockClearVerdict()
}

// ⑨ 批量 `--timeout`：预算到点后**剩下的不再发**（逐条「未跑」），已跑的照打，rc=1。
func TestAIChatBatchTimeoutStopsRest(t *testing.T) {
	dir := aiCliEnv(t)
	reqFile := filepath.Join(dir, "slow.jsonl")
	body := `{"id":"fast-1","prompt":"ping-1"}` + "\n" +
		`{"id":"card-slow","prompt":"slow"}` + "\n" +
		`{"id":"never","prompt":"ping-3"}` + "\n"
	if err := os.WriteFile(reqFile, []byte(body), 0o644); err != nil {
		t.Fatalf("写批量件: %v", err)
	}
	var out, errb bytes.Buffer
	start := time.Now()
	rc := cmdAIChat(aiCliInv(t, "--batch", reqFile, "--timeout", "400ms"), &out, &errb)
	elapsed := time.Since(start)
	if rc != exitFail {
		t.Fatalf("批内有条目超时/未跑 ⇒ rc=1，实得 %d（stderr=%s）", rc, errb.String())
	}
	rows := aiCliParseRows(t, out.String(), 3)
	if !rows[0].OK || rows[0].ID != "fast-1" {
		t.Fatalf("第 1 条应成功且带 id：%+v", rows[0])
	}
	if rows[1].OK || !strings.Contains(rows[1].Error, "超时") {
		t.Fatalf("第 2 条应是超时失败且带原因：%+v", rows[1])
	}
	if !rows[2].Skipped || rows[2].ID != "never" || !strings.Contains(rows[2].Error, "未跑") {
		t.Fatalf("第 3 条应是「未跑」且可分辨（✗ 静默缺行）：%+v", rows[2])
	}
	// 上游那条要卡 2s；400ms 预算下还在等 ⇒ 取消/跳过都没生效。
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("400ms 预算跑了 %v ⇒ 预算到点后还在发请求", elapsed)
	}
	// 逐条 id 必须进 stderr 的点名（不然失败行只能靠序号认）。
	if !strings.Contains(errb.String(), "card-slow") || !strings.Contains(errb.String(), "never") {
		t.Fatalf("stderr 点名要带 id：%s", errb.String())
	}
	// 预算到点要**钉住结论**：`--timeout` 同时是全局墙钟旗标，不钉 ⇒ 墙钟把
	// 「这一批有几条没跑」覆盖成「整趟等不起（11）」，items 面被抹平。
	if code, why := wallclockPinnedVerdict(); code != exitFail || !strings.Contains(why, "未跑") {
		t.Fatalf("批量超时没钉住结论：code=%d why=%q", code, why)
	}
	wallclockClearVerdict()
}
