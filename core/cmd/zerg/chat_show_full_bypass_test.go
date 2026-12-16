// chat_show_full_bypass_test.go —— D01 / D02 的回归牙（2026-11-06 · 双蛋交叉确认的两处真缺陷）。
//
//	D01：`chat show --full` 被**全局 8000 字输出窗**截断（实测「只有前 8000 字符 / 共 10465 字符」）
//	     ⇒ 默认档那句「看全：加 --full」等于撒谎。本件钉三面：
//	     ① >10000 字符的会话 `--full` 与库内 `content` **逐字相同**、没有任何截断标记；
//	     ② `--out <件>` 把**未裁**正文落盘并回一行回执（路径 + 字节数 + sha256 前 16 · 与 `gap ls` /
//	        `task ls` 同一口径；人面 1200 字符截断也不许进来 —— 三族试点 3×3 格里的 chat 那三格在本档）；
//	     ③ 默认档的「看全」提示**同时**给 `--full` 与 `--out`（两个出口都可发现）。
//	D02：默认档只隐去**整行**取证头，正文行内嵌的 `[EXEC x-…]` / `[SIG] …` 仍露出。
//	     ④ 行内片段被剔、`--with-evidence` 逐字还原；
//	     ⑤ 负控：`[EXECUTABLE]` / `[SIGMA]` 这类普通方括号文本**一个字节都不许动**。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cssBigBody —— >10000 字符的正文（D01 的实测量级：10465 字符那一档）。
func cssBigBody() string {
	body := strings.Repeat("甲乙丙丁戊己庚辛壬癸", 1001) // 10010 字符
	for len([]rune(body)) <= 10000 {
		body += "甲"
	}
	return body
}

// cssBigFixture —— 一条超长正文 + 一条短正文（短的那条是「不许被污染」的负控）。
func cssBigFixture(t *testing.T) (cssShowFixture, string) {
	t.Helper()
	f := cssShowFixtureNew()
	body := cssBigBody()
	f.userBody = body
	f.asstBody = "短正文"
	if n := len([]rune(body)); n <= 10000 {
		t.Fatalf("夹具正文只有 %d 字符（要 >10000 才够撞 8000 窗）", n)
	}
	cssShowStub(t, f)
	return f, body
}

