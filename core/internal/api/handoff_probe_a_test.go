package api

import "testing"

// TestHandoffProbeA —— 交接单探针测试（task-1797160453105781000 第 2 步）：
// 按原名调用第 1 步定义的 HandoffProbeA，断言返回 42。
func TestHandoffProbeA(t *testing.T) {
	if got := HandoffProbeA(); got != 42 {
		t.Fatalf("HandoffProbeA() = %d, want 42", got)
	}
}
