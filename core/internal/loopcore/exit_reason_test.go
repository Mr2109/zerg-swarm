package loopcore

// exit_reason_test.go —— 结束原因分类学的判据。
// 钉两件事：① 三种「原来没有名字」的结束面必须各有责任面与建议；
// ② 未知 kind 必须显式落「未判」，✗ 静默当正常。

import (
	"strings"
	"testing"
)

func TestExitReasonLineBudget(t *testing.T) {
	got := ExitReasonLine(ExitBudgetExhausted, "tokens 262144/262144")
	if !strings.Contains(got, "kind=budget_exhausted") || !strings.Contains(got, "责任面=系统（额度）") {
		t.Fatalf("额度耗尽的责任面不对：%s", got)
	}
	if !strings.Contains(got, "建议=") || strings.Contains(got, "建议=补这一类") {
		t.Fatalf("额度耗尽没有给具体建议：%s", got)
	}
}

func TestExitReasonLineEnv(t *testing.T) {
	got := ExitReasonLine(ExitEnvFailed, "引擎起不来")
	if !strings.Contains(got, "责任面=环境") {
		t.Fatalf("环境问题被归错责任面（重试不会自愈，必须和模型问题分开）：%s", got)
	}
}

func TestExitReasonLineWithheld(t *testing.T) {
	got := ExitReasonLine(ExitCapabilityWithheld, "撤工具")
	if !strings.Contains(got, "责任面=系统（能力面）") {
		t.Fatalf("撤能力被归错责任面：%s", got)
	}
}

func TestExitReasonLineUnknownIsExplicit(t *testing.T) {
	got := ExitReasonLine("whatever_new", "")
	if !strings.Contains(got, "责任面=未判") {
		t.Fatalf("未知 kind 必须显式落「未判」，✗ 静默当正常：%s", got)
	}
	if !strings.Contains(got, "依据=未给") {
		t.Fatalf("没给依据时要写明「未给」，✗ 留空让人以为是没触发：%s", got)
	}
}
