package loopcore

import "testing"

// GAP-20261203-01（P0 · 门禁面）· 反例探针（2026-12-04 落 RED）
//
// 病：交付判的「写过盘」不看落点 —— 写到仓外（scratch / 任务目录 / state 文件）也算一次
// 写成功，于是 `natural + 仓内零落件` 照样给 delivered(ok)。实测（2026-12-03 双路）：
// 两路各 25 分钟、45+ 次工具全只读、`git status` 无改动，交付判仍 delivered(ok)。
//
// 两态判据：
//   ① 今天的路径盲口径（对照 · 修前后都应绿 —— 它指出病在何处：子命令判据只看命令串）
//   ② 应有的第四路「仓内落件」（修前必 RED：函数不存在 ⇒ 编译失败）
//   ③ 第四路自身的三条分支形态（判红 / 不判红 / 真落件绿）

// scratchProbePath —— 一个明显在仓外的落点（不写 /tmp：门里对 /tmp 目标另有规矩）。
const scratchProbePath = "/probe/probe.md"

// ① 对照：`fs write` 被认成写面，但判据不看路径 ⇒ 仓外写被记进「写盘过」。
func TestDeliveryProbeWriteCountIsPathBlind(t *testing.T) {
	args := map[string]any{"command": "fs write --path " + scratchProbePath}
	if !isWriteSubcommandCall("zerg", args) {
		t.Fatalf("①：该调用不被认成写面 ⇒ 口径已变，本探针需重看")
	}
	if writeTargetsInsideRepo(args, "/repo") {
		t.Fatalf("①：仓外绝对路径被算成仓内落件（修后口径，不该与①同格）")
	}
}

// ② 第四路：题面要求落件时，「写成功在仓外」不得算交付。
func TestDeliveryFourthViewRequiresRepoDelivery(t *testing.T) {
	v := DeliveryVerdictOfViews("natural", 2, 0, 0, true) // 写成功 2（全仓外）· 仓内落件 0 · 无无据 · 题面要求落件
	if v.Verdict != "undelivered" || v.Reason != "no_repo_delivery" {
		t.Fatalf("②：第四路缺位，实际 %s/%s（Detail=%s）", v.Verdict, v.Reason, v.Detail)
	}
	// 只读型（题面不要求落件）：第四路不该把它判红 —— 它的交付物就是正文。
	if r := DeliveryVerdictOfViews("natural", 0, 0, 0, false); r.Verdict == "undelivered" {
		t.Errorf("②：只读型不该判红，实际 %s/%s", r.Verdict, r.Reason)
	}
	// 真落件 ⇒ 绿（第四路不许把正常交付打成红）。
	if r := DeliveryVerdictOfViews("natural", 1, 1, 0, true); r.Verdict != "delivered" || r.Reason != "ok" {
		t.Errorf("②：真落件应绿，实际 %s/%s", r.Verdict, r.Reason)
	}
}

// ③ 落点解析：只认显式路径参数，解析不出 ⇒ 不猜（false）。
func TestWriteTargetInsideRepo(t *testing.T) {
	if !writeTargetsInsideRepo(map[string]any{"argv": []any{"fs", "write", "--path", "core/internal/loopcore/x.go"}}, "/repo") {
		t.Errorf("③：相对路径（工作目录 = 仓根）应算仓内落件")
	}
	if writeTargetsInsideRepo(map[string]any{"command": "fs write --path " + scratchProbePath}, "/repo") {
		t.Errorf("③：仓外绝对路径不该算仓内落件")
	}
	if writeTargetsInsideRepo(map[string]any{"argv": []any{"fs", "write"}}, "/repo") {
		t.Errorf("③：解析不出路径不该猜")
	}
}
