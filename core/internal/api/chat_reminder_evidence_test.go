package api

import (
	"strings"
	"testing"
)

// TestChineseRetryReminderHasEvidence —— GAP-20261127-04：有成功回执时才许说「基于已获取的工具结果」。
func TestChineseRetryReminderHasEvidence(t *testing.T) {
	got := chineseRetryReminder(3)
	if !strings.Contains(got, "基于已获取的工具结果") {
		t.Errorf("有 3 条成功回执时应允许说「基于已获取的工具结果」，实际：%q", got)
	}
}

// TestChineseRetryReminderNoEvidence —— ★ 核心：零成功回执时**不许**预设已有结果。
//
// 病灶（缺口原文）：旧文案无条件写「基于已获取的工具结果」，而调用点条件只保证
// `len(traces) > 0`（调过工具），不保证拿到了结果 —— 工具全报错时模型会去找
// 不存在的证据 ⇒ 反复自问 ⇒ 元思考空转烧光预算。
func TestChineseRetryReminderNoEvidence(t *testing.T) {
	got := chineseRetryReminder(0)
	if strings.Contains(got, "基于已获取的工具结果") {
		t.Fatalf("零成功回执时**不许**说「基于已获取的工具结果」（会诱发元思考空转），实际：%q", got)
	}
	// 必须点名「失败」与「没取到证据」，并禁止反复自问
	for _, want := range []string{"未成功", "没有可用回执", "不要猜", "反复自问"} {
		if !strings.Contains(got, want) {
			t.Errorf("零回执文案应含 %q，实际：%q", want, got)
		}
	}
}

// TestChineseRetryReminderBothMentionChinese —— 两句都要保留「用中文直接回答」这个原意（不许丢掉主诉求）。
func TestChineseRetryReminderBothMentionChinese(t *testing.T) {
	for _, n := range []int{0, 1, 5} {
		got := chineseRetryReminder(n)
		if !strings.Contains(got, "用中文直接回答") {
			t.Errorf("okTraces=%d 时仍应要求「用中文直接回答」，实际：%q", n, got)
		}
		if !strings.HasPrefix(got, "（") || !strings.HasSuffix(got, "）") {
			t.Errorf("okTraces=%d 时应保持括号包裹的注入格式，实际：%q", n, got)
		}
	}
}

// TestChineseRetryReminderBranchesDiffer —— 两句必须真的不同（否则分支无意义）。
func TestChineseRetryReminderBranchesDiffer(t *testing.T) {
	if chineseRetryReminder(0) == chineseRetryReminder(1) {
		t.Error("零回执与有回执必须是两句不同的话")
	}
}
