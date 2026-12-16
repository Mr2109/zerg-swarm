package api

// step_artifact_session_test.go —— GAP-20261209-06 的判据。
//
// 病（2026-12-09 实测）：对话路写盘会懒建工作树，改动落在 `~/zerg-wt/chat-…/`；
// 而产物判定只看 `stepRepoRoot()`（主仓）⇒ 一律判「改码步无改动」，任务 3 次后 paused。
// 证据：审计 `fs_file_written(ebd923…)`、主仓 `git status` 为空、工作树内 sha 命中。

import "testing"

// TestStepRepoRootForSessionPrefersChatWorkdir —— 有会话工作树时，产物判定必须看它，而不是主仓。
func TestStepRepoRootForSessionPrefersChatWorkdir(t *testing.T) {
	// TestMain 为其它用例关了这面闸；本条测的正是「生产口径下优先会话树」⇒ 本用例内打开。
	old := stepRequireWorktree
	stepRequireWorktree = true
	t.Cleanup(func() { stepRequireWorktree = old })
	dir := t.TempDir()
	sid := "t-step-artifact-session"
	chatWorkdirs.Store(sid, dir)
	defer chatWorkdirs.Delete(sid)

	if got := stepRepoRootForSession(sid); got != dir {
		t.Fatalf("会话工作树未优先：got=%q want=%q", got, dir)
	}

	// 空 sid 不许命中任何会话树（必须回落 stepRepoRoot）
	if got := stepRepoRootForSession(""); got == dir {
		t.Fatalf("空 sid 误命中会话树：%q", got)
	}
}

// TestStepArtifactAtUsesGivenRoot —— 判定函数必须按传入的根取证，而不是固定主仓。
func TestStepArtifactAtUsesGivenRoot(t *testing.T) {
	st := TaskStep{N: 1, Kind: "do", Do: "改一件", Check: "true"}
	if stepIsDocStepFor(st) {
		t.Fatalf("前置：该步不应被判文档步")
	}
	// 根不可读（不存在路径）⇒ 降级放行且带原因（G17 语义），这条同时证明它真的去读了传入的根
	ok, why := stepCodeArtifactOKAt(st, nil, "/nonexistent-zerg-root-xyz")
	if !ok {
		t.Fatalf("取不到 git 状态时应降级放行，实得 ok=false")
	}
	if why == "" {
		t.Fatalf("降级放行必须留痕（why 为空）")
	}
}
