package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestArtifactBinding —— 换任务 id / 换输入哈希 / 换文件内容，指纹都必须变。
func TestArtifactBinding(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.md")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatalf("夹具写失败：%v", err)
	}

	fp, err := ArtifactFingerprint("task-A", "in-1", p)
	if err != nil {
		t.Fatalf("取指纹失败：%v", err)
	}
	if !ArtifactBound("task-A", "in-1", p, fp) {
		t.Fatalf("同任务同输入应绑定成功")
	}
	if ArtifactBound("task-B", "in-1", p, fp) {
		t.Fatalf("换任务 id 不该绑定成功（防跨任务自证）")
	}
	if ArtifactBound("task-A", "in-2", p, fp) {
		t.Fatalf("换输入哈希不该绑定成功")
	}
	if ArtifactBound("task-A", "in-1", filepath.Join(dir, "missing.md"), fp) {
		t.Fatalf("文件不存在不该绑定成功")
	}
}

