package chatdefault

import (
	"os"
	"path/filepath"
	"testing"
)

// 判据：文件是"对话默认模型"的**唯一权威**，且改完立刻可读（读侧按 mtime+size 失效）。
//
// 为什么必须钉这三格：
//   - 写后不回读 ⇒ 写成功但没落盘，对话面静默用旧值（无声错误）；
//   - 读侧不做失效 ⇒ 改完要重启主控才生效（这正是本件要消灭的行为）；
//   - Clear 不彻底 ⇒ `--clear` 之后仍读到旧模型。
func TestChatDefaultFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	if _, ok := Read(); ok {
		t.Fatalf("初始应无文件 ⇒ ok=false")
	}
	if err := Write("Model-A", "tester", "首写"); err != nil {
		t.Fatalf("写失败: %v", err)
	}
	got, ok := Read()
	if !ok || got.Model != "Model-A" {
		t.Fatalf("写后读不回来: ok=%v model=%q", ok, got.Model)
	}
	if got.UpdatedBy != "tester" {
		t.Fatalf("审计格丢了: updated_by=%q", got.UpdatedBy)
	}
	if fi, err := os.Stat(filepath.Join(dir, FileName)); err != nil || fi.Size() == 0 {
		t.Fatalf("落点不对: %v", err)
	}

	// 改一个值 ⇒ **立刻**读到新值（不重启、不清缓存）
	if err := Write("Model-B", "tester", "改"); err != nil {
		t.Fatalf("改失败: %v", err)
	}
	if got, ok := Read(); !ok || got.Model != "Model-B" {
		t.Fatalf("改后应立刻生效: ok=%v model=%q", ok, got.Model)
	}

	// 清掉 ⇒ 回到"未设"
	if err := Clear(); err != nil {
		t.Fatalf("清失败: %v", err)
	}
	if _, ok := Read(); ok {
		t.Fatalf("清后仍读到模型")
	}
	// 空名拒写（fail-closed：不许把默认写成空串）
	if err := Write("  ", "tester", ""); err == nil {
		t.Fatalf("空模型名应被拒")
	}
}
