package backend

// residency_graceful_exit_test.go —— 规范退出记 `released`，不记 `vanished`（2026-12-08 · GAP-20261206-01）。
//
// 病：巡检收尸处**无条件**落 `vanished`，而回收者其实已拿到真实退码（写进 `ExitCode` 却没用）
// ⇒ 台账里分不清「进程自己正常退」与「被硬杀」，事后查不出是谁让出的。
//
// 闭集口径（Mr2109 2026-12-08 拍，只此一条）：**rc=0 ⇒ `released`（reason=released）**；
// ✗ 其余（rc≠0 / 拿不到退码）一律 `vanished` —— 拿不到就不猜。
//
// 牙（两条，互为负控）：
//
//	① rc=0 ⇒ State=released、Reason=released，且**不许**再记 vanished
//	② rc=3 ⇒ State=vanished（不许把所有退出都洗成 released）

import (
	"testing"
)

// resGracefulCase —— 跑一次「装载 → 杀进程 → 记退码 → 巡检」的完整链，返回巡检后的第一条账。
func resGracefulCase(t *testing.T, exitCode *int, loadingFail bool) ResidencyRecord {
	t.Helper()
	resTestLedger(t)
	m := &Manager{procs: map[string]*subproc{}, loading: map[string]*loadWaiter{}}
	sl := resTestSleeper(t)
	m.procs["egg-g"] = &subproc{model: "egg-g", state: StateReady, enginePID: sl.pid, port: 0}
	if recs := m.PatrolResidency(); len(recs) == 0 {
		t.Fatalf("装载后必须落一条账")
	}
	sl.kill(t)
	delete(m.procs, "egg-g")
	if exitCode != nil {
		if m.exitCodes == nil {
			m.exitCodes = map[string]int{} // 手搭 Manager 时这张表是 nil ⇒ 不初始化会 panic（实测）
		}
		m.exitCodes["egg-g"] = *exitCode
	}
	if loadingFail {
		if m.exitLoadingFail == nil {
			m.exitLoadingFail = map[string]bool{}
		}
		m.exitLoadingFail["egg-g"] = true
	}
	resForcePatrol(m)
	recs := m.PatrolResidency()
	if len(recs) != 1 {
		t.Fatalf("判过之后记录不许被删（它是证据）：实得 %d 条", len(recs))
	}
	return recs[0]
}

func TestResidencyGracefulExitRecordedAsReleased(t *testing.T) {
	zero := 0
	rec := resGracefulCase(t, &zero, false)
	if rec.State != ResidencyStateReleased {
		t.Fatalf("rc=0 是规范退出 ⇒ 账必须落 %q，实得 %q（reason=%s）", ResidencyStateReleased, rec.State, rec.Reason)
	}
	if rec.Reason != ResidencyReasonReleased {
		t.Fatalf("reason 必须是 %q，实得 %q", ResidencyReasonReleased, rec.Reason)
	}
	if rec.ExitCode == nil || *rec.ExitCode != 0 {
		t.Fatalf("退码要照实留档（0），实得 %+v", rec.ExitCode)
	}
}

// ③ 对抗复核反例：**loading 期 exit(0)** 是「起不来」，不许洗成 released。
func TestResidencyLoadingFailureStaysVanished(t *testing.T) {
	zero := 0
	rec := resGracefulCase(t, &zero, true)
	if rec.State != ResidencyStateVanished {
		t.Fatalf("loading 期退 0 = 起不来 ⇒ 必须仍落 %q，实得 %q", ResidencyStateVanished, rec.State)
	}
}

func TestResidencyNonZeroExitStaysVanished(t *testing.T) {
	bad := 3
	rec := resGracefulCase(t, &bad, false)
	if rec.State != ResidencyStateVanished {
		t.Fatalf("rc=3 不是规范退出 ⇒ 必须仍落 %q，实得 %q", ResidencyStateVanished, rec.State)
	}
	if rec.ExitCode == nil || *rec.ExitCode != 3 {
		t.Fatalf("退码要照实留档（3），实得 %+v", rec.ExitCode)
	}
}
