// family_chat_verify_test.go —— `zerg chat verify` 的 CLI 牙（GAP-20261030-03 · P2）。
//
// 钉三件：
//
//	① 三态**同页共存**时逐条分得清（ok / bad / unsigned），且 bad 一出就退 1；
//	② `--limit N` 只验**最后** N 条（穷举面由人显式要 —— ✗ 悄悄只验一条）；
//	③ **密钥缺失 ⇒ 8**（✗ 不降级、✗ 不把「验不了」说成「过了」）。
//
// 桩主控按真端点形状回包（`GET /api/chat/sessions/{id}` ⇒ `{session, messages[]}`），
// 消息里的回执是**真签出来的**（`chat.ExecReceiptSigLine`），不是手写字符串 —— 否则
// 「验签器与签名器各错一半、正好对上」这种假绿就抓不住。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// cvSignedReceipt —— 用**传给被测命令的同一把密钥**签一段真回执（rc 行 · EXEC 行 · SIG 行 · 正文）。
func cvSignedReceipt(t *testing.T, argv []string, rc int, stdout, execID string) string {
	t.Helper()
	sigLine, err := chat.ExecReceiptSigLine(chat.ZergCmdToolName, argv, rc, chatShaForTest(stdout), execID,
		time.Date(2026, 11, 4, 15, 20, 11, 0, time.UTC))
	if err != nil {
		t.Fatalf("签名面不可用（密钥应先由 CLI 侧共用同一把）：%v", err)
	}
	return "rc=" + strconv.Itoa(rc) + "\n" +
		"[EXEC " + execID + "] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它，没带即视为未取证\n" +
		sigLine + "\n--- stdout ---\n" + stdout
}

// chatShaForTest —— 正文摘要（测试侧自己算一遍：与被测件同一算法、不同实现路径）。
func chatShaForTest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// cvStub —— 起桩主控：把一组消息（role/content）挂在 `GET /api/chat/sessions/{sid}` 上。
func cvStub(t *testing.T, sid string, msgs []map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, sid) {
			http.Error(w, `{"error":"no such session"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session":  map[string]any{"id": sid, "title": "回执验签", "source": "cli"},
			"messages": msgs,
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
}

// cvRun —— 直调 `cmdChatVerify`（与命令行同一组旗标）。
func cvRun(t *testing.T, sid string, limit int, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "verify"}, kv: map[string][]string{}, args: []string{sid}}
	if limit > 0 {
		inv.kv["--limit"] = []string{strconv.Itoa(limit)}
	}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatVerify(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// cvFixture —— 三条消息：① 真回执（ok）· ② 真回执但 rc 被改成 1（bad）· ③ 模型自编（unsigned）。
func cvFixture(t *testing.T) []map[string]any {
	t.Helper()
	good := cvSignedReceipt(t, []string{"zerg", "fs", "write", "core/x.go"}, 0,
		"已写 core/x.go · 128 字节 · sha 2fa251c6 → db01d92e\n", "x-1a2b3c4d")
	tampered := strings.Replace(good, "rc=0\n", "rc=1\n", 1) // 只改**首行那个 rc**（模型最爱的假 rc）
	forged := "rc=0\n[EXEC x-deadbeef] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它，没带即视为未取证\n" +
		"--- stdout ---\n已写 3 件 · sha 12345678 → 9abcdef0\n"
	return []map[string]any{
		{"id": 3487, "role": "assistant", "content": good, "timestamp": 1.0},
		{"id": 3488, "role": "assistant", "content": tampered, "timestamp": 2.0},
		{"id": 3489, "role": "assistant", "content": forged, "timestamp": 3.0},
	}
}

// TestChatVerifyThreeStates —— ① 三态逐条分得清 + bad/unsigned 都退 1（未签名 ≠ ok）。
func TestChatVerifyThreeStates(t *testing.T) {
	const sid = "chat_20261104_152011_ab12cd"
	// 先备一把密钥（与 CLI 共用同一 env 落点；删掉也不是这里的事）
	keyPath := filepath.Join(t.TempDir(), "exec-receipt.key")
	t.Setenv(chat.ExecSigKeyEnv, keyPath)
	if _, err := chat.EnsureExecSigKey(); err != nil {
		t.Fatalf("备密钥失败：%v", err)
	}
	cvStub(t, sid, cvFixture(t))

	rc, out, errOut := cvRun(t, sid, 0, []string{"state", "exec_id", "rc", "detail"})
	if rc != exitCodeOf("failed") {
		t.Fatalf("页里有 bad/unsigned ⇒ 必须退 %d，实得 %d\nstdout:\n%s\nstderr:\n%s",
			exitCodeOf("failed"), rc, out, errOut)
	}
	var env struct {
		Items []struct {
			State  string `json:"state"`
			ExecID string `json:"exec_id"`
			Detail string `json:"detail"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &env); err != nil {
		t.Fatalf("`--json` 输出不是合法 JSON：%v\n原文：%s", err, out)
	}
	if len(env.Items) != 3 {
		t.Fatalf("应验 3 条回执，实得 %d 条：%+v", len(env.Items), env.Items)
	}
	want := []struct{ state, id, detail string }{
		{"ok", "x-1a2b3c4d", ""},
		{"bad", "x-1a2b3c4d", "rc_mismatch"},
		{"unsigned", "x-deadbeef", ""},
	}
	for i, w := range want {
		got := env.Items[i]
		if got.State != w.state || got.ExecID != w.id || got.Detail != w.detail {
			t.Fatalf("第 %d 条不符：want {%s %s %s} got {%s %s %s}",
				i+1, w.state, w.id, w.detail, got.State, got.ExecID, got.Detail)
		}
	}
	if !strings.Contains(errOut, "verdict=failed") {
		t.Fatalf("判词行缺失（人面唯一结论）：%s", errOut)
	}
	// 人面（不带 --json）：表格必须逐条可读 —— 三态同页时「一眼分得出」是这条命令的全部意义。
	rc2, out2, errOut2 := cvRun(t, sid, 0, nil)
	if rc2 != exitCodeOf("failed") {
		t.Fatalf("人面退码应同为 %d，实得 %d", exitCodeOf("failed"), rc2)
	}
	t.Logf("人面输出（三态同页）：\n%s%s", out2, errOut2)
}

