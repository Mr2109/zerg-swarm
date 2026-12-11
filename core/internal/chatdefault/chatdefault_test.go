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

// T5：主/子两档互不覆盖。
func TestLaneIndependent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	if err := SetLane("main", "A"); err != nil {
		t.Fatalf("SetLane main 失败: %v", err)
	}
	if err := SetLane("sub", "B"); err != nil {
		t.Fatalf("SetLane sub 失败: %v", err)
	}

	m, err := GetLane("main")
	if err != nil || m != "A" {
		t.Fatalf("GetLane main 期望 A, got=%q err=%v", m, err)
	}
	s, err := GetLane("sub")
	if err != nil || s != "B" {
		t.Fatalf("GetLane sub 期望 B, got=%q err=%v", s, err)
	}
}

// T5：旧单键件向后兼容——旧件只有 model ⇒ sub 兜底取 model，main 空。
func TestLegacySingleKeyCompat(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte(`{"model":"X"}`), 0o644); err != nil {
		t.Fatalf("写旧件失败: %v", err)
	}

	got, err := GetEffective("sub")
	if err != nil || got != "X" {
		t.Fatalf("GetEffective(sub) 期望 X, got=%q err=%v", got, err)
	}
	m, err := GetLane("main")
	if err != nil {
		t.Fatalf("GetLane main 不应报错: %v", err)
	}
	if m != "" {
		t.Fatalf("GetLane main 期望空串, got=%q", m)
	}
}

// T5：旧件读进再写一次，model 字段仍在（不许被抹掉）。
func TestLegacyReadBackward(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte(`{"model":"X"}`), 0o644); err != nil {
		t.Fatalf("写旧件失败: %v", err)
	}

	// 写一个 lane，触发整件重写。
	if err := SetLane("sub", "B"); err != nil {
		t.Fatalf("SetLane 失败: %v", err)
	}

	s, ok := Read()
	if !ok {
		t.Fatalf("重写后读不回文件")
	}
	if s.Model != "X" {
		t.Fatalf("model 字段被抹掉: 期望 X, got=%q", s.Model)
	}
	if s.Sub != "B" {
		t.Fatalf("sub 未写入: got=%q", s.Sub)
	}
}

// T5：非法 lane 拒绝。
func TestSetLaneRejectsBadLane(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	if err := SetLane("brain", "X"); err == nil {
		t.Fatalf("非法 lane brain 应报错")
	}
	if _, err := GetLane("brain"); err == nil {
		t.Fatalf("GetLane 非法应报错")
	}
	if _, err := GetEffective("brain"); err == nil {
		t.Fatalf("GetEffective 非法应报错")
	}
}
