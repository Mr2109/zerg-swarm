package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/codeopt"
)

// cmdRepoApplyCandidate implements the five-step code-optimization apply pipeline.
//
// Steps (fixed order):
//  1. LoadCandidate → compare rollback.sha256 vs disk → patch_stale
//  2. C11 coverage gate → coverage_zero
//  3. git worktree add --detach + git apply → apply_failed
//  4. go test + gates → test_red / gate_red
//  5. git commit (no push) → commit_failed; all green → MarkApplied
//
// --dry-run: steps 1–2 + print plan, zero side-effects.
// --yes: full execution.
func cmdRepoApplyCandidate(inv *invocation, stdout, stderr io.Writer) int {
	// Parse arguments.
	// ★ 旗标必须走 inv.hasFlag —— 框架已把旗标从 inv.args 剥走（实测 2026-12-11：
	//   在 inv.args 里找 "--dry-run" 恒为 false ⇒ 传了 --dry-run 仍报「需要 --dry-run 或 --yes」）。
	id := ""
	// ★ 这两枚旗标**不进 kv**：全局解析器把它们落进专用字段（`main.go:1823` ⇒ `inv.dryRun`、
	//   `main.go:1855` ⇒ `inv.yes`）。在 args 里找或走 hasFlag 都恒为 false（2026-12-11 实测：
	//   传了 `--dry-run` 仍报「需要 --dry-run 或 --yes」）。
	dryRun := inv.dryRun
	yes := inv.yes
	root := inv.flagVal("--root")

	for _, a := range inv.args {
		if !isFlag(a) && id == "" {
			id = a
		}
	}

	if id == "" {
		fmt.Fprintf(stderr, "%s repo apply-candidate: 缺 <id>\n", progName)
		return exitUsage
	}
	if !dryRun && !yes {
		fmt.Fprintf(stderr, "%s repo apply-candidate: 需要 --dry-run 或 --yes\n", progName)
		return exitUsage
	}

	// Resolve root.
	if root == "" {
		root = defaultRepoRoot()
	}

	// Resolve codeopt store dir (state dir).
	stateDir := defaultStateDir()

	// --- Step 1: LoadCandidate + sha check ---
	// ★ LoadCandidate(dir) 内部拼 `<dir>/candidates/<id>.json` ⇒ dir 必须是 **codeopt 目录**，
	//   传 state 根会去 `<state>/candidates/` 找死路（2026-12-11 实测报「候选不存在」）。
	cand, err := codeopt.LoadCandidate(filepath.Join(stateDir, "codeopt"), id)
	if err != nil {
		fmt.Fprintf(stderr, "%s repo apply-candidate: Candidate %s 不存在（%v）\n", progName, id, err)
		return exitUsage
	}

	// ★ 候选里的 `file` 是**相对 `core/`** 的口径（atlas map 的取法）⇒ 先试 `root/core/<file>`，
	//   不存在再回落 `root/<file>`（2026-12-11 实测：直接开 `cmd/xxx` 报 no such file）。
	origPath := cand.File
	if _, statErr := os.Stat(filepath.Join(root, "core", cand.File)); statErr == nil {
		origPath = filepath.Join(root, "core", cand.File)
	} else if !filepath.IsAbs(cand.File) {
		origPath = filepath.Join(root, cand.File)
	}

	actualSHA, _, shaErr := sha256File(origPath)
	if shaErr != nil {
		fmt.Fprintf(stderr, "%s repo apply-candidate: 读原件失败（%v）\n", progName, shaErr)
		return 1
	}
	if actualSHA != cand.Rollback.SHA256 {
		// patch_stale
		fmt.Fprintf(stderr, "%s repo apply-candidate: patch_stale（期望 %s，现读 %s）\n",
			progName, cand.Rollback.SHA256, actualSHA)
		writeAudit(stateDir, id, "patch_stale", map[string]string{
			"expected": cand.Rollback.SHA256,
			"actual":   actualSHA,
		})
		markRejected(stateDir, id, "patch_stale")
		return 1
	}

	// --- Step 2: C11 coverage gate ---
	// ★ 包里跑 `go test -cover` 的口径：包路径要**带目录层级**（`./cmd/compressor_demo`），
	//   且 go test 必须在 **core/ 模块根**里跑（仓根没有 go.mod）。2026-12-11 实测：
	//   用 `./`+Base(dir) 且 root=仓根 ⇒ go test 立刻 rc=1 ⇒ 一律误判 coverage_unknown。
	pkgRel := "./" + filepath.Dir(cand.File)
	coreRoot := filepath.Join(root, "core")
	cov, err := codeopt.FunctionCoverage(coreRoot, pkgRel, cand.Symbol)
	if err != nil {
		// ★ dry-run 是「只报告不执行」⇒ 覆盖算不出来也只报，不判红、不改候选状态
		//   （与 dryrun-semantics 登记一致：dry-run 零副作用 · rc=0）。
		if dryRun {
			fmt.Fprintf(stdout, "%s repo apply-candidate: dry-run plan for %s\n", progName, id)
			fmt.Fprintf(stdout, "  sha_ok=true coverage=unknown（%v）\n", err)
			fmt.Fprintf(stdout, "  plan: 不建 worktree · 不 apply · 不跑测试 · 不提交（零副作用）\n")
			return 0
		}
		// coverage_unknown
		fmt.Fprintf(stderr, "%s repo apply-candidate: coverage_unknown（%v）\n", progName, err)
		writeAudit(stateDir, id, "coverage_unknown", map[string]string{"error": err.Error()})
		markRejected(stateDir, id, "coverage_unknown")
		return 1
	}
	if cov <= 0 {
		if dryRun {
			fmt.Fprintf(stdout, "%s repo apply-candidate: dry-run plan for %s\n", progName, id)
			fmt.Fprintf(stdout, "  sha_ok=true coverage=0%%（symbol=%s）⇒ C11 只报告不执行\n", cand.Symbol)
			fmt.Fprintf(stdout, "  plan: 不建 worktree · 不 apply · 不跑测试 · 不提交（零副作用）\n")
			return 0
		}
		// coverage_zero
		fmt.Fprintf(stderr, "%s repo apply-candidate: coverage_zero（symbol=%s, coverage=0）\n",
			progName, cand.Symbol)
		writeAudit(stateDir, id, "coverage_zero", map[string]string{
			"symbol": cand.Symbol,
			"gate":   "0",
		})
		markRejected(stateDir, id, "coverage_zero")
		return 1
	}

	// --- dry-run: print plan, stop here ---
	if dryRun {
		fmt.Fprintf(stdout, "%s repo apply-candidate: dry-run plan for %s\n", progName, id)
		fmt.Fprintf(stdout, "  sha_ok=true coverage=%.1f%%\n", cov)
		fmt.Fprintf(stdout, "  plan: worktree add → git apply → go test → gates → commit\n")
		return 0
	}

	// --- Step 3: worktree + git apply ---
	wt, err := createWorktree(root)
	if err != nil {
		// 失败也要把半成品工作树收拾干净（否则 git worktree list 里越积越多，
		// 后续 worktree add 会撞 "already registered"）。
		pruneWorktrees(root)
		fmt.Fprintf(stderr, "%s repo apply-candidate: worktree_failed（%v）\n", progName, err)
		writeAudit(stateDir, id, "worktree_failed", map[string]string{"error": err.Error()})
		markRejected(stateDir, id, "worktree_failed")
		return 1
	}
	defer removeWorktree(root, wt)

	applyRC := gitApply(wt, cand.PatchPath)
	if applyRC != 0 {
		// apply_failed
		fmt.Fprintf(stderr, "%s repo apply-candidate: apply_failed（rc=%d）\n", progName, applyRC)
		writeAudit(stateDir, id, "apply_failed", map[string]string{"rc": fmt.Sprintf("%d", applyRC)})
		markRejected(stateDir, id, "apply_failed")
		return 1
	}

	// --- Step 4: go test + gates ---
	testRC := runTests(wt, pkgRel)
	if testRC != 0 {
		// test_red
		fmt.Fprintf(stderr, "%s repo apply-candidate: test_red（rc=%d）\n", progName, testRC)
		writeAudit(stateDir, id, "test_red", map[string]string{"rc": fmt.Sprintf("%d", testRC)})
		markRejected(stateDir, id, "test_red")
		return 1
	}

	gateRC := runGates(wt, pkgRel)
	if gateRC != 0 {
		// gate_red
		fmt.Fprintf(stderr, "%s repo apply-candidate: gate_red（rc=%d）\n", progName, gateRC)
		writeAudit(stateDir, id, "gate_red", map[string]string{"rc": fmt.Sprintf("%d", gateRC)})
		markRejected(stateDir, id, "gate_red")
		return 1
	}

	// --- Step 5: commit (no push) ---
	commitHash, err := gitCommit(wt, cand)
	if err != nil {
		// commit_failed
		fmt.Fprintf(stderr, "%s repo apply-candidate: commit_failed（%v）\n", progName, err)
		writeAudit(stateDir, id, "commit_failed", map[string]string{"error": err.Error()})
		markRejected(stateDir, id, "commit_failed")
		return 1
	}

	// Mark applied.
	pool, perr := codeopt.OpenPool(stateDir, 500)
	if perr != nil {
		fmt.Fprintf(stderr, "%s repo apply-candidate: 打开池失败（%v）\n", progName, perr)
		return 1
	}
	if err := pool.MarkApplied(id, commitHash); err != nil {
		fmt.Fprintf(stderr, "%s repo apply-candidate: MarkApplied failed: %v\n", progName, err)
		return 1
	}

	fmt.Fprintf(stdout, "%s repo apply-candidate: 已提交 %s\n", progName, commitHash)
	return 0
}

