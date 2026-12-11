package loopcore

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/quota"
)

// TestResolveExitKind_QuotaHitError 钉住：撞线错误（quota.HitError）被终局分类
// 认领成 quota_exceeded，且撞线原因（Cause）不丢。
func TestResolveExitKind_QuotaHitError(t *testing.T) {
	ev := exitEvidence{lastErr: &quota.HitError{Cause: "limit_exceeded"}}
	kind, reason := resolveExitKind(ev)
	if kind != "quota_exceeded" {
		t.Errorf("判据1: kind = %q, 期望 %q", kind, "quota_exceeded")
	}
	if !strings.Contains(reason, "limit_exceeded") {
		t.Errorf("判据2: reason = %q, 期望含 %q", reason, "limit_exceeded")
	}
}

// TestResolveExitKind_PlainErrorNotQuota 反面对照：普通错误不得被吞成撞线。
func TestResolveExitKind_PlainErrorNotQuota(t *testing.T) {
	ev := exitEvidence{lastErr: errors.New("随便一个错")}
	kind, _ := resolveExitKind(ev)
	if kind == "quota_exceeded" {
		t.Errorf("判据3: kind = %q, 不得为 %q（普通错误被误判为撞线）", kind, "quota_exceeded")
	}
}
