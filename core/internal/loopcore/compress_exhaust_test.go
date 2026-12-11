package loopcore

import "testing"

// TestCompactTryVerdict —— 压缩尝试计数：压下来了就清零；连压到上限才判终态。
func TestCompactTryVerdict(t *testing.T) {
	cases := []struct {
		tries   int
		still   bool
		wantN   int
		wantEnd bool
	}{
		{0, false, 0, false}, // 没超 ⇒ 计数保持 0
		{0, true, 1, false},  // 第 1 次仍超 ⇒ 1，未到上限
		{1, true, 2, true},   // 第 2 次仍超 ⇒ 到上限，终态
		{1, false, 0, false}, // 一次成功 ⇒ 清零（下轮重新数）
		{2, true, 3, true},   // 已超上限仍超 ⇒ 仍是终态（幂等）
	}
	for _, c := range cases {
		n, end := compactTryVerdict(c.tries, c.still)
		if n != c.wantN || end != c.wantEnd {
			t.Fatalf("compactTryVerdict(%d,%v) = (%d,%v)，期望 (%d,%v)",
				c.tries, c.still, n, end, c.wantN, c.wantEnd)
		}
	}
}

// TestCompressionExhaustedSurface —— 终态要能被上层正确归层：防护层、不可续跑。
func TestCompressionExhaustedSurface(t *testing.T) {
	const k = "compression_exhausted"
	if got := classifyError(k); got.Layer != LayerGuard || got.Retryable || got.Code != k {
		t.Fatalf("classifyError(%q) = %+v，期望 LayerGuard/不可重试", k, got)
	}
	if Resumable(k) {
		t.Fatalf("compression_exhausted 不该可续跑：同样历史再跑一遍只会同样撞线")
	}
}
