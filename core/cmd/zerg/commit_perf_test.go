// commit_perf_test.go —— T-06 判据：提交性能台账（`<状态目录>/commit-perf.jsonl`）。
//
// 三条判据（缺一即红）：
//
//	① 连跑 3 笔 ⇒ 台账真多 3 行，且每行 `at · head · files · gate_mode · gate_rc · gate_seconds ·
//	   total_seconds` 七格齐全、取值自洽（head 非空 / files = 本笔件数 / gate_rc = 0 / 秒数 ≥ 0）；
//	② 能**直接从台账**算中位数（排序后取中位 ⇒ 不需要翻任何日志目录）；
//	③ 台账**写不下去**（只读状态目录）⇒ 提交照旧落地（rc=0），只在 stderr 出声 ——
//	   性能记录是记账面，**不许**反过来改判决/退码。
//
// 为什么用合成仓（`fakeGateRepo`）：判据要真跑 `repo commit`，但一个字节都不许碰真仓/真账
// —— 与 `repo_commit_tier_test.go` 同一套夹具（假门件 + `ZERG_REPO`/`ZERG_STATE_DIR` 指到仓外临时）。
package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// commitPerfLines —— 读台账（一行一 JSON）；读不到 ⇒ nil。
func commitPerfLines(t *testing.T, stateDir string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(stateDir, "commit-perf.jsonl"))
	if err != nil {
		return nil
	}
	out := []map[string]any{}
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("台账里有读不成 JSON 的行：%q", ln)
		}
		out = append(out, m)
	}
	return out
}

// installPerfFakeGate —— 把夹具的假门件换成**答得出机读步表**的那一版（`--list --json --fast`）。
//
// 为什么必须换：`repo commit` 开局要现读「提交档必需集」（`gateFastBlockingSteps`，fail-closed：
// 读不回 ⇒ rc=8）。`fakeGateRepo` 原来那份只答人面 `--list`，够用于带 `--allow-stale-gates` 的用例；
// 本判据要跑**不带跳道**的提交（写失败用例里状态目录只读 ⇒ 跳道留痕也写不下去），故补机读面。
func installPerfFakeGate(t *testing.T, root, gateRC string) {
	t.Helper()
	gate := "#!/usr/bin/env bash\n" +
		"if [ \"${1:-}\" = \"--list\" ]; then\n" +
		"  printf '{\"count\":1,\"steps\":[{\"name\":\"core: go vet ./cmd/zerg\",\"scope\":\"core\",\"mode\":\"rc\",\"fast\":true}]}\\n'\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit " + gateRC + "\n"
	if err := os.WriteFile(filepath.Join(root, "scripts", "gates", "precommit-gates.sh"), []byte(gate), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestCommitPerfThreeCommitsFieldsCompleteAndMedian(t *testing.T) {
	root := fakeGateRepo(t, "0")
	installPerfFakeGate(t, root, "0")
	stateDir := os.Getenv("ZERG_STATE_DIR")
	if stateDir == "" {
		t.Fatal("夹具没设 ZERG_STATE_DIR（本判据要读那里的台账）")
	}
	want := []string{"at", "head", "files", "gate_mode", "gate_rc", "gate_seconds", "total_seconds"}
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("perf-%d.txt", i)
		if err := os.WriteFile(filepath.Join(root, name), []byte(fmt.Sprintf("perf %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		var out, errb strings.Builder
		rc := zerg.RunForTest([]string{"repo", "commit", "--message", fmt.Sprintf("T-06 判据 第%d笔", i+1),
			"--file", name, "--yes"}, &out, &errb)
		if rc != 0 {
			t.Fatalf("第%d笔提交应落地，实测 rc=%d · stderr=%s", i+1, rc, errb.String())
		}
	}
	lines := commitPerfLines(t, stateDir)
	if len(lines) != 3 {
		t.Fatalf("连跑 3 笔后台账应有 3 行，实测 %d 行", len(lines))
	}
	totals := make([]float64, 0, len(lines))
	for i, ln := range lines {
		for _, k := range want {
			if _, ok := ln[k]; !ok {
				t.Fatalf("第%d行缺 `%s` 格：%v", i+1, k, ln)
			}
		}
		if h, _ := ln["head"].(string); h == "" {
			t.Errorf("第%d行 head 为空", i+1)
		}
		if f, _ := ln["files"].(float64); int(f) != 1 {
			t.Errorf("第%d行 files = %v（本笔 1 件）", i+1, ln["files"])
		}
		if gm, _ := ln["gate_mode"].(string); gm != "复用" && gm != "现跑" {
			t.Errorf("第%d行 gate_mode = %v（只许 `复用`/`现跑`）", i+1, ln["gate_mode"])
		}
		if rcv, _ := ln["gate_rc"].(float64); rcv != 0 {
			t.Errorf("第%d行 gate_rc = %v（本笔 rc=0 才落地）", i+1, ln["gate_rc"])
		}
		gs, ok := ln["gate_seconds"].(float64)
		if !ok || gs < 0 {
			t.Errorf("第%d行 gate_seconds = %v（要 ≥ 0 的秒数）", i+1, ln["gate_seconds"])
		}
		ts, ok := ln["total_seconds"].(float64)
		if !ok || ts < 0 {
			t.Errorf("第%d行 total_seconds = %v（要 ≥ 0 的秒数）", i+1, ln["total_seconds"])
		}
		if ts < gs {
			t.Errorf("第%d行 total_seconds(%v) < gate_seconds(%v) —— 门禁段不可能比整笔还长", i+1, ts, gs)
		}
		totals = append(totals, ts)
	}
	// ② 直接从台账算中位数（3 笔 ⇒ 排序后第 2 个）
	sort.Float64s(totals)
	median := totals[len(totals)/2]
	if median < totals[0] || median > totals[len(totals)-1] {
		t.Fatalf("中位数算不出来：%v", totals)
	}
	t.Logf("3 笔 total_seconds=%v ⇒ 中位数=%.3fs", totals, median)
}

func TestCommitPerfWriteFailureKeepsCommitRC(t *testing.T) {
	root := fakeGateRepo(t, "0")
	installPerfFakeGate(t, root, "0")
	stateDir := os.Getenv("ZERG_STATE_DIR")
	ro := filepath.Join(stateDir, "readonly")
	if err := os.MkdirAll(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	// 目录自读起就不可写（属主去掉 w 位）⇒ 台账 OpenFile(O_APPEND) 必失败。
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
	t.Setenv("ZERG_STATE_DIR", ro)
	name := "perf-ro.txt"
	if err := os.WriteFile(filepath.Join(root, name), []byte("ro\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	rc := zerg.RunForTest([]string{"repo", "commit", "--message", "T-06 写失败不影响退码", "--file", name, "--yes"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("台账写不下去不许改退码：实测 rc=%d（要 0）· stderr=%s", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "提交性能台账落不下") {
		t.Errorf("写失败必须出声（stderr 含「提交性能台账落不下」），实测 stderr=%s", errb.String())
	}
	if _, err := os.Stat(filepath.Join(ro, "commit-perf.jsonl")); err == nil {
		t.Errorf("只读目录里不该出现台账件")
	}
}
