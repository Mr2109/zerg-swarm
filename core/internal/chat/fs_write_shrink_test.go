package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFsWriteShrinkGuard —— 整件覆盖的缩水闸（2026-11-25 实测事故：3984 行 → 99 行）。
//
// 口径（Mr2109 定）：「确认 yes ⇒ 执行；不确认 ⇒ 命令无效」。
//
//	· 目标件已存在且新内容行数 < 原行数一半 ⇒ **不写**，回执给**具体数字**（原 N 行 / 新 M 行 / 降幅）
//	· 重发并带 confirm_shrink=true ⇒ 执行
//	· 新建件 / 行数未骤降 / 小文件（<10 行）⇒ 不受影响
func TestFsWriteShrinkGuard(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("line\n", 100) // 100 行
	path := filepath.Join(dir, "big.go")
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}

	// ① 不确认 ⇒ 命令无效，且盘上一个字节不动
	res := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path": "big.go", "content": "package x\n\nvar A = 1\n",
	}, dir)
	if res.Error == "" {
		t.Fatal("100 行 → 3 行 且未确认 ⇒ 必须拒写（命令无效）")
	}
	if !strings.Contains(res.Error, "shrink_guard") {
		t.Fatalf("判词应点名 shrink_guard，实际：%s", res.Error)
	}
	for _, want := range []string{"100", "3"} {
		if !strings.Contains(res.Error, want) {
			t.Fatalf("判词必须把**数字**回给模型（缺 %q）：%s", want, res.Error)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != big {
		t.Fatal("拒写后盘上文件被改动（命令应当完全无效）")
	}

	// ② 确认 ⇒ 执行
	res2 := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path": "big.go", "content": "package x\n\nvar A = 1\n",
		"confirm_shrink": true, "shrink_reason": "判据：确认路径必须能写",
	}, dir)
	if res2.Error != "" {
		t.Fatalf("带 confirm_shrink=true 应放行，实际：%s", res2.Error)
	}
	if got, _ := os.ReadFile(path); strings.Count(string(got), "\n") != 3 {
		t.Fatalf("确认后应写成 3 行，实际 %q", string(got))
	}

	// ③ 新建件不受影响（目标不存在 ⇒ 无原行数可比）
	res3 := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path": "new.go", "content": "package x\n",
	}, dir)
	if res3.Error != "" {
		t.Fatalf("新建件不该被缩水闸拦：%s", res3.Error)
	}

	// ④ 小文件不受影响（<10 行）
	small := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(small, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res4 := ChatFsWriteTool(WriteFileToolName, map[string]any{
		"path": "small.txt", "content": "z\n",
	}, dir)
	if res4.Error != "" {
		t.Fatalf("小文件（<10 行）不该被拦：%s", res4.Error)
	}
}
