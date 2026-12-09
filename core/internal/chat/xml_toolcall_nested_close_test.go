package chat

// xml_toolcall_nested_close_test.go —— 参数值里出现字面 `</tool_call>` 时，块不能被截断。
//
// 实测样本（2026-12-09 S138X@pc01）：
//
//	<tool_call>
//	<function=zerg>
//	<parameter=command>
//	zerg code find '</tool_call>' --limit 25
//	</parameter>
//	</function>
//	</tool_call>
//
// 非贪婪正则在参数中间的那个 `</tool_call>` 就截断 ⇒ 块成残片 ⇒ 解析失败 ⇒ 连续两轮同输出判死。

import (
	"strings"
	"testing"
)

const reproNestedClose = "<tool_call>\n<function=zerg>\n<parameter=command>\nzerg code find '</tool_call>' --limit 25\n</parameter>\n</function>\n</tool_call>"

func TestParseXMLToolCalls_NestedCloseInsideParam(t *testing.T) {
	calls := parseXMLToolCalls(reproNestedClose)
	if len(calls) != 1 {
		t.Fatalf("应解析出 1 个调用，实得 %d", len(calls))
	}
	c := calls[0]
	if c.Name != "zerg" {
		t.Fatalf("工具名应为 zerg，实得 %q", c.Name)
	}
	cmd, _ := c.Args["command"].(string)
	if cmd == "" {
		t.Fatalf("参数 command 应取到完整值，实得 %#v", c.Args)
	}
	// 关键：参数值里必须**保留**那个字面闭标签，不能被截断
	if !strings.Contains(cmd, "</tool_call>") {
		t.Fatalf("command 参数被截断（丢了字面闭标签）：%q", cmd)
	}
	if !strings.Contains(cmd, "--limit 25") {
		t.Fatalf("command 参数被截断（丢了尾部 --limit 25）：%q", cmd)
	}
}
