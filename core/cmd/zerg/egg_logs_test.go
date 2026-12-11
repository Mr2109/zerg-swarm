// egg_logs_test.go —— `zerg egg logs`（承接 `Q-192`）的契约测试。
//
// 四判据（都用合成主控，不碰真机）：
//
//	① 正控：名册里有这台机 + 日志面有这枚卵的行 ⇒ rc=0，且**只**出点名这枚卵的行
//	   （同一台机上 `model` 空的 / 别家模型的行**不许**混进来）。
//	② `--tail N` 只留最后 N 行（N=1 ⇒ 只要最后那行）。
//	③ 负控·机器不在册 ⇒ rc=8（不给结论；✗ 不拿「日志面空集」冒充「机器不存在」）。
//	④ 负控·用法错 ⇒ rc=2（缺卵 id / `--tail` 不是正整数）。
package main_test

import (
	"strings"
	"testing"
)

// eggLogsFleetJSON —— 合成名册：两台机，Egg-A 在 ms01，Egg-B 在 ms02。
const eggLogsFleetJSON = `{"count":2,"models":[
 {"id":"Egg-A","host":"ms01","backend":"llama-server","mem_gb":6},
 {"id":"Egg-B","host":"ms02","backend":"llama-server","mem_gb":7}]}`

// eggLogsQueryJSON —— 合成日志面（ms01）：三行里只有两行点名 Egg-A，
// 中间那行 `model` 为空（属于整机、不属任何一枚卵）。
const eggLogsQueryJSON = `[
 {"ts":"2026-11-05T01:00:00Z","level":"info","machine":"ms01","component":"egg","model":"Egg-A","request_id":"r1","message":"loaded"},
 {"ts":"2026-11-05T01:00:01Z","level":"warn","machine":"ms01","component":"fleet","model":"","request_id":"r2","message":"heartbeat"},
 {"ts":"2026-11-05T01:00:02Z","level":"error","machine":"ms01","component":"egg","model":"Egg-A","request_id":"r3","message":"oom"}]`

// TestEggLogsCmdOnlyRowsNamingTheEgg —— 判据①：rc=0 + 归属筛选（`model` 格是唯一口径）。
func TestEggLogsCmdOnlyRowsNamingTheEgg(t *testing.T) {
	srv := newSyntheticMaster(t, map[string]string{
		"/api/fleet/models":     eggLogsFleetJSON,
		"/api/fleet/logs/query": eggLogsQueryJSON,
	})
	defer srv.Close()

	rc, out, errs := runEggCmd(t, "egg", "logs", "Egg-A@ms01")
	if rc != 0 {
		t.Fatalf("`egg logs Egg-A@ms01` 退码 %d（要 0）· stderr=%s", rc, errs)
	}
	for _, want := range []string{"loaded", "oom"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout 缺这枚卵的行 %q：\n%s", want, out)
		}
	}
	if strings.Contains(out, "heartbeat") {
		t.Errorf("stdout 混进了 `model` 为空的行（它不属任何一枚卵）：\n%s", out)
	}
	if !strings.Contains(errs, "命中 2 行") {
		t.Errorf("stderr 没报命中行数（要 2）：%s", errs)
	}
}

// TestEggLogsCmdTailKeepsLast —— 判据②：`--tail 1` 只留最后一行。
func TestEggLogsCmdTailKeepsLast(t *testing.T) {
	srv := newSyntheticMaster(t, map[string]string{
		"/api/fleet/models":     eggLogsFleetJSON,
		"/api/fleet/logs/query": eggLogsQueryJSON,
	})
	defer srv.Close()

	rc, out, errs := runEggCmd(t, "egg", "logs", "Egg-A@ms01", "--tail", "1")
	if rc != 0 {
		t.Fatalf("`egg logs --tail 1` 退码 %d（要 0）· stderr=%s", rc, errs)
	}
	if !strings.Contains(out, "oom") {
		t.Errorf("`--tail 1` 要留最后一行（oom）：\n%s", out)
	}
	if strings.Contains(out, "loaded") {
		t.Errorf("`--tail 1` 还留了更早的行（loaded）：\n%s", out)
	}
}

// TestEggLogsCmdMachineNotInRosterRc8 —— 判据③：机器不在名册 ⇒ 8，且 stdout 一个字不出。
func TestEggLogsCmdMachineNotInRosterRc8(t *testing.T) {
	srv := newSyntheticMaster(t, map[string]string{
		"/api/fleet/models":     eggLogsFleetJSON,
		"/api/fleet/logs/query": eggLogsQueryJSON,
	})
	defer srv.Close()

	rc, out, errs := runEggCmd(t, "egg", "logs", "Egg-A@no-such-machine")
	if rc != 8 {
		t.Fatalf("机器不在名册要退 8（不拿空集冒充结论），实得 %d · stderr=%s", rc, errs)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("退 8 时 stdout 要空：%q", out)
	}
	if !strings.Contains(errs, "不在卵名册") {
		t.Errorf("stderr 要点名「不在卵名册」：%s", errs)
	}
}

// TestEggLogsCmdUsageRc2 —— 判据④：用法错一律 2（缺卵 id / `--tail` 不是正整数）。
func TestEggLogsCmdUsageRc2(t *testing.T) {
	cases := [][]string{
		{"egg", "logs"},
		{"egg", "logs", "Egg-A", "--machine", "ms01", "--tail", "0"},
		{"egg", "logs", "Egg-A", "--machine", "ms01", "--tail", "x"},
	}
	for _, argv := range cases {
		rc, out, errs := runEggCmd(t, argv...)
		if rc != 2 {
			t.Errorf("%v 退码 %d（要 2）· stderr=%s", argv, rc, errs)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%v 用法错时 stdout 要空：%q", argv, out)
		}
	}
}
