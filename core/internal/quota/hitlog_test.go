package quota

import (
	"strings"
	"testing"
)

func TestFormatHitLog(t *testing.T) {
	h := HitLog{
		TS:          1700000000,
		TaskID:      "T1",
		SessionID:   "S1",
		Model:       "qwen 4",
		Machine:     "mac",
		Tier:        "pro",
		Window:      "day",
		WindowStart: 1700000000,
		Used:        10,
		Estimate:    5,
		Limit:       100,
		HitRule:     "default",
		Decision:    "allow",
		Source:      "whatever",
	}
	out := FormatHitLog(h)

	// 判据1：单行且以 ts= 开头
	if strings.Contains(out, "\n") {
		t.Fatalf("判据1: 输出含换行")
	}
	if !strings.HasPrefix(out, "ts=") {
		t.Fatalf("判据1: 未以 ts= 开头")
	}

	// 判据2：14 个字段名全部出现
	fields := []string{"ts", "task_id", "session_id", "model", "machine", "tier", "window", "window_start", "used", "estimate", "limit", "hit_rule", "decision", "source"}
	for _, f := range fields {
		if !strings.Contains(out, f+"=") {
			t.Fatalf("判据2: 缺字段 %s", f)
		}
	}

	// 判据3：值里的空格换成下划线
	if !strings.Contains(out, "model=qwen_4") {
		t.Fatalf("判据3: 空格未替换")
	}

	// 判据4：Source 恒为 quota_window
	if !strings.Contains(out, "source=quota_window") {
		t.Fatalf("判据4: source 不恒为 quota_window")
	}
}
