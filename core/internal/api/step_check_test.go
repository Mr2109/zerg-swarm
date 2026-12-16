package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestStepCheckAllowed —— deny-by-default：白名单受、其余一律拒。
func TestStepCheckAllowed(t *testing.T) {
	ok := []string{"zerg task show x", "go build ./...", "git status", "stat x", "test 1 -eq 1"}
	for _, c := range ok {
		if got, why := stepCheckAllowed(c); !got {
			t.Errorf("%q 应放行，实际拒：%s", c, why)
		}
	}
	bad := []string{"", "  ", "rm -rf /", "curl http://x", "ls", "sh -c 'x'"}
	for _, c := range bad {
		if got, _ := stepCheckAllowed(c); got {
			t.Errorf("%q 应拒，实际放行", c)
		}
	}
}

// TestRunStepCheckRc —— 真跑：rc 与输出都要对得上。
func TestRunStepCheckRc(t *testing.T) {
	rc, out, err := runStepCheck("test 1 -eq 1", 30*time.Second)
	if err != nil || rc != 0 {
		t.Fatalf("命中命令应 rc=0：rc=%d err=%v", rc, err)
	}
	_ = out

	rc, _, err = runStepCheck("test 1 -eq 2", 30*time.Second)
	if err != nil || rc == 0 {
		t.Fatalf("不命中命令应 rc!=0：rc=%d err=%v", rc, err)
	}

	// 白名单外必须拒执，且不产生副作用
	if _, _, err := runStepCheck("echo hack", 5*time.Second); err == nil {
		t.Fatal("白名单外命令必须返回错误")
	}
}

// TestRunStepCheckTimeoutIsBudget —— 超时必须归 budget（ErrStepCheckBudget），不是普通失败。
func TestRunStepCheckTimeoutIsBudget(t *testing.T) {
	// go 在白名单内；用 go 跑一个 sleep 来触发超时（避免引入 sleep 命令）
	start := time.Now()
	rc, _, err := runStepCheck("go env -w GOFLAGS=-mod=mod >/dev/null 2>&1; sleep 3", 300*time.Millisecond)
	if time.Since(start) > 2*time.Second {
		t.Fatalf("超时后必须立刻返回，实际耗时 %v", time.Since(start))
	}
	if rc != -1 || err != ErrStepCheckBudget {
		t.Fatalf("超时应 rc=-1 且 ErrStepCheckBudget，实际 rc=%d err=%v", rc, err)
	}
}

