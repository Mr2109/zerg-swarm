package main

import "testing"

// TestMediaTypeRegistryParity —— approval / sigstore 两个 mediaType 已入真源与闭集。
//
// ① 真源表里每条 Media 值在闭集里必返回「已知类」（不是 foreign/unknown）；
// ② 特别断言 approval 与 sigstore 两个值在闭集内。
func TestMediaTypeRegistryParity(t *testing.T) {
	closed := zegMediaTypeClosedSet()

	// 遍历真源表里每条 Media 值，断言返回已知类。
	for _, r := range zegSegMediaType {
		cls, known := closed[r.Media]
		if !known {
			t.Fatalf("真源表里 %s 未在闭集内（注册缺失）", r.Media)
		}
		if cls == "foreign" || cls == "unknown" {
			t.Fatalf("真源表里 %s 在闭集内却返回类 %q（应为已知类）", r.Media, cls)
		}
	}

	// 特别断言 approval 与 sigstore 两个值在闭集内。
	if _, ok := closed[zegMediaApproval]; !ok {
		t.Fatalf("approval 的 mediaType %q 未在闭集内", zegMediaApproval)
	}
	if _, ok := closed[zegMediaSigstore]; !ok {
		t.Fatalf("sigstore 的 mediaType %q 未在闭集内", zegMediaSigstore)
	}
}

// ── E2b（2026-11-11）：foreign 汇总 + 段名枚举中性 ──────────────────────────────

// TestMediaTypeForeignCollected —— 闭集外的 mediaType 必须被**如实收出**，闭集内的不收。
func TestMediaTypeForeignCollected(t *testing.T) {
	const unknown = "application/vnd.acme.weights+json"
	idx := &zegIndex{Entries: []zegEntryJSON{
		{Path: "recipe/a.json", MediaType: zegMediaConfig},
		{Path: "weights/a.gguf", MediaType: unknown},
		{Path: "weights/b.gguf", MediaType: unknown}, // 重复值只收一次
		{Path: "engine/llama-server", MediaType: ""}, // 空值不算 foreign
	}}
	got := zegForeignMediaTypes(idx)
	if len(got) != 1 || got[0] != unknown {
		t.Fatalf("foreign 收错了：%v（期望只收 %s）", got, unknown)
	}
}

// TestSegKindEnumNeutral —— 枚举化后**显示口径不变**：任何路径上
// segDisplayName(segKindOf(p)) 必须逐字等于 zegSegOfPath(p)。
// 这条钉的是「判断改成枚举、回执仍用原中文」⇒ 字节与文案都不变。
func TestSegKindEnumNeutral(t *testing.T) {
	paths := []string{
		"engine/llama-server", "libs/libggml.so", "contract/policy.json",
		"weights/model.gguf", "model.safetensors", "config.yaml",
		"recipe/params.json", "unknown.bin", "a/b/c",
	}
	for _, p := range paths {
		want := zegSegOfPath(p)
		got := segDisplayName(segKindOf(p))
		if got != want {
			t.Fatalf("%s：枚举回显 %q ≠ 原判定 %q（中性被破坏）", p, got, want)
		}
	}
}