// --- helpers ---

func createWorktree(root string) (string, error) {
	wt, err := os.MkdirTemp("", "zerg-apply-")
	if err != nil {
		return "", err
	}
	os.RemoveAll(wt) // git worktree add requires target not exist
	out, err := exec.Command("git", "-C", root, "worktree", "add", "--detach", wt, "HEAD").CombinedOutput()
	if err != nil {
		os.RemoveAll(wt) // 别把空壳目录留在 /tmp
		pruneWorktrees(root)
		return "", fmt.Errorf("worktree add: %v\n%s", err, out)
	}
	return wt, nil
}

func removeWorktree(root, wt string) {
	exec.Command("git", "-C", root, "worktree", "remove", "--force", wt).Run()
	os.RemoveAll(wt)
	pruneWorktrees(root)
}

// pruneWorktrees 清掉「目录已消失但 git 还记着」的工作树登记。
// 不 prune ⇒ 下次 worktree add 会撞 already registered，且 list 越积越多。
func pruneWorktrees(root string) {
	exec.Command("git", "-C", root, "worktree", "prune").Run()
}

func gitApply(wt, patchPath string) int {
	f, err := os.Open(patchPath)
	if err != nil {
		return 1
	}
	defer f.Close()
	cmd := exec.Command("git", "-C", wt, "apply", "--allow-empty", "-")
	cmd.Stdin = f
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "git apply: %s\n", out)
		return 1
	}
	return 0
}

