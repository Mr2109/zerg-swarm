// plan_run_signoff_test.go —— 取消「人签」硬前置后的三格判据（2026-11-10 拍板）。
//
// 拍的是一条机制：复合任务不再要求 `approvals/<plan_id>.sig` 才能跑；
// 替代闸换成机器闸 —— **写面计划**（任一步 effect=write）必须有 verdict=approve 的审查件。
//
// 三格成对（缺一则这道闸没有牙）：
//
//	① 正控：无批件 + 全只读 ⇒ 照跑（rc=0）—— 证明「取消人签」真的生效了
//	② 负控：无批件 + 有写面步 ⇒ 拒跑（rc=2，判词点「② 审查」）—— 证明写面没有裸奔
//	③ 正控：无批件 + 有写面步 + approve 审查件（digest 对得上）⇒ 放行 —— 证明闸不是恒拒
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// planRunSignoffWriteFixture —— 把夹具改成「有写面步」：第 1 步 effect=write。
// 只改 effect：快照与 targets 夹具里本来就有（机检第 4/7 条才过）。
func planRunSignoffWriteFixture(t *testing.T) planRunFixture {
	t.Helper()
	f := planRunMakeFixture(t)
	raw, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatalf("读夹具计划件失败：%v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("夹具不是 JSON：%v", err)
	}
	steps, _ := doc["steps"].([]any)
	if len(steps) == 0 {
		t.Fatalf("夹具没有步")
	}
	s0, _ := steps[0].(map[string]any)
	s0["effect"] = "write"
	// 机检第 5 条：写步必须给非空退点（本件是只读检证件，退点写回读即可）
	s0["rollback"] = "zerg fs read " + f.target
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(f.planPath, b, 0o644); err != nil {
		t.Fatalf("回写夹具失败：%v", err)
	}
	return f
}

// planRunSignoffScript —— 夹具三步的退码：第 2 步计划里就写 2。
func planRunSignoffScript(f planRunFixture) *planRunScript {
	dir := filepath.Dir(f.target)
	return &planRunScript{rcs: map[string]int{
		"zerg fs read " + f.target:                        0,
		"zerg fs read " + filepath.Join(dir, "core-b.go"): 2,
		"zerg fs read " + filepath.Join(dir, "core-c.go"): 0,
	}}
}

// planRunSignoffDropSig —— 删掉批件：模拟「没人签」。
func planRunSignoffDropSig(t *testing.T, f planRunFixture) {
	t.Helper()
	if err := os.Remove(f.sigPath); err != nil {
		t.Fatalf("删批件失败：%v", err)
	}
}

// ① 无批件 + 全只读 ⇒ 照跑。
func TestPlanRunUnsigned_ReadOnlyRuns(t *testing.T) {
	f := planRunMakeFixture(t)
	planRunSignoffDropSig(t, f)
	sc := planRunSignoffScript(f)
	rc, out, errb := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitOK {
		t.Fatalf("无批件 + 只读应放行 rc=0，得 %d · err=%s", rc, errb)
	}
	if !strings.Contains(out, "无批件") {
		t.Fatalf("应打印「无批件」让人看见签已不是前置，实得：%s", out)
	}
}

// ② 无批件 + 有写面步 ⇒ 拒跑（判词必须点「审查」）。
func TestPlanRunUnsigned_WritePlanNeedsReview(t *testing.T) {
	f := planRunSignoffWriteFixture(t)
	planRunSignoffDropSig(t, f)
	sc := planRunSignoffScript(f)
	rc, _, errb := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitUsage {
		t.Fatalf("写面且无审查件应拒跑 rc=2，得 %d · err=%s", rc, errb)
	}
	if !strings.Contains(errb, "审查") {
		t.Fatalf("判词必须点「审查」（✗ 只报一句模糊拒绝），实得：%s", errb)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("拒跑时一步都不许执行，却跑了 %v", sc.calls)
	}
}

// ③ 无批件 + 写面步 + approve 审查件（digest 对得上）⇒ 放行。
func TestPlanRunUnsigned_WritePlanWithApproveReview(t *testing.T) {
	f := planRunSignoffWriteFixture(t)
	planRunSignoffDropSig(t, f)

	feedPath := filepath.Join(filepath.Dir(f.planPath), "feed.md")
	feed := "# 喂料件\n\n## 1 版本与身份\n- 计划件：x\n"
	if err := os.WriteFile(feedPath, []byte(feed), 0o644); err != nil {
		t.Fatalf("落喂料件失败：%v", err)
	}
	p := planReviewPath(f.planID, "")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("建审查件目录失败：%v", err)
	}
	body, _ := json.Marshal(planReview{
		PlanID: f.planID, Verdict: planReviewApprove,
		Reasons:     []string{"逐步可执行，无不可逆风险"},
		InputPath:   feedPath,
		InputDigest: planSHA256Of([]byte(feed)),
	})
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatalf("落审查件失败：%v", err)
	}

	sc := planRunSignoffScript(f)
	rc, out, errb := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitOK {
		t.Fatalf("有 approve 审查件应放行 rc=0，得 %d · err=%s", rc, errb)
	}
	if !strings.Contains(out, "审查：过") {
		t.Fatalf("应打印「审查：过」，实得：%s", out)
	}
}