// TestChatVerifyAllOKExitsZero —— 全 ok ⇒ 0（不然「验过了」与「验不过」分不开）。
func TestChatVerifyAllOKExitsZero(t *testing.T) {
	const sid = "chat_20261104_152011_ff00aa"
	t.Setenv(chat.ExecSigKeyEnv, filepath.Join(t.TempDir(), "exec-receipt.key"))
	if _, err := chat.EnsureExecSigKey(); err != nil {
		t.Fatalf("备密钥失败：%v", err)
	}
	good := cvSignedReceipt(t, []string{"zerg", "gap", "ls"}, 0, "GAP-1 中文\n", "x-00c0ffee")
	cvStub(t, sid, []map[string]any{{"id": 10, "role": "assistant", "content": good, "timestamp": 1.0}})
	rc, out, errOut := cvRun(t, sid, 0, []string{"state", "exec_id"})
	if rc != exitOK {
		t.Fatalf("全 ok ⇒ 必须退 0，实得 %d\nstdout:%s\nstderr:%s", rc, out, errOut)
	}
	if !strings.Contains(out, `"state":"ok"`) || !strings.Contains(errOut, "verdict=ok") {
		t.Fatalf("ok 没体现出来：stdout=%s stderr=%s", out, errOut)
	}
}

// TestChatVerifyLimitKeepsLastN —— ② `--limit 1` 只验最后一条（unsigned）⇒ 3 条里只出 1 行。
func TestChatVerifyLimitKeepsLastN(t *testing.T) {
	const sid = "chat_20261104_152011_0a0b0c"
	t.Setenv(chat.ExecSigKeyEnv, filepath.Join(t.TempDir(), "exec-receipt.key"))
	if _, err := chat.EnsureExecSigKey(); err != nil {
		t.Fatalf("备密钥失败：%v", err)
	}
	cvStub(t, sid, cvFixture(t))
	rc, out, errOut := cvRun(t, sid, 1, []string{"state", "exec_id"})
	if rc != exitCodeOf("failed") {
		t.Fatalf("最后一条是 unsigned ⇒ 退 1，实得 %d", rc)
	}
	if n := strings.Count(out, `"exec_id"`); n != 1 {
		t.Fatalf("`--limit 1` 应只出 1 条，实得 %d 条：%s", n, out)
	}
	if !strings.Contains(out, "x-deadbeef") || !strings.Contains(errOut, "回执 3 条（本页验 1 条）") {
		t.Fatalf("裁剪口径不对（应报「共 3 条 · 本页验 1 条」）：stdout=%s stderr=%s", out, errOut)
	}
}

// TestChatVerifyKeyMissingIsBlocked —— ③ 密钥缺失 ⇒ 8（✗ 不降级成空密钥、✗ 不当「过了」）。
func TestChatVerifyKeyMissingIsBlocked(t *testing.T) {
	const sid = "chat_20261104_152011_999999"
	// 先把夹具签出来（这一步本身会按需生成密钥）—— 之后再把落点挪到一个**不存在**的件：
	// 顺序反了就等于「夹具替你生成了一把 ⇒ 永远验不缺失」。
	fixture := cvFixture(t)
	t.Setenv(chat.ExecSigKeyEnv, filepath.Join(t.TempDir(), "nope", "exec-receipt.key"))
	cvStub(t, sid, fixture)
	rc, out, errOut := cvRun(t, sid, 0, []string{"state"})
	if rc != exitCodeOf("blocked") {
		t.Fatalf("密钥缺失必须退 %d（blocked），实得 %d\nstdout:%s\nstderr:%s",
			exitCodeOf("blocked"), rc, out, errOut)
	}
	if !strings.Contains(errOut, "sig_key_missing") {
		t.Fatalf("错误明细必须点名 sig_key_missing（机器面读 kind/detail）：%s", errOut)
	}
	if strings.Contains(out, `"state"`) {
		t.Fatalf("没有密钥时不许给任何 state（说了就是编的）：%s", out)
	}
}
