package sandboxx

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 取仓根：从测试工作目录向上找含 .git 的目录。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Skip("未在测试目录树中找到 git 仓库根，跳过")
		}
		dir = parent
	}
}

func TestSandboxWhitelist(t *testing.T) {
	root := repoRoot(t)
	probe := filepath.Join(t.TempDir(), "should_not_exist_probe.txt")

	// 非白名单命令：应被拒绝，且不应执行（探测文件不存在）。
	opts := Options{
		Root:    root,
		CID:     "whitelist-reject",
		Timeout: 10 * time.Second,
	}
	res, err := Run(opts, "rm -rf "+probe+" 2>/dev/null; touch "+probe)
	if err == nil {
		t.Logf("Run 返回 nil error（白名单预检走的是 res.Violated）")
	}
	if !res.Violated {
		t.Fatalf("期望 res.Violated=true，实际=%v\n输出：%s", res.Violated, res.Stdout)
	}

	// 等待一下确保没有异步执行。
	time.Sleep(200 * time.Millisecond)
	if _, statErr := os.Stat(probe); statErr == nil {
		os.Remove(probe)
		t.Fatalf("探测文件存在 ⇒ 命令被执行（白名单未拦截）")
	}
	t.Logf("✓ 非白名单命令被拒：res.Violated=true，探测文件未创建")
}

func TestSandboxStateIsolation(t *testing.T) {
	root := repoRoot(t)
	opts := Options{
		Root:    root,
		CID:     "state-isolation",
		Timeout: 10 * time.Second,
		Allow:   []string{"echo"},
	}
	res, err := Run(opts, "echo $ZERG_STATE_DIR")
	if err != nil {
		t.Fatalf("Run 返回错误：%v\n输出：%s", err, res.Stdout)
	}
	got := res.Stdout
	if got == "" {
		t.Fatalf("输出为空")
	}
	if got == os.Getenv("HOME")+"/.zerg/state" {
		t.Fatalf("状态目录未隔离：输出指向 ~/.zerg/state")
	}
	if !filepath.IsAbs(got) {
		t.Fatalf("状态目录不是绝对路径：%q", got)
	}
	t.Logf("✓ 状态隔离：ZERG_STATE_DIR=%q（非 ~/.zerg/state）", got)
}

func TestSandboxTimeout(t *testing.T) {
	root := repoRoot(t)
	opts := Options{
		Root:    root,
		CID:     "timeout-test",
		Timeout: 1 * time.Second,
		Allow:   []string{"sleep"},
	}
	start := time.Now()
	res, err := Run(opts, "sleep 5")
	elapsed := time.Since(start)
	if err != nil {
		t.Logf("Run 返回错误：%v", err)
	}
	if !res.TimedOut {
		t.Fatalf("期望 res.TimedOut=true，实际=%v\n输出：%s", res.TimedOut, res.Stdout)
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("耗时 %v ≥ 3s，超时未生效", elapsed)
	}
	t.Logf("✓ 超时生效：TimedOut=true，耗时 %v", elapsed)
}

// TestSandboxLogSurvives — 日志必须落在沙箱目录之外：Run 返回后 LogPath 仍存在且非空。
// ★ 2026-11-24 修 bug 后加的防回潮判据（原实现把 run.log 写进沙箱目录，末尾 RemoveAll 连证据一起删）。
func TestSandboxLogSurvives(t *testing.T) {
	root := repoRoot(t)
	opts := Options{Root: root, CID: "log-survive", Timeout: 60 * time.Second}
	res, err := Run(opts, "go build ./internal/sandboxx")
	if err != nil {
		t.Fatalf("whitelisted run failed: %v", err)
	}
	if res.LogPath == "" {
		t.Fatal("LogPath 为空")
	}
	fi, statErr := os.Stat(res.LogPath)
	if statErr != nil {
		t.Fatalf("LogPath 指向的文件不存在（%s）：%v", res.LogPath, statErr)
	}
	if fi.Size() == 0 {
		t.Fatalf("日志为空：%s", res.LogPath)
	}
}

// TestSandboxSameCIDTwice — 同 CID 连跑两次不得因陈旧 worktree 注册失败。
func TestSandboxSameCIDTwice(t *testing.T) {
	root := repoRoot(t)
	opts := Options{Root: root, CID: "same-cid-twice", Timeout: 60 * time.Second}
	for i := 0; i < 2; i++ {
		if _, err := Run(opts, "go build ./internal/sandboxx"); err != nil {
			t.Fatalf("第 %d 次同 CID 运行失败：%v", i+1, err)
		}
	}
}
