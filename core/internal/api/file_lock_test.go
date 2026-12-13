package api

import (
	"os"
	"path/filepath"
	"testing"
)

// 件锁（治本 §15.2 · Mr2109 拍板）：同件同时只许一个任务改；**新增件不算冲突**。
func TestFileLockConflict(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 已存在的件
	if err := os.WriteFile(filepath.Join(root, "core", "exists.go"), []byte("package core\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 只锁已存在的件：新增件不占锁
	notYet := &Task{ID: "t-new", ExpectedFiles: []string{"core/new_file.go"}}
	if got := taskScopeFilesAt(root, notYet); len(got) != 0 {
		t.Fatalf("新增件不该占锁，实得 %v", got)
	}

	// 同件 ⇒ 冲突
	t1 := &Task{ID: "t1", ExpectedFiles: []string{"core/exists.go"}}
	t2 := &Task{ID: "t2", ExpectedFiles: []string{"core/exists.go"}}
	s := NewMasterScheduler("/bin/echo", 4)
	s.running[t1.ID] = t1

	if !scopeHas(taskScopeFilesAt(root, t1), "core/exists.go") {
		t.Fatal("已存在的件应进锁集")
	}
	// 直接验"同一件被占"的判定逻辑（不依赖 repo 根）：双方锁集交集非空即冲突
	theirs := map[string]bool{}
	for _, f := range taskScopeFilesAt(root, t1) {
		theirs[f] = true
	}
	hit := false
	for _, f := range taskScopeFilesAt(root, t2) {
		if theirs[f] {
			hit = true
		}
	}
	if !hit {
		t.Fatal("两单锁同一件，应判冲突")
	}

	// 不同件 ⇒ 不冲突
	t3 := &Task{ID: "t3", ExpectedFiles: []string{"core/new_file.go"}}
	theirs2 := map[string]bool{}
	for _, f := range taskScopeFilesAt(root, t3) {
		theirs2[f] = true
	}
	if ours := taskScopeFilesAt(root, t2); len(ours) > 0 && theirs2[ours[0]] {
		t.Fatal("新增件与已存在件不同，不该冲突")
	}
}

func scopeHas(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
