package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestOrphanDetectionThreeWay —— 片4 判据：orphan 回收必须三面交叉（state=orphan + 心跳过宽限 + 目录真在），
// 且 dryRun 只报告、真跑走 rename 进 .trash（不 rm）。
func TestOrphanDetectionThreeWay(t *testing.T) {
	baseDir := t.TempDir()
	repoDir := filepath.Join(baseDir, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wtRoot := filepath.Join(baseDir, "zerg-wt")
	old := filepath.Join(wtRoot, "task-old-orphan")
	fresh := filepath.Join(wtRoot, "task-fresh-orphan")
	ready := filepath.Join(wtRoot, "task-ready")
	for _, d := range []string{old, fresh, ready} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 老 orphan：心跳 8 天前。
	// 注意：writeTreeMeta 每次都会把 heartbeat 刷成 now（这是它的正确行为），
	// 所以「造老心跳」只能直接写原始 JSON，不能走 writeTreeMeta。
	raw := `{"task_id":"old","branch":"task-old-orphan","state":"orphan","heartbeat":"` +
		time.Now().Add(-8*24*time.Hour).UTC().Format(time.RFC3339) + `"}`
	if err := os.WriteFile(treeMetaPath(old), []byte(raw+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 新 orphan：心跳刚刚 ⇒ 宽限内，不该回收
	if err := writeTreeMeta(fresh, TreeMeta{TaskID: "fresh", Branch: "task-fresh-orphan", State: "orphan"}); err != nil {
		t.Fatal(err)
	}
	// ready 树：状态不是 orphan ⇒ 永远不回收
	if err := writeTreeMeta(ready, TreeMeta{TaskID: "r", Branch: "task-ready", State: "ready"}); err != nil {
		t.Fatal(err)
	}

	n, detail := pruneOrphans(repoDir, true)
	if n != 1 {
		t.Fatalf("dryRun 应命中 1 棵（只有老 orphan），实得 %d · %v", n, detail)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("dryRun 不许动目录：%v", err)
	}

	n2, detail2 := pruneOrphans(repoDir, false)
	if n2 != 1 {
		t.Fatalf("真跑应回收 1 棵，实得 %d · %v", n2, detail2)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("回收后原目录应不在了：%v", err)
	}
	// 走 rename 进 .trash（不是删除）
	if _, err := os.Stat(filepath.Join(baseDir, ".trash")); err != nil {
		t.Fatalf("应留下 .trash 目录（rename 而非删除）：%v", err)
	}
	// 宽限内的与 ready 的都必须还在
	for _, d := range []string{fresh, ready} {
		if _, err := os.Stat(d); err != nil {
			t.Fatalf("%s 不该被回收：%v", filepath.Base(d), err)
		}
	}
}

// TestMarkTreeOrphan —— 无报告的残留树要被标成 orphan（而不是被强清）。
func TestMarkTreeOrphan(t *testing.T) {
	dir := t.TempDir()
	if err := markTreeOrphan(dir, "no_report"); err != nil {
		t.Fatalf("标 orphan 失败：%v", err)
	}
	st, hb := readTreeMetaState(dir)
	if st != "orphan" {
		t.Fatalf("状态应为 orphan，实得 %q", st)
	}
	if hb.IsZero() {
		t.Fatalf("心跳应被写入")
	}
}
