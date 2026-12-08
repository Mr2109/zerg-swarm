package main

import (
	"bytes"
	"strings"
	"testing"
)

// TestPrintNominationFormat —— 提名段格式锁：编号从 ① 起、每条一行、以 `名字` 起句。
func TestPrintNominationFormat(t *testing.T) {
	var b bytes.Buffer
	printNomination(&b, "把 cmd 换成判据本体", "证据用真跑读数")
	got := b.String()
	want := "  提名① 把 cmd 换成判据本体\n  提名② 证据用真跑读数\n"
	if got != want {
		t.Fatalf("格式不符：\n got=%q\nwant=%q", got, want)
	}
	if !strings.HasPrefix(got, "  提名①") {
		t.Fatalf("首条应从 ① 起：%q", got[:12])
	}
}

// TestPrintNominationCaps —— 超过 5 条要截断：多到看不动等于没给。
func TestPrintNominationCaps(t *testing.T) {
	var b bytes.Buffer
	printNomination(&b, "a", "b", "c", "d", "e", "f", "g")
	if n := strings.Count(b.String(), "提名"); n != 5 {
		t.Fatalf("应截断到 5 条，实得 %d 条：%q", n, b.String())
	}
	if strings.Contains(b.String(), " f") {
		t.Fatalf("第 6 条不该出现：%q", b.String())
	}
}

// TestPrintNominationEmpty —— 零条不打印任何东西（✗ 只印个空标题）。
func TestPrintNominationEmpty(t *testing.T) {
	var b bytes.Buffer
	printNomination(&b)
	if b.Len() != 0 {
		t.Fatalf("零条时应零输出，实得 %q", b.String())
	}
}

// TestRefuseNoYesTwoSegments —— 危险档拒执必须是两段：先「拒了什么 + 零改动」，再给可粘贴的出路。
func TestRefuseNoYesTwoSegments(t *testing.T) {
	var b bytes.Buffer
	refuseNoYes(&b, "zerg", "agent reload", "补 `--yes` 重发：zerg agent reload <机> --yes", "先干跑看计划：… --dry-run")
	got := b.String()
	for _, want := range []string{"拒执：`agent reload`", "盘上零改动", "提名① 补 `--yes` 重发", "提名②"} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺 %q：\n%s", want, got)
		}
	}
	// 顺序也要对：拒执行必须在提名之前。
	if strings.Index(got, "拒执：") > strings.Index(got, "提名①") {
		t.Fatalf("拒执行应在提名段之前：\n%s", got)
	}
}
