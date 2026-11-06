// family_chat_show_evidence_test.go —— `chat show` 的**取证头读面过滤**回归牙
// （task-1793888592970426000 · edge-node 实测：每条工具结果开头都挂着 `[EXEC x-…]`（引用 rc / sha256 /
// 字节数 / hunk 的凭据行）与紧跟的 `[SIG …]`（内核签名）—— 读聊天记录时被逼着先处理取证信息，
// 正文被挤到后面）。
//
// 两条腿，都是**逐字节**比（✗ 不只 `strings.Contains` 了事）：
//
//	① 默认档：`[EXEC …]` / `[SIG …]` 整行不见，其余正文**逐字节原样**
//	  （`rc=0` / `--- stdout ---` 段 / 正文一个字不动）；
//	② `--with-evidence` 档：正文与桩件给的原文**逐字相等**（不缺不多 —— 少一个字节也算改了正文）。
//
// ★ 门73 改名消歧：本档的布尔旗标原名 `--with-evidence` —— 与值旗标 `--with-evidence <证据>`
//
//	（`task done` / `gap *`）同名两义、用法串里一处取值一处裸形 ⇒ 面「形态」判红。
//	现名 `--with-evidence`（✗ 无别名）；`--with-evidence` 的取值义**一字不动**。
//
// ★ 为什么两种分隔形态都要有：工具回包落库的形态是
//
//	`[成功·N字] <tool_response>\n{"name": "zerg", "content": "rc=0\n[EXEC …]\n[SIG] …\n--- stdout ---\n…"}`
//	—— 内层换行是**字面两字符 `\n`**（JSON 转义），整条消息里真正的换行只有 `<tool_response>` 前后两处；
//	而助手正文里转抄的回执段是真换行。只认一种 ⇒ 另一种滤不掉（或把正文切坏）。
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

const (
	cseExecSeg = `[EXEC x-a7f47b29] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它`
	cseSigSeg  = `[SIG] sig_alg=hmac-sha256 tool=zerg rc=0 exec_id=x-a7f47b29 stdout_sha256=7fda290f argv_sha256=372684d7 sig=9fffd826`
)

// cseToolBody —— 工具消息原文（**转义换行**形态：与真库逐字同形）。
func cseToolBody() string {
	return "[成功·123字] <tool_response>\n" +
		`{"name": "zerg", "content": "rc=0\n` + cseExecSeg + `\n` + cseSigSeg +
		`\n--- stdout ---\n已写 1 件 · 7282 字节 · sha256=67b35f9d\n"}` +
		"\n</tool_response>"
}

// cseToolBodyStripped —— 同一件的**期望读面**：只少了那两整行，`rc=0` 与正文一字不动。
func cseToolBodyStripped() string {
	return "[成功·123字] <tool_response>\n" +
		`{"name": "zerg", "content": "rc=0\n--- stdout ---\n已写 1 件 · 7282 字节 · sha256=67b35f9d\n"}` +
		"\n</tool_response>"
}

// cseAsstBody —— 助手正文里**转抄**的回执段（真换行形态）。
func cseAsstBody() string {
	return "回执如下：\nrc=0\n" + cseExecSeg + "\n" + cseSigSeg + "\n正文结论：已写完。\n"
}

func cseAsstBodyStripped() string {
	return "回执如下：\nrc=0\n正文结论：已写完。\n"
}