// cssOutRun —— 直调 `cmdChatShow`，带上 `--out <件>`（与解析面同一格 `inv.kv["--out"]`）。
func cssOutRun(t *testing.T, sid, outPath string, full bool, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "show"}, args: []string{sid},
		orig: []string{"zerg", "chat", "show", sid}, kv: map[string][]string{}}
	inv.kv["--out"] = []string{outPath}
	inv.full = full
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatShow(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// TestChatShowFullFlagKeeps10kBodyVerbatim —— ① >10000 字符会话：`--full` 与库内 content 逐字相同。
func TestChatShowFullFlagKeeps10kBodyVerbatim(t *testing.T) {
	f, body := cssBigFixture(t)

	rcJSON, outJSON, errJSON := cssFullRun(t, f.sid, false, []string{"content"})
	if rcJSON != exitOK {
		t.Fatalf("`--json content` rc=%d（want %d）· stderr=%q", rcJSON, exitOK, errJSON)
	}
	want := cssShowDecode(t, outJSON).Items[0]["content"]
	if want != body {
		t.Fatalf("库内 content 与夹具不逐字：%d / %d 字符", len([]rune(want)), len([]rune(body)))
	}

	rc, out, errOut := cssFullRun(t, f.sid, true, nil)
	if rc != exitOK {
		t.Fatalf("`--full` rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	got := cssShowTSVLastCol(t, out)[0]
	if got != want {
		t.Fatalf("`--full` 与 `--json content` 不逐字：got %d 字符 / want %d 字符", len([]rune(got)), len([]rune(want)))
	}
	// 无截断标记（三层：人面 1200 / 全局 8000 窗 / 旧「省略」说法）。
	for _, marker := range []string{"已省略", "只有前", "输出已截断", "看全："} {
		if strings.Contains(got, marker) {
			t.Fatalf("`--full` 档仍带截断标记 %q（正文 %d 字符）", marker, len([]rune(got)))
		}
	}
}

// TestChatShowDefaultsHintsFullAndOut —— ③ 默认档截断处**同时**给 `--full` 与 `--out` 两个出口。
func TestChatShowDefaultsHintsFullAndOut(t *testing.T) {
	f, body := cssBigFixture(t)
	rc, out, errOut := cssFullRun(t, f.sid, false, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	got := cssShowTSVLastCol(t, out)[0]
	if !strings.Contains(got, "已省略") || len([]rune(got)) >= len([]rune(body)) {
		t.Fatalf("默认档没截断：%d 字符 / 原文 %d 字符", len([]rune(got)), len([]rune(body)))
	}
	if !strings.Contains(got, "--full") {
		t.Fatalf("截断提示没给 `--full`：...%q", tailOfRunes(got, 160))
	}
	if !strings.Contains(got, "--out") {
		t.Fatalf("截断提示没给 `--out`：...%q", tailOfRunes(got, 160))
	}
}

// TestChatShowOutReceiptMatchesFile —— ① `--out <件>`：件 = **未裁读面正文**，stdout 只剩一行回执，
// 回执里的字节数 / sha256 前 16 由件自证（与 `gap ls` / `task ls` 同一口径）。
func TestChatShowOutReceiptMatchesFile(t *testing.T) {
	f, body := cssBigFixture(t)
	dir := t.TempDir()
	t.Setenv("ZERG_FS_WRITE_EXTRA_ROOTS", dir) // 落点判据走 `fs` 那一套 ⇒ 临时目录要先登记成允许根
	path := filepath.Join(dir, "session.txt")
	rc, out, errOut := cssOutRun(t, f.sid, path, false, nil)
	if rc != exitOK {
		t.Fatalf("`--out` rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	if n := strings.Count(strings.TrimSuffix(out, "\n"), "\n"); n != 0 {
		t.Fatalf("stdout 应只有一行回执（✗ 再把全文打一遍），实得 %q", out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("`--out` 没落盘 %s：%v", path, err)
	}
	sum := sha256.Sum256(raw)
	want := fmt.Sprintf("已写入 %s · %d 字节 · sha256 %s", path, len(raw), hex.EncodeToString(sum[:])[:16])
	if strings.TrimSpace(out) != want {
		t.Fatalf("回执与件不符\n实得 %q\nwant %q", strings.TrimSpace(out), want)
	}
	s := string(raw)
	if !strings.Contains(s, body) {
		t.Fatalf("落盘件里正文不逐字（%d 字节 · 正文 %d 字符）", len(raw), len([]rune(body)))
	}
	if strings.Contains(s, "已省略") || strings.Contains(s, "只有前") {
		t.Fatalf("落盘件里出现了截断标记（`--out` 必须未裁）")
	}
	if !strings.Contains(errOut, "未裁正文") {
		t.Fatalf("stderr 没交代「这是未裁那一份」：%q", errOut)
	}
}

// TestChatShowNoOutKeepsClippedTableFace —— ② 不给 `--out` ⇒ 旧面逐字节不变：TSV 表头 + 1200 字符截断
// 提示 + 零回执行（`--out` 那条外壳对它是直通，不碰一个字节）。
func TestChatShowNoOutKeepsClippedTableFace(t *testing.T) {
	f, _ := cssBigFixture(t)
	rc, out, errOut := cssShowRun(t, f.sid, true, "", nil)
	if rc != exitOK {
		t.Fatalf("不带 `--out` rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	if strings.Contains(out, "已写入") {
		t.Fatalf("不带 `--out` 却出现了落盘回执：%q", tailOfRunes(out, 120))
	}
	if !strings.HasPrefix(out, "message_id\trole\ttimestamp\tcontent\n") {
		t.Fatalf("旧面表头变了：%q", tailOfRunes(out, 120))
	}
	if !strings.Contains(out, "看全") || !strings.Contains(out, "--out") {
		t.Fatalf("旧面的「看全」提示不见了（`--full` / `--out` 都要有）：%q", tailOfRunes(out, 200))
	}
}

// TestChatShowOutBadPathRc2 —— ③ 落点不在允许根内 ⇒ rc=2 · stdout 0 字节 · 件不存在 · 判词点名。
func TestChatShowOutBadPathRc2(t *testing.T) {
	f, _ := cssBigFixture(t)
	t.Setenv("ZERG_FS_WRITE_EXTRA_ROOTS", "")
	path := filepath.Join(t.TempDir(), "nope", "x.txt")
	rc, out, errOut := cssOutRun(t, f.sid, path, false, nil)
	if rc != exitUsage {
		t.Fatalf("仓外落点 rc=%d（want %d）· out=%q · stderr=%q", rc, exitUsage, out, errOut)
	}
	if out != "" {
		t.Fatalf("被拒还往 stdout 打了正文（%d 字节）⇒ 静默退档", len(out))
	}
	if !strings.Contains(errOut, "不在允许根内") || !strings.Contains(errOut, "退码 2") {
		t.Fatalf("判词没点名原因：%q", errOut)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("被拒却落了件（%v）", err)
	}
}

// TestChatShowStripsInlineEvidence —— ④ 正文**行内**嵌的 `[EXEC …]` / `[SIG] …` 默认档剔除、
// `--with-evidence` 逐字还原；⑤ 负控 `[EXECUTABLE]` / `[SIGMA]` 不动。
func TestChatShowStripsInlineEvidence(t *testing.T) {
	const sid = "chat_20261106_101500_d020d0"
	inline := "已写 1 件 [EXEC x-a7f47b29]（凭据）\n" +
		"结论：rc=0 [SIG] sig_alg=hmac-sha256 tool=zerg rc=0 exec_id=x-a7f47b29 sig=9fffd826 已核对\n"
	negative := "普通回答，没有取证片段。\n[EXECUTABLE] 这行不是取证头\n[SIGMA] 也不是\n"
	wantStrip := "已写 1 件 （凭据）\n结论：rc=0 已核对\n"

	cseStub(t, sid, []map[string]any{
		{"id": 201, "role": "assistant", "content": inline, "timestamp": 1.0, "active": true},
		{"id": 202, "role": "assistant", "content": negative, "timestamp": 2.0, "active": true},
	})

	// 默认档：行内片段被剔（① 逐字节比），负控两行一字不动（②）。
	rc, out, errOut := cseRun(t, sid, false, []string{"message_id", "content"})
	if rc != exitOK {
		t.Fatalf("默认档 rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	items := cssShowDecode(t, out).Items
	if len(items) != 2 {
		t.Fatalf("items=%d（want 2）· %q", len(items), out)
	}
	if got := items[0]["content"]; got != wantStrip {
		t.Fatalf("行内取证片段没剔干净\n got=%q\nwant=%q", got, wantStrip)
	}
	if got := items[0]["content"]; strings.Contains(got, "[EXEC") || strings.Contains(got, "[SIG") {
		t.Fatalf("默认档仍露出内嵌取证：%q", got)
	}
	if got := items[1]["content"]; got != negative {
		t.Fatalf("负控（`[EXECUTABLE]` / `[SIGMA]`）被误剔\n got=%q\nwant=%q", got, negative)
	}

	// 行式面：行数不变（只剔内嵌、不删行），且 stderr 自报「N 处内嵌」。
	_, outP, errP := cseRun(t, sid, false, nil)
	if cells := cseRawContentCells(t, outP); len(cells) != 2 {
		t.Fatalf("行式面 %d 行（want 2）—— 内嵌剔除不该删整行", len(cells))
	}
	if !strings.Contains(errP, "已隐去") || !strings.Contains(errP, "2 处内嵌") {
		t.Fatalf("stderr 没自报内嵌剔除数（应含「2 处内嵌」）：%q", errP)
	}

	// `--with-evidence`：逐字还原（内嵌片段一个字节不少）。
	rcE, outE, errE := cseRun(t, sid, true, []string{"message_id", "content"})
	if rcE != exitOK {
		t.Fatalf("`--with-evidence` rc=%d（want %d）· stderr=%q", rcE, exitOK, errE)
	}
	itemsE := cssShowDecode(t, outE).Items
	if got := itemsE[0]["content"]; got != inline {
		t.Fatalf("`--with-evidence` 没逐字还原\n got=%q\nwant=%q", got, inline)
	}
	if got := itemsE[1]["content"]; got != negative {
		t.Fatalf("`--with-evidence` 档负控被改：%q", got)
	}
}

// tailOfRunes —— 取尾部 n 个字符（日志用 · ✗ 按字节切会把中文切坏）。
func tailOfRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}
