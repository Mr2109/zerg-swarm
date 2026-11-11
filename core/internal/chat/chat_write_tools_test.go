package chat

import (
	"strings"
	"testing"
)

// TestChatWriteTools —— T7：fs_read / fs_write / fs_patch 三件，
// 与写面**共用同一套根**（越根一律拒）。字符串那一侧的负控由 CLI 面单独跑（见提交信息里的实测）。
func TestChatWriteTools(t *testing.T) {
	root := t.TempDir()

	// ① 名清单里有三个新名（注册 / 执行 / 提示共用这一处清单）。
	for _, n := range []string{FsWriteToolName, FsPatchToolName, FsReadToolName} {
		found := false
		for _, got := range ChatFsWriteToolNames {
			if got == n {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("名清单里没有 %q：%v", n, ChatFsWriteToolNames)
		}
	}

	// ② fs_write 写仓内件 ⇒ 成功；fs_read 读回内容对（只读门真能读）。
	if res := ChatFsWriteTool(FsWriteToolName, map[string]any{
		"path": "a.txt", "content": "hello\n",
	}, root); res.Error != "" {
		t.Fatalf("fs_write 仓内写失败：%s", res.Error)
	}
	rd := ChatFsWriteTool(FsReadToolName, map[string]any{"path": "a.txt"}, root)
	if rd.Error != "" {
		t.Fatalf("fs_read 读仓内件失败：%s", rd.Error)
	}
	if !strings.Contains(rd.Content, "hello") {
		t.Fatalf("fs_read 读回的内容不含刚写进去的字：%q", rd.Content)
	}

	// ③ fs_patch 改一处 ⇒ 成功（证明别名落到同一实现）。
	if res := ChatFsWriteTool(FsPatchToolName, map[string]any{
		"path": "a.txt", "old": "hello", "new": "hi",
	}, root); res.Error != "" {
		t.Fatalf("fs_patch 仓内改失败：%s", res.Error)
	}
	if rd := ChatFsWriteTool(FsReadToolName, map[string]any{"path": "a.txt"}, root); !strings.Contains(rd.Content, "hi") {
		t.Fatalf("fs_patch 之后读不到新内容：%q", rd.Content)
	}

	// ④ 越根：三件对同一 `../越根.txt` 一律拒（这就是「共用同一 Gate」的实证）。
	cases := []struct {
		name string
		args map[string]any
	}{
		{FsWriteToolName, map[string]any{"path": "../越根.txt", "content": "x"}},
		{FsPatchToolName, map[string]any{"path": "../越根.txt", "old": "a", "new": "b"}},
		{FsReadToolName, map[string]any{"path": "../越根.txt"}},
	}
	for _, c := range cases {
		r := ChatFsWriteTool(c.name, c.args, root)
		if r.Error == "" {
			t.Errorf("%s 对越根件竟然放行（应当拒）：%q", c.name, r.Content)
		}
	}
}

// TestChatWriteToolsLineMode —— `line` 模式（T11 实测出来的那条路）：
// 只给 path + line + new，工具自己从盘上取第 N 行当 old ⇒ 改一行不必背原文。
func TestChatWriteToolsLineMode(t *testing.T) {
	root := t.TempDir()
	if r := ChatFsWriteTool(FsWriteToolName, map[string]any{
		"path": "b.txt", "content": "alpha\nbeta\ngamma\n",
	}, root); r.Error != "" {
		t.Fatalf("准备件失败：%s", r.Error)
	}

	// 第 2 行 beta → BETA，不给 old。
	res := ChatFsWriteTool(FsPatchToolName, map[string]any{
		"path": "b.txt", "line": 2, "new": "BETA",
	}, root)
	if res.Error != "" {
		t.Fatalf("line 模式失败：%s", res.Error)
	}
	rd := ChatFsWriteTool(FsReadToolName, map[string]any{"path": "b.txt"}, root)
	if rd.Error != "" || !strings.Contains(rd.Content, "BETA") {
		t.Fatalf("line 模式没改到第 2 行：%q", rd.Content)
	}
	if strings.Contains(rd.Content, "beta") {
		t.Fatalf("第 2 行没被替换干净：%q", rd.Content)
	}

	// 越界行号 ⇒ 不伪造、照常报错（fail-closed）。
	if r := ChatFsWriteTool(FsPatchToolName, map[string]any{
		"path": "b.txt", "line": 999, "new": "x",
	}, root); r.Error == "" {
		t.Errorf("越界行号竟然放行：%q", r.Content)
	}
}
