package api

import (
	"os"
	"path/filepath"
	"testing"
)

// 2026-12-13（实测：交付件齐、判据全过、报告已渲染的任务仍被判 partial 回队，
// 队列永不为空 ⇒ 补位一次都没跑起来）：交付判定加一条硬事实 —— 件在盘且非空。
func TestTaskDeliveredOnDisk(t *testing.T) {
	tmp := t.TempDir()
	wt := filepath.Join(tmp, "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}

	// ① 声明了期望件但它不在盘上 ⇒ false
	task := &Task{ID: "t1", WorktreePath: wt, ExpectedFiles: []string{"reports/a.md"}}
	if taskDeliveredOnDisk(task) {
		t.Fatal("件不在盘上不该判交付")
	}

	// ② 期望件在盘但空 ⇒ false（空文件不是交付）
	p := filepath.Join(wt, "reports")
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "a.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if taskDeliveredOnDisk(task) {
		t.Fatal("空文件不该判交付")
	}

	// ③ 期望件在盘且非空 ⇒ true
	if err := os.WriteFile(filepath.Join(p, "a.md"), []byte("# ok\n正文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !taskDeliveredOnDisk(task) {
		t.Fatal("件在盘且非空应判交付")
	}

	// ④ 没声明期望件 ⇒ 看任务目录 report.md（>200 字节才算）
	t2 := &Task{ID: "task-probe-report", WorktreePath: wt}
	if taskDeliveredOnDisk(t2) {
		t.Fatal("没有 report.md 不该判交付")
	}
}
