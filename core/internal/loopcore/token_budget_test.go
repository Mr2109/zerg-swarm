package loopcore

import "testing"

func TestTokenBudgetHit(t *testing.T) {
	if tokenBudgetHit(0, 1000000000) {
		t.Error("limit=0 应恒 false（不限）")
	}
	if !tokenBudgetHit(100, 100) {
		t.Error("limit=100 used=100 应 true（撞线即停）")
	}
	if tokenBudgetHit(100, 99) {
		t.Error("limit=100 used=99 应 false（未撞线）")
	}
}