// TestStepArtifactSHA —— 不存在/空文件都返回空串，正常文件返回 64 位。
func TestStepArtifactSHA(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.md")
	if got, err := stepArtifactSHA(missing); got != "" || err != nil {
		t.Fatalf("不存在应返回空串+nil：got=%q err=%v", got, err)
	}

	empty := filepath.Join(dir, "empty.md")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := stepArtifactSHA(empty); got != "" || err != nil {
		t.Fatalf("空文件应返回空串（空产物不算通过）：got=%q err=%v", got, err)
	}

	full := filepath.Join(dir, "full.md")
	if err := os.WriteFile(full, []byte("第一步骤产物 abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := stepArtifactSHA(full)
	if err != nil || len(got) != 64 {
		t.Fatalf("正常文件应 64 位十六进制：got=%q err=%v", got, err)
	}
	// 内容变 ⇒ 哈希必须变（D3 的判定基础）
	if err := os.WriteFile(full, []byte("第二版产物 abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	got2, _ := stepArtifactSHA(full)
	if got2 == got {
		t.Fatal("内容变化后哈希未变 ⇒ D3 会误判「没变」而保留下游")
	}
}

// TestStepKeyThreeStates —— 首跑写 pending、完成写 done、未过期拒、过期可接管。
func TestStepKeyThreeStates(t *testing.T) {
	root := t.TempDir()
	key := "task-x#1"

	// 首跑：允许，并落 pending（防首跑重复副作用）
	take, st, err := stepKeyBegin(root, key, time.Now())
	if err != nil || !take || st != StepKeyPending {
		t.Fatalf("首跑应允许并落 pending：take=%v st=%q err=%v", take, st, err)
	}

	// 紧接着再跑：未过期 ⇒ 拒
	take, _, _ = stepKeyBegin(root, key, time.Now())
	if take {
		t.Fatal("pending 未过期必须拒（否则并发重跑）")
	}

	// 过期 ⇒ 允许接管（reclaim 误杀后不死锁）
	take, _, err = stepKeyBegin(root, key, time.Now().Add(stepKeyLease+time.Minute))
	if err != nil || !take {
		t.Fatalf("pending 过期应允许接管：take=%v err=%v", take, err)
	}

	// 完成 ⇒ 拒
	if err := stepKeyFinish(root, key); err != nil {
		t.Fatal(err)
	}
	take, _, _ = stepKeyBegin(root, key, time.Now().Add(24*time.Hour))
	if take {
		t.Fatal("done 后必须拒（重复副作用）")
	}

	// 键文件名不得含路径穿越
	if p := stepKeyPath(root, "../../etc/passwd"); strings.Contains(p, "..") {
		t.Fatalf("键路径未转义：%s", p)
	}
}

// TestNormalizeAcceptance —— 自然语言『存在/不存在』归一为 test 命令；白命令原样透传；其余拒。
func TestNormalizeAcceptance(t *testing.T) {
	cases := []struct {
		in      string
		wantCmd string
		wantWhy string
	}{
		{"/tmp/f2slow.txt 存在", "test -e /tmp/f2slow.txt", ""},
		{"/tmp/x 不存在", "test ! -e /tmp/x", ""},
		{"  /tmp/y 存在 ", "test -e /tmp/y", ""},   // 带空白先 trim
		{"test -f /tmp/z", "test -f /tmp/z", ""}, // 白命令原样透传
		{"zerg task show a", "zerg task show a", ""},
		{"", "", "非白命令且非『…存在』句式"},     // 空串不匹配任何后缀
		{"存在", "", "路径空"},             // 归一后路径空
		{"代码能跑", "", "非白命令且非『…存在』句式"}, // 不可机检
	}
	for _, c := range cases {
		cmd, why := normalizeAcceptance(c.in)
		if cmd != c.wantCmd || why != c.wantWhy {
			t.Errorf("normalizeAcceptance(%q) = (%q,%q)；want (%q,%q)", c.in, cmd, why, c.wantCmd, c.wantWhy)
		}
	}
}

// TestAcceptGate —— 真跑验收判据：不过/不可机检⇒false，全绿⇒true，无验收⇒不拦（存量）。
func TestAcceptGate(t *testing.T) {
	// 无 acceptance ⇒ 不拦（存量行为）。
	noAcc := &Task{ID: "t0"}
	if pass, _ := acceptGate(noAcc); !pass {
		t.Errorf("无验收判据应不拦，实际 false")
	}

	// 构造一个会过的 acceptance：先建一个临时文件，判据『<file> 存在』。
	dir := t.TempDir()
	p := filepath.Join(dir, "probe.txt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	acc := []string{fmt.Sprintf("%s 存在", p)}
	passTask := &Task{ID: "t1", Acceptance: &acc}
	if pass, why := acceptGate(passTask); !pass {
		t.Errorf("应全绿，实际 false：%s", why)
	}

	// 构造一个会失败的 acceptance：指向不存在的文件。
	miss := []string{"/tmp/does-not-exist-zerg-gap-probe 存在"}
	failTask := &Task{ID: "t2", Acceptance: &miss}
	if pass, _ := acceptGate(failTask); pass {
		t.Errorf("产物不存在应判未过，实际 true")
	}

	// 不可机检的判据 ⇒ 拒。
	bad := []string{"代码能跑"}
	badTask := &Task{ID: "t3", Acceptance: &bad}
	if pass, _ := acceptGate(badTask); pass {
		t.Errorf("不可机检判据应拒，实际 true")
	}
}

// TestSettleAcceptanceGate —— 收口真跑：done 任务若有验收判据且不过 ⇒ 不落 done、不写假证据（GAP-20261201-02）。
// 直接经 settleChatStatusLocked 验整条收口链，不认 acceptGate 单测。
// 注：不过验收后任务会走既有「waiting_retry ⇒ 重派（最多 3 次转 paused）」机制，
// 所以终态可能是 queued / paused —— 唯一硬要求是**不得落 done、不得写 done_evidence**。
func TestSettleAcceptanceGate(t *testing.T) {
	s := newTestScheduler(t)
	miss := []string{"/tmp/does-not-exist-zerg-settle-probe 存在"}
	task := &Task{ID: "task-settle-acc-1", Acceptance: &miss}
	s.running[task.ID] = task
	s.settleChatStatusLocked(task, "done")
	if task.Status == "done" {
		t.Fatalf("验收未过不得落 done，实得 %s", task.Status)
	}
	if task.DoneEvidence != nil {
		t.Fatalf("验收未过不得写 done_evidence，实得 %+v", task.DoneEvidence)
	}

	// 反例的另一半：验收**真过** ⇒ 落 done 且写 done_evidence（证据面不再全 null）。
	dir := t.TempDir()
	probe := filepath.Join(dir, "product.txt")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := []string{fmt.Sprintf("%s 存在", probe)}
	okTask := &Task{ID: "task-settle-acc-2", Acceptance: &ok}
	s.running[okTask.ID] = okTask
	s.settleChatStatusLocked(okTask, "done")
	if okTask.Status != "done" {
		t.Fatalf("验收通过应落 done，实得 %s", okTask.Status)
	}
	if !hasDoneEvidence(okTask) {
		t.Fatalf("验收通过应写 done_evidence，实得 %+v", okTask.DoneEvidence)
	}
}
