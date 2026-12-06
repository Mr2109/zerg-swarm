// chat_nowrite_beat_test.go — 「先落件再验证」硬节拍单测
package chat

import (
	"context"
	"strings"
	"testing"
)

func TestNoWriteBeat_ResetOnWriteTool(t *testing.T) {
	c := &ChatInfer{noWriteBeat: make(map[string]int)}
	ctx := WithSessionID(context.Background(), "s1")

	// 连续 3 轮只读 ⇒ 计数 3
	for i := 0; i < 3; i++ {
		c.applyNoWriteBeat(ctx, "sys")
	}
	if got := c.noWriteBeatCount("s1"); got != 3 {
		t.Fatalf("只读 3 轮后计数=%d，期望 3", got)
	}

	// 第 4 轮带写面工具 ⇒ 清零
	writeTools := []map[string]any{{"name": "fs_write"}}
	c.applyNoWriteBeat(ctx, "sys", writeTools)
	if got := c.noWriteBeatCount("s1"); got != 0 {
		t.Fatalf("写盘轮后计数=%d，期望 0", got)
	}
}

func TestNoWriteBeat_InjectAtThreshold(t *testing.T) {
	c := &ChatInfer{noWriteBeat: make(map[string]int)}
	ctx := WithSessionID(context.Background(), "s2")

	// 前 noWriteBeatAfter-1 轮只读 ⇒ 不注入
	for i := 0; i < noWriteBeatAfter-1; i++ {
		out := c.applyNoWriteBeat(ctx, "base")
		if strings.Contains(out, "硬节拍") {
			t.Fatalf("第 %d 轮（未达阈值）已注入硬指令", i+1)
		}
	}

	// 第 noWriteBeatAfter 轮 ⇒ 注入
	out := c.applyNoWriteBeat(ctx, "base")
	if !strings.Contains(out, "硬节拍") {
		t.Fatalf("达阈值（%d 轮）未注入硬指令", noWriteBeatAfter)
	}
	if !strings.Contains(out, "zerg fs write") {
		t.Fatalf("注入内容缺关键指令： %s", out)
	}
}

func TestNoWriteBeat_PerSessionIsolation(t *testing.T) {
	c := &ChatInfer{noWriteBeat: make(map[string]int)}
	ctxA := WithSessionID(context.Background(), "A")
	ctxB := WithSessionID(context.Background(), "B")

	// A 只读 5 轮，B 只读 2 轮
	for i := 0; i < 5; i++ {
		c.applyNoWriteBeat(ctxA, "sys")
	}
	for i := 0; i < 2; i++ {
		c.applyNoWriteBeat(ctxB, "sys")
	}

	if got := c.noWriteBeatCount("A"); got != 5 {
		t.Fatalf("会话 A 计数=%d，期望 5", got)
	}
	if got := c.noWriteBeatCount("B"); got != 2 {
		t.Fatalf("会话 B 计数=%d，期望 2", got)
	}

	// A 写盘 ⇒ A 清零，B 不受影响
	writeTools := []map[string]any{{"name": "patch_file"}}
	c.applyNoWriteBeat(ctxA, "sys", writeTools)
	if got := c.noWriteBeatCount("A"); got != 0 {
		t.Fatalf("A 写盘后计数=%d，期望 0", got)
	}
	if got := c.noWriteBeatCount("B"); got != 2 {
		t.Fatalf("A 写盘后 B 计数=%d，期望 2（隔离失败）", got)
	}
}

func TestHasWriteTool(t *testing.T) {
	cases := []struct {
		name  string
		tools []map[string]any
		want  bool
	}{
		{"nil", nil, false},
		{"empty group", []map[string]any{{}}, false},
		{"read tool", []map[string]any{{"name": "zerg"}}, false},
		{"fs_write", []map[string]any{{"name": "fs_write"}}, true},
		{"fs_patch", []map[string]any{{"name": "fs_patch"}}, true},
		{"write_file", []map[string]any{{"name": "write_file"}}, true},
		{"patch_file", []map[string]any{{"name": "patch_file"}}, true},
		{"mixed", []map[string]any{{"name": "zerg"}, {"name": "fs_write"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := hasWriteTool(tc.tools)
			if got != tc.want {
				t.Fatalf("hasWriteTool(%v)=%v，期望 %v", tc.tools, got, tc.want)
			}
		})
	}
}

