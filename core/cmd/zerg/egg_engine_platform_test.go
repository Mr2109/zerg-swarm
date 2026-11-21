package main

// egg_engine_platform_test.go —— E5 判据：落地选引擎口（task-1794382507955125000）。
//
// 三条口径各一格：精确命中 / 有段但没本机的必须拒 / 老蛋无引擎段放行。

import (
	"strings"
	"testing"
)

func TestEggPickEngineExactHit(t *testing.T) {
	entries := []zegEntryJSON{
		{Path: "config.json"},
		{Path: "model.gguf"},
		{Path: "engine/darwin-arm64/llama-server"},
	}
	picked, all, err := zegEggPickEngines(entries, "darwin-arm64")
	if err != nil {
		t.Fatalf("本机有引擎段却拒了：%v", err)
	}
	if len(picked) != 1 || picked[0] != "engine/darwin-arm64/llama-server" {
		t.Fatalf("选层不对：picked=%v all=%v", picked, all)
	}
}

func TestEggPickEngineMissingFailsClosed(t *testing.T) {
	entries := []zegEntryJSON{
		{Path: "model.gguf"},
		{Path: "engine/linux-amd64-rocm/llama-server"},
	}
	picked, all, err := zegEggPickEngines(entries, "darwin-arm64")
	if err == nil {
		t.Fatalf("只有别的平台的引擎段却放行了（picked=%v all=%v）—— 这就是静默降级的入口", picked, all)
	}
	msg := err.Error()
	if !strings.Contains(msg, "darwin-arm64") || !strings.Contains(msg, "linux-amd64-rocm") {
		t.Fatalf("拒了但没点名（缺本机键或蛋内键）：%s", msg)
	}
	if len(picked) != 0 {
		t.Fatalf("拒的时候不该返回任何选中段：%v", picked)
	}
}

func TestEggPickEngineNoEnginePasses(t *testing.T) {
	entries := []zegEntryJSON{
		{Path: "config.json"},
		{Path: "model.gguf"},
	}
	picked, all, err := zegEggPickEngines(entries, "darwin-arm64")
	if err != nil {
		t.Fatalf("老蛋（无引擎段）被拒了 ⇒ 兼容地基破了：%v", err)
	}
	if len(picked) != 0 || len(all) != 0 {
		t.Fatalf("无引擎段不该选出东西：picked=%v all=%v", picked, all)
	}
}

// ★ 老布局兜底：engine/bin/…（无平台键）⇒ 放行（v2 及更早的蛋都是这个形状）。
func TestZegEggPickEngines_LegacyEngineBinAllowed(t *testing.T) {
	entries := []zegEntryJSON{
		{Path: "engine/bin/llama-server"},
		{Path: "engine/bin/libggml-hip.so.0.22.0"},
		{Path: "models/model.gguf"},
	}
	picked, all, err := zegEggPickEngines(entries, "linux-amd64")
	if err != nil {
		t.Fatalf("老布局应放行，却拒: %v（all=%v）", err, all)
	}
	if len(picked) != 2 {
		t.Fatalf("应选中 2 个引擎件，实得 %d: %v", len(picked), picked)
	}
}

// ★ 有平台段时不许混入老布局（禁静默降级）。
func TestZegEggPickEngines_PlatformSegmentWins(t *testing.T) {
	entries := []zegEntryJSON{
		{Path: "engine/linux-amd64/llama-server"},
		{Path: "engine/bin/llama-server"},
	}
	picked, _, err := zegEggPickEngines(entries, "linux-amd64")
	if err != nil {
		t.Fatalf("不该拒: %v", err)
	}
	if len(picked) != 1 || picked[0] != "engine/linux-amd64/llama-server" {
		t.Fatalf("应只选平台段，实得 %v", picked)
	}
}
