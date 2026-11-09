// plan_run_resume_test.go —— T2「断点续跑」的判据件（2026-11-09）。
//
// 病（v0.5 §D2 / T2 只读勘察）：扣在飞就只剩 not_run，续跑会把可能已生效的步再跑一遍；
// 且消费账一次性 ⇒ 第二次 plan run 直接被拒（T5a 已解）。
//
// 三格：
//
//	① 跳过 done、停在 partial：第二次跑**一个步都不执行**（partial 不自动重跑）
//	② 崩溃步（回执 running 非空）⇒ 记 partial + 停手，✗ 自动重跑
//	③ 执行级锁：同一 plan 已有另一路在跑 ⇒ 当场拒并点名，✗ 排队
package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// t2CmdsOf —— 从计划件里按顺序取每步的 cmd（测试要知道假 runner 该给谁配什么退码）。
func t2CmdsOf(t *testing.T, planPath string) []string {
	t.Helper()
	b, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读计划件失败：%v", err)
	}
	var doc struct {
		Steps []struct {
			Cmd string `json:"cmd"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("计划件解析失败：%v", err)
	}
	out := make([]string, 0, len(doc.Steps))
	for _, s := range doc.Steps {
		out = append(out, strings.TrimSpace(s.Cmd))
	}
	return out
}

// ① 第一次：第 2 步退码不符 ⇒ 停；第二次：一步都不跑（done 跳过、partial 停手）。
func TestPlanRunResume_SkipsDoneAndStopsAtPartial(t *testing.T) {
	f := planRunMakeFixture(t)
	cmds := t2CmdsOf(t, f.planPath)
	if len(cmds) < 3 {
		t.Fatalf("夹具应有 3 步，实得 %d", len(cmds))
	}

	// 第 1 步照期望 0；第 2 步给 0 但计划期望 2 ⇒ 不符 ⇒ partial。
	rcs := map[string]int{cmds[0]: 0, cmds[1]: 0, cmds[2]: 0}
	s1 := &planRunScript{rcs: rcs}
	rc, _, errOut := planRunRun(t, f, planRunOpts{Exec: s1.exec})
	if rc != exitFail {
		t.Fatalf("第一次该以 1 收（第 2 步不符），实得 %d · stderr=%s", rc, errOut)
	}
	if len(s1.calls) != 3 { // 步1 命令 + 步1 自检 + 步2 命令
		t.Fatalf("第一次应调 3 次（步1+步1自检+步2），实得 %d：%v", len(s1.calls), s1.calls)
	}
	r := planRunReceiptOf(t, f.stateDir, f.planID)
	if r == nil || len(r.Done) != 1 || len(r.Partial) != 1 {
		t.Fatalf("第一次后回执应是 1 done / 1 partial，实得 %+v", r)
	}
	if r.Running != nil {
		t.Fatalf("停了之后 running 必须清空，实得 %+v", r.Running)
	}

	// 第二次：done 的跳过、partial 的停手 ⇒ 一个步都不许执行。
	s2 := &planRunScript{rcs: rcs}
	rc, out, errOut := planRunRun(t, f, planRunOpts{Exec: s2.exec})
	if rc != exitFail {
		t.Fatalf("续跑到 partial 应停手（rc=1），实得 %d · stderr=%s", rc, errOut)
	}
	if len(s2.calls) != 0 {
		t.Fatalf("续跑不该再执行任何步（done 跳过 / partial 停手），实调 %d 次：%v", len(s2.calls), s2.calls)
	}
	if !strings.Contains(out, "跳过（过程账已记 done）") {
		t.Fatalf("stdout 应点明「跳过 done」，实得：%s", out)
	}
	if !strings.Contains(out, "停手待判") {
		t.Fatalf("stdout 应点明 partial 停手待判，实得：%s", out)
	}
}

// ② 崩溃步：回执里 running 非空 ⇒ 那一步记 partial 并停手，✗ 自动重跑。
func TestPlanRunResume_CrashStepStopsWithoutRetry(t *testing.T) {
	f := planRunMakeFixture(t)
	cmds := t2CmdsOf(t, f.planPath)

	// 先真跑一次：第 1 步成、第 2 步不符 ⇒ 停（同①）。
	s1 := &planRunScript{rcs: map[string]int{cmds[0]: 0, cmds[1]: 0, cmds[2]: 0}}
	if rc, _, _ := planRunRun(t, f, planRunOpts{Exec: s1.exec}); rc != exitFail {
		t.Fatalf("夹具第一次该 rc=1")
	}

	// 手工模拟「进程在第 3 步执行中被 kill」：把 running 写进回执。
	r := planRunReceiptOf(t, f.stateDir, f.planID)
	if r == nil {
		t.Fatalf("回执不见了")
	}
	// 第 2 步的 partial 先清掉（模拟人已处理过），让第 3 步成为下一个要跑的步。
	if err := planReceiptMark(r, "S2", planReceiptNotRun, "人已判：跳过"); err != nil {
		t.Fatalf("清 partial 失败：%v", err)
	}
	r.Running = &planReceiptRunning{ID: "S3", StartedAt: "2026-11-09T10:00:00Z"}
	if _, err := planReceiptSave(r); err != nil {
		t.Fatalf("写 running 失败：%v", err)
	}

	s2 := &planRunScript{rcs: map[string]int{cmds[0]: 0, cmds[1]: 0, cmds[2]: 0}}
	rc, _, errOut := planRunRun(t, f, planRunOpts{Exec: s2.exec})
	if rc != exitFail {
		t.Fatalf("崩溃步续跑该停手（rc=1），实得 %d", rc)
	}
	if len(s2.calls) != 0 {
		t.Fatalf("崩溃步**不许**自动重跑，实调 %d 次：%v", len(s2.calls), s2.calls)
	}
	if !strings.Contains(errOut, "不自动重跑") {
		t.Fatalf("stderr 应说明不自动重跑，实得：%s", errOut)
	}
	r2 := planRunReceiptOf(t, f.stateDir, f.planID)
	if r2 == nil || r2.Running != nil {
		t.Fatalf("崩溃步落账后 running 应清空，实得 %+v", r2)
	}
	if !planReceiptHas(r2, planReceiptPartial, "S3") {
		t.Fatalf("崩溃步应转成 partial，实得 %+v", r2)
	}
}

// ③ 执行级锁：另一路持锁 ⇒ 当场拒（rc=2），✗ 排队偷跑。
func TestPlanRunResume_RunLockRejectsSecondLane(t *testing.T) {
	f := planRunMakeFixture(t)
	cmds := t2CmdsOf(t, f.planPath)

	lock, err := planReceiptRunLock(f.planID, "")
	if err != nil {
		t.Fatalf("抢锁失败：%v", err)
	}
	defer planLedgerUnlock(lock)

	s := &planRunScript{rcs: map[string]int{cmds[0]: 0, cmds[1]: 0, cmds[2]: 0}}
	rc, _, errOut := planRunRun(t, f, planRunOpts{Exec: s.exec})
	if rc != exitUsage {
		t.Fatalf("锁被占时该 rc=2（不给结论），实得 %d", rc)
	}
	if len(s.calls) != 0 {
		t.Fatalf("锁被占时一步都不许跑，实调 %d 次", len(s.calls))
	}
	if !strings.Contains(errOut, "另一路") {
		t.Fatalf("报错应点名「另一路执行」，实得：%s", errOut)
	}
}

// 确保 io 被用到（假 runner 的签名要件）。
var _ = io.Discard
