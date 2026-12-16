package loopcore

import "testing"

// TestHasOrphanToolCloseTag —— 残片判据（2026-12-08 实测 6 次 lane 空手的那个形态）。
//
// 判据边界：**有 `<tool_call>` 开标签 ⇒ 一律 false**（交给既有修复器）；
// 只有闭标签（`</tool_call>`，或 `</parameter>` 与 `</function>` 同时出现）⇒ true。
func TestHasOrphanToolCloseTag(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"孤立 </tool_call>", "</parameter>\n</function>\n</tool_call>", true},
		{"参数+函数闭标签", "<parameter name=\"argv\">[]</parameter>\n</function>", true},
		{"完整包裹", "<tool_call>\n<function=zerg>\n<parameter=argv>[]</parameter>\n</function>\n</tool_call>", false},
		{"普通正文", "已完成核对，结论如下：一切正常。", false},
		{"只有 </parameter> 一半", "</parameter>", false}, // 需同时有 </function> 才认
	}
	for _, c := range cases {
		if got := HasOrphanToolCloseTag(c.in); got != c.want {
			t.Fatalf("%s：HasOrphanToolCloseTag=%v want %v（输入 %q）", c.name, got, c.want, c.in)
		}
	}
}