// cseStub —— 桩主控：`GET /api/chat/sessions/{id}` 回逐条消息（形状照真端点）。
func cseStub(t *testing.T, sid string, msgs []map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, sid) {
			http.Error(w, `{"error":"no such session"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session":  map[string]any{"id": sid, "title": "取证头噪音", "source": "cli"},
			"messages": msgs,
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	t.Setenv("ZERG_PORT", strconv.Itoa(port))
}

// cseRun —— 按命令行同一组旗标直调 `cmdChatShow`（`--with-evidence` 走 `inv.withEvidence`，与解析面同一字段）。
func cseRun(t *testing.T, sid string, evidence bool, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "show"}, kv: map[string][]string{}}
	inv.args = []string{sid}
	inv.withEvidence = evidence
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatShow(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// cseRawContentCells —— 行式面最后一列（`content`）的**未反解**原文（与 `render.go:tsvEscape` 同口径：
// 比之前用同一个 `tsvEscape` 转一遍 ⇒ 逐字节比，✗ 不靠「解出来再比」那种会把字面 `\n` 吃掉的写法）。
func cseRawContentCells(t *testing.T, out string) []string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("行式面只有 %d 行（表头都没出）：%q", len(lines), out)
	}
	idx := -1
	for i, c := range strings.Split(lines[0], "\t") {
		if c == "content" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("行式面表头里没有 content 列：%q", lines[0])
	}
	cells := make([]string, 0, len(lines)-1)
	for _, ln := range lines[1:] {
		parts := strings.Split(ln, "\t")
		if idx >= len(parts) {
			t.Fatalf("行式面这一行短于表头（%d < %d）：%q", len(parts), idx+1, ln)
		}
		cells = append(cells, parts[idx])
	}
	return cells
}

func TestChatShowEvidenceFlagHidesReceiptHeaders(t *testing.T) {
	const sid = "chat_20261105_223000_ce0e11"
	// ③ 精确性负控：正文里以 `[EXEC` / `[SIG` 起头、但**不是**取证头的那些行，一个字节都不许动。
	plainBody := "普通回答，没有取证头。\n[EXECUTABLE] 这行不是取证头\n[SIGMA] 也不是\n"

	msgs := []map[string]any{
		{"id": 101, "role": "tool", "content": cseToolBody(), "timestamp": 1.0, "active": true},
		{"id": 102, "role": "assistant", "content": cseAsstBody(), "timestamp": 2.0, "active": true},
		{"id": 103, "role": "assistant", "content": plainBody, "timestamp": 3.0, "active": true},
	}
	cseStub(t, sid, msgs)

	wantDefault := []string{cseToolBodyStripped(), cseAsstBodyStripped(), plainBody}
	wantEvidence := []string{cseToolBody(), cseAsstBody(), plainBody}

	// ---- ① 默认档 · 机器面（逐字节 = 只少了那两整行）----
	rc, out, errOut := cseRun(t, sid, false, []string{"message_id", "content"})
	if rc != exitOK {
		t.Fatalf("默认档 `--json` rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	env := cssShowDecode(t, out)
	if len(env.Items) != len(wantDefault) {
		t.Fatalf("默认档 items=%d（want %d）· 原文=%q", len(env.Items), len(wantDefault), out)
	}
	for i, want := range wantDefault {
		got := env.Items[i]["content"]
		if i < 2 && (strings.Contains(got, "[EXEC") || strings.Contains(got, "[SIG")) {
			// ★ 只查前两条（它们真带取证头）；第 3 条是**精确性负控**，那里的 `[EXECUTABLE]` /
			// `[SIGMA]` 本来就该留着 —— 一刀切 `Contains` 会把它误判成「没滤干净」。
			t.Fatalf("默认档 items[%d] 仍带取证头：%q", i, got)
		}
		if got != want {
			t.Fatalf("默认档 items[%d] 正文被改动（应只少两整行）\n got=%q\nwant=%q", i, got, want)
		}
	}

	// ---- ① 默认档 · 行式面（同一份字节；正文还在）----
	rcP, outP, errP := cseRun(t, sid, false, nil)
	if rcP != exitOK {
		t.Fatalf("默认档 行式面 rc=%d（want %d）· stderr=%q", rcP, exitOK, errP)
	}
	if strings.Contains(outP, cseExecSeg) || strings.Contains(outP, cseSigSeg) {
		// 按**整条取证头原文**判（负控里的 `[EXECUTABLE]` / `[SIGMA]` 前缀相近但不是取证头）。
		t.Fatalf("默认档 行式面仍带取证头：%q", outP)
	}
	cellsP := cseRawContentCells(t, outP)
	if len(cellsP) != len(wantDefault) {
		t.Fatalf("默认档 行式面 %d 行（want %d）", len(cellsP), len(wantDefault))
	}
	for i, want := range wantDefault {
		esc, _ := tsvEscape(want)
		if cellsP[i] != esc {
			t.Fatalf("默认档 行式面第 %d 格与期望逐字节不符\n got=%q\nwant=%q", i, cellsP[i], esc)
		}
	}
	if !strings.Contains(errP, "已隐去") {
		t.Fatalf("默认档没给出「已隐去 N 行取证头」的提示（--with-evidence 不可发现）：%q", errP)
	}

	// ---- ② `--with-evidence` 档 · 机器面（与原文逐字相等）----
	rcE, outE, errE := cseRun(t, sid, true, []string{"message_id", "content"})
	if rcE != exitOK {
		t.Fatalf("`--with-evidence` rc=%d（want %d）· stderr=%q", rcE, exitOK, errE)
	}
	envE := cssShowDecode(t, outE)
	if len(envE.Items) != len(wantEvidence) {
		t.Fatalf("`--with-evidence` items=%d（want %d）· 原文=%q", len(envE.Items), len(wantEvidence), outE)
	}
	defBytes, evBytes := 0, 0
	for i, want := range wantEvidence {
		got := envE.Items[i]["content"]
		if got != want {
			t.Fatalf("`--with-evidence` items[%d] 与原文**不逐字相等**\n got=%q\nwant=%q", i, got, want)
		}
		evBytes += len(got)
		defBytes += len(wantDefault[i])
	}
	if !strings.Contains(envE.Items[0]["content"], "[EXEC") || !strings.Contains(envE.Items[0]["content"], "[SIG") {
		t.Fatalf("`--with-evidence` 档工具消息两行取证头不齐：%q", envE.Items[0]["content"])
	}
	if !strings.Contains(envE.Items[1]["content"], "[EXEC") || !strings.Contains(envE.Items[1]["content"], "[SIG") {
		t.Fatalf("`--with-evidence` 档助手转抄两行取证头不齐：%q", envE.Items[1]["content"])
	}
	if defBytes >= evBytes {
		t.Fatalf("默认档（%d 字节）没有比 `--with-evidence` 档（%d 字节）更小", defBytes, evBytes)
	}
	t.Logf("同一会话两档字节数：默认 %d → --with-evidence %d（少 %d）", defBytes, evBytes, evBytes-defBytes)

	// ---- ② `--with-evidence` 档 · 行式面（逐字：raw cell == tsvEscape(原文)）----
	rcEP, outEP, errEP := cseRun(t, sid, true, nil)
	if rcEP != exitOK {
		t.Fatalf("`--with-evidence` 行式面 rc=%d（want %d）· stderr=%q", rcEP, exitOK, errEP)
	}
	cellsEP := cseRawContentCells(t, outEP)
	if len(cellsEP) != len(wantEvidence) {
		t.Fatalf("`--with-evidence` 行式面 %d 行（want %d）", len(cellsEP), len(wantEvidence))
	}
	for i, want := range wantEvidence {
		esc, _ := tsvEscape(want)
		if cellsEP[i] != esc {
			t.Fatalf("`--with-evidence` 行式面第 %d 格与原文逐字节不符\n got=%q\nwant=%q", i, cellsEP[i], esc)
		}
	}

	// ---- ④ 旗标真在解析面（门73 面⑧/⑨：usage 写了就必须真读、裸形不许收值）----
	invOn, errOn := parseInvocation([]string{"chat", "show", "--with-evidence"})
	if errOn != nil || invOn == nil {
		t.Fatalf("`--with-evidence` 过不了解析面：err=%v", errOn)
	}
	if !invOn.withEvidence {
		t.Fatalf("解析面没把 `--with-evidence` 置进 inv.withEvidence（真跑会被当未知旗标或静默无痕）")
	}
	if got := invOn.flagVal("--with-evidence"); got != "" {
		t.Fatalf("`--with-evidence` 是布尔、不许收值（面⑨）：flagVal=%q", got)
	}
	invOff, errOff := parseInvocation([]string{"chat", "show"})
	if errOff != nil || invOff == nil || invOff.withEvidence {
		t.Fatalf("不给 `--with-evidence` 时 inv.withEvidence 应为假：err=%v inv=%+v", errOff, invOff)
	}
	// ★ 门73 改名消歧的**回归牙**：`--evidence` 在 `chat show` 上一律走**取值**义，
	//   ✗ 不许再把布尔位置真（旧写法 `chat show <id> --evidence --json …` 现在不会静默变义）。
	invOld, errOld := parseInvocation([]string{"chat", "show", "s-1", "--evidence", "--json", "message_id"})
	if errOld != nil || invOld == nil {
		t.Fatalf("`chat show --evidence`（旧写法）不该退 2：err=%v", errOld)
	}
	if invOld.withEvidence {
		t.Fatalf("`chat show --evidence` 又被当成布尔档 ⇒ 同名两义没消干净")
	}

	// ---- ⑤ 值旗标 `--evidence` 一字不动（`task done` / `gap *` 的取值义）----
	//   `--evidence` 本来就是值旗标（`task done --evidence '<cmd=… · rc=… · reading=…>'`）；
	//   改名消歧后它与布尔档**再无同名关系**，这里钉死两侧互不影响。
	const wantEv = "cmd=zerg task show t-1 · rc=0 · reading=t-1 status=queued"
	invTask, errTask := parseInvocation([]string{"task", "done", "t-1", "--evidence", wantEv})
	if errTask != nil || invTask == nil {
		t.Fatalf("`task done --evidence <值>` 过不了解析面：err=%v", errTask)
	}
	if got := invTask.flagVal("--evidence"); got != wantEv {
		t.Fatalf("`task done --evidence` 的值被吞：got=%q want=%q", got, wantEv)
	}
	if invTask.withEvidence {
		t.Fatalf("`task done --evidence <值>` 被误判成 `chat show` 的布尔档")
	}
}

// ★ T78 格①：`chat show --help` 的**三档对照表**三行齐 —— 判据只看真渲染面
// （`cmdUsageHelp` = `--help` 的唯一出口），✗ 不读 `cmd.args` 原文：读原文的话，
// 渲染器把表切歪 / 串位也照样绿。
//
// 为什么要这张表（蛋实测）：三档语义分散在各参数行 ⇒ 看到「已裁头部 N 条」「已隐去 N 行取证头」
// 会误判成 `--full` 失效；表把「管什么 / 不管什么」并排，一眼看出是另一档在管。
func TestChatShowHelpThreeFlagTable(t *testing.T) {
	var c *command
	for _, x := range catalog() {
		if joinPath(x.path) == "chat show" {
			c = x
			break
		}
	}
	if c == nil {
		t.Fatal("命令树里没有 chat show")
	}
	var buf bytes.Buffer
	if rc := cmdUsageHelp(c, &buf); rc != exitOK {
		t.Fatalf("`chat show --help` rc=%d（want %d）", rc, exitOK)
	}
	face := buf.String()
	if !strings.Contains(face, "| 旗标 | 管什么 | 不管什么 |") {
		t.Fatalf("对照表缺表头：\n%s", face)
	}
	if !strings.Contains(face, "三档各管一格") {
		t.Fatalf("对照表缺「三档各管一格」那句：\n%s", face)
	}
	rows := []string{}
	for _, ln := range strings.Split(face, "\n") {
		s := strings.TrimSpace(ln)
		if strings.HasPrefix(s, "| `--") {
			rows = append(rows, s)
		}
	}
	if len(rows) != 3 {
		t.Fatalf("对照表数据行 = %d（want 3）：%v", len(rows), rows)
	}
	for _, flag := range []string{"`--limit", "`--full`", "`--with-evidence`"} {
		ok := false
		for _, r := range rows {
			cells := strings.Split(strings.Trim(r, "|"), "|")
			if len(cells) != 3 {
				t.Fatalf("表行不是三格（旗标/管什么/不管什么）：%q", r)
			}
			if !strings.Contains(cells[0], flag) {
				continue
			}
			if strings.TrimSpace(cells[1]) == "" {
				t.Fatalf("%s 行缺「管什么」描述：%q", flag, r)
			}
			if strings.TrimSpace(cells[2]) == "" {
				t.Fatalf("%s 行缺「不管什么」描述：%q", flag, r)
			}
			ok = true
		}
		if !ok {
			t.Fatalf("对照表缺 %s 行：%v", flag, rows)
		}
	}
}
