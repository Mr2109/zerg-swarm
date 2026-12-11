package api

import "testing"

// 判据（2026-11-24 · 设计-主对话树 v0.6 §六「合流人签」）：
// `git diff --numstat` 的解析必须**只报数得出来的**——二进制件标 Binary、
// 解析不了的行不猜（丢掉），绝不把 "-" 当成 0 行改动混进统计。
func TestParseNumstat(t *testing.T) {
	out := "" +
		"12\t3\tcore/a.go\n" +
		"0\t7\tui/b.rs\n" +
		"-\t-\tassets/logo.png\n" +
		"坏行没有制表符\n" +
		"\n" +
		"5\t\tcore/c.go\n" // 缺第三列 ⇒ 丢

	files := parseNumstat(out)
	if len(files) != 3 {
		t.Fatalf("应解析出 3 件（弃坏行），实得 %d: %+v", len(files), files)
	}
	if files[0].Path != "core/a.go" || files[0].Added != 12 || files[0].Removed != 3 {
		t.Fatalf("第 1 件解析错: %+v", files[0])
	}
	if files[1].Path != "ui/b.rs" || files[1].Added != 0 || files[1].Removed != 7 {
		t.Fatalf("第 2 件解析错: %+v", files[1])
	}
	if !files[2].Binary {
		t.Fatalf("二进制件必须标 Binary（不许把 - 当 0 行）: %+v", files[2])
	}
	if files[2].Added != 0 || files[2].Removed != 0 {
		t.Fatalf("二进制件增删行必须为 0: %+v", files[2])
	}
}

// 无树会话必须返回 HasTree=false 且不 panic（未写过盘的会话很常见）。
func TestWorktreeSummaryNoTree(t *testing.T) {
	s := WorktreeSummary("chat_不存在")
	if s.HasTree {
		t.Fatal("没有工作树的会话，HasTree 应为 false")
	}
	if s.Branch != "" || len(s.Files) != 0 {
		t.Fatalf("无树时不该报分支/文件: %+v", s)
	}
}
