package main

// plan_run_test.go —— 执行段的六格机检（L1-T4b）。
//
// 验的面（照题面）：全绿 / 第 2 步 rc 不符即停且 not_run 正确 / 签字过期 / 件已陈旧 /
// 重复消费 / 干跑零副作用。
//
// 口径（照实）：
//   - ⑤⑥ 的执行器一律**假 runner**（`planRunOpts.Exec`）⇒ 不打任何真命令；
//   - ①② 的验签同样注入（本机没有签名钥，蛋会话禁签 —— 真签要人/主控侧出）；
//   - ③ 的陈旧、④ 的账、⑦ 的回执走**真件真盘**（`ZERG_STATE_DIR` 指到 t.TempDir）——
//     这三处正是本单要证明「真落盘」的地方，✗ 拿桩糊过去；
//   - 每格都把 planRun 的 stdout/stderr 打进 t.Log（`-v` 看得见人面真样）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// planRunFixture —— 一件三步的合格计划（第 1 步带快照，第 1、3 步带自检）。
type planRunFixture struct {
	planPath string
	sigPath  string
	target   string
	planID   string
	stateDir string
}

// planRunSnap —— 一步的 preconditions.snapshot 一格（plan_stale.go 的 planStaleEntry 形）。
func planRunSnap(path, sum string) map[string]string {
	return map[string]string{"path": path, "sha256": sum}
}

func planRunSHAOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败：%v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// planRunStepJSON —— 拼一步（effect 取 read：本单判的是执行面，不判写步的 targets/rollback 六格）。
func planRunStepJSON(t *testing.T, n int, cmd string, expect int, checkCmd string, checkExpect int, snaps []map[string]string) string {
	t.Helper()
	m := map[string]any{"id": "S" + strconv.Itoa(n), "step": n, "cmd": cmd, "effect": "read", "expect_rc": expect, "why": ""}
	if checkCmd != "" {
		m["check_cmd"] = checkCmd
		m["check_expect_rc"] = checkExpect
	}
	if len(snaps) > 0 {
		m["preconditions"] = map[string]any{"snapshot": snaps}
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("拼第 %d 步失败：%v", n, err)
	}
	return string(b)
}

// planRunMakeFixture —— 落一件三步计划 + 一枚假批件（签名内容由 verify 桩判，本件只当指纹源）。
//
// 第 1 步的 targets / snapshot 指向真件（sha 现算）⇒ ① 机检第 7 条与 ④ 陈旧同吃这一份读数。
func planRunMakeFixture(t *testing.T) planRunFixture {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	t.Setenv("ZERG_STATE_DIR", state)

	target := filepath.Join(dir, "core-a.go")
	if err := os.WriteFile(target, []byte("package a // v1\n"), 0o644); err != nil {
		t.Fatalf("落靶件失败：%v", err)
	}
	sum := planRunSHAOf(t, target)
	planID := "PLAN-0123456789ab"

	steps := []string{
		planRunStepJSON(t, 1, "zerg fs read "+target, 0, "zerg fs read "+target, 0,
			[]map[string]string{planRunSnap(target, sum)}),
		planRunStepJSON(t, 2, "zerg fs read "+filepath.Join(dir, "core-b.go"), 2, "", 0, nil),
		planRunStepJSON(t, 3, "zerg fs read "+filepath.Join(dir, "core-c.go"), 0, "zerg fs read "+filepath.Join(dir, "core-c.go"), 0, nil),
	}
	// 第 1 步记 targets，机检第 7 条才要求快照覆盖它。
	steps[0] = strings.Replace(steps[0], `"effect":"read"`, `"effect":"read","targets":["`+target+`"]`, 1)
	doc := `{"plan_id":"` + planID + `","approval":{"status":"approved","by":"human","fpr":"SHA256:test","max_runs":1},"steps":[` +
		strings.Join(steps, ",") + `]}`

	planPath := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(planPath, []byte(doc), 0o644); err != nil {
		t.Fatalf("落计划件失败：%v", err)
	}
	sigPath := filepath.Join(dir, "plan.sig")
	if err := os.WriteFile(sigPath, []byte(`{"payloadType":"application/vnd.zerg.approval+json","signatures":[]}`), 0o644); err != nil {
		t.Fatalf("落批件失败：%v", err)
	}
	return planRunFixture{planPath: planPath, sigPath: sigPath, target: target, planID: planID, stateDir: state}
}

