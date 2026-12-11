package write

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGateRejectsTrunk —— 片6 判据①：主干仓根写盘必须被拒，且错误点名路径 + 给下一步。
func TestGateRejectsTrunk(t *testing.T) {
	t.Setenv("ZERG_WORKTREE_GATE", "1")
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv("ZERG_HOTFIX", "")

	p := Plan{Abs: filepath.Join(dir, "repo", "core", "internal", "api", "x.go")}
	err := gateCheckWorktree(p, Meta{Actor: "t"})
	if err == nil {
		t.Fatalf("主干写盘应被拒，实得 nil")
	}
	var werr *Error
	if e, ok := err.(*Error); ok {
		werr = e
	}
	if werr == nil || werr.Code != "gate_outside_worktree" {
		t.Fatalf("错误码应是 gate_outside_worktree，实得 %v", err)
	}
	if !strings.Contains(err.Error(), "x.go") && !strings.Contains(err.Error(), "path") {
		t.Fatalf("拒执要能定位路径，实得 %v", err)
	}
}

// TestGateAllowsWorktree —— 片6 判据②：树内写盘放行。
func TestGateAllowsWorktree(t *testing.T) {
	t.Setenv("ZERG_WORKTREE_GATE", "1")
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	root := filepath.Join(dir, "models", "zerg-wt", "task-1", "core", "x.go")
	if err := gateCheckWorktree(Plan{Abs: root}, Meta{Actor: "t"}); err != nil {
		t.Fatalf("树内写盘应放行，实得 %v", err)
	}
}

// TestHotfixAudit —— 片6 判据③④⑤：无审批拒；有审批件放行且留审计行；环境变量兜底同样留痕。
func TestHotfixAudit(t *testing.T) {
	t.Setenv("ZERG_WORKTREE_GATE", "1")
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv("ZERG_HOTFIX", "")
	target := filepath.Join(dir, "repo", "core", "y.go")

	// ① 无审批 ⇒ 拒
	if err := gateCheckWorktree(Plan{Abs: target}, Meta{Actor: "t"}); err == nil {
		t.Fatalf("无审批应拒")
	}

	// ② 审批件（覆盖目标）⇒ 放行 + 审计行
	ap := filepath.Join(dir, "hotfix-approval.json")
	body := `{"actor":"父代","scope":"` + filepath.Join(dir, "repo") + `","expires_at":"2999-01-01T00:00:00Z","reason":"修主干"}`
	if err := os.WriteFile(ap, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := gateCheckWorktree(Plan{Abs: target}, Meta{Actor: "t", Session: "s1"}); err != nil {
		t.Fatalf("有审批件应放行，实得 %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "hotfix-audit.jsonl"))
	if err != nil || !strings.Contains(string(b), "approval-file") {
		t.Fatalf("审批放行必须留审计行，读回 err=%v body=%q", err, string(b))
	}

	// ③ 过期审批件 ⇒ 拒
	expired := `{"actor":"父代","scope":"` + filepath.Join(dir, "repo") + `","expires_at":"2000-01-01T00:00:00Z"}`
	if err := os.WriteFile(ap, []byte(expired), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := gateCheckWorktree(Plan{Abs: target}, Meta{Actor: "t"}); err == nil {
		t.Fatalf("过期审批件应拒")
	}

	// ④ 环境变量兜底 ⇒ 放行 + 审计行记 env
	_ = os.Remove(ap)
	t.Setenv("ZERG_HOTFIX", "1")
	if err := gateCheckWorktree(Plan{Abs: target}, Meta{Actor: "t"}); err != nil {
		t.Fatalf("ZERG_HOTFIX=1 应放行，实得 %v", err)
	}
	b2, _ := os.ReadFile(filepath.Join(dir, "hotfix-audit.jsonl"))
	if !strings.Contains(string(b2), `"source":"env"`) {
		t.Fatalf("环境变量放行也要留审计行，读回 %q", string(b2))
	}
}

// TestGatePathWithinBoundary —— 边界匹配：/a/b 不应被 /a/bc 前缀误放。
func TestGatePathWithinBoundary(t *testing.T) {
	if gatePathWithin("/a/bc/x.go", "/a/b") {
		t.Fatalf("/a/bc 不在 /a/b 之下，不该放行")
	}
	if !gatePathWithin("/a/b/x.go", "/a/b") {
		t.Fatalf("/a/b/x.go 应在 /a/b 之下")
	}
}
