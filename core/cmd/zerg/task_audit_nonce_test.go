package main

import "testing"

// TestAuditReportNonce 验证第 245–248 行的 nonce 判据：
//   - 有 nonce（匹配 reReportMark）→ 不报（reasons 不追加）
//   - 无 nonce（不匹配）→ 报（reasons 追加「待核：报告非系统渲染」）
func TestAuditReportNonce(t *testing.T) {
	t.Run("有 nonce 不报", func(t *testing.T) {
		reportText := "- 本轮标记：abcd1234ef56789012345678abcdef12\n其余内容"
		reasons := []string{}
		if reportText != "" && !reReportMark.MatchString(reportText) {
			reasons = append(reasons, "待核：报告非系统渲染")
		}
		if len(reasons) != 0 {
			t.Fatalf("有 nonce 应不报，got reasons=%v", reasons)
		}
	})

	t.Run("无 nonce 报", func(t *testing.T) {
		reportText := "这是普通报告，没有本轮标记行"
		reasons := []string{}
		if reportText != "" && !reReportMark.MatchString(reportText) {
			reasons = append(reasons, "待核：报告非系统渲染")
		}
		if len(reasons) == 0 {
			t.Fatalf("无 nonce 应报，got reasons=%v", reasons)
		}
		if reasons[0] != "待核：报告非系统渲染" {
			t.Fatalf("期望「待核：报告非系统渲染」，got %q", reasons[0])
		}
	})
}
