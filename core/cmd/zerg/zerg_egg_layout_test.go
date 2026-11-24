package main

import (
	"testing"
)

// zerg_egg_layout_test.go —— egg layout 自检（卵沙箱第 3 步）：engine/<基名>/ 内必须齐备 bin 与 lib。
//
// ★ 为什么本单要它：`--engine-dir` 语义是「以目录基名落到 egg 内 engine/<基名>/」，而孵化器硬要求
// engine/{bin,lib,rocblas}（engine/lib 映射到 /lib64 供 PT_INTERP 用）。按直觉传
// `--engine-dir .../bin --libs-dir .../lib` 会打出一枚展开 88G、到装载阶段才被拒的蛋（「蛋内
// loader 目录 …/engine/lib 读不到 ⇒ 拒孵」），白走 6 分钟。本检在**写第一个字节之前**（闭包自检同档）
// 就按目录基名核对落点：缺 bin 报「缺 bin」、缺 lib 报「缺 lib」，并告诉用户怎么传参。
//
// ★ 直接验 `zegEngineLayoutGate`（入参 = 已收进蛋的段）：真蛋流程里 `zegPackV2Tree` 先跑
// `zegClosureGate` 再跑本检，而本单要证的就是「落点齐否」这条独立判据，故绕开闭包自检直接验函数——
// 退码 2 是命令面契约（本检返回 error ⇒ 命令面 exitUsage=2），由 pack 调用链保证。

// engineLayoutEntry —— 造一枚落在 `engine/<base>/<rel>` 的段。
func engineLayoutEntry(base, rel string) *zegEntry {
	return &zegEntry{Path: "engine/" + base + "/" + rel}
}

func TestEggPackAcceptsBinAndLib(t *testing.T) {
	// 两者齐 ⇒ 校验通过（不真写 88G 蛋，只验校验函数）。
	entries := []*zegEntry{
		engineLayoutEntry("foo", "bin/zlame-server"),
		engineLayoutEntry("foo", "bin/loader"),
		engineLayoutEntry("foo", "lib/libc.so.6"),
		engineLayoutEntry("foo", "lib/libm.so.6"),
		engineLayoutEntry("foo", "rocblas/5.1.0/library/a.hsaco"),
	}
	if err := zegEngineLayoutGate(entries); err != nil {
		t.Fatalf("bin 与 lib 齐竟被判缺：%v", err)
	}
}

func TestEggPackRejectsMissingLib(t *testing.T) {
	// 只给 bin、不给 lib ⇒ 红且点名「缺 lib」。
	entries := []*zegEntry{
		engineLayoutEntry("foo", "bin/zlame-server"),
		engineLayoutEntry("foo", "bin/loader"),
	}
	err := zegEngineLayoutGate(entries)
	if err == nil {
		t.Fatalf("缺 lib 竟没拒（判据无牙）")
	}
	if !containsAll(err.Error(), "缺 lib") {
		t.Fatalf("报话应点名缺 lib：%v", err)
	}
	// 缺 lib 时不应点名缺 bin（bin 在）。
	if containsAll(err.Error(), "缺 bin") {
		t.Fatalf("报话不应点名缺 bin：%v", err)
	}
}

func TestEggPackRejectsMissingBin(t *testing.T) {
	// 只给 lib、不给 bin ⇒ 红且点名「缺 bin」。
	entries := []*zegEntry{
		engineLayoutEntry("foo", "lib/libc.so.6"),
		engineLayoutEntry("foo", "lib/libm.so.6"),
	}
	err := zegEngineLayoutGate(entries)
	if err == nil {
		t.Fatalf("缺 bin 竟没拒（判据无牙）")
	}
	if !containsAll(err.Error(), "缺 bin") {
		t.Fatalf("报话应点名缺 bin：%v", err)
	}
}

func TestEggPackLayoutNoEngineDirNotRequired(t *testing.T) {
	// 没给 engine-dir（无 engine/ 落点）⇒ 不要求本检（行为与旧档一致）。
	entries := []*zegEntry{{Path: "models/w.txt"}, {Path: "recipe.json"}}
	if err := zegEngineLayoutGate(entries); err != nil {
		t.Fatalf("无 engine-dir 竟被判缺：%v", err)
	}
}

// containsAll —— 子串全在真源里（报话逐子串点名）。
func containsAll(haystack string, subs ...string) bool {
	for _, s := range subs {
		found := false
		for i := 0; i+len(s) <= len(haystack); i++ {
			if haystack[i:i+len(s)] == s {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