// planRunScript —— 假 runner：按命令串交回**排好的**退码（✗ 起进程），并记下调用序。
type planRunScript struct {
	rcs   map[string]int
	calls []string
}

func (s *planRunScript) exec(cmd string, stdout, stderr io.Writer) int {
	s.calls = append(s.calls, cmd)
	return s.rcs[cmd]
}

func planRunRun(t *testing.T, f planRunFixture, opts planRunOpts) (int, string, string) {
	t.Helper()
	var out, errb strings.Builder
	opts.Stdout, opts.Stderr = &out, &errb
	if opts.Verify == nil {
		opts.Verify = func(planPath, sigPath string) error { return nil }
	}
	rc := planRun(f.planPath, f.sigPath, opts)
	t.Logf("planRun rc=%d\n--- stdout ---\n%s--- stderr ---\n%s", rc, out.String(), errb.String())
	return rc, out.String(), errb.String()
}

// planRunReceiptOf —— 读回执件（不存在 ⇒ 交回 nil）。
func planRunReceiptOf(t *testing.T, stateDir, planID string) *planReceipt {
	t.Helper()
	path := filepath.Join(stateDir, "plan-receipts", planReceiptFileName(planID))
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("回执件读不出来：%v", err)
	}
	var r planReceipt
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("回执件不是合法 JSON：%v", err)
	}
	return &r
}

func planRunLedgerLines(t *testing.T, stateDir string) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(stateDir, "plan-ledger.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatalf("账读不出来：%v", err)
	}
	n := 0
	for _, ln := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	return n
}

