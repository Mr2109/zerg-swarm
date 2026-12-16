package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHandoffBrief —— H1-1 判据子例（任务 task-1797150675986083000 步 2/3）：
// ① 五格齐全；② 缺判据时写「本条判据缺失」；③ digest 随内容变化。
// 落盘隔离：ZERG_TASK_ROOT 切到 t.TempDir()（与 isolateTaskRoot 同口径，
// core/internal/api/master_scheduler_test.go:17），✗ 不写真机任务目录。
func TestHandoffBrief(t *testing.T) {
	t.Setenv("ZERG_TASK_ROOT", t.TempDir())

	mkTask := func() *Task {
		return &Task{
			ID:          "task-handoff-brief-test",
			Description: "H 单生成器测试任务",
			Steps: []TaskStep{
				{N: 1, Kind: "do", Do: "写生成器", Check: "cd core && go build ./...", Done: true},
				{N: 2, Kind: "do", Do: "写落盘", Check: "cd core && go test ./internal/api/ -run TestHandoffBrief"},
			},
		}
	}

	// ① 五格齐全（含头部 ttl/digest）
	t.Run("五格齐全", func(t *testing.T) {
		task := mkTask()
		got, err := RenderHandoffBrief(task, 2)
		if err != nil {
			t.Fatalf("RenderHandoffBrief 报错: %v", err)
		}
		for _, want := range []string{
			"ttl: ", "digest: sha256:",
			"## H1 改动面", "## H2 判据", "## H4 负结果", "## H5 没做与风险", "## H9 NEXT",
			"zerg task step done --id task-handoff-brief-test --n 2",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("交接单缺 %q；正文：\n%s", want, got)
			}
		}
		if n := len([]rune(got)); n > handoffBriefMax {
			t.Errorf("交接单 %d 字，超上限 %d", n, handoffBriefMax)
		}
	})

	// ② 缺判据时写「本条判据缺失」
	t.Run("缺判据", func(t *testing.T) {
		task := mkTask()
		task.Steps[0].Check = ""
		task.Steps[0].Text = ""
		got, err := RenderHandoffBrief(task, 1)
		if err != nil {
			t.Fatalf("RenderHandoffBrief 报错: %v", err)
		}
		if !strings.Contains(got, handoffBriefMissingCheck) {
			t.Errorf("H2 格未写「%s」；正文：\n%s", handoffBriefMissingCheck, got)
		}
	})

	// ③ digest 随内容变化（步账变了 ⇒ 正文变 ⇒ digest 变）
	t.Run("digest随内容变化", func(t *testing.T) {
		a := mkTask()
		b := mkTask()
		b.Steps[0].Evidence = "core/internal/api/handoff_brief.go:1 已验"
		gotA, err := RenderHandoffBrief(a, 1)
		if err != nil {
			t.Fatalf("A 渲染报错: %v", err)
		}
		gotB, err := RenderHandoffBrief(b, 1)
		if err != nil {
			t.Fatalf("B 渲染报错: %v", err)
		}
		dig := func(s string) string {
			for _, ln := range strings.Split(s, "\n") {
				if strings.HasPrefix(ln, "digest: ") {
					return strings.TrimPrefix(ln, "digest: ")
				}
			}
			return ""
		}
		da, db := dig(gotA), dig(gotB)
		if da == "" || db == "" {
			t.Fatalf("头部缺 digest 行: A=%q B=%q", da, db)
		}
		if da == db {
			t.Errorf("内容变了 digest 没变（%s）", da)
		}
	})

	// ④ 落盘：路径 handoff-<n>.md、编号递增、头部两行、≤600 字
	t.Run("落盘与编号", func(t *testing.T) {
		task := mkTask()
		p1, err := WriteHandoffBrief(task, 2)
		if err != nil {
			t.Fatalf("WriteHandoffBrief 报错: %v", err)
		}
		if filepath.Base(p1) != "handoff-1.md" {
			t.Errorf("首份应落 handoff-1.md，实得 %s", filepath.Base(p1))
		}
		raw, err := os.ReadFile(p1)
		if err != nil {
			t.Fatalf("读回落盘件失败: %v", err)
		}
		lines := strings.SplitN(string(raw), "\n", 3)
		if !strings.HasPrefix(lines[0], "ttl: ") || !strings.HasPrefix(lines[1], "digest: sha256:") {
			t.Errorf("头部两行不对：%q / %q", lines[0], lines[1])
		}
		p2, err := WriteHandoffBrief(task, 2)
		if err != nil {
			t.Fatalf("第二次 WriteHandoffBrief 报错: %v", err)
		}
		if filepath.Base(p2) != "handoff-2.md" {
			t.Errorf("第二份应落 handoff-2.md，实得 %s", filepath.Base(p2))
		}
	})
}
