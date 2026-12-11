package main

// plan_run_timeout_test.go —— 缺口（2026-12-09）：plan 每步执行器无超时，`check_cmd` 卡死＝整条计划永不返回。
// 判据：卡住的步必须在墙钟内被杀掉并返回专属退码 124（不是 0、不是 127）。

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func TestPlanRunExecShellTimeoutKillsHangingStep(t *testing.T) {
	start := time.Now()
	rc := planRunExecShellTimeout("sleep 30", 300*time.Millisecond, io.Discard, io.Discard)
	elapsed := time.Since(start)

	if rc != planRunExitTimeout {
		t.Fatalf("卡死步应返 %d（超时），实得 %d", planRunExitTimeout, rc)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("超时未生效：实际用了 %s", elapsed)
	}
}

func TestPlanRunExecShellTimeoutNormalStepUnaffected(t *testing.T) {
	var out bytes.Buffer
	rc := planRunExecShellTimeout("echo hi", 5*time.Second, &out, io.Discard)
	if rc != exitOK {
		t.Fatalf("正常步应 rc=0，实得 %d", rc)
	}
	if out.String() != "hi\n" {
		t.Fatalf("stdout 未直通：%q", out.String())
	}
}

func TestPlanRunExecShellTimeoutKeepsExitCode(t *testing.T) {
	rc := planRunExecShellTimeout("exit 3", 5*time.Second, io.Discard, io.Discard)
	if rc != 3 {
		t.Fatalf("子进程退码应原样透传 3，实得 %d", rc)
	}
}
