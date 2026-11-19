package api

import "testing"

// TestJudgeBaselineGreenRejects —— 判别力硬门槛（判官层 P0·J2 · §16 B1）。
//
// 为什么钉这条：恒真判据（动手前基线就过）必须被拒为 unjudgeable，
// 而不是被当作「通过」——否则「一律拒」与「一律放」就塌成一格，
// 判别力门槛等于没做。本函数是「不是「一律拒」」的判官核心：
// 基线绿一律拒，基线红才谈判别力（红→绿才是真·通过）。
func TestJudgeBaselineGreenRejects(t *testing.T) {
	cases := []struct {
		name      string
		baseline  string
		delivered string
		want      string
	}{
		{"基线绿即拒（恒真判据）", "green", "green", "unjudgeable"},
		{"基线绿交付红也拒", "green", "red", "unjudgeable"},
		{"基线红交付绿才是真绿", "red", "green", "green"},
		{"基线红交付红未修好", "red", "red", "red"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := JudgeDiscrimination(c.baseline, c.delivered)
			if got != c.want {
				t.Fatalf("JudgeDiscrimination(%q,%q)=%q, want %q",
					c.baseline, c.delivered, got, c.want)
			}
		})
	}
}

// TestJudgeBaselineGreenRejectsNotBlanket —— 反向用例：基线红、交付绿 ⇒ green。
//
// 证明不是「一律拒」：基线红时交付绿能真·通过，绿拒只在基线绿时成立。
func TestJudgeBaselineGreenRejectsNotBlanket(t *testing.T) {
	if got := JudgeDiscrimination("red", "green"); got != "green" {
		t.Fatalf("基线红交付绿应判绿，got %q", got)
	}
	if got := JudgeDiscrimination("green", "green"); got != "unjudgeable" {
		t.Fatalf("基线绿交付绿应判 unjudgeable，got %q", got)
	}
}

