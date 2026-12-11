package api

// sched_drain_test.go —— 派发链收尾公共 helper（**与自动复查无关的全包资产**）。
//
// 来历: 原在 review_scheduler_test.go（随自动复查功能一并摘除，2026-11-26 Mr2109 拍板），
// 但这条纪律本身不属于那个功能：任何用例只要 dispatchLocked 起过后台 runTask，就必须在
// 返回前等它收尾，否则 goroutine 会在夹具恢复 tasksFile 之后继续落盘（-race 报 DATA RACE），
// 或在 TempDir 被清掉后重建目录（`TempDir RemoveAll cleanup: unlinkat` 红）。
//
// 判据不放松: 只要求「队空 + running 空」，不要求任务达终态（ping 不通时任务本就停在
// waiting_retry——非终态，不能因此判失败）。用 t.Errorf 而非 t.Fatalf: 它在 t.Cleanup 里跑，
// Fatal 会打断后续清理。

import "testing"

// drainDispatchedWork 等本轮派发链收尾（队列空 + running 空）——用例返回前必须调用。
func drainDispatchedWork(t *testing.T, s *MasterScheduler) {
	t.Helper()
	sn, ok, polls := waitSchedulerIdle(s, nil)
	if !ok {
		t.Errorf("派发链未在上限内收尾（上限 %s，轮询 %d 次）——后台 goroutine 可能仍会读 tasksFile，与夹具恢复相撞: %s",
			schedIdleLimit, polls, sn)
	}
}
