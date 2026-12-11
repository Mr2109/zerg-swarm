// flow_run_test.go —— `flow run` 的四格判据（T6d）。
//
// 钉的是「审查件缺时能现审、不缺时一步不乱、审查不过就停」这三件事：
//
//	① 参数面：不给计划件 ⇒ 2（执行前判）
//	② 前置面：require_review 且盘上无审查件、又没给 --model/--host ⇒ 2，且判词必须点名缺什么
//	③ 干跑面：--dry-run ⇒ 0，零副作用（不起模型、不落审查件、不追加消费账）
//	④ 闸门面：审查件 verdict=reject ⇒ 1（✗ 当成没意见放行）
//
// 正控与负控成对：③ 若不 return，就会真去起模型/落件，测试用「盘上有没有新件」抓它。
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// flowRunInv —— 造一枚最小 invocation（只填本命令真读的几格）。
func flowRunInv(planPath string, kv map[string][]string, model string, dryRun, yes bool) *invocation {
	if kv == nil {
		kv = map[string][]string{}
	}
	return &invocation{
		path:      []string{"flow", "run"},
		args:      []string{planPath},
		orig:      []string{"flow", "run", planPath},
		kv:        kv,
		modelWant: model,
		dryRun:    dryRun,
		yes:       yes,
	}
}

// flowRunSetRequireReview —— 把夹具计划件改成「声明必须有审查件」。
func flowRunSetRequireReview(t *testing.T, planPath string) {
	t.Helper()
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读夹具计划件失败：%v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("夹具计划件不是 JSON：%v", err)
	}
	doc["require_review"] = true
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("回写夹具计划件失败：%v", err)
	}
	if err := os.WriteFile(planPath, b, 0o644); err != nil {
		t.Fatalf("落回夹具计划件失败：%v", err)
	}
}

// ① 不给计划件 ⇒ 2。
func TestFlowRun_NeedsPlanArg(t *testing.T) {
	var out, errb strings.Builder
	inv := &invocation{path: []string{"flow", "run"}}
	if rc := cmdFlowRun(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("rc=%d（要 %d）· stderr=%s", rc, exitUsage, errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("stdout 应零字节，实得 %q", out.String())
	}
}

// ② require_review 且无审查件、又没给 --model/--host ⇒ 2，判词点名缺什么。
func TestFlowRun_AutoReviewNeedsModelAndHost(t *testing.T) {
	f := planRunMakeFixture(t)
	flowRunSetRequireReview(t, f.planPath)
	var out, errb strings.Builder
	inv := flowRunInv(f.planPath, nil, "", false, true)
	if rc := cmdFlowRun(inv, &out, &errb); rc != exitUsage {
		t.Fatalf("rc=%d（要 %d）· stderr=%s", rc, exitUsage, errb.String())
	}
	msg := errb.String()
	if !strings.Contains(msg, "--model") || !strings.Contains(msg, "--host") {
		t.Fatalf("判词必须点名缺 --model 与 --host，实得：%s", msg)
	}
}

// ③ 干跑 ⇒ 0，且零副作用：不落审查件、不追加消费账。
func TestFlowRun_DryRunZeroSideEffects(t *testing.T) {
	f := planRunMakeFixture(t)
	var out, errb strings.Builder
	inv := flowRunInv(f.planPath, nil, "", true, false)
	rc := cmdFlowRun(inv, &out, &errb)
	if rc != exitOK {
		t.Fatalf("rc=%d（要 0）· stderr=%s", rc, errb.String())
	}
	if !strings.Contains(out.String(), "干跑") {
		t.Fatalf("干跑必须明说是干跑，stdout=%s", out.String())
	}
	// 负控：审查件不得被落出（干跑若漏了 return，会走现审分支）
	raw, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatalf("读计划件失败：%v", err)
	}
	chk, err := planCheckLoad(raw)
	if err != nil {
		t.Fatalf("计划件不合法：%v", err)
	}
	if p := planReviewPath(strings.TrimSpace(chk.PlanID), flowRevisionOf(chk)); fileExists(p) {
		t.Fatalf("干跑却落了审查件：%s", p)
	}
	if lines := planRunLedgerLines(t, f.stateDir); lines != 0 {
		t.Fatalf("干跑却写了消费账 %d 行", lines)
	}
}

// ④ 审查件判 reject ⇒ 1（闸门拦在消费之前）。
func TestFlowRun_RejectVerdictBlocks(t *testing.T) {
	f := planRunMakeFixture(t)
	raw, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatalf("读计划件失败：%v", err)
	}
	chk, err := planCheckLoad(raw)
	if err != nil {
		t.Fatalf("计划件不合法：%v", err)
	}
	planID, rev := strings.TrimSpace(chk.PlanID), flowRevisionOf(chk)
	p := planReviewPath(planID, rev)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("建审查件目录失败：%v", err)
	}
	body, _ := json.Marshal(planReview{
		PlanID: planID, Revision: rev,
		Verdict: planReviewReject, Reasons: []string{"第 2 步的命令解析不到件"},
	})
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatalf("落审查件失败：%v", err)
	}
	var out, errb strings.Builder
	inv := flowRunInv(f.planPath, nil, "", false, true)
	if rc := cmdFlowRun(inv, &out, &errb); rc != exitFail {
		t.Fatalf("rc=%d（要 %d）· stderr=%s", rc, exitFail, errb.String())
	}
	if !strings.Contains(errb.String(), "审查") {
		t.Fatalf("判词必须点名「审查」，实得：%s", errb.String())
	}
}

// fileExists —— 小工具（本件只用一次，✗ 引 os.Stat 满屏）。
func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
