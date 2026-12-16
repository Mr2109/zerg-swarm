package api

import "testing"

// TestStepsShellLikeEmptyVsContent —— 钉住 stepsShellLike 口径：
// 所有步的 Do 与 Check 都为空（TrimSpace 后）⇒ true（空壳）；
// 只要有一个步有内容 ⇒ false。空切片 ⇒ true（vacuous truth）。
func TestStepsShellLikeEmptyVsContent(t *testing.T) {
	// 1) 空切片 ⇒ true（vacuous truth）
	if !stepsShellLike(nil) {
		t.Fatal("stepsShellLike(nil) 应为 true（vacuous truth）")
	}
	if !stepsShellLike([]TaskStep{}) {
		t.Fatal("stepsShellLike([]TaskStep{}) 应为 true（vacuous truth）")
	}

	// 2) 两步全空 ⇒ true
	if !stepsShellLike([]TaskStep{{}, {}}) {
		t.Fatal("两步全空应判空壳（true）")
	}

	// 3) 其中一步有内容 ⇒ false
	if stepsShellLike([]TaskStep{{}, {Do: "写文件"}}) {
		t.Fatal("一步有 Do 内容不得判空壳（false）")
	}
	if stepsShellLike([]TaskStep{{}, {Check: "grep -q x"}}) {
		t.Fatal("一步有 Check 内容不得判空壳（false）")
	}
	// Do 只有空白 ⇒ TrimSpace 后为空，仍空壳
	if !stepsShellLike([]TaskStep{{}, {Do: "   "}}) {
		t.Fatal("Do 只有空白应仍判空壳（true）")
	}
}
