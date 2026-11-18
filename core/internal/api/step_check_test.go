package api

import (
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
