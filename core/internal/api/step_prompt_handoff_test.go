package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// H1-2（Mr2109 拍板设计稿 §三 · 2026-12-13）：
//
//	① 上一步的交接单必须注入到提示**最前**
//	② 本步要做的事（do）必须是**最后一句**
//	③ 没有交接单时不注入、也不报错（降级到指针层）
func TestStepPromptHandoffFirst(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ZERG_TASK_ROOT", tmp)

	task := &Task{
		ID: "task-handoff-probe",
		Steps: []TaskStep{
			{N: 1, Do: "读现状"},
			{N: 2, Do: "改代码"},
		},
	}

	dir := filepath.Join(tmp, task.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// ① 没有交接单：降级到**指针层**（点出上一步权威产物），且末句仍是本步 do
	p1 := stepPrompt(task, 1)
	if !strings.Contains(p1, "指针层") {
		t.Fatal("交接单缺失时应降级到指针层（点名上一步权威产物）")
	}
	if !strings.Contains(p1, "现在开始：") {
		t.Fatal("末句必须是「现在开始：<本步 do>」")
	}

	// ② 有交接单：必须出现在最前，且 do 仍在最后
	body := "# 交接单 · 第 1 步\n- H1 改动面：core/a.go (+3/-1)\n- H2 判据：go build ./... · rc=0\n"
	if err := os.WriteFile(filepath.Join(dir, "handoff-1.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	p2 := stepPrompt(task, 1)

	iHandoff := strings.Index(p2, "【交接单")
	iHead := strings.Index(p2, "第 2/2 步目标")
	if iHandoff < 0 {
		t.Fatal("有交接单时必须注入")
	}
	if iHead >= 0 && iHandoff > iHead {
		t.Fatalf("交接单必须在最前：交接单位置 %d，步目标位置 %d", iHandoff, iHead)
	}
	if !strings.Contains(p2, "core/a.go (+3/-1)") {
		t.Fatal("交接单正文必须原样带进提示（H1 改动面）")
	}
	lines := strings.Split(strings.TrimSpace(p2), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(last, "现在开始：") {
		t.Fatalf("最后一句必须是本步 do，实际：%q", last)
	}
}

// 精简层：交接单超 600 字 ⇒ 截到 300 字并指回权威件（防止一步把上下文吃光）。
func TestHandoffTextDegrade(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ZERG_TASK_ROOT", tmp)
	task := &Task{ID: "task-handoff-big", Steps: []TaskStep{{N: 1}, {N: 2}}}

	dir := filepath.Join(tmp, task.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("事实", 500) // 1000 字
	if err := os.WriteFile(filepath.Join(dir, "handoff-1.md"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	got := handoffTextForStep(task, 1)
	if n := len([]rune(got)); n > 600 {
		t.Fatalf("超长交接单必须降级到 ≤600 字，实际 %d 字", n)
	}
	if !strings.Contains(got, "精简层") {
		t.Fatal("降级后必须标注「精简层」并指回权威件")
	}
}
