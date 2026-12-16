package server

// version_endpoint_test.go —— 出处自校验的三态（GAP-20261212-05 · 2026-12-12）。
//
// 判据：只比两个本机现读事实（二进制 mtime ⟷ build-info 的 build_time），且读不到一律 unknown
// —— ✗ 不许把「不知道」折成 ok（那正是「旧件 + 新 build-info」能骗过人的原因）。

import "testing"

func TestProvenanceVerdict(t *testing.T) {
	cases := []struct {
		name string
		bm   interface{}
		bt   interface{}
		want string
	}{
		{"同批构建：mtime 晚于 build_time ⇒ ok", "2026-12-12T09:52:45Z", "2026-12-12T09:52:32Z", "ok"},
		{"旧件 + 新 build-info ⇒ mismatch", "2026-12-12T08:16:00Z", "2026-12-12T09:52:32Z", "mismatch"},
		{"缺 binary_mtime ⇒ unknown", nil, "2026-12-12T09:52:32Z", "unknown"},
		{"缺 build_time ⇒ unknown", "2026-12-12T09:52:45Z", nil, "unknown"},
		{"时间串坏 ⇒ unknown", "not-a-time", "2026-12-12T09:52:32Z", "unknown"},
		{"空串 ⇒ unknown", "", "", "unknown"},
	}
	for _, c := range cases {
		if got := provenanceVerdict(c.bm, c.bt); got != c.want {
			t.Fatalf("%s：应得 %q，实得 %q", c.name, c.want, got)
		}
	}
}
