package api

import "testing"

// TestStepGateBlocksDone —— 收口闸判据（P4）。
//
// 四条口径，任何一条放宽都会让存量任务被误拦或让假完成混过去：
//  1. 开关 off（默认）⇒ 永不拦（存量 180+ 任务行为不变）
//  2. 空壳三步（Do/Check 全空）⇒ 永不拦（那是系统兜底的占位步，不是真拆解）
//  3. 真步 + 全 done ⇒ 不拦
//  4. 真步 + 有步没 done ⇒ 拦，且停在第几步要对
func TestStepGateBlocksDone(t *testing.T) {
	real := func() []TaskStep {
		return []TaskStep{
			{N: 1, Kind: "do", Do: "做第一步", Check: "go build ./...", Done: true},
			{N: 2, Kind: "check", Do: "验第二步", Check: "go test ./...", Done: false},
		}
	}
	shell := []TaskStep{{N: 1}, {N: 2}, {N: 3}}

	// 1) 开关 off
	t.Setenv("ZERG_STEP_DRIVEN", "")
	if blocked, _ := stepGateBlocksDone(&Task{Steps: real()}); blocked {
		t.Fatal("开关 off 时不得拦（存量任务会被误杀）")
	}

	// 2) 开关 on + 空壳
	t.Setenv("ZERG_STEP_DRIVEN", "on")
	if blocked, _ := stepGateBlocksDone(&Task{Steps: shell}); blocked {
		t.Fatal("空壳三步不得拦（那是兜底占位，不是真拆解）")
	}

	// 3) 全 done
	allDone := []TaskStep{{N: 1, Do: "a", Check: "go build ./...", Done: true}, {N: 2, Do: "b", Check: "go test ./...", Done: true}}
	if blocked, _ := stepGateBlocksDone(&Task{Steps: allDone}); blocked {
		t.Fatal("全 done 不得拦")
	}

	// 4) 有步没 done ⇒ 拦，停在第 2 步
	blocked, stop := stepGateBlocksDone(&Task{Steps: real()})
	if !blocked || stop != 2 {
		t.Fatalf("应拦并停在第 2 步：blocked=%v stop=%d", blocked, stop)
	}

	// 5) degraded 也算已结算（D14：降级算该步成功）
	deg := []TaskStep{{N: 1, Do: "a", Check: "go build ./...", Done: true, Degraded: true}, {N: 2, Do: "b", Check: "go test ./...", Done: true}}
	if blocked, _ := stepGateBlocksDone(&Task{Steps: deg}); blocked {
		t.Fatal("degraded 已完成结算，不得拦")
	}
}

// TestStepsShellLike —— 空壳判据本身。
func TestStepsShellLike(t *testing.T) {
	if !stepsShellLike([]TaskStep{{N: 1}, {N: 2, Text: ""}}) {
		t.Fatal("全空应判空壳")
	}
	if stepsShellLike([]TaskStep{{N: 1}, {N: 2, Do: "有内容"}}) {
		t.Fatal("有 Do 不是空壳")
	}
	if stepsShellLike([]TaskStep{{N: 1, Check: "go build ./..."}}) {
		t.Fatal("有 Check 不是空壳")
	}
}
