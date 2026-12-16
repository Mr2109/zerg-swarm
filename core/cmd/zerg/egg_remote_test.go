package main

// egg_remote_test.go —— GAP-20261208-04 第二段回归锁（2026-12-08）。
//
// 事故形态：主控 `egg info` 只按**本机**路径 stat，远端机的蛋（明明 ready）一律报「盘上缺件」。
// 现在名册行带 `machine` 且本机读不到 ⇒ 判 remote（「在别的机（本机不判）」），老行（无 machine）行为不变。

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/store/eggstore"
)

func TestEggInfoItemRemoteNotMissing(t *testing.T) {
	e := eggstore.Egg{
		Name:    "qwen4-35b",
		Path:    "/mnt/raid0/models/zerg-eggs/qwen4.egg",
		Machine: "pc02",
	}
	it := eggInfoItemOf(e, 0, eggDeclIndex{})
	if got := it.Row["verdict"]; got != "remote" {
		t.Fatalf("带 machine 且本机读不到 ⇒ verdict 应为 remote，实得 %q", got)
	}
	if got := it.Row["machine"]; got != "pc02" {
		t.Fatalf("要把机器名带出来，实得 %q", got)
	}
}

func TestEggInfoItemNoMachineStillMissing(t *testing.T) {
	e := eggstore.Egg{Name: "ghost", Path: "/nowhere/ghost.egg"}
	it := eggInfoItemOf(e, 0, eggDeclIndex{})
	if got := it.Row["verdict"]; got != "missing" {
		t.Fatalf("老行（无 machine）读不到 ⇒ 仍判 missing，实得 %q", got)
	}
}
