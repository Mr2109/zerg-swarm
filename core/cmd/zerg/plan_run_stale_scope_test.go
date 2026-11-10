// plan_run_stale_scope_test.go —— 陈旧门「范围」两格判据（台账第 1 行 · 2026-11-10）。
//
// 改的是一条**范围**：陈旧门核的是「落点有没有被人改过」。只读计划没有落点 ⇒ 不适用；
// 写面计划没有快照 ⇒ 照旧拒跑（fail-closed 不许松）。两格成对，缺一则这次改动没有牙。
//
//	① 只读 + 无快照 ⇒ rc=0，且 stdout 必须打「陈旧：不适用」
//	② 写面 + 无快照 ⇒ rc=2，且**一步都不许执行**（负控：Exec 被调用即红）
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// planRunStaleFixture —— 在既有夹具上剥掉所有 preconditions（造「无快照」件）。
func planRunStaleFixture(t *testing.T, wantWrite bool) planRunFixture {
	t.Helper()
	f := planRunMakeFixture(t)
	raw, err := os.ReadFile(f.planPath)
	if err != nil {
		t.Fatalf("读夹具失败：%v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("夹具不是 JSON：%v", err)
	}
	steps, _ := doc["steps"].([]any)
	if len(steps) == 0 {
		t.Fatalf("夹具没有步")
	}
	for _, s := range steps {
		if m, ok := s.(map[string]any); ok {
			delete(m, "preconditions")
			// 机检第 7 条：targets 一定要有快照覆盖 ⇒ 「无快照」的真实形态是连 targets 也没有（本格只测陈旧门范围，不测机检）
			delete(m, "targets")
		}
	}
	if wantWrite {
		s0, _ := steps[0].(map[string]any)
		s0["effect"] = "write"
		s0["rollback"] = "zerg fs read " + f.target
	}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(f.planPath, b, 0o644); err != nil {
		t.Fatalf("回写夹具失败：%v", err)
	}
	return f
}

// ① 只读 + 无快照 ⇒ 放行，且明说「陈旧：不适用」。
func TestPlanRunStale_ReadOnlyNoSnapshotRuns(t *testing.T) {
	f := planRunStaleFixture(t, false)
	sc := planRunSignoffScript(f)
	rc, out, errb := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitOK {
		t.Fatalf("只读 + 无快照应放行 rc=0，得 %d · err=%s", rc, errb)
	}
	if !strings.Contains(out, "陈旧：不适用") {
		t.Fatalf("必须明说陈旧不适用（✗ 静默跳过）：%s", out)
	}
}

// ② 写面 + 无快照 ⇒ 拒跑，且一步都不许执行。
func TestPlanRunStale_WriteNoSnapshotRejected(t *testing.T) {
	f := planRunStaleFixture(t, true)
	sc := planRunSignoffScript(f)
	rc, _, errb := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitUsage {
		t.Fatalf("写面 + 无快照应拒跑 rc=2，得 %d", rc)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("拒跑时一步都不许执行，却跑了 %v", sc.calls)
	}
	// 实测：写面步缺 targets/快照时，**机检第 4/7 条先拦**（effect=write 必须给 targets、targets 必须有快照覆盖），
	// 根本走不到陈旧门 ⇒ 本格断「被拦且步不跑」，判词认 机检/陈旧/快照 三者之一。
	if !strings.Contains(errb, "机检") && !strings.Contains(errb, "陈旧") && !strings.Contains(errb, "快照") {
		t.Fatalf("判词必须点 机检/陈旧/快照：%s", errb)
	}
}
