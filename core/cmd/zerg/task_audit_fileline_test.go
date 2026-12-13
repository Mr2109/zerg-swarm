package main

import (
	"strings"
	"testing"
)

// TestCountAnchorsRequireFileLine 覆盖增量判据两分支：
//   - 有件:行 ⇒ 不触发「无法按行核对」
//   - 无件:行 但有其他锚点 ⇒ 触发「无法按行核对」
func TestCountAnchorsRequireFileLine(t *testing.T) {
	cases := []struct {
		name        string
		text        string
		hasFileLine bool // 是否含 件:行 形状
	}{
		{
			name:        "有件:行_不触发",
			text:        "core/cmd/zerg/task_audit.go:229 rc=0 sha256=abcdef1234567890",
			hasFileLine: true,
		},
		{
			name:        "无件:行_触发",
			text:        "rc=0 sha256=abcdef1234567890",
			hasFileLine: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			anchors := countAnchors(c.text)
			flMatches := reAnchorFileLine.FindAllString(c.text, -1)

			// 分支前提校验
			if c.hasFileLine && len(flMatches) == 0 {
				t.Fatalf("前提失败：期望含 件:行 但未匹配到")
			}
			if !c.hasFileLine && len(flMatches) > 0 {
				t.Fatalf("前提失败：期望无 件:行 但匹配到 %v", flMatches)
			}

			// 判据逻辑复现：anchors > 0 && 无件:行 ⇒ 追加「无法按行核对」
			var reasons []string
			if anchors > 0 && len(flMatches) == 0 {
				reasons = append(reasons, "无法按行核对")
			}

			triggered := len(reasons) > 0 && strings.Contains(reasons[0], "无法按行核对")

			if c.hasFileLine && triggered {
				t.Errorf("有件:行 时不应触发「无法按行核对」，实际触发了")
			}
			if !c.hasFileLine && !triggered {
				t.Errorf("无件:行 且有锚点时应触发「无法按行核对」，实际未触发")
			}
		})
	}
}