// ── ① 全绿：三步都照计划落，回执 done=3 ─────────────────────────────────────────────
func TestPlanRunAllGreen(t *testing.T) {
	f := planRunMakeFixture(t)
	sc := &planRunScript{rcs: map[string]int{
		"zerg fs read " + f.target: 0, // 第 1 步 + 第 1 步自检
	}}
	c1 := "zerg fs read " + f.target
	c3 := "zerg fs read " + filepath.Join(filepath.Dir(f.target), "core-c.go")
	sc.rcs["zerg fs read "+filepath.Join(filepath.Dir(f.target), "core-b.go")] = 2 // 第 2 步期望 2（计划里就写 2）
	sc.rcs[c3] = 0

	rc, out, _ := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitOK {
		t.Fatalf("全绿该退 0，得到 %d", rc)
	}
	if len(sc.calls) != 5 { // 3 步 + 2 处自检
		t.Fatalf("命令调用数该是 5（3 步 + 2 自检），得到 %d：%v", len(sc.calls), sc.calls)
	}
	want := []string{c1, c1, "zerg fs read " + filepath.Join(filepath.Dir(f.target), "core-b.go"), c3, c3}
	for i := range want {
		if sc.calls[i] != want[i] {
			t.Fatalf("第 %d 次调用该是 %q，得到 %q（序：%v）", i+1, want[i], sc.calls[i], sc.calls)
		}
	}
	r := planRunReceiptOf(t, f.stateDir, f.planID)
	if r == nil {
		t.Fatal("全绿却没落回执")
	}
	if len(r.Done) != 3 || len(r.Partial) != 0 || len(r.NotRun) != 0 || r.Total != 3 {
		t.Fatalf("回执三段不符：%+v", r)
	}
	if err := planReceiptConserve(r); err != nil {
		t.Fatalf("落盘回执不守恒：%v", err)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 1 {
		t.Fatalf("账该恰 1 行，得到 %d", n)
	}
	if !strings.Contains(out, "✓ 全部 3 步照计划落") {
		t.Fatalf("结语不对：\n%s", out)
	}
}

// ── ② 第 2 步 rc 不符 ⇒ 即停；第 3 步记 not_run ─────────────────────────────────────
func TestPlanRunStopsOnRC(t *testing.T) {
	f := planRunMakeFixture(t)
	dir := filepath.Dir(f.target)
	sc := &planRunScript{rcs: map[string]int{
		"zerg fs read " + f.target:           0,
		"zerg fs read " + dir + "/core-b.go": 1, // 计划写 2，实得 1 ⇒ 停
		"zerg fs read " + dir + "/core-c.go": 0,
	}}
	rc, out, errs := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitFail {
		t.Fatalf("动手后不符该退 1，得到 %d", rc)
	}
	if len(sc.calls) != 3 { // 第 1 步 + 自检 + 第 2 步；第 3 步与它的自检一步都不许跑
		t.Fatalf("该恰 3 次调用（停在第 2 步），得到 %d：%v", len(sc.calls), sc.calls)
	}
	for _, c := range sc.calls {
		if strings.Contains(c, "core-c.go") {
			t.Fatalf("第 3 步不许跑，却跑了 %q", c)
		}
	}
	r := planRunReceiptOf(t, f.stateDir, f.planID)
	if r == nil {
		t.Fatal("停在中途也必须落回执（三段账）")
	}
	if len(r.Done) != 1 || len(r.Partial) != 1 || len(r.NotRun) != 1 || r.Total != 3 {
		t.Fatalf("三段该是 1/1/1，得到：%+v", r)
	}
	if r.Done[0].ID != "S1" || r.Partial[0].ID != "S2" || r.NotRun[0].ID != "S3" {
		t.Fatalf("三段里的步名不对：%+v", r)
	}
	if !strings.Contains(r.Partial[0].Note, "rc=1 ≠ 期望 2") {
		t.Fatalf("partial 的判词没点名差在哪：%q", r.Partial[0].Note)
	}
	if !strings.Contains(errs, "停在原地") || !strings.Contains(errs, "第 2 步与计划不符") {
		t.Fatalf("缺「停」的判词：stdout=%s stderr=%s", out, errs)
	}
}

// ── ③ 签字过期 ⇒ rc=2，一步不跑、账不记、无回执 ─────────────────────────────────────
func TestPlanRunApprovalExpired(t *testing.T) {
	f := planRunMakeFixture(t)
	sc := &planRunScript{rcs: map[string]int{}}
	expired := approvalErrOf("usage", "approval_expired", "批已过期（expires_at 2026-01-01T00:00:00Z < 现在）⇒ 不施加")
	rc, _, errs := planRunRun(t, f, planRunOpts{
		Exec:   sc.exec,
		Verify: func(planPath, sigPath string) error { return expired },
	})
	if rc != exitUsage {
		t.Fatalf("验签不过该退 2，得到 %d", rc)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("验签不过一步都不许跑，却跑了 %v", sc.calls)
	}
	if !strings.Contains(errs, "approval_expired") || !strings.Contains(errs, "一步不跑") {
		t.Fatalf("判词没点名过期 / 没说不跑：%s", errs)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 0 {
		t.Fatalf("验签不过不许记账，账却有 %d 行", n)
	}
	if r := planRunReceiptOf(t, f.stateDir, f.planID); r != nil {
		t.Fatalf("验签不过不许落回执，却有：%+v", r)
	}
}

// ── ④ 件已陈旧 ⇒ rc=2、一步不跑，且账**一格不动**（签名没被吃掉）────────────────────
func TestPlanRunStaleStops(t *testing.T) {
	f := planRunMakeFixture(t)
	if err := os.WriteFile(f.target, []byte("package a // v2 —— 计划之后被改过\n"), 0o644); err != nil {
		t.Fatalf("改靶件失败：%v", err)
	}
	sc := &planRunScript{rcs: map[string]int{}}
	rc, _, errs := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitUsage {
		t.Fatalf("陈旧该退 2，得到 %d", rc)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("陈旧一步都不许跑，却跑了 %v", sc.calls)
	}
	if !strings.Contains(errs, "已变") || !strings.Contains(errs, "③ 陈旧") {
		t.Fatalf("判词没点名「已变」/「③ 陈旧」：%s", errs)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 0 {
		t.Fatalf("陈旧在消费**之前**（签名为修好的件留着）⇒ 账该 0 行，得到 %d", n)
	}
	if r := planRunReceiptOf(t, f.stateDir, f.planID); r != nil {
		t.Fatalf("一步没跑不许落回执，却有：%+v", r)
	}
}

// ── ⑤ 重复消费 ⇒ rc=2「此计划已消费」、一步不跑 ──────────────────────────────────────
func TestPlanRunAlreadyConsumed(t *testing.T) {
	f := planRunMakeFixture(t)
	already, err := planLedgerConsume(f.planID, "", false, "deadbeef", "human", "SHA256:test")
	if err != nil || already {
		t.Fatalf("预置消费失败：already=%v err=%v", already, err)
	}
	sc := &planRunScript{rcs: map[string]int{}}
	rc, _, errs := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitUsage {
		t.Fatalf("重复消费该退 2，得到 %d", rc)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("已消费一步都不许跑，却跑了 %v", sc.calls)
	}
	if !strings.Contains(errs, "此计划已消费") {
		t.Fatalf("判词没点名「已消费」：%s", errs)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 1 {
		t.Fatalf("重复消费不许追加行，账却有 %d 行", n)
	}
	if r := planRunReceiptOf(t, f.stateDir, f.planID); r != nil {
		t.Fatalf("已消费不许落回执，却有：%+v", r)
	}
}

// ── ⑥ 干跑：四门真判、一步不跑、签名不消费、无回执（零副作用）─────────────────────────
func TestPlanRunDryRunZeroSideEffects(t *testing.T) {
	f := planRunMakeFixture(t)
	sigBefore := planRunSHAOf(t, f.sigPath)
	planBefore := planRunSHAOf(t, f.planPath)
	called := 0
	consumeCalls := 0

	rc, out, _ := planRunRun(t, f, planRunOpts{
		DryRun: true,
		Exec:   func(cmd string, stdout, stderr io.Writer) int { called++; return exitOK },
		Consume: func(planID, revision string, allowResume bool, sigSHA, approver, fpr string) (bool, error) {
			consumeCalls++
			return false, nil
		},
	})
	if rc != exitOK {
		t.Fatalf("干跑四门全过该退 0，得到 %d", rc)
	}
	if called != 0 || consumeCalls != 0 {
		t.Fatalf("干跑不许跑命令 / 不许记账，实得 exec=%d consume=%d", called, consumeCalls)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 0 {
		t.Fatalf("干跑不许记账，账却有 %d 行", n)
	}
	if _, err := os.Stat(filepath.Join(f.stateDir, "plan-ledger.jsonl.lock")); err == nil {
		t.Fatal("干跑连锁件都不该建（只读看账不取锁）")
	}
	if _, err := os.Stat(filepath.Join(f.stateDir, "plan-receipts")); err == nil {
		t.Fatal("干跑不许建回执目录，却建了")
	}
	if planRunSHAOf(t, f.sigPath) != sigBefore || planRunSHAOf(t, f.planPath) != planBefore {
		t.Fatal("干跑改了盘上的件（批件 / 计划件字节变了）")
	}
	for _, key := range []string{
		"① 机检：" + planCheckCountText(len(planCheckRules)) + "条全过",
		"② 验签：过",
		"③ 陈旧：1 件全相符",
		"④ 消费：账上未见此 plan",
		"将要跑（3 步 · 四门已过，真跑会逐步执行）",
		"一个命令都没跑 · 签字未消费 · 无回执",
	} {
		if !strings.Contains(out, key) {
			t.Fatalf("干跑输出缺 %q：\n%s", key, out)
		}
	}
}

// ── ⑦ 陈旧 ⇒ 账件行数（真读前后）不变，且那枚批没被吃掉（件修好后仍能跑）─────────────────
func TestPlanRunStaleKeepsLedgerAndSignature(t *testing.T) {
	f := planRunMakeFixture(t)
	// 账上先有一行（别的计划）⇒ 账件**真存在**，「不变」才有得比。
	if already, err := planLedgerConsume("PLAN-other0000ff", "", false, "cafe", "human", "SHA256:test"); err != nil || already {
		t.Fatalf("预置账失败：already=%v err=%v", already, err)
	}
	ledgerPath := filepath.Join(f.stateDir, "plan-ledger.jsonl")
	rowsBefore := planRunLedgerLines(t, f.stateDir)
	shaBefore := planRunSHAOf(t, ledgerPath)
	if rowsBefore != 1 {
		t.Fatalf("预置后账该恰 1 行，得到 %d", rowsBefore)
	}
	if err := os.WriteFile(f.target, []byte("package a // v2 —— 计划之后被改过\n"), 0o644); err != nil {
		t.Fatalf("改靶件失败：%v", err)
	}
	sc := &planRunScript{rcs: map[string]int{}}
	rc, _, errs := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitUsage {
		t.Fatalf("陈旧该退 2，得到 %d", rc)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("陈旧一步都不许跑，却跑了 %v", sc.calls)
	}
	// ★ 本格的要害：账件行数与字节**前后一模一样** ⇒ 陈旧的计划一格签名都没吃掉。
	rowsAfter := planRunLedgerLines(t, f.stateDir)
	shaAfter := planRunSHAOf(t, ledgerPath)
	t.Logf("陈旧场景账件：行数 %d → %d · sha %s → %s", rowsBefore, rowsAfter, shaBefore[:16], shaAfter[:16])
	if rowsAfter != rowsBefore {
		t.Fatalf("陈旧不许动账：前 %d 行，后 %d 行", rowsBefore, rowsAfter)
	}
	if shaAfter != shaBefore {
		t.Fatalf("陈旧改动了账件字节：前 %s 后 %s", shaBefore, shaAfter)
	}
	if r := planRunReceiptOf(t, f.stateDir, f.planID); r != nil {
		t.Fatalf("一步没跑不许落回执，却有：%+v", r)
	}
	// 件改回原样 ⇒ **同一枚批**仍然能跑（先记账就会在此撞「已消费」，那正是旧序的病）。
	if err := os.WriteFile(f.target, []byte("package a // v1\n"), 0o644); err != nil {
		t.Fatalf("复原靶件失败：%v", err)
	}
	dir := filepath.Dir(f.target)
	okScript := &planRunScript{rcs: map[string]int{
		"zerg fs read " + f.target:           0,
		"zerg fs read " + dir + "/core-b.go": 2,
		"zerg fs read " + dir + "/core-c.go": 0,
	}}
	rc2, _, errs2 := planRunRun(t, f, planRunOpts{Exec: okScript.exec})
	if rc2 != exitOK {
		t.Fatalf("件修好后同一枚批该能跑（签名未被吃），得到 rc=%d：%s", rc2, errs2)
	}
	if r := planRunReceiptOf(t, f.stateDir, f.planID); r == nil || len(r.Done) != 3 {
		t.Fatalf("修好后回执该 done=3，得到 %+v", r)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 2 {
		t.Fatalf("修好后账该 2 行（别人的 1 + 本计划 1），得到 %d", n)
	}
	if !strings.Contains(errs, "③ 陈旧") {
		t.Fatalf("陈旧那次该点名 ③ 陈旧：%s", errs)
	}
}

// ── ⑧ 已消费 且 同时陈旧 ⇒ 报「已消费」（✗ 让「件陈了」盖住「已经跑过一遍」）──────────────
func TestPlanRunAlreadyConsumedBeatsStale(t *testing.T) {
	f := planRunMakeFixture(t)
	if already, err := planLedgerConsume(f.planID, "", false, "deadbeef", "human", "SHA256:test"); err != nil || already {
		t.Fatalf("预置消费失败：already=%v err=%v", already, err)
	}
	// 上一次动手把靶件改过 ⇒ 此刻既「已消费」又「已陈旧」，两种症状俱全。
	if err := os.WriteFile(f.target, []byte("package a // v2 —— 上一次动手改过\n"), 0o644); err != nil {
		t.Fatalf("改靶件失败：%v", err)
	}
	sc := &planRunScript{rcs: map[string]int{}}
	rc, _, errs := planRunRun(t, f, planRunOpts{Exec: sc.exec})
	if rc != exitUsage {
		t.Fatalf("该退 2，得到 %d", rc)
	}
	if len(sc.calls) != 0 {
		t.Fatalf("一步都不许跑，却跑了 %v", sc.calls)
	}
	if !strings.Contains(errs, "此计划已消费") {
		t.Fatalf("已消费优先：判词该点名「此计划已消费」：%s", errs)
	}
	if strings.Contains(errs, "③ 陈旧") || strings.Contains(errs, "已变") {
		t.Fatalf("已消费优先：「已陈旧」不许盖住「已消费」：%s", errs)
	}
	if n := planRunLedgerLines(t, f.stateDir); n != 1 {
		t.Fatalf("重复兑现不许追行，账却有 %d 行", n)
	}
	if r := planRunReceiptOf(t, f.stateDir, f.planID); r != nil {
		t.Fatalf("一步没跑不许落回执，却有：%+v", r)
	}
}

// ── 演示（默认 skip）：真 shell / 真账 / 真回执 / 真陈旧，只把「验签」换成桩 ─────────────
//
// 为什么验签是桩：本机没有签名钥，且蛋会话禁签（`ZERG_SUBAGENT_SESSION` 非空 ⇒ approvalSignPlan 直退 2）。
// 其余五门全走真路径 ⇒ 这份输出是「执行段在人面上真长什么样」的证据。
func TestPlanRunDemoRealShell(t *testing.T) {
	if os.Getenv("ZERG_PLAN_RUN_DEMO") != "1" {
		t.Skip("演示：置 ZERG_PLAN_RUN_DEMO=1 才真跑 shell（默认定检不打真命令）")
	}
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("v1\n"), 0o644); err != nil {
		t.Fatalf("落靶件失败：%v", err)
	}
	sum := planRunSHAOf(t, target)
	planID := "PLAN-demo0001ab"
	steps := []string{
		planRunStepJSON(t, 1, "sh -c 'echo step1-ok'", 0, "sh -c 'test -f "+target+"'", 0,
			[]map[string]string{planRunSnap(target, sum)}),
		planRunStepJSON(t, 2, "sh -c 'echo step2-ok'", 0, "", 0, nil),
		planRunStepJSON(t, 3, "sh -c 'echo step3-ok'", 0, "sh -c 'echo check3-ok'", 0, nil),
	}
	steps[0] = strings.Replace(steps[0], `"effect":"read"`, `"effect":"read","targets":["`+target+`"]`, 1)
	planPath := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(planPath, []byte(`{"plan_id":"`+planID+`","approval":{"status":"approved","by":"human","fpr":"SHA256:demo"},`+
		`"steps":[`+strings.Join(steps, ",")+`]}`), 0o644); err != nil {
		t.Fatalf("落计划件失败：%v", err)
	}
	sigPath := filepath.Join(dir, "plan.sig")
	if err := os.WriteFile(sigPath, []byte(`{"payloadType":"application/vnd.zerg.approval+json"}`), 0o644); err != nil {
		t.Fatalf("落批件失败：%v", err)
	}
	sigBefore := planRunSHAOf(t, sigPath)
	var dOut, dErr strings.Builder
	drc := planRun(planPath, sigPath, planRunOpts{
		DryRun: true, Stdout: &dOut, Stderr: &dErr,
		Verify: func(planPath, sigPath string) error { return nil },
	})
	t.Logf("① 干跑 rc=%d\n--- stdout ---\n%s--- stderr ---\n%s", drc, dOut.String(), dErr.String())
	if drc != exitOK {
		t.Fatalf("干跑该退 0，得到 %d", drc)
	}
	if _, err := os.Stat(filepath.Join(dir, "state", "plan-ledger.jsonl")); err == nil {
		t.Fatal("干跑记了账（应零副作用）")
	}
	if _, err := os.Stat(filepath.Join(dir, "state", "plan-receipts")); err == nil {
		t.Fatal("干跑落了回执（应零副作用）")
	}
	if planRunSHAOf(t, sigPath) != sigBefore {
		t.Fatal("干跑动了批件")
	}
	t.Log("① 干跑后：账件不在 · 回执目录不在 · 批件字节未变（零副作用）")

	var out, errb strings.Builder
	rc := planRun(planPath, sigPath, planRunOpts{
		Stdout: &out, Stderr: &errb,
		Verify: func(planPath, sigPath string) error { return nil }, // 桩（见上）
	})
	t.Logf("② 真跑 rc=%d\n--- stdout ---\n%s--- stderr ---\n%s", rc, out.String(), errb.String())
	if rc != exitOK {
		t.Fatalf("演示计划该全绿，得到 %d", rc)
	}
	r := planRunReceiptOf(t, filepath.Join(dir, "state"), planID)
	if r == nil || len(r.Done) != 3 {
		t.Fatalf("演示回执该 done=3，得到 %+v", r)
	}
	rawRcpt, err := os.ReadFile(filepath.Join(dir, "state", "plan-receipts", planReceiptFileName(planID)))
	if err != nil {
		t.Fatalf("回执读不回来：%v", err)
	}
	t.Logf("② 回执件原文：\n%s", rawRcpt)

	var again strings.Builder
	rc2 := planRun(planPath, sigPath, planRunOpts{
		Stdout: &again, Stderr: &again,
		Verify: func(planPath, sigPath string) error { return nil },
	})
	t.Logf("③ 再跑一次 rc=%d\n--- stdout+stderr ---\n%s", rc2, again.String())
	if rc2 != exitUsage {
		t.Fatalf("同一份计划第二次该被「已消费」拦下（退 2），得到 %d", rc2)
	}
}

// ── ⑧ 产件 → 签 → 干跑：四门全过，且 ③ 陈旧吃的是**真 sha256**（不是空快照）────────────────
//
// 这一格是本单②③的端到端：产侧写的是真摘要（旧版只写 `"core:<路径>"` 这种字符串、全树没有
// 摘要生产者），签是**真 ed25519**（假 runner 只在 seed 从哪来），验是**真判据**
// （`approvalVerifyPlan` 走 approvalLoadAny + 件体字节复算）。
func prProducedSigned(t *testing.T) (planPath, sigPath, target string) {
	t.Helper()
	state, _ := approvalSignEnv(t)
	target = filepath.Join(state, "target.go")
	if err := os.WriteFile(target, []byte("package a // v1\n"), 0o644); err != nil {
		t.Fatalf("落靶件失败：%v", err)
	}
	planPath = filepath.Join(state, "plan.json")
	var out, errb strings.Builder
	inv := &invocation{path: []string{"plan"}, args: []string{"core", "reload", target}, yes: true,
		kv: map[string][]string{"--out": {planPath}}}
	if rc := cmdPlan(inv, &out, &errb); rc != exitOK {
		t.Fatalf("产件 rc=%d（要 0）：%s", rc, errb.String())
	}
	var err error
	sigPath, err = approvalSignPlan(planPath, "human:t29")
	if err != nil {
		t.Fatalf("签失败：%v", err)
	}
	return planPath, sigPath, target
}

// prNoExec —— 假执行器：这几格都在四门里被拦下 ⇒ 一个命令都不许跑。
func prNoExec(t *testing.T) planRunExecFunc {
	return func(cmd string, stdout, stderr io.Writer) int {
		t.Fatalf("四门未过却动手了：%s", cmd)
		return 0
	}
}

func TestPlanRunProducedPlanDryRunFourGates(t *testing.T) {
	planPath, sigPath, target := prProducedSigned(t)

	// 产侧：快照里逐落点是**现算 sha256**（不是空、不是占位符、不是只有 ref/expect 的字符串）。
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读产件失败：%v", err)
	}
	var probe struct {
		Items []struct {
			Steps []struct {
				Targets       []string `json:"targets"`
				Preconditions struct {
					Snapshot []struct {
						Target string `json:"target"`
						Expect string `json:"expect"`
					} `json:"snapshot"`
				} `json:"preconditions"`
			} `json:"steps"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		t.Fatalf("产件不是合法 JSON：%v", err)
	}
	if len(probe.Items) != 1 || len(probe.Items[0].Steps) != 1 {
		t.Fatalf("产件形不对（items=%d）：%s", len(probe.Items), raw)
	}
	snaps := probe.Items[0].Steps[0].Preconditions.Snapshot
	want := planRunSHAOf(t, target)
	if len(snaps) != 1 || snaps[0].Target != "core:"+target || snaps[0].Expect != want {
		t.Fatalf("产侧快照不是落点的真 sha256：%+v（要 target=core:%s · expect=%s）", snaps, target, want)
	}

	// ◆ 2026-11-10 拍板：人签不再是硬前置，但**写面计划必须有 approve 审查件** ⇒ 本演示同批补一份。
	{
		var pid string
		var pr struct {
			Items []struct {
				PlanID string `json:"plan_id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &pr); err == nil && len(pr.Items) == 1 {
			pid = pr.Items[0].PlanID
		}
		if pid == "" {
			t.Fatalf("产件没有 plan_id，无法补审查件：%s", raw)
		}
		feedPath := filepath.Join(filepath.Dir(planPath), "feed.md")
		feed := "# 喂料件\n\n## 1 版本与身份\n- 计划件：" + planPath + "\n"
		if err := os.WriteFile(feedPath, []byte(feed), 0o644); err != nil {
			t.Fatalf("落喂料件失败：%v", err)
		}
		rp := planReviewPath(pid, "")
		if err := os.MkdirAll(filepath.Dir(rp), 0o755); err != nil {
			t.Fatalf("建审查件目录失败：%v", err)
		}
		rb, _ := json.Marshal(planReview{PlanID: pid, Verdict: planReviewApprove,
			Reasons:   []string{"演示用：单步不可逆风险已真实评估"},
			InputPath: feedPath, InputDigest: planSHA256Of([]byte(feed))})
		if err := os.WriteFile(rp, rb, 0o644); err != nil {
			t.Fatalf("落审查件失败：%v", err)
		}
	}

	var so, se strings.Builder
	rc := planRun(planPath, sigPath, planRunOpts{DryRun: true, Stdout: &so, Stderr: &se, Exec: prNoExec(t)})
	t.Logf("干跑 stdout：\n%s", so.String())
	if rc != exitOK {
		t.Fatalf("干跑 rc=%d（要 0）：%s%s", rc, so.String(), se.String())
	}
	for _, w := range []string{"① 机检：" + planCheckCountText(len(planCheckRules)) + "条全过", "② 验签：过", "③ 陈旧：1 件全相符", "④ 消费：账上未见"} {
		if !strings.Contains(so.String(), w) {
			t.Fatalf("四门读数缺 %q：\n%s", w, so.String())
		}
	}
	if strings.Contains(so.String(), "③ 陈旧：0 件") || strings.Contains(se.String(), "没有可核的件") {
		t.Fatalf("陈旧吃的是空快照（fail-closed 本该拦住，或产侧没写摘要）：\n%s%s", so.String(), se.String())
	}
}

// ── ⑨ 签后改一格 `expect` ⇒ ② 验签 rc=2 `plan_digest_mismatch`（本单③）───────────────────
func TestPlanRunRejectsTamperedSnapshotExpect(t *testing.T) {
	planPath, sigPath, target := prProducedSigned(t)
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读产件失败：%v", err)
	}
	old := planRunSHAOf(t, target)
	if !strings.Contains(string(raw), old) {
		t.Fatalf("件里找不到落点的真 sha256（产侧没写真摘要）：%s", raw)
	}
	// 换成另一枚**合法十六进制 64 位**：机检第 13 条照样过 ⇒ 只有「件体字节」那层能拦。
	fake := strings.Repeat("ab", 32)
	mut := strings.Replace(string(raw), old, fake, 1)
	if err := os.WriteFile(planPath, []byte(mut), 0o644); err != nil {
		t.Fatalf("改件失败：%v", err)
	}
	var so, se strings.Builder
	rc := planRun(planPath, sigPath, planRunOpts{DryRun: true, Stdout: &so, Stderr: &se, Exec: prNoExec(t)})
	t.Logf("改 expect 后 stdout：\n%s", so.String())
	t.Logf("改 expect 后 stderr：\n%s", se.String())
	if rc != exitUsage {
		t.Fatalf("rc=%d（要 2）：%s%s", rc, so.String(), se.String())
	}
	if !strings.Contains(se.String(), "② 验签") || !strings.Contains(se.String(), "detail=plan_digest_mismatch") {
		t.Fatalf("判词不对（要 ② 验签 · detail=plan_digest_mismatch）：%s", se.String())
	}
}

// ── ⑩ 签后追加一个无关字段 ⇒ 同 ⑨（本单③：件体字节变了就现形）──────────────────────────
func TestPlanRunRejectsAppendedField(t *testing.T) {
	planPath, sigPath, _ := prProducedSigned(t)
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("读产件失败：%v", err)
	}
	// 解析会无视这个字段（结构体不认它）⇒ 旧口径「结构体规范序列化」下摘要不变、照样能跑。
	mut := strings.Replace(string(raw), `"status":"proposed"`,
		`"status":"proposed","x_note":"sign 之后追加的"`, 1)
	if mut == string(raw) {
		t.Fatalf("件里找不到 status 那一格：%s", raw)
	}
	if err := os.WriteFile(planPath, []byte(mut), 0o644); err != nil {
		t.Fatalf("改件失败：%v", err)
	}
	var so, se strings.Builder
	rc := planRun(planPath, sigPath, planRunOpts{DryRun: true, Stdout: &so, Stderr: &se, Exec: prNoExec(t)})
	t.Logf("追加字段后 stdout：\n%s", so.String())
	t.Logf("追加字段后 stderr：\n%s", se.String())
	if rc != exitUsage {
		t.Fatalf("rc=%d（要 2）：%s%s", rc, so.String(), se.String())
	}
	if !strings.Contains(se.String(), "② 验签") || !strings.Contains(se.String(), "detail=plan_digest_mismatch") {
		t.Fatalf("判词不对（要 ② 验签 · detail=plan_digest_mismatch）：%s", se.String())
	}
}
