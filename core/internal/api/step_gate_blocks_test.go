package api

import "testing"

// TestStepGateBlocksDone_ThreeCases —— 收口闸三条核心断言。
func TestStepGateBlocksDone_ThreeCases(t *testing.T) {
	t.Setenv("ZERG_STEP_DRIVEN", "on")

	// 1) 两步都 Done ⇒ 不拦
	allDone := []TaskStep{
		{N: 1, Do: "a", Check: "go build ./...", Done: true},
		{N: 2, Do: "b", Check: "go test ./...", Done: true},
	}
	if blocked, _ := stepGateBlocksDone(&Task{Steps: allDone}); blocked {
		t.Fatal("两步都 Done 不得拦")
	}

	// 2) 一步 done、一步未 done ⇒ 拦，停在第 2 步
	mixed := []TaskStep{
		{N: 1, Do: "a", Check: "go build ./...", Done: true},
		{N: 2, Do: "b", Check: "go test ./...", Done: false},
	}
	blocked, stop := stepGateBlocksDone(&Task{Steps: mixed})
	if !blocked || stop != 2 {
		t.Fatalf("应拦并停在第 2 步：blocked=%v stop=%d", blocked, stop)
	}

	// 3) 步全是空壳（Do/Check 都空）⇒ 不拦
	shell := []TaskStep{{N: 1}, {N: 2}, {N: 3}}
	if blocked, _ := stepGateBlocksDone(&Task{Steps: shell}); blocked {
		t.Fatal("空壳步不得拦")
	}
}
