package main

// plan_binding_test.go —— 写面 × 计划绑定 棘轮的验收夹具（L1-T6 · 四态 ＋ 两条负控 ＋ 一条回归）。
//
// 假仓只造判据吃得着的三样：core/cmd/zerg 的 `run:` 调用点、对应处理器正文、scripts/gates 下的表。
// ★ 负控两条：① 只在**注释**里提 plan_id 不算已绑；② 调用点少一处 ⇒ rc=2（不是绿、也不是红）。
// ★ 回归一条：--emit 把一处绑定记进表之后再拆掉那处绑定 ⇒ P2 红（绑定失效的真正形态）。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pbFixTable —— 造表正文（只造两个数键：带引号值的键值形态别落进他门的扫描面）。
func pbFixTable(unboundMax, bindingsMin int) string {
	return fmt.Sprintf("{\n  \"unbound_max\": %d,\n  \"bindings_min\": %d\n}\n", unboundMax, bindingsMin)
}

// pbFixSites —— 写调用点件（drop 非空则少写那一处 ⇒ 读数域不全）。
func pbFixSites(t *testing.T, root, drop string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("package main\n\n")
	for _, s := range pbSurfaces {
		if s.Entry == drop {
			continue
		}
		b.WriteString("var _ = []struct{ run func() }{\n{\n\t\trun: " + s.Entry + ",\n},\n}\n")
	}
	if err := os.WriteFile(filepath.Join(root, pathCmdZergDir, "cmdtable_fix.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatalf("写夹具调用点失败：%v", err)
	}
}

// pbFixHandlers —— 写处理器件：bind 里的正文真读 plan_id，commentOnly 里的只在注释里提，其余空壳。
func pbFixHandlers(t *testing.T, root string, bind, commentOnly map[string]bool) {
	t.Helper()
	var b strings.Builder
	b.WriteString("package main\n\n")
	for _, s := range pbSurfaces {
		body := "\t_ = inv\n"
		switch {
		case bind[s.Entry]:
			body = "\trow := auditLine{PlanID: planTraceID(inv)}\n\t_ = row\n"
		case commentOnly[s.Entry]:
			body = "\t// 本版还没接 PlanID：这里只是话\n\t_ = inv\n"
		}
		b.WriteString("func " + s.Entry + "(inv *invocation, stdout, stderr io.Writer) int {\n" + body + "\treturn 0\n}\n\n")
	}
	if err := os.WriteFile(filepath.Join(root, pathCmdZergDir, "family_fix.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatalf("写夹具处理器失败：%v", err)
	}
}

// pbFixRepo —— 最小假仓（table 为空则不落表 ⇒ 第四条验收态）。
func pbFixRepo(t *testing.T, table string, bind, commentOnly map[string]bool, drop string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, pathCmdZergDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建假仓失败：%v", err)
	}
	pbFixSites(t, root, drop)
	pbFixHandlers(t, root, bind, commentOnly)
	if table != "" {
		gdir := filepath.Join(root, pathScriptsGates)
		if err := os.MkdirAll(gdir, 0o755); err != nil {
			t.Fatalf("建夹具表目录失败：%v", err)
		}
		if err := os.WriteFile(filepath.Join(gdir, "plan-bindings.json"), []byte(table), 0o644); err != nil {
			t.Fatalf("写夹具表失败：%v", err)
		}
	}
	return root
}

// pbRun —— 跑一次入口，回 (rc, stdout, stderr)。
func pbRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var so, se bytes.Buffer
	rc := planBindingGateMain(&so, &se, argv)
	return rc, so.String(), se.String()
}

// ① 绿灯：三处全未绑，表写 3/0 ⇒ rc=0 且读数行给出比例。
func TestPlanBindingCheckGreen(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(3, 0), nil, nil, "")
	rc, so, se := pbRun(t, "--check", "--root", root)
	t.Logf("rc=%d · 读数行：%s", rc, strings.TrimSpace(so))
	if rc != 0 {
		t.Fatalf("rc=%d 期望 0（stderr=%s）", rc, se)
	}
	if !strings.Contains(so, "已绑 0/3（0%）") || !strings.Contains(so, "未绑 3 ≤ 3") {
		t.Errorf("读数行不对：%q", so)
	}
}

// ② 绑定失效（红）：表承诺 1 处已绑，现读 0 处 ⇒ rc=1 且判词点名 P2。
func TestPlanBindingBindingLost(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(2, 1), nil, nil, "")
	rc, _, se := pbRun(t, "--check", "--root", root)
	t.Logf("rc=%d · 判词：%s", rc, strings.TrimSpace(se))
	if rc != 1 {
		t.Fatalf("rc=%d 期望 1", rc)
	}
	if !strings.Contains(se, "P2 已绑写面 0 < 下限 1") {
		t.Errorf("判词缺 P2 点名：%q", se)
	}
}

