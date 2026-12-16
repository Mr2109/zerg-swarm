package unattended

import (
	"strings"
	"testing"
)

func TestUnattendedHighRiskFrozen(t *testing.T) {
	v := Judge(ModeUnattended, []Action{
		{Name: "list", Risk: "low"},
		{Name: "wipe-disk", Risk: "high"},
		{Name: "reboot", Risk: "low"},
	})
	if !v.Freeze {
		t.Fatalf("预期 Freeze=true，得 Freeze=false")
	}
	if v.ExitCode != 3 {
		t.Fatalf("预期 ExitCode=3，得 %d", v.ExitCode)
	}
	if !strings.Contains(v.Why, "wipe-disk") {
		t.Fatalf("Why 须点名第一个高危动作名 'wipe-disk'，得 %q", v.Why)
	}
	if !strings.Contains(v.Why, "无人值守") {
		t.Fatalf("Why 须含 '无人值守'，得 %q", v.Why)
	}
}

func TestUnattendedLowRiskRuns(t *testing.T) {
	v := Judge(ModeUnattended, []Action{
		{Name: "ls", Risk: "low"},
		{Name: "cat", Risk: "low"},
	})
	if v.Freeze {
		t.Fatalf("预期不冻结，得 Freeze=true")
	}
	if v.ExitCode != 0 {
		t.Fatalf("预期 ExitCode=0，得 %d", v.ExitCode)
	}
	if !strings.Contains(v.Why, "低危放行") {
		t.Fatalf("Why 须含 '低危放行'，得 %q", v.Why)
	}
}

func TestAttendedNeverFreezes(t *testing.T) {
	v := Judge(ModeAttended, []Action{
		{Name: "wipe-disk", Risk: "high"},
	})
	if v.Freeze {
		t.Fatalf("有人值守 + high 须不冻结，得 Freeze=true")
	}
	if v.ExitCode != 0 {
		t.Fatalf("预期 ExitCode=0，得 %d", v.ExitCode)
	}
}

func TestUnknownRiskTreatedAsHigh(t *testing.T) {
	for _, risk := range []string{"", "weird"} {
		v := Judge(ModeUnattended, []Action{
			{Name: "op-a", Risk: risk},
		})
		if !v.Freeze {
			t.Fatalf("Risk=%q 无人值守须冻结（fail-closed），得 Freeze=false", risk)
		}
		if !strings.Contains(v.Why, "op-a") {
			t.Fatalf("Risk=%q 须点名动作名 'op-a'，得 %q", risk, v.Why)
		}
	}
}

func TestNonZeroExit(t *testing.T) {
	v := Judge(ModeUnattended, []Action{{Name: "x", Risk: "high"}})
	if !v.Freeze {
		t.Fatalf("预期冻结")
	}
	if v.ExitCode <= 0 {
		t.Fatalf("冻结时 ExitCode 须 >0，得 %d", v.ExitCode)
	}
}
