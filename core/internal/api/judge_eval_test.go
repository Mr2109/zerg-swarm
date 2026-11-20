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

// TestJudgeEvaluateAcceptance —— simple 任务（无步）回落到 acceptance，不许一律 fail。
func TestJudgeEvaluateAcceptance(t *testing.T) {
	okAcc := []string{"test 1 -eq 1"}
	if v, why := JudgeEvaluate(&Task{ID: "t-acc-ok", Acceptance: &okAcc}); v != JudgeVerdictPass {
		t.Fatalf("验收判据全绿应 pass，得 %s（%s）", v, why)
	}
	badAcc := []string{"test 1 -eq 2"}
	if v, _ := JudgeEvaluate(&Task{ID: "t-acc-bad", Acceptance: &badAcc}); v != JudgeVerdictFail {
		t.Fatalf("验收判据红应 fail，得 %s", v)
	}
	if v, _ := JudgeEvaluate(&Task{ID: "t-acc-none"}); v != JudgeVerdictFail {
		t.Fatalf("无步又无验收应 fail，得 %s", v)
	}
}
