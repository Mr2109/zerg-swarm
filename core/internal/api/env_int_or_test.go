package api

import "testing"

// TestEnvIntOr 钉住 token 闸的环境变量读口（envIntOr）：
// 空/非法/<=0 一律回落 def；只有合法正整数才原样返回。
// 「0=不限」的口子不得被误读成「上限 0 立刻撞线」（断言 4）。
func TestEnvIntOr(t *testing.T) {
	const key = "ZERG_API_TEST_TOKEN_LIMIT"

	// 断言 1：不设该变量（空值=未设，契约：空 ⇒ def）⇒ 返 def；def=0 与 def=7 各测一次
	t.Run("unset_returns_def", func(t *testing.T) {
		t.Setenv(key, "")
		if got := envIntOr(key, 0); got != 0 {
			t.Errorf("unset def=0: got %d, want 0", got)
		}
		if got := envIntOr(key, 7); got != 7 {
			t.Errorf("unset def=7: got %d, want 7", got)
		}
	})

	// 断言 2：合法正整数 ⇒ 原样返回
	t.Run("valid_int", func(t *testing.T) {
		t.Setenv(key, "1500000")
		if got := envIntOr(key, 7); got != 1500000 {
			t.Errorf("got %d, want 1500000", got)
		}
	})

	// 断言 3：非法字符串 ⇒ 回落 def
	t.Run("invalid_returns_def", func(t *testing.T) {
		t.Setenv(key, "abc")
		if got := envIntOr(key, 7); got != 7 {
			t.Errorf("got %d, want 7", got)
		}
	})

	// 断言 4：0 或负数 ⇒ 回落 def（0=不限 的口子，不是「上限 0 立刻撞线」）
	t.Run("zero_or_negative_returns_def", func(t *testing.T) {
		t.Setenv(key, "0")
		if got := envIntOr(key, 7); got != 7 {
			t.Errorf("0: got %d, want 7", got)
		}
		t.Setenv(key, "-5")
		if got := envIntOr(key, 7); got != 7 {
			t.Errorf("-5: got %d, want 7", got)
		}
	})
}