// ②′ 绑定失效的真形态：先 emit 把一处绑定记进表（3/0 → 2/1），再把那处绑定拆掉 ⇒ P2 红。
func TestPlanBindingBindingRemovedAfterEmit(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(3, 0), map[string]bool{"cmdFSWrite": true}, nil, "")
	if rc, _, se := pbRun(t, "--emit", "--root", root); rc != 0 {
		t.Fatalf("emit rc=%d（%s）", rc, se)
	}
	rc, so, _ := pbRun(t, "--check", "--root", root)
	t.Logf("收紧后 --check rc=%d · 读数行：%s", rc, strings.TrimSpace(so))
	if rc != 0 {
		t.Fatalf("收紧后该绿，rc=%d", rc)
	}
	pbFixHandlers(t, root, nil, nil) // 人为让这一处绑定失效
	rc, _, se := pbRun(t, "--check", "--root", root)
	t.Logf("拆掉后 --check rc=%d · 判词：%s", rc, strings.TrimSpace(se))
	if rc != 1 || !strings.Contains(se, "P2 已绑写面 0 < 下限 1") {
		t.Fatalf("绑定被拆后应红且点名 P2：rc=%d se=%q", rc, se)
	}
}

// ②″ 未绑面变多（红）：表 2，现读 3 ⇒ rc=1 且判词点名 P1。
func TestPlanBindingUnboundGrew(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(2, 0), nil, nil, "")
	rc, _, se := pbRun(t, "--check", "--root", root)
	if rc != 1 {
		t.Fatalf("rc=%d 期望 1", rc)
	}
	if !strings.Contains(se, "P1 未绑写面 3 > 上限 2") {
		t.Errorf("判词缺 P1 点名：%q", se)
	}
}

// ③ --emit 收紧：松表 9/0 ⇒ 写成 3/0；再跑一次「已是最严」。
func TestPlanBindingEmitTightens(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(9, 0), nil, nil, "")
	rc, so, se := pbRun(t, "--emit", "--root", root)
	t.Logf("rc=%d · 收紧读数：%s", rc, strings.TrimSpace(so))
	if rc != 0 {
		t.Fatalf("rc=%d 期望 0（stderr=%s）", rc, se)
	}
	if !strings.Contains(so, "unbound_max 9 → 3") {
		t.Errorf("收紧读数不对：%q", so)
	}
	b, err := os.ReadFile(filepath.Join(root, pathScriptsGates, "plan-bindings.json"))
	if err != nil {
		t.Fatalf("读回表失败：%v", err)
	}
	if !strings.Contains(string(b), "\"unbound_max\": 3") {
		t.Errorf("表没写回 3：%s", b)
	}
	rc, so, _ = pbRun(t, "--emit", "--root", root)
	if rc != 0 || !strings.Contains(so, "已是最严（未变）") {
		t.Errorf("第二次 emit 应已是最严：rc=%d %q", rc, so)
	}
}

// ③′ --emit 抬下限：一处已绑（正文真读 plan_id）⇒ bindings_min 0 → 1、unbound_max 3 → 2。
func TestPlanBindingEmitFloorsUp(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(3, 0), map[string]bool{"cmdFSWrite": true}, nil, "")
	rc, so, se := pbRun(t, "--emit", "--root", root)
	if rc != 0 {
		t.Fatalf("rc=%d 期望 0（stderr=%s）", rc, se)
	}
	for _, want := range []string{"unbound_max 3 → 2", "bindings_min 0 → 1", "已绑 1/3 ＝ 33%"} {
		if !strings.Contains(so, want) {
			t.Errorf("缺 %q：%q", want, so)
		}
	}
}

// ④ 表改名/缺席 ⇒ rc=2（fail-closed · 不拿「没有登记表」当「没有被绑的写面」）。
func TestPlanBindingTableMissing(t *testing.T) {
	root := pbFixRepo(t, "", nil, nil, "")
	for _, flag := range []string{"--check", "--emit"} {
		rc, _, se := pbRun(t, flag, "--root", root)
		t.Logf("④ %s 无表 ⇒ rc=%d · 判词：%s", flag, rc, strings.TrimSpace(se))
		if rc != 2 {
			t.Fatalf("%s rc=%d 期望 2（stderr=%q）", flag, rc, se)
		}
		if !strings.Contains(se, "登记表读不到") {
			t.Errorf("%s 判词缺点名：%q", flag, se)
		}
	}
}

