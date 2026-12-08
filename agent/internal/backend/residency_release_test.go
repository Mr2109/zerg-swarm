package backend

// residency_release_test.go —— GAP-20261206-01 回归锁（2026-12-08）。
//
// 事故形态：主动卸载曾与「掉线」同码（都记 vanished），事后无法区分「人按的停」与「进程没了」。
// `markResidencyReleased`（:389）已把主动卸载写成 released + 退码；本件钉住这条语义。

import (
	"path/filepath"
	"testing"
)

func TestMarkResidencyReleasedRecordsReleasedNotVanished(t *testing.T) {
	// EnvResidencyLedger 是**账本路径**（值 "off" 才禁用）⇒ 给临时文件既开账本又隔离落地。
	t.Setenv(EnvResidencyLedger, filepath.Join(t.TempDir(), "residency.json"))

	m := &Manager{
		residency: map[string]*ResidencyRecord{
			"qwen4": {EggID: "qwen4", State: ResidencyStateLoaded, PID: 4199, Port: 9000},
		},
		exitCodes: map[string]int{"qwen4": 0},
	}

	m.markResidencyReleased("qwen4", "定向卸载")

	rec, ok := m.residency["qwen4"]
	if !ok || rec == nil {
		t.Fatal("记录不应被删掉")
	}
	if rec.State != ResidencyStateReleased {
		t.Fatalf("主动卸载应记 released，实得 %q", rec.State)
	}
	if rec.Reason != ResidencyReasonReleased {
		t.Fatalf("理由应为 %q，实得 %q", ResidencyReasonReleased, rec.Reason)
	}
	if rec.Detail != "定向卸载" {
		t.Fatalf("detail 应保留原因，实得 %q", rec.Detail)
	}
}

func TestMarkResidencyReleasedIgnoresNonLoaded(t *testing.T) {
	// EnvResidencyLedger 是**账本路径**（值 "off" 才禁用）⇒ 给临时文件既开账本又隔离落地。
	t.Setenv(EnvResidencyLedger, filepath.Join(t.TempDir(), "residency.json"))

	m := &Manager{
		residency: map[string]*ResidencyRecord{
			"gone": {EggID: "gone", State: ResidencyStateVanished},
		},
		exitCodes: map[string]int{},
	}
	m.markResidencyReleased("gone", "不该改动")
	if got := m.residency["gone"].State; got != ResidencyStateVanished {
		t.Fatalf("非 loaded 记录不应被改成 released，实得 %q", got)
	}
}
