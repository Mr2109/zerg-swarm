package api

import "testing"

// TestTaskNeedsHumanDecision —— 须人拍拦截的判定口径（派发前最后一道）。
//
// 背景：`task-1790623992465285000` 任务书自述「须人拍」，系统照常派发并自动判 done。
// 这里把词表钉死：只认显式要求人拍板的写法，别的「拍」字不算（不误杀）。
func TestTaskNeedsHumanDecision(t *testing.T) {
	cases := []struct {
		desc string
		want bool
	}{
		{"这一步须人拍：选 A 还是 B", true},
		{"本任务需人拍板后方可开工", true},
		{"待拍板：等 Mr2109 定版本号", true},
		{"结论等人拍一下再落", true},
		{"把三处断言补齐（普通任务）", false},
		{"拍板后开工（这是流程叙述，不是本条要求人拍）", false},
		{"", false},
	}
	for _, c := range cases {
		tk := &Task{Description: c.desc, Status: StatusQueued}
		if got := taskNeedsHumanDecision(tk); got != c.want {
			t.Fatalf("描述 %q：期望 %v，实得 %v", c.desc, c.want, got)
		}
	}
	// 已在待审态 ⇒ 不重复搬
	if taskNeedsHumanDecision(&Task{Description: "须人拍", Status: StatusManualReview}) {
		t.Fatal("manual_review 态不该再次被判为需人拍")
	}
	// nil 安全
	if taskNeedsHumanDecision(nil) {
		t.Fatal("nil 任务不该判 true")
	}
}
