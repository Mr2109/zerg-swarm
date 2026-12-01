package budget

import "testing"

// 分档阈值的牙（设计稿 v0.3 §4.1）。
//
// 要守住三件事：
//
//	① 边界含等于（≤2000 直传、≤8000 骨架）—— 边界写错会让最大的一批小回执被误判成「要给骨架」，
//	   凭空多出一条取件往返
//	② 常量自洽（0 < 直传 < 骨架）—— 反了就是「常关」或「常开」，两种都是病
//	③ 8000 这个数有出处（对齐 chat 侧单次落盘），不是随手取的 —— 改它必须连带改注释里的依据
func TestTierOf(t *testing.T) {
	cases := []struct {
		n    int
		want string
		why  string
	}{
		{0, TierNamePassthrough, "空回执"},
		{1, TierNamePassthrough, "极小"},
		{TierPassthroughChars - 1, TierNamePassthrough, "边界前一格"},
		{TierPassthroughChars, TierNamePassthrough, "边界含等于"},
		{TierPassthroughChars + 1, TierNameSkeleton, "边界后一格"},
		{TierSkeletonChars - 1, TierNameSkeleton, "骨架档上沿前一格"},
		{TierSkeletonChars, TierNameSkeleton, "骨架档边界含等于"},
		{TierSkeletonChars + 1, TierNameLong, "长文档起点"},
		{1 << 20, TierNameLong, "超大"},
		{-5, TierNamePassthrough, "负数按 0 处理，不许 panic"},
	}
	for _, c := range cases {
		if got := TierOf(c.n); got != c.want {
			t.Errorf("TierOf(%d) = %q，要 %q（%s）", c.n, got, c.want, c.why)
		}
	}
}

func TestTierConstantsSane(t *testing.T) {
	if TierPassthroughChars <= 0 {
		t.Fatalf("直传阈值必须为正：%d", TierPassthroughChars)
	}
	if TierSkeletonChars <= TierPassthroughChars {
		t.Fatalf("骨架阈值必须大于直传阈值，否则「骨架档」为空：%d <= %d", TierSkeletonChars, TierPassthroughChars)
	}
	if TierHeadTailLines <= 0 {
		t.Fatalf("首尾行数必须为正：%d", TierHeadTailLines)
	}
	if TierSkeletonChars != 8000 {
		t.Fatalf("骨架阈值必须 = 8000（对齐 chat 侧单次落盘阈值 · 见包注释）；"+
			"改这个数必须连带改注释里的依据，✗ 不许悄悄改：现读 %d", TierSkeletonChars)
	}
}

func TestTierNamesClosedSet(t *testing.T) {
	// 档名是闭集：TierOf 只许返回这三个之一
	valid := map[string]bool{TierNamePassthrough: true, TierNameSkeleton: true, TierNameLong: true}
	for _, n := range []int{0, 2000, 2001, 8000, 8001, 1 << 20} {
		if got := TierOf(n); !valid[got] {
			t.Errorf("TierOf(%d) 返回闭集外的档名 %q", n, got)
		}
	}
}
