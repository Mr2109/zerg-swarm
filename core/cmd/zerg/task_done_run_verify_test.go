package main

// task_done_run_verify_test.go —— `task done` 强锚**真校验**的四种判定（缺口 GAP-20261105-07）。
//
// 病根：此前「强锚」只比字符串（reading 里出现判据里的命令形片段就算强）⇒
// `zerg gap show GAP-x` 打印自身那一行、`zerg task done --help` 打印用法，都能冒充「跑过」。
//
// 四判（外加「跑不了」一档）· 每格都跑真二进制 + 临时账 + 死端口：
//
//	A 合法且真跑相符 ⇒ rc=0 · anchor=strong（证据落盘可查）；
//	B 申报 rc 与真跑 rc 不符 ⇒ rc=2 · evidence_run_rc_mismatch · 一字节未落账；
//	C reading 不在真跑输出里 ⇒ rc=2 · evidence_run_reading_mismatch · 一字节未落账；
//	D 禁止型证据（`gap show` 自身状态 / `--help` 存在性）⇒ rc=2 · evidence_weak_source；
//	E 跑不了 ⇒ 落账但**明说未强校验**、锚封顶 weak（申报不是强证据）。
//
// ★ 证据命令用白名单里的只读命令（`ls <件>` / `wc -l <件>`）—— 读数就是那个路径，逐字可复跑。

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// tdRunPath —— 同 tdRun，但把 PATH 钉成给定值（用来造「命令跑不起来」那一档）。
func tdRunPath(t *testing.T, dir, port, path string, args ...string) (int, string, string) {
	t.Helper()
	bin := tdBinary(t)
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(),
		"ZERG_STATE_DIR="+dir,
		"ZERG_PORT="+port,
		"ZERG_HOST=testhost",
		"PATH="+path,
	)
	var ob, eb strings.Builder
	cmd.Stdout = &ob
	cmd.Stderr = &eb
	err := cmd.Run()
	rc := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("跑不起 %s %v：%v", bin, args, err)
		}
		rc = ee.ExitCode()
	}
	return rc, ob.String(), eb.String()
}

// A —— 三格合法且真跑相符：anchor 必须是 strong（真跑是强锚唯一来路）。
func TestTaskDone_RunVerifiedStrong(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	w := tdWitness(t, dir)

	rc, out, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=ls "+w+" · rc=0 · reading="+w,
		"--confirm", "testhost", "--yes")
	if rc != 0 {
		t.Fatalf("真跑相符要 rc=0，得到 %d · stdout=%s · stderr=%s", rc, out, errOut)
	}
	if !strings.Contains(errOut, "校验档") || !strings.Contains(errOut, "强证据") {
		t.Errorf("成功路径要点名校验档与「强证据」：%s", errOut)
	}
	task := tdTask(t, tdRead(t, dir), "t-queued")
	ev, _ := task["done_evidence"].(map[string]any)
	if fmt.Sprint(ev["anchor"]) != "strong" {
		t.Errorf("真跑相符 ⇒ anchor 要 strong，得到 %q", fmt.Sprint(ev["anchor"]))
	}
	after, _ := ev["after"].(map[string]any)
	if fmt.Sprint(after["reading"]) != w {
		t.Errorf("after.reading 要逐字落盘，得到 %q", fmt.Sprint(after["reading"]))
	}
}

// B —— 申报 rc 与真跑不符：拒，判词点名 evidence_run_rc_mismatch，盘上一字节未改。
func TestTaskDone_RunRCMismatch(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	w := tdWitness(t, dir)
	before := tdSHA(t, dir)

	// rc 与 --expect 自洽（都是 1）⇒ 走到真跑那一关才露馅：真跑 `ls` 是 0。
	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=ls "+w+" · rc=1 · reading="+w,
		"--expect", "1", "--confirm", "testhost", "--yes")
	if rc != 2 {
		t.Fatalf("真跑 rc=0 ≠ 申报 rc=1 要 rc=2，得到 %d · stderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "evidence_run_rc_mismatch") || !strings.Contains(errOut, "真跑 rc=0") {
		t.Errorf("判词要点名 evidence_run_rc_mismatch 且报真跑退码：%s", errOut)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("真跑不符的路径**一字节都不许改账**")
	}
}

// C —— reading 不在真跑输出里：拒，判词点名 evidence_run_reading_mismatch。
func TestTaskDone_RunReadingMismatch(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	w := tdWitness(t, dir)
	before := tdSHA(t, dir)

	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=ls "+w+" · rc=0 · reading=t-queued 全部绿了",
		"--confirm", "testhost", "--yes")
	if rc != 2 {
		t.Fatalf("reading 不在输出里要 rc=2，得到 %d · stderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "evidence_run_reading_mismatch") {
		t.Errorf("判词要点名 evidence_run_reading_mismatch：%s", errOut)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("reading 不符的路径**一字节都不该改账**")
	}
}

// D —— 禁止型证据：`gap show` 自身状态 与 `--help` 存在性 都不得当强证据。
func TestTaskDone_WeakSourceRejected(t *testing.T) {
	for _, ev := range []string{
		"cmd=zerg gap show GAP-20261105-07 · rc=0 · reading=GAP-20261105-07 P1 open",
		"cmd=zerg task done --help · rc=0 · reading=t-queued 用法",
	} {
		dir, port := tdEnv(t)
		tdSeed(t, dir, tdQueuedLedger)
		before := tdSHA(t, dir)

		rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
			"--evidence", ev, "--confirm", "testhost", "--yes")
		if rc != 2 {
			t.Fatalf("禁止型证据要 rc=2，得到 %d · evidence=%s · stderr=%s", rc, ev, errOut)
		}
		if !strings.Contains(errOut, "evidence_weak_source") {
			t.Errorf("判词要点名 evidence_weak_source：%s", errOut)
		}
		if tdSHA(t, dir) != before {
			t.Errorf("弱证据被拒的路径**一字节都不许改账**（evidence=%s）", ev)
		}
	}
}

// E —— cmd 跑不了（PATH 上没这个命令）：落账但**明说未强校验**、锚封顶 weak。
func TestTaskDone_UnverifiedFallsBackToWeak(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)

	rc, out, errOut := tdRunPath(t, dir, port, dir, "task", "done", "t-queued",
		"--evidence", "cmd=zerg task show t-queued · rc=0 · reading=t-queued status=queued",
		"--expect", "0",
		"--confirm", "testhost", "--yes")
	if rc != 0 {
		t.Fatalf("跑不了的 cmd 走申报档应放行，得到 %d · stdout=%s · stderr=%s", rc, out, errOut)
	}
	if !strings.Contains(errOut, "未强校验") {
		t.Errorf("未真跑时必须明说「未强校验」：%s", errOut)
	}
	ev, _ := tdTask(t, tdRead(t, dir), "t-queued")["done_evidence"].(map[string]any)
	if fmt.Sprint(ev["anchor"]) != "weak" {
		t.Errorf("未真跑 ⇒ anchor 封顶 weak，得到 %q", fmt.Sprint(ev["anchor"]))
	}
}