// ④′ 缺键（unbound_max 被删）⇒ rc=2（缺键 ≠ 0）。
func TestPlanBindingKeyMissing(t *testing.T) {
	root := pbFixRepo(t, "{\n  \"bindings_min\": 0\n}\n", nil, nil, "")
	rc, _, se := pbRun(t, "--check", "--root", root)
	if rc != 2 || !strings.Contains(se, "缺键") {
		t.Fatalf("rc=%d se=%q 期望 2 ＋ 缺键点名", rc, se)
	}
}

// 负控①：只有**注释**提到 PlanID ⇒ 仍算未绑（话不是闸）。
func TestPlanBindingCommentOnlyNotBound(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(2, 0), nil, map[string]bool{"cmdDevEdit": true}, "")
	rc, _, se := pbRun(t, "--check", "--root", root)
	if rc != 1 || !strings.Contains(se, "P1 未绑写面 3 > 上限 2") {
		t.Fatalf("注释里的 PlanID 不该算已绑：rc=%d se=%q", rc, se)
	}
}

// 负控②：调用点少一处 ⇒ rc=2（读数域不全 · 既不绿也不红）。
func TestPlanBindingCallSiteMissing(t *testing.T) {
	root := pbFixRepo(t, pbFixTable(3, 0), nil, nil, "cmdDevRollback")
	rc, _, se := pbRun(t, "--check", "--root", root)
	if rc != 2 || !strings.Contains(se, "调用点现读 0 处") {
		t.Fatalf("rc=%d se=%q 期望 2 ＋ 调用点点名", rc, se)
	}
}

// 真仓现读：--check 必须绿（表与盘面同源），且读数行给全三档。
func TestPlanBindingLiveRepo(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("定仓根失败：%v", err)
	}
	if live, lerr := pbReadLive(root); lerr == nil {
		t.Logf("① 真仓现读：已绑 %v · 未绑 %v", live.Bound, live.Unbound)
	}
	rc, so, se := pbRun(t, "--check", "--root", root)
	t.Logf("① 真仓 --check rc=%d · 读数行：%s", rc, strings.TrimSpace(so))
	if rc != 0 {
		t.Fatalf("真仓 --check rc=%d 期望 0（stdout=%q stderr=%q）", rc, so, se)
	}
	if !strings.Contains(so, "计划绑定：已绑") {
		t.Errorf("读数行缺：%q", so)
	}
}

// 真源 + 假表：把表放宽松（9/0）再 --emit ⇒ 用**真仓三处写面**读数收紧成 0/3（③ 的前后值证据）。
func TestPlanBindingEmitRealSourcesTempTable(t *testing.T) {
	realRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("定仓根失败：%v", err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(realRoot, "core"), filepath.Join(root, "core")); err != nil {
		t.Fatalf("链 core 失败：%v", err)
	}
	gdir := filepath.Join(root, pathScriptsGates)
	if err := os.MkdirAll(gdir, 0o755); err != nil {
		t.Fatalf("建表目录失败：%v", err)
	}
	baseP := filepath.Join(gdir, "plan-bindings.json")
	if err := os.WriteFile(baseP, []byte(pbFixTable(9, 0)), 0o644); err != nil {
		t.Fatalf("写松表失败：%v", err)
	}
	rc, so, se := pbRun(t, "--emit", "--root", root)
	t.Logf("③ 真源 --emit rc=%d · 读数：%s", rc, strings.TrimSpace(so))
	if rc != 0 {
		t.Fatalf("rc=%d（%s）", rc, se)
	}
	after, err := os.ReadFile(baseP)
	if err != nil {
		t.Fatalf("读回失败：%v", err)
	}
	var a pbBase
	if err := json.Unmarshal(after, &a); err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	t.Logf("③ 真源前后值：unbound_max 9 → %d · bindings_min 0 → %d", *a.UnboundMax, *a.BindingsMin)
	if *a.UnboundMax != 0 || *a.BindingsMin != 3 {
		t.Errorf("收紧值不对：%d/%d 期望 0/3", *a.UnboundMax, *a.BindingsMin)
	}
	// 再跑一次：已是最严 ⇒ 未变（emit 幂等 · 也证明不会放宽）
	rc, so, _ = pbRun(t, "--emit", "--root", root)
	if rc != 0 || !strings.Contains(so, "已是最严（未变）") {
		t.Errorf("第二次 emit 应未变：rc=%d %q", rc, so)
	}
	// 再 --check：表 ＝ 现读 ⇒ 必绿
	if rc, so, se := pbRun(t, "--check", "--root", root); rc != 0 {
		t.Errorf("收紧后 --check 应绿：rc=%d so=%q se=%q", rc, so, se)
	}
}
