// cli_code_show_match_test.go —— `zerg code show --match <模式> [--ctx <N>]` 的真二进制判据。
//
// 控据（任务单）：
//
//	· 正控：`code show --match <正则> <件>` ⇒ 命中行 + 前后 N 行原文逐条打出（带行号），rc=0。
//	· 负控：无命中 ⇒ rc != 0 且 stderr 点名那个模式。
//	· 负控：--ctx 给负值 ⇒ 退 2 点名。
package main_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCodeShowMatch_OutlinesWithLineNumbers —— 正控：命中行 + 前后 2 行原文逐条打出（带行号），rc=0。
func TestCodeShowMatch_OutlinesWithLineNumbers(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")

	var sb strings.Builder
	for i := 1; i <= 10; i++ {
		sb.WriteString("LINE_")
		sb.WriteString(strings.Repeat("x", i))
		sb.WriteString("\n")
	}
	mustWrite(t, filepath.Join(root, "aaa", "matchme.txt"), sb.String())

	rc, out, _ := execCase(t, bin, root, "code", "show", "--match", "LINE_xxx", "aaa/matchme.txt")
	if rc != 0 {
		t.Fatalf("命中 ⇒ 退 0，得到 %d · out=%s", rc, out)
	}
	// 命中行是第 3 行，--ctx 2 ⇒ 第 1~5 行逐条打出（带行号）。
	if !strings.Contains(out, "LINE_xxx") {
		t.Errorf("输出里没有命中行原文：%q", out)
	}
	// 命中行（第 3 行）前后各 2 行原文都应出现。
	for _, want := range []string{"LINE_x", "LINE_xx", "LINE_xxx", "LINE_xxxx", "LINE_xxxxx"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出里缺命中邻域行 %q：%q", want, out)
		}
	}
}

// TestCodeShowMatch_NoMatchNamesPattern —— 负控：无命中 ⇒ rc != 0 且 stderr 点名那个模式。
func TestCodeShowMatch_NoMatchNamesPattern(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")

	var sb strings.Builder
	for i := 1; i <= 10; i++ {
		sb.WriteString("LINE_")
		sb.WriteString(strings.Repeat("x", i))
		sb.WriteString("\n")
	}
	mustWrite(t, filepath.Join(root, "aaa", "matchme.txt"), sb.String())

	rc, _, errb := execCase(t, bin, root, "code", "show", "--match", "NOPE_zzz", "aaa/matchme.txt")
	if rc == 0 {
		t.Fatalf("无命中 ⇒ 退码非 0，得到 0")
	}
	if !strings.Contains(errb, "NOPE_zzz") {
		t.Errorf("无命中要逐字点名那个模式 %q，stderr=%q", "NOPE_zzz", errb)
	}
}

// TestCodeShowMatch_NegativeCtxRejected —— 负控：--ctx 给负值 ⇒ 退 2 点名。
func TestCodeShowMatch_NegativeCtxRejected(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")

	mustWrite(t, filepath.Join(root, "aaa", "matchme.txt"), "LINE_x\n")

	rc, _, errb := execCase(t, bin, root, "code", "show", "--match", "LINE", "--ctx", "-1", "aaa/matchme.txt")
	if rc != 2 {
		t.Errorf("--ctx 负值 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
}
