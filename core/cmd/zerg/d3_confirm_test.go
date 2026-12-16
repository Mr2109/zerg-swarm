package main

import (
	"bytes"
	"strings"
	"testing"
)

// 判据（P0-9 挂起-回签）：D3 缺 --confirm 时
//
//	① 非终端 ⇒ 明确拒绝（且点名该给的值，不许静默放行）；
//	② 终端 + 输入 y ⇒ 放行；
//	③ 终端 + 其它输入 / EOF ⇒ 取消。
func TestD3InteractiveConfirm(t *testing.T) {
	// ① 非终端
	var errb bytes.Buffer
	if d3InteractiveConfirm("zerg", "task-abc", strings.NewReader("y\n"), false, &errb) {
		t.Fatal("非终端必须拒绝（哪怕输入了 y）")
	}
	out := errb.String()
	if !strings.Contains(out, "非交互环境") || !strings.Contains(out, "--confirm=task-abc") {
		t.Fatalf("拒绝文案应点名非交互与确切值，实得: %q", out)
	}

	// ② 终端 + y
	errb.Reset()
	if !d3InteractiveConfirm("zerg", "task-abc", strings.NewReader("y\n"), true, &errb) {
		t.Fatalf("终端输入 y 应放行，输出: %q", errb.String())
	}

	// ③ 终端 + n
	errb.Reset()
	if d3InteractiveConfirm("zerg", "task-abc", strings.NewReader("n\n"), true, &errb) {
		t.Fatal("终端输入 n 必须取消")
	}

	// ④ 终端 + EOF（读不到输入）
	errb.Reset()
	if d3InteractiveConfirm("zerg", "task-abc", strings.NewReader(""), true, &errb) {
		t.Fatal("读不到确认输入必须取消")
	}
}
