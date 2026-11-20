package api

import "testing"

// TestJudgeEvaluate —— 判据全绿才 pass；任一条红、或有步未完成、或压根没判据 ⇒ fail。
func TestJudgeEvaluate(t *testing.T) {
	pass := &Task{ID: "t-pass", Steps: []TaskStep{
		{N: 1, Do: "a", Done: true, Check: "test 1 -eq 1"},
		{N: 2, Do: "b", Done: true, Check: "test 2 -eq 2"},
	}}
	if v, why := JudgeEvaluate(pass); v != JudgeVerdictPass {
		t.Fatalf("应 pass，得 %s（%s）", v, why)
	}

	red := &Task{ID: "t-red", Steps: []TaskStep{
		{N: 1, Do: "a", Done: true, Check: "test 1 -eq 1"},
		{N: 2, Do: "b", Done: true, Check: "test 1 -eq 2"},
	}}
	if v, _ := JudgeEvaluate(red); v != JudgeVerdictFail {
		t.Fatalf("判据红应 fail，得 %s", v)
	}

	unfinished := &Task{ID: "t-half", Steps: []TaskStep{{N: 1, Do: "a", Done: false, Check: "test 1 -eq 1"}}}
	if v, _ := JudgeEvaluate(unfinished); v != JudgeVerdictFail {
		t.Fatalf("有步未完成应 fail，得 %s", v)
	}

	empty := &Task{ID: "t-empty", Steps: []TaskStep{{N: 1, Do: "a", Done: true}}}
	if v, _ := JudgeEvaluate(empty); v != JudgeVerdictFail {
		t.Fatalf("没有可跑判据应 fail，得 %s", v)
	}
}
