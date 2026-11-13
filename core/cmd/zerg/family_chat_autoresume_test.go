package main

import "testing"

func TestAutoResumeEligible(t *testing.T) {
	cases := []struct {
		rc          int
		hasResume   bool
		want        bool
		desc        string
	}{
		{rc: 11, hasResume: false, want: true, desc: "撞墙钟且没带 --resume ⇒ 可续跑"},
		{rc: 11, hasResume: true, want: false, desc: "撞墙钟但已带 --resume ⇒ 不再续跑"},
		{rc: 0, hasResume: false, want: false, desc: "正常退出 ⇒ 不续跑"},
		{rc: 8, hasResume: false, want: false, desc: "非超时退出码 ⇒ 不续跑"},
	}
	for _, c := range cases {
		if got := autoResumeEligible(c.rc, c.hasResume); got != c.want {
			t.Errorf("%s: autoResumeEligible(%d,%v)=%v, want %v", c.desc, c.rc, c.hasResume, got, c.want)
		}
	}
}

