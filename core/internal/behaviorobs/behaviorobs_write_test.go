package behaviorobs

import "testing"

// TestIsWriteToolNames — writeTools 白名单口径验收（闭集：新增写工具必须在此登记）。
// ① 2026-11-13 起对话侧实际在用的四个写工具名必须为真；
// ② 旧白名单名仍为真；③ 非写工具（含只读、未登记、执行类）一律为假。
func TestIsWriteToolNames(t *testing.T) {
	write := []string{
		"write_file", "patch_file", "fs_write", "fs_patch", // ① 四个新名
		"write", "edit", "apply_patch", // ② 老名
	}
	for _, name := range write {
		if !IsWriteTool(name) {
			t.Errorf("IsWriteTool(%q) = false，want true（白名单内）", name)
		}
	}

	nonWrite := []string{
		"zerg", "fs_read", "bash", // ③ 非写工具
	}
	for _, name := range nonWrite {
		if IsWriteTool(name) {
			t.Errorf("IsWriteTool(%q) = true，want false（非写工具）", name)
		}
	}
}

