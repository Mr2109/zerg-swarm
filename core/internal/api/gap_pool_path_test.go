package api

import "testing"

// 判据（2026-11-24 实测缺陷）：
// UI 的分页请求是 `/api/gap-pools/gaps/?offset=…`（**带尾斜杠**）。
// 旧码只剥前缀 ⇒ 池名成了 `gaps/` ⇒ 与 `gaps` 不等 ⇒ 404 POOL_UNKNOWN ⇒ **界面显示为空**。
// 归一化必须容忍尾斜杠，否则同一个池"有时有、有时空"，全看客户端怎么写路径。
func TestGapPoolNameFromPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/api/gap-pools", ""},           // 概要分支
		{"/api/gap-pools/", ""},          // 概要分支（带尾斜杠）
		{"/api/gap-pools/gaps", "gaps"},  // 正常
		{"/api/gap-pools/gaps/", "gaps"}, // ★ UI 实际写法（缺陷现场）
		{"/api/gap-pools/gap-candidates/", "gap-candidates"},
		{"/api/gap-pools//gaps//", "gaps"}, // 多余斜杠也归一
	}
	for _, c := range cases {
		if got := gapPoolNameFromPath(c.in); got != c.want {
			t.Errorf("gapPoolNameFromPath(%q) = %q，应为 %q", c.in, got, c.want)
		}
	}
}
