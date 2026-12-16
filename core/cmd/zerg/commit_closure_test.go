package main

// 2026-12-08 · SD-13（设计稿 §4.2 B 案）有牙用例：
//   ① 报 `undefined: Sym` ⇒ 能定位到**提供者**（且它已改动）
//   ② 同名符号在**别的包**里 ⇒ 不补（跨包同名不猜）
//   ③ 提供者**没改动**（干净件）⇒ 不补（补了也没意义，门照旧红）
// 用真 git 仓（临时目录）造场景，不 mock —— 判据是 `git grep` / `git status` 的真行为。

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func ccGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func ccWrite(t *testing.T, dir, rel, body string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCommitClosureFindsDirtyProviderInImportedPkg(t *testing.T) {
	dir := t.TempDir()
	ccGit(t, dir, "init", "-q")
	ccWrite(t, dir, "core/internal/store/store.go", "package store\n\nvar Old = 1\n")
	ccWrite(t, dir, "core/internal/api/handlers.go", "package api\n\nimport \"github.com/Mr2109/zerg-swarm/core/internal/store\"\n\nvar _ = store.Old\n")
	ccGit(t, dir, "add", "-A")
	ccGit(t, dir, "commit", "-qm", "base")

	// 提供者新增符号（脏件），调用方引用它（也是脏件 —— 本笔只点名调用方）
	ccWrite(t, dir, "core/internal/store/store.go", "package store\n\nvar Old = 1\n\nvar SnapshotStale = 2\n")
	ccWrite(t, dir, "core/internal/api/handlers.go", "package api\n\nimport \"github.com/Mr2109/zerg-swarm/core/internal/store\"\n\nvar _ = store.SnapshotStale\n")

	got := commitClosureAdds(dir, []string{"core/internal/api/handlers.go"},
		"internal/api/handlers.go:9:15: undefined: SnapshotStale\n")
	if len(got) != 1 || got[0] != "core/internal/store/store.go" {
		t.Fatalf("应补进提供者 core/internal/store/store.go，实得 %v", got)
	}
}

func TestCommitClosureIgnoresSameNameInOtherPkg(t *testing.T) {
	dir := t.TempDir()
	ccGit(t, dir, "init", "-q")
	ccWrite(t, dir, "core/internal/store/store.go", "package store\n\nvar Sym = 1\n")
	ccWrite(t, dir, "core/internal/api/handlers.go", "package api\n\nvar Old = 1\n")
	ccWrite(t, dir, "agent/internal/other/other.go", "package other\n\nvar Old = 1\n")
	ccGit(t, dir, "add", "-A")
	ccGit(t, dir, "commit", "-qm", "base")

	// 只有**无关包**里的同名符号被改动 ⇒ 不该补（它不是 handler 的 import 面）
	ccWrite(t, dir, "agent/internal/other/other.go", "package other\n\nvar Old = 1\n\nvar Sym = 2\n")
	ccWrite(t, dir, "core/internal/api/handlers.go", "package api\n\nvar Old = 1\nvar _ = Sym\n")

	got := commitClosureAdds(dir, []string{"core/internal/api/handlers.go"},
		"internal/api/handlers.go:4:9: undefined: Sym\n")
	if len(got) != 0 {
		t.Fatalf("跨包同名不该补，实得 %v", got)
	}
}

func TestCommitClosureSkipsCleanProvider(t *testing.T) {
	dir := t.TempDir()
	ccGit(t, dir, "init", "-q")
	ccWrite(t, dir, "core/internal/store/store.go", "package store\n\nvar Sym = 1\n")
	ccWrite(t, dir, "core/internal/api/handlers.go", "package api\n\nimport \"github.com/Mr2109/zerg-swarm/core/internal/store\"\n\nvar _ = store.Sym\n")
	ccGit(t, dir, "add", "-A")
	ccGit(t, dir, "commit", "-qm", "base")

	// 只动调用方；提供者是干净件
	ccWrite(t, dir, "core/internal/api/handlers.go", "package api\n\nimport \"github.com/Mr2109/zerg-swarm/core/internal/store\"\n\nvar _ = store.Sym\nvar _ = 2\n")

	got := commitClosureAdds(dir, []string{"core/internal/api/handlers.go"},
		"internal/api/handlers.go:5:9: undefined: Sym\n")
	if len(got) != 0 {
		t.Fatalf("干净件不该补，实得 %v", got)
	}
}

// V3（设计稿 §4.2 第 4 条）：定位不到提供者时，报错要点名"缺哪个符号"。
// 这条钉的是抽符号本身：门输出里可能一次报多个，且同一个符号可能重复报。
func TestCommitClosureUndefinedSymbols(t *testing.T) {
	out := "core/internal/api/handlers.go:1583:15: undefined: SnapshotStale\n" +
		"core/internal/api/x.go:9:2: undefined: Foo\n" +
		"core/internal/api/y.go:3:1: undefined: SnapshotStale\n"
	got := ccUndefinedSymbols(out)
	if len(got) != 2 || got[0] != "SnapshotStale" || got[1] != "Foo" {
		t.Fatalf("应去重保序为 [SnapshotStale Foo]，实得 %v", got)
	}
	if got := ccUndefinedSymbols("no such thing here"); len(got) != 0 {
		t.Fatalf("没有 undefined 行应回空，实得 %v", got)
	}
}
