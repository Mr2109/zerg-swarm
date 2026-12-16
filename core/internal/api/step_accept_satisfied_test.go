package api

import (
	"os"
	"path/filepath"
	"testing"
)

// 2026-12-13（验收早收工）：判据全过 ⇒ 提前收口；任一不过 / 没判据 / 取不到结果 ⇒ 继续跑。
// 判据命令走 stepCheckAllowed 白名单 ⇒ 用 `test -f` 这类真实判据，别用 `true`（会被拒）。
func TestAcceptanceSatisfied(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	pass := []string{"test -f a.txt", "test -f a.txt"}
	miss := []string{"test -f a.txt", "test -f b.txt"}
	blank := []string{"", "  "}

	if acceptanceSatisfied(nil) {
		t.Fatal("nil 任务不该判「已满足」")
	}
	if acceptanceSatisfied(&Task{}) {
		t.Fatal("没有验收判据 ⇒ 不猜，应为 false")
	}
	if !acceptanceSatisfied(&Task{WorktreePath: dir, Acceptance: &pass}) {
		t.Fatal("全部 rc=0 应判已满足")
	}
	if acceptanceSatisfied(&Task{WorktreePath: dir, Acceptance: &miss}) {
		t.Fatal("有一条 rc!=0 ⇒ 不该判已满足")
	}
	if acceptanceSatisfied(&Task{WorktreePath: dir, Acceptance: &blank}) {
		t.Fatal("全空判据 ⇒ 不该判已满足")
	}
}
