// gate_run_since_test.go —— `gate run --since` **转正**的**进程内**判据（一）：登记面（2026-11-05）。
//
// 病：`--since` 过去只在 `gate.go:247` 按 `inv.orig` 截获 —— 抢在 `gate.go:290` 的「旗标名前移校验」
// **之前** ⇒ 「能跑但不入册」：`gateRunValueFlags` 不认它 ⇒ 同一条 argv 走到前移校验就成了「未知参数」。
//
// 本件只钉**登记面**（纯函数 · 零子进程）；帮助/拒执/默认路径三面见 `cli_gate_run_since_test.go`
// （`package main_test`：真二进制 · 合成夹具）。
package main

import (
	"strings"
	"testing"
)

// ── ① 登记面：`--since` 是值旗标；`--partial` **不是**（拒执文案 ≠ 旗标登记）──
func TestGateRunSinceRegisteredAsValueFlag(t *testing.T) {
	if !gateRunTakesValue("--since") {
		t.Fatalf("`--since` 必须登记进 `gateRunValueFlags`（本单的登记点）—— 现读未登记")
	}
	if gateRunIsBool("--since") {
		t.Fatalf("`--since` 不许同时进布尔表（值旗标与布尔表互斥）")
	}
	if gateRunTakesValue("--partial") || gateRunIsBool("--partial") {
		t.Fatalf("`--partial` **不许**登记（本仓从无此旗标；定向拒执只是换判词，不是转正）")
	}
	// 前移校验：同一串 argv 里 `--since` 不再落进「未知旗标 ⇒ rc=2」（改前这里必红）。
	for _, tail := range [][]string{
		{"--since"},
		{"--since", "/tmp/某趟目录"},
		{"--outdir", "Z", "--since"},
	} {
		var errb strings.Builder
		if rc := gateRunPrecheckFlags(tail, &errb); rc != exitOK {
			t.Fatalf("tail=%v ⇒ 前移校验必须放行（rc=%d），现读拒了：%s", tail, rc, errb.String())
		}
	}
	// 行为零回归的入口条件：`--since` 仍被部分趟入口认出；不带它的 tail 不进部分趟。
	if !gatePartialSinceGiven([]string{"--since", "/tmp/某趟目录"}) {
		t.Fatalf("`--since` 必须仍被部分趟入口认出（否则登记就把主链改断了）")
	}
	if gatePartialSinceArg([]string{"--since", "/tmp/某趟目录"}) != "/tmp/某趟目录" {
		t.Fatalf("裸值与 `=` 形的取值口径必须逐字不变")
	}
	if gatePartialSinceGiven([]string{"--scope", "gates"}) {
		t.Fatalf("`--scope` 不是部分趟入口（登记 ≠ 谁都能进部分趟）")
	}
}