func runTests(wt, pkgRel string) int {
	cmd := exec.Command("go", "test", pkgRel)
	cmd.Dir = wt
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "go test: %s\n", out)
		return 1
	}
	return 0
}

// runGates 跑「提交前必过」的最小门面集：gofmt 不许留未格式化件 + go vet 该包。
//
// 为什么不是全量 precommit-gates.sh：那套是分钟级、还会重生成文档，
// 放在「候选落码」这一步会把它变成一个几十秒到几分钟的黑箱；全量门留给提交工序。
// 这里只拦「明显不合格」——没格式化、vet 不通过 —— 让 gate_red 成为**真能触发**的码，
// 而不是一条永远走不到的死分支。
func runGates(wt, pkgRel string) int {
	// ① gofmt：只看被改到的包
	fmtCmd := exec.Command("gofmt", "-l", pkgRel)
	fmtCmd.Dir = wt
	out, err := fmtCmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gofmt: %s\n", out)
		return 1
	}
	if dirty := strings.TrimSpace(string(out)); dirty != "" {
		fmt.Fprintf(os.Stderr, "gofmt 未格式化：%s\n", dirty)
		return 1
	}

	// ② go vet：该包
	vetCmd := exec.Command("go", "vet", pkgRel)
	vetCmd.Dir = wt
	if out, err := vetCmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go vet: %s\n", out)
		return 1
	}
	return 0
}

func gitCommit(wt string, cand codeopt.Candidate) (string, error) {
	msg := fmt.Sprintf("codeopt: apply candidate %s (%s)", cand.ID, cand.Symbol)
	cmd := exec.Command("git", "-C", wt, "commit", "--allow-empty", "-m", msg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git commit: %v\n%s", err, out)
	}
	// Get commit hash.
	hashCmd := exec.Command("git", "-C", wt, "rev-parse", "HEAD")
	hashOut, err := hashCmd.Output()
	if err != nil {
		return "", fmt.Errorf("rev-parse: %v", err)
	}
	return string(hashOut[:40]), nil
}

func writeAudit(stateDir, id, code string, fields map[string]string) {
	auditPath := filepath.Join(stateDir, "edit_audit.jsonl")
	entry := map[string]string{"id": id, "code": code}
	for k, v := range fields {
		entry[k] = v
	}
	data, _ := json.Marshal(entry)
	f, err := os.OpenFile(auditPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(data)
	f.Write([]byte("\n"))
}

func markRejected(stateDir, id, reason string) {
	pool, err := codeopt.OpenPool(stateDir, 500)
	if err != nil {
		return
	}
	pool.MarkRejected(id, reason)
}

func isFlag(s string) bool {
	return len(s) > 0 && s[0] == '-'
}

func defaultRepoRoot() string {
	return "."
}

func defaultStateDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".zerg", "state")
}
