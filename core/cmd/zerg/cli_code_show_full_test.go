// cli_code_show_full_test.go —— `code show <件>`（整件读）**长行行尾被裁**的判据件。
//
// 病（edge-node 蛋实测 2026-11-06）：`zerg code show README.md` 抬头写「整件读（共 101 行）」，可其中 4 行被
// 一行 200 字的上限**静默**换成 `…`（`go test ./core/cm…` 断在半句）⇒ 调用方把残片当全件、无法完整理解一个件。
// 行数一行没少、**字**少了 —— 只有按字判才看得见，故抬头与退出码都不报。
//
// 治法（✗ 不改默认输出 · ✗ 不新造旗标名）：续读旗标 = 既有 `--full`（`main.go:1745` 上户口 ·
// 缺口 `GAP-20260927-09`「长行不截断」）；只补「裁了几行 + 两条可照抄的续读命令」。
//
// 四组判据：① 不给旗标 ⇒ stdout 与改前**逐字节相同**（200 字 + `…`）· ② `--full` 拿得到后段
// （那条照抄命令**真跑**）· ③ 裁了必须明报并点名行号 · ④ 越界 ⇒ rc=2 且点名（`--offset`）。
package main_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// codeShowFullFile —— 造三行：短行 / 长行（268 字，尾标 `TAILMARK` 落在 200 字之后）/ 短行。
func codeShowFullFile(t *testing.T, root string) (rel, long string) {
	t.Helper()
	rel = "long/long.txt"
	long = strings.Repeat("x", 260) + "TAILMARK"
	mustWrite(t, filepath.Join(root, rel), "HEAD\n"+long+"\nEND\n")
	return rel, long
}

// TestCodeShowLongLine_DefaultByteIdentical —— ① 不给旗标：仍是「200 字 + `…`」，逐字节同一段。
func TestCodeShowLongLine_DefaultByteIdentical(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	rel, long := codeShowFullFile(t, root)

	rc, out, errb := execCase(t, bin, root, "code", "show", rel)
	if rc != 0 {
		t.Fatalf("整件读 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	clipped := string([]rune(long)[:200]) + "…"
	want := fmt.Sprintf("line\ttext\n1\tHEAD\n2\t%s\n3\tEND\n", clipped)
	if out != want {
		t.Fatalf("默认面必须与改前逐字节相同\n得到 %q\n应为 %q", out, want)
	}
	if !strings.Contains(errb, "整件读（共 3 行）") {
		t.Errorf("抬头必须与改前逐字一致：%q", errb)
	}
	if strings.Contains(out, "TAILMARK") {
		t.Errorf("默认面不该出 200 字之后的尾巴：%q", out)
	}
}

// TestCodeShowLongLine_ClippedReported —— ③ 裁了必须明报（行号）+ 给可照抄的两条续读命令。
func TestCodeShowLongLine_ClippedReported(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	rel, _ := codeShowFullFile(t, root)

	rc, _, errb := execCase(t, bin, root, "code", "show", rel)
	if rc != 0 {
		t.Fatalf("整件读 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "已裁 1 行行尾") || !strings.Contains(errb, "第 2 行") {
		t.Fatalf("裁了行尾必须明报「几行 / 哪几行」：%q", errb)
	}
	for _, want := range []string{
		"zerg code show " + rel + " --full",           // ① 整件不裁
		"zerg code show " + rel + ":2 --ctx 0 --full", // ② 只取该行全宽（确切行号，不是占位）
	} {
		if !strings.Contains(errb, want) {
			t.Errorf("续读命令没给这条可照抄的原话 %q：%q", want, errb)
		}
	}
}

// TestCodeShowLongLine_FullGivesTail —— ② 真跑那两条照抄命令：后段（`TAILMARK`）拿得到。
func TestCodeShowLongLine_FullGivesTail(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	rel, long := codeShowFullFile(t, root)

	// ① 「整件不裁」
	rc, out, errb := execCase(t, bin, root, "code", "show", rel, "--full")
	if rc != 0 {
		t.Fatalf("--full 整件 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, long) {
		t.Fatalf("--full 必须出整行长文（含尾标）：%q", out)
	}
	if strings.Contains(errb, "已裁") {
		t.Errorf("--full 下不该再报裁：%q", errb)
	}

	// ② 「只取该行全宽」
	rc, out, errb = execCase(t, bin, root, "code", "show", rel+":2", "--ctx", "0", "--full")
	if rc != 0 {
		t.Fatalf("<件:2> --ctx 0 --full ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, long) {
		t.Fatalf("按行续读必须出该行全宽：%q", out)
	}
	if rows := strings.Count(strings.TrimRight(out, "\n"), "\n"); rows != 1 {
		t.Errorf("--ctx 0 应只出 1 条数据行，得到 %d：%q", rows, out)
	}
}

// TestCodeShowLongLine_OffsetOutOfRange —— ④ 越界 ⇒ rc=2 + 点名（不给结论、stdout 0 字节）。
func TestCodeShowLongLine_OffsetOutOfRange(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	rel, _ := codeShowFullFile(t, root)

	for _, c := range []struct {
		argv []string
		want []string
	}{
		{[]string{"code", "show", rel, "--offset", "99"}, []string{"--offset 越界", "共 3 行", "--offset=99"}},
		{[]string{"code", "show", rel, "--offset", "0"}, []string{"--offset 要从 1 起"}},
	} {
		rc, out, errb := execCase(t, bin, root, c.argv...)
		if rc != 2 {
			t.Errorf("%v ⇒ 退 2，得到 %d · stderr=%s", c.argv, rc, errb)
		}
		for _, w := range c.want {
			if !strings.Contains(errb, w) {
				t.Errorf("%v 的报话没点到 %q：%q", c.argv, w, errb)
			}
		}
		if out != "" {
			t.Errorf("%v 用法错必须 stdout 0 字节，得到 %q", c.argv, out)
		}
	}
}
