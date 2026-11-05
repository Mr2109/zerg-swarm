package main

// plan_receipt_test.go —— 回执：三段守恒、落盘真样、以及三条内部错误的驳回。

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPlanReceiptConserveAndSave(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	r := planReceiptNew("plan-t4a-rcpt", 3)
	for _, c := range []struct{ seg, id, note string }{
		{planReceiptDone, "S1", "落件已核"},
		{planReceiptPartial, "S2", "只落了核心件"},
		{planReceiptNotRun, "S3", "他路在改，未碰"},
	} {
		if err := planReceiptAdd(r, c.seg, c.id, c.note); err != nil {
			t.Fatalf("加步失败 %s：%v", c.id, err)
		}
	}
	if err := planReceiptConserve(r); err != nil {
		t.Fatalf("三段条数 == 总步数，该过：%v", err)
	}
	path, err := planReceiptSave(r)
	if err != nil {
		t.Fatalf("落盘失败：%v", err)
	}
	if want := filepath.Join(dir, "plan-receipts", "plan-t4a-rcpt.json"); path != want {
		t.Fatalf("落点不对：%s，要 %s", path, want)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("回执件读不出来：%v", err)
	}
	var back planReceipt
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("回执件不是合法 JSON：%v", err)
	}
	if back.Total != 3 || len(back.Done) != 1 || len(back.Partial) != 1 || len(back.NotRun) != 1 {
		t.Fatalf("落盘三段不符：%+v", back)
	}
	if back.Done[0].ID != "S1" || back.Partial[0].Note != "只落了核心件" || back.NotRun[0].ID != "S3" {
		t.Fatalf("落盘内容不符：%+v", back)
	}
	for _, key := range []string{`"done"`, `"partial"`, `"not_run"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("回执件缺段 %s：\n%s", key, raw)
		}
	}
}

func TestPlanReceiptConserveRejects(t *testing.T) {
	// ① 少一步：三段加起来 ≠ 总步数 ⇒ 内部错误（且落盘也拒）。
	r := planReceiptNew("plan-t4a-bad", 3)
	if err := planReceiptAdd(r, planReceiptDone, "S1", ""); err != nil {
		t.Fatalf("加步失败：%v", err)
	}
	err := planReceiptConserve(r)
	if err == nil {
		t.Fatalf("1 步 / 总 3 步却判过 —— 守恒没牙")
	}
	if !strings.Contains(err.Error(), "≠ 总步数") || !strings.Contains(err.Error(), "内部错误") {
		t.Fatalf("报话要点名「≠ 总步数」与「内部错误」，实得：%v", err)
	}
	if _, err := planReceiptSave(r); err == nil {
		t.Fatalf("不守恒的回执不该落盘")
	}

	// ② 多一步（同一 id 记两次）：拒在加步那一刻。
	if err := planReceiptAdd(r, planReceiptPartial, "S1", ""); err == nil {
		t.Fatalf("同一步记两段该被拒")
	}

	// ③ 未知段名：拒。
	if err := planReceiptAdd(r, "skipped", "S2", ""); err == nil {
		t.Fatalf("第四段该被拒（闭集只有 done/partial/not_run）")
	}

	// ④ 空 id：拒。
	if err := planReceiptAdd(r, planReceiptNotRun, "  ", ""); err == nil {
		t.Fatalf("空步 id 该被拒")
	}

	// ⑤ 凑满 3 步（含 not_run）后守恒该过。
	if err := planReceiptAdd(r, planReceiptPartial, "S2", "半途"); err != nil {
		t.Fatalf("加步失败：%v", err)
	}
	if err := planReceiptAdd(r, planReceiptNotRun, "S3", "没跑"); err != nil {
		t.Fatalf("加步失败：%v", err)
	}
	if err := planReceiptConserve(r); err != nil {
		t.Fatalf("3 步 == 总 3 步，该过：%v", err)
	}
}

func TestPlanReceiptFileNameStaysInDir(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	r := planReceiptNew("../../etc/evil", 0)
	path, err := planReceiptSave(r)
	if err != nil {
		t.Fatalf("空回执（total=0，三段皆空）该能落盘：%v", err)
	}
	if got := filepath.Dir(path); got != filepath.Join(stateDirOf(), "plan-receipts") {
		t.Fatalf("回执落到目录外了：%s", path)
	}
	if strings.Contains(filepath.Base(path), "..") {
		t.Fatalf("件名没归一：%s", filepath.Base(path))
	}
}

// ── 落盘补强：目录项刷盘（①）与同 plan_id 并发互斥（②）─────────────────────────────

// TestPlanReceiptSaveSyncsDirAfterRename —— rename 之后真扫一遍目录（✗ 真掉电，用注入钩子）。
// 钩子只在「rename 已成型、目录项还没刷」那一步被调 ⇒ 它一进门就该读得到回执件本体。
func TestPlanReceiptSaveSyncsDirAfterRename(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	wantDir := filepath.Join(dir, "plan-receipts")

	r := planReceiptNew("plan-t4a-sync", 1)
	if err := planReceiptAdd(r, planReceiptDone, "S1", "已落"); err != nil {
		t.Fatalf("加步失败：%v", err)
	}

	var calls []string
	sawFileAt := false
	planReceiptDirSyncForTest = func(d string) error {
		calls = append(calls, d)
		if _, err := os.Stat(filepath.Join(d, "plan-t4a-sync.json")); err == nil {
			sawFileAt = true
		}
		return nil
	}
	defer func() { planReceiptDirSyncForTest = nil }()

	if _, err := planReceiptSave(r); err != nil {
		t.Fatalf("落盘失败：%v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("目录刷盘该恰调 1 次，实得 %d 次（%v）⇒ rename 之后没刷目录项", len(calls), calls)
	}
	if calls[0] != wantDir {
		t.Fatalf("刷的目录不对：%q，要 %q", calls[0], wantDir)
	}
	if !sawFileAt {
		t.Fatalf("刷目录那一刻回执件还不存在 ⇒ 顺序错了（必须先 rename 再刷目录）")
	}

	// 刷盘失败必须外传（✗ 静默吞 —— 那正是「允诺了从未发生的持久化」）。
	planReceiptDirSyncForTest = func(string) error { return errors.New("注入的目录刷盘失败") }
	if _, err := planReceiptSave(r); err == nil || !strings.Contains(err.Error(), "注入的目录刷盘失败") {
		t.Fatalf("目录刷盘失败未外传：%v", err)
	}

	// 真路径（无钩子）在真目录上也要跑得通。
	planReceiptDirSyncForTest = nil
	if err := planReceiptSyncDir(wantDir); err != nil {
		t.Fatalf("真目录刷盘失败：%v", err)
	}
}

// TestPlanReceiptSaveChild —— 子进程侧：按 env 给定的 plan_id / tag 落一份回执。
// 正常跑测试（无 env）时直接 Skip。
func TestPlanReceiptSaveChild(t *testing.T) {
	planID := os.Getenv("ZERG_TEST_T4A_RCPT_PLAN")
	if planID == "" {
		t.Skip("不是落盘子进程（无 ZERG_TEST_T4A_RCPT_PLAN）⇒ 跳过")
	}
	tag := os.Getenv("ZERG_TEST_T4A_RCPT_TAG")
	r := planReceiptNew(planID, 3)
	for _, c := range []struct{ seg, id, note string }{
		{planReceiptDone, "S1", "done-" + tag},
		{planReceiptPartial, "S2", "partial-" + tag},
		{planReceiptNotRun, "S3", "not_run-" + tag},
	} {
		if err := planReceiptAdd(r, c.seg, c.id, c.note); err != nil {
			t.Fatalf("子进程加步失败：%v", err)
		}
	}
	if _, err := planReceiptSave(r); err != nil {
		t.Fatalf("子进程落盘失败：%v", err)
	}
}

// TestPlanReceiptSaveConcurrent20SamePlan —— 20 个真进程并发 save 同一 plan_id：
// 落定后必须是**一份完整三段**（三段同出一个进程，不许 A 的 done 配 B 的 not_run），
// 且目录里不许留 `.tmp` 临时件。
func TestPlanReceiptSaveConcurrent20SamePlan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	const planID = "plan-t4a-conc"
	const n = 20

	var wg sync.WaitGroup
	errs := make([]error, n)
	outs := make([]string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestPlanReceiptSaveChild$", "-test.timeout=120s")
			cmd.Env = append(os.Environ(),
				"ZERG_STATE_DIR="+dir,
				"ZERG_TEST_T4A_RCPT_PLAN="+planID,
				"ZERG_TEST_T4A_RCPT_TAG="+strconv.Itoa(i),
			)
			out, err := cmd.CombinedOutput()
			errs[i], outs[i] = err, string(out)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("第 %d 个子进程落盘失败：%v\n%s", i, err, outs[i])
		}
	}

	recDir := filepath.Join(dir, "plan-receipts")
	recPath := filepath.Join(recDir, planID+".json")
	raw, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatalf("并发落定后的回执件读不出来：%v", err)
	}
	var back planReceipt
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("回执件不是合法 JSON（被混写了）：%v\n%s", err, raw)
	}
	if back.Total != 3 || len(back.Done) != 1 || len(back.Partial) != 1 || len(back.NotRun) != 1 {
		t.Fatalf("并发后三段不完整：total=%d done=%d partial=%d not_run=%d\n%s",
			back.Total, len(back.Done), len(back.Partial), len(back.NotRun), raw)
	}
	if err := planReceiptConserve(&back); err != nil {
		t.Fatalf("并发落定后的回执件不守恒：%v", err)
	}
	tags := []string{
		strings.TrimPrefix(back.Done[0].Note, "done-"),
		strings.TrimPrefix(back.Partial[0].Note, "partial-"),
		strings.TrimPrefix(back.NotRun[0].Note, "not_run-"),
	}
	if tags[0] != tags[1] || tags[1] != tags[2] {
		t.Fatalf("三段出自不同进程（混写了）：done=%q partial=%q not_run=%q", tags[0], tags[1], tags[2])
	}

	ents, err := os.ReadDir(recDir)
	if err != nil {
		t.Fatalf("读回执目录失败：%v", err)
	}
	var leftovers []string
	for _, e := range ents {
		if strings.Contains(e.Name(), ".tmp") {
			leftovers = append(leftovers, e.Name())
		}
	}
	if len(leftovers) != 0 {
		t.Fatalf("目录里留了临时件（该被 rename 掉 / 清掉）：%v", leftovers)
	}

	sum := sha256.Sum256(raw)
	t.Logf("并发 %d 进程后：%s · %d 字节 · sha256 %x · 三段各 1 · 胜出进程 tag=%s · 临时件残留 0",
		n, recPath, len(raw), sum, tags[0])
}

// TestPlanReceiptSaveBlocksWhileSamePlanLocked —— 锁有牙：父进程持着同一 plan_id 的锁时，
// 另一个进程的 save 必须**阻塞到放锁**为止（不加锁时它立刻写完 ⇒ 这条红）。
func TestPlanReceiptSaveBlocksWhileSamePlanLocked(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	const planID = "plan-t4a-lock"
	recDir := filepath.Join(dir, "plan-receipts")
	recPath := filepath.Join(recDir, planID+".json")

	lock, err := planReceiptLock(recPath)
	if err != nil {
		t.Fatalf("取锁失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(recDir, planID+".lock")); err != nil {
		planLedgerUnlock(lock)
		t.Fatalf("锁件不在 <state>/plan-receipts/%s.lock：%v", planID, err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestPlanReceiptSaveChild$", "-test.timeout=120s")
	cmd.Env = append(os.Environ(),
		"ZERG_STATE_DIR="+dir,
		"ZERG_TEST_T4A_RCPT_PLAN="+planID,
		"ZERG_TEST_T4A_RCPT_TAG=held",
	)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		planLedgerUnlock(lock)
		t.Fatalf("起子进程失败：%v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		planLedgerUnlock(lock)
		t.Fatalf("父进程还持着锁，子进程却已结束（err=%v）⇒ 同一 plan_id 的 save 没上锁\n%s", err, out.String())
	case <-time.After(1500 * time.Millisecond):
	}
	if _, err := os.Stat(recPath); !os.IsNotExist(err) {
		planLedgerUnlock(lock)
		t.Fatalf("锁还没放，回执件却已落盘（stat err=%v）", err)
	}

	planLedgerUnlock(lock)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("放锁后子进程仍失败：%v\n%s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("放锁后子进程没在 30s 内完成")
	}
	if _, err := os.Stat(recPath); err != nil {
		t.Fatalf("放锁后回执件该已落盘：%v", err)
	}
}
