package main

// dev_run_pass_line_test.go —— `work run --test` 通过行必须带 `--run`（2026-12-07 · GAP-20261207-15）。
//
// 现场：同一台机上连跑 6 条不同 `--run`，回执 stdout 的 sha256 逐字相同 ⇒
// 父代无法从输出确认「跑的是哪一条」，误传错 `--run` 也长得一样。

import (
	"strings"
	"testing"
)

func TestDevRunPassLineCarriesRunPattern(t *testing.T) {
	got := devRunPassLine("zerg", 1, "TestRecordAppendsFacts")
	if !strings.Contains(got, "--run TestRecordAppendsFacts") {
		t.Fatalf("通过行必须带 --run 的值，实得 %q", got)
	}
	if !strings.Contains(got, "跑了 1 个用例") {
		t.Fatalf("原有「跑了 N 个用例」必须保留，实得 %q", got)
	}
}

// 负控位：没给 --run（跑整包）⇒ 逐字保持旧形态（✗ 输出一个空的 --run）。
func TestDevRunPassLineWithoutPatternUnchanged(t *testing.T) {
	got := devRunPassLine("zerg", 7, "  ")
	want := "zerg: 通过（跑了 7 个用例）\n"
	if got != want {
		t.Fatalf("无 --run 时应逐字保持旧形态 %q，实得 %q", want, got)
	}
}
