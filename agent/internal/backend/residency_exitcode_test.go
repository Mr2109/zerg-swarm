// residency_exitcode_test.go — 06-01（2026-12-07）：驻留事件必须能落**真实退码**。
//
// 病：rc=0 正常退出与崩溃都只记 `process_vanished`，事后无法区分（用户口径：治本）。
// 修：回收者的退码经 `Manager.exitCodes` 传给巡检，写进事件行 `exit_code`。
//
// 负控（父代）：把 residencyEvent.ExitCode 的 `json:"exit_code,omitempty"` 删掉（不落盘）⇒ 本测试必红。
package backend

import (
	"strings"
	"testing"
	"time"
)

func TestResidencyEventLineCarriesExitCode(t *testing.T) {
	zero := 0
	rec := ResidencyRecord{
		EggID: "egg-a", Model: "qwen4-35b", PID: 4321, Port: 9400,
		State: ResidencyStateVanished, ExitCode: &zero,
	}
	line := ResidencyEventLine(rec, ResidencyReasonProcessVanished, "test", time.Unix(0, 0))
	if !strings.Contains(line, `"exit_code":0`) {
		t.Fatalf("rc=0 必须原样落盘（否则与崩溃无法区分）：%s", line)
	}

	seven := 7
	rec.ExitCode = &seven
	line = ResidencyEventLine(rec, ResidencyReasonProcessVanished, "test", time.Unix(0, 0))
	if !strings.Contains(line, `"exit_code":7`) {
		t.Fatalf("rc=7 必须原样落盘：%s", line)
	}
}

func TestResidencyEventLineOmitsUnknownExitCode(t *testing.T) {
	rec := ResidencyRecord{EggID: "egg-a", Model: "m", PID: 1, State: ResidencyStateVanished}
	line := ResidencyEventLine(rec, ResidencyReasonProcessVanished, "test", time.Unix(0, 0))
	if strings.Contains(line, "exit_code") {
		t.Fatalf("拿不到退码时不该编一个 0（应整格缺席）：%s", line)
	}
}
