// chat_show_full_hint_test.go —— task-1793888592884714000 的回归牙（「看全」入口那一格）：
//
//	① 人面默认档：每条正文超 1200 字符即截断，且**截断处自带一句可照抄的看全命令**
//	   （修前只有 `[省略 N 字符]`，读面无处补看 ⇒ 只能猜/放弃）；
//	② `--full`：人面逐字全给（一个字节都不少）；
//	③ `--json`（机器面）：**恒不裁** —— 人面可裁，机器面保真，这是本族既有的分面口径。
package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestChatShowLongBodyClipsWithFullHint —— ① 默认档：截短 + 截断处给出可照抄的看全命令。
func TestChatShowLongBodyClipsWithFullHint(t *testing.T) {
	f, body := cssFullFixture(t)
	rc, out, errOut := cssFullRun(t, f.sid, false, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	cells := cssShowTSVLastCol(t, out)
	if len(cells) != 2 {
		t.Fatalf("行式面 %d 行（want 2）", len(cells))
	}
	got := cells[0]
	if len([]rune(got)) >= len([]rune(body)) {
		t.Fatalf("默认档没截断：%d 字符（原文 %d 字符）", len([]rune(got)), len([]rune(body)))
	}
	// 截断点之前必须是原文**逐字**（✗ 顺手把正文改了）。
	if !strings.HasPrefix(got, string([]rune(body)[:chatShowBodyClipRunes])) {
		t.Fatalf("截断点之前的正文被改了（应是原文前 %d 字符）：%q", chatShowBodyClipRunes, got[:40])
	}
	wantHint := "zerg chat show " + f.sid + " --limit 2 --full"
	if !strings.Contains(got, wantHint) {
		t.Fatalf("截断处没有可照抄的看全命令 %q：...%q", wantHint, got[len(got)-140:])
	}
	if !strings.Contains(got, "已省略") {
		t.Fatalf("截断处没自报省了多少：...%q", got[len(got)-140:])
	}
	// 负控：短正文那条**不许**挂截断记号（缺省档不能顺手污染正常输出）。
	if strings.Contains(cells[1], "已省略") {
		t.Fatalf("短正文也被标了截断：%q", cells[1])
	}
}

// TestChatShowFullFlagKeepsBodyVerbatim —— ② `--full`：人面逐字全给。
func TestChatShowFullFlagKeepsBodyVerbatim(t *testing.T) {
	f, body := cssFullFixture(t)
	inv, err := parseInvocation([]string{"chat", "show", f.sid, "--full"})
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if !inv.full {
		t.Fatalf("`--full` 没被解析成 inv.full ⇒ 该命令等于不可用")
	}
	rc, out, errOut := cssFullRun(t, f.sid, true, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	if got := cssShowTSVLastCol(t, out)[0]; got != body {
		t.Fatalf("`--full` 档正文不逐字：got %d 字符 / want %d", len([]rune(got)), len([]rune(body)))
	}
}

// TestChatShowJSONNeverClipsBody —— ③ 机器面（`--json content`）恒逐字，不受人面截断影响。
func TestChatShowJSONNeverClipsBody(t *testing.T) {
	f, body := cssFullFixture(t)
	rc, out, errOut := cssFullRun(t, f.sid, false, []string{"content"})
	if rc != exitOK {
		t.Fatalf("rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	if got := cssShowDecode(t, out).Items[0]["content"]; got != body {
		t.Fatalf("机器面被裁了：got %d 字符 / want %d", len([]rune(got)), len([]rune(body)))
	}
}

// cssFullFixture —— 两格桩：一条超长正文（4000 字符）+ 一条短正文（截断的成对负控）。
func cssFullFixture(t *testing.T) (cssShowFixture, string) {
	t.Helper()
	f := cssShowFixtureNew()
	body := strings.Repeat("这是一段很长的正文🙂", 400) // 4000 字符 > chatShowBodyClipRunes
	f.userBody = body
	f.asstBody = "短正文"
	cssShowStub(t, f)
	return f, body
}

// cssFullRun —— 直调 `cmdChatShow`（`full` 走 `inv.full`，与解析面同一格）。
func cssFullRun(t *testing.T, sid string, full bool, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "show"}, args: []string{sid},
		orig: []string{"zerg", "chat", "show", sid}, kv: map[string][]string{}}
	inv.full = full
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatShow(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}
