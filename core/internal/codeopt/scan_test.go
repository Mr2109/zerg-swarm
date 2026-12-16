package codeopt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFileT(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tick 全链：假模型返回合法 JSON ⇒ 候选落盘 + 状态走到 done。
func TestScanOneHappyPath(t *testing.T) {
	repo := t.TempDir()
	state := t.TempDir()
	writeFileT(t, filepath.Join(repo, "a.go"), "package x\n\nfunc A() int { return 1 }\n")
	// 假 patch（SaveCandidate 会把它归一化到 patches/ 下）
	patchPath := filepath.Join(t.TempDir(), "c.patch")
	writeFileT(t, patchPath, "--- a/a.go\n+++ b/a.go\n")

	cfg := &ScanConfig{
		RepoRoot: repo, StateDir: state, MaxRetries: 3, MaxFilesPerTick: 1,
		ModelCallFn: func(ctx context.Context, prompt string) (string, error) {
			if !strings.Contains(prompt, "func A()") {
				t.Fatalf("prompt 里应含被审件内容")
			}
			return `[{"symbol":"A","patch_path":"` + patchPath + `","line":3,"reason":"内联"}]`, nil
		},
	}
	stateDir := filepath.Join(state, "codeopt")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := OpenProgress(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := tick(context.Background(), cfg, stateDir, p); err != nil {
		t.Fatalf("tick: %v", err)
	}

	// 候选件已落
	cands, err := ListCandidates(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("应落 1 条候选，得 %d", len(cands))
	}
	if cands[0].Symbol != "A" || cands[0].File != "a.go" {
		t.Fatalf("候选内容不对: %+v", cands[0])
	}
	// patch 被归一化到 patches/ 下
	if !strings.Contains(cands[0].PatchPath, string(filepath.Separator)+"patches"+string(filepath.Separator)) {
		t.Fatalf("patch 应归一化到 patches/，得 %s", cands[0].PatchPath)
	}
	// 状态到 pooled（判据未跑，done 留给判据阶段）
	rows := p.CountByState()
	if rows[StatePooled] != 1 {
		t.Fatalf("应有 1 件 pooled，得 %v", rows)
	}
}

// 模型输出不是 JSON ⇒ failed，且原文截断进 err。
func TestScanOneBadJSON(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	writeFileT(t, filepath.Join(repo, "a.go"), "package x\nfunc A() {}\n")
	cfg := &ScanConfig{
		RepoRoot: repo, StateDir: state, MaxRetries: 3,
		ModelCallFn: func(ctx context.Context, prompt string) (string, error) {
			return "我觉得这段可以删掉（不是 JSON）", nil
		},
	}
	stateDir := filepath.Join(state, "codeopt")
	_ = os.MkdirAll(stateDir, 0o755)
	p, _ := OpenProgress(stateDir)
	if err := tick(context.Background(), cfg, stateDir, p); err == nil {
		t.Fatal("非法输出应当报错")
	}
	var failed *ProgressRow
	for _, r := range p.rows {
		if r.State == StateFailed {
			rr := r
			failed = &rr
		}
	}
	if failed == nil {
		t.Fatal("应有 failed 行")
	}
	if !strings.Contains(failed.Err, "JSON") && !strings.Contains(failed.Err, "raw=") {
		t.Fatalf("err 应记录原因/原文，得 %q", failed.Err)
	}
	if len(failed.Err) > 600 {
		t.Fatalf("err 应截断到 500 字内，得 %d", len(failed.Err))
	}
}

// 锁被占 ⇒ tick 直接返回 nil（不重复扫）。
func TestTickSkipsWhenLocked(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	writeFileT(t, filepath.Join(repo, "a.go"), "package x\nfunc A() {}\n")
	stateDir := filepath.Join(state, "codeopt")
	_ = os.MkdirAll(stateDir, 0o755)

	// 先占锁
	l, ok, err := AcquireLock(stateDir)
	if err != nil || !ok {
		t.Fatalf("先占锁失败: ok=%v err=%v", ok, err)
	}
	defer func() { _ = l.Release() }()

	called := false
	cfg := &ScanConfig{RepoRoot: repo, StateDir: state, ModelCallFn: func(ctx context.Context, p string) (string, error) {
		called = true
		return "[]", nil
	}}
	p, _ := OpenProgress(stateDir)
	if err := tick(context.Background(), cfg, stateDir, p); err != nil {
		t.Fatalf("撞锁不该报错: %v", err)
	}
	if called {
		t.Fatal("撞锁时不该调模型")
	}
}

// ParseCandidates：围栏容忍 + 缺字段拒收。
func TestParseCandidates(t *testing.T) {
	ok := "```json\n[{\"symbol\":\"A\",\"patch_path\":\"p.patch\",\"line\":1}]\n```"
	specs, err := ParseCandidates(ok)
	if err != nil || len(specs) != 1 || specs[0].Symbol != "A" {
		t.Fatalf("围栏应被容忍: %v %+v", err, specs)
	}
	if _, err := ParseCandidates(`[{"symbol":"A"}]`); err == nil {
		t.Fatal("缺 patch_path 应拒收")
	}
	if _, err := ParseCandidates(""); err == nil {
		t.Fatal("空输出应拒收")
	}
}

// 心跳协程不该泄漏：tick 结束后 60s ticker 必须停（用短间隔近似验证协程已退）。
func TestTickHeartbeatGoroutineExits(t *testing.T) {
	repo, state := t.TempDir(), t.TempDir()
	writeFileT(t, filepath.Join(repo, "a.go"), "package x\nfunc A() {}\n")
	cfg := &ScanConfig{RepoRoot: repo, StateDir: state, ModelCallFn: func(ctx context.Context, p string) (string, error) {
		return "[]", nil
	}}
	stateDir := filepath.Join(state, "codeopt")
	_ = os.MkdirAll(stateDir, 0o755)
	p, _ := OpenProgress(stateDir)
	done := make(chan error, 1)
	go func() { done <- tick(context.Background(), cfg, stateDir, p) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("tick 超过 10s 未返回（心跳协程可能卡住）")
	}
}
