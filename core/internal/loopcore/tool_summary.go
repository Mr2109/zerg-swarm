package loopcore

import (
	"fmt"
	"strings"
)

// toolCallSummary —— GAP-20261210-19：正文空但有工具成果时，交付工具调用摘要作正文。
// 只列事实（工具名、退码、错误），不伪造结论。
func toolCallSummary(traces []Trace) string {
	var b strings.Builder
	b.WriteString("[工具成果摘要（正文空 · 被闸按停）]\n")
	for _, t := range traces {
		line := fmt.Sprintf("  轮%d %s rc=%d", t.Round, t.Name, t.ExitCode)
		if t.Error != "" {
			line += " err=" + t.Error
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}
