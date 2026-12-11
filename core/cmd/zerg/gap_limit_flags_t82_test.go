// gap_limit_flags_t82_test.go —— 池建议 `CAND-20261106-06`（task-1793972360351241000 · 片 sug-exec-02）
// 的**牙**：gap 族列表面统一补 `--limit <N>`（缺省 20 · 保尾砍头 · 0 = 不分页 · 与 `chat show --limit` 同口径）。
//
// 钉住的两格（抽两条新增 `--limit` 的命令各一枚）：
//
//	① `zerg gap hints --limit 2` ⇒ 人面**只回 2 条**，且是账内**最后两条**（保尾砍头 · 砍掉的是头）；
//	   不给 `--limit` ⇒ 缺省 20（25 条账只出最后 20 条，头 5 条被砍并自报）。
//	② `zerg gap idea ls --limit 2` ⇒ 池内**只回 2 条**，且是落池序最后两条。
//
// 负控：`--limit -1` ⇒ 用法错 2（✗ 静默回落成缺省 —— 「给了值」必须有个说法）。
// 全部合成盘面（`t.TempDir()` 当状态目录）：不碰真 `~/.zerg/state`、不碰仓内件（复用同族 `gapRun` /
// `gapEnv` / `gapTriageWriteLedger` / `gapPoolStatusEnv` 夹具）。
package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gapLimitRows —— 人面表里以「两空格 + 号」起的条目号（顺序 = 印出顺序）。
func gapLimitRows(out, prefix string) []string {
	ids := []string{}
	for _, ln := range strings.Split(out, "\n") {
		if strings.HasPrefix(ln, "  "+prefix) {
			ids = append(ids, strings.Fields(ln)[0])
		}
	}
	return ids
}

// gapLimitFixtureRec —— 一条**形状合法**的账行（只本件用：hints 面只读 id/state/repro/verify 四格，
// 其余按真源必填格补够 —— ✗ 借别家的夹具，免得两条单改一条夹具就互相绊）。
func gapLimitFixtureRec(id string) map[string]any {
	return map[string]any{
		"id": id, "fp": "fp-" + id, "symptom": "夹具症状（--limit 面）", "handmade": "夹具",
		"impact": "命令面", "prio": "P1", "state": "仍缺",
		"want_family": "gap", "want_action": "hints",
		"repro_cmd": "zerg gap hints", "verify_cmd": "zerg gap hints",
		"found_at": "2026-11-06T00:00:00+08:00", "unit": "core/cmd/zerg",
	}
}

// gapLimitWriteLedger —— 把账行按序写成合成真源（顺序 = 写入序，尾 = 最新）。
func gapLimitWriteLedger(t *testing.T, state string, recs []map[string]any) {
	t.Helper()
	var b strings.Builder
	for _, r := range recs {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("夹具行序列化失败：%v", err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(state, "zerg-cli-gaps.jsonl"), []byte(b.String()), 0o644); err != nil {
		t.Fatalf("写夹具账失败：%v", err)
	}
}

// ① `gap hints --limit 2` ⇒ 两条 · 且是账内最后两条（保尾砍头 = 砍头，不是砍尾）。
func TestGapHintsLimitKeepsTail(t *testing.T) {
	state, _, _ := gapEnv(t)
	recs := []map[string]any{}
	for i := 1; i <= 5; i++ {
		recs = append(recs, gapLimitFixtureRec(fmt.Sprintf("GAP-20261106-%02d", i)))
	}
	gapLimitWriteLedger(t, state, recs)

	rc, out, errb := gapRun(t, "gap", "hints", "--limit", "2")
	if rc != 0 {
		t.Fatalf("`gap hints --limit 2` 应 rc=0，得 %d（stderr=%q）", rc, errb)
	}
	got := gapLimitRows(out, "GAP-")
	if len(got) != 2 {
		t.Fatalf("`--limit 2` 应只回 2 条，实得 %d：%v", len(got), got)
	}
	if got[0] != "GAP-20261106-04" || got[1] != "GAP-20261106-05" {
		t.Fatalf("保尾砍头应留最后两条（04/05），实得 %v", got)
	}
	if !strings.Contains(errb, "砍掉前 3 条") {
		t.Fatalf("砍掉的条数必须自报（✗ 静默截断），stderr=%q", errb)
	}

	// 缺省 20：25 条账 ⇒ 只出最后 20 条（头 5 条被砍 · 自报）。
	for i := 6; i <= 25; i++ {
		recs = append(recs, gapLimitFixtureRec(fmt.Sprintf("GAP-20261106-%02d", i)))
	}
	gapLimitWriteLedger(t, state, recs)
	rc, out, errb = gapRun(t, "gap", "hints")
	if rc != 0 {
		t.Fatalf("`gap hints`（缺省）应 rc=0，得 %d（stderr=%q）", rc, errb)
	}
	if got := gapLimitRows(out, "GAP-"); len(got) != 20 || got[0] != "GAP-20261106-06" {
		t.Fatalf("缺省应只出最后 20 条（06…25），实得 %d 条 · 首条 %v", len(got), got)
	}

	// 负控：负数 ⇒ 用法错 2（不静默回落成缺省）。
	if rc, _, _ := gapRun(t, "gap", "hints", "--limit", "-1"); rc != 2 {
		t.Fatalf("`--limit -1` 应 rc=2（用法错），得 %d", rc)
	}
}

// ③ `gap assign ls --limit 2` ⇒ 只回两条 · 且是账内最后两条 `已派`（同一把 `--limit` 也把派单面收窄）。
func TestGapAssignLsLimitKeepsTail(t *testing.T) {
	state, _, _ := gapEnv(t)
	recs := []map[string]any{}
	for i := 1; i <= 5; i++ {
		r := gapLimitFixtureRec(fmt.Sprintf("GAP-20261106-%02d", i))
		r["state"] = "已派"
		r["notes"] = []string{fmt.Sprintf(
			"2026-11-06T0%d:00:00+08:00 · subagent:t82 · 派单登记 egg=E%02d · receipt=/tmp/r%02d.md · allow=无 · forbid=无 · occupies=无 · criterion=夹具判据 · deadline=2026-11-09T00:00:00+08:00",
			i, i, i)}
		recs = append(recs, r)
	}
	gapLimitWriteLedger(t, state, recs)

	rc, out, errb := gapRun(t, "gap", "assign", "ls", "--limit", "2")
	if rc != 0 {
		t.Fatalf("`gap assign ls --limit 2` 应 rc=0，得 %d（stderr=%q）", rc, errb)
	}
	got := gapLimitRows(out, "GAP-")
	if len(got) != 2 {
		t.Fatalf("`--limit 2` 应只回 2 条，实得 %d：%v", len(got), got)
	}
	if got[0] != "GAP-20261106-04" || got[1] != "GAP-20261106-05" {
		t.Fatalf("保尾砍头应留最后两条（04/05），实得 %v", got)
	}
	if !strings.Contains(errb, "砍掉前 3 条") {
		t.Fatalf("砍掉的条数必须自报（✗ 静默截断），stderr=%q", errb)
	}
}

// ② `gap idea ls --limit 2` ⇒ 池内只回两条 · 且是落池序最后两条。
func TestGapIdeaLsLimitKeepsTail(t *testing.T) {
	rows := []string{}
	for i := 1; i <= 5; i++ {
		rows = append(rows, gapPoolStatusRow(fmt.Sprintf("CAND-20261106-%02d", i), "pending"))
	}
	gapPoolStatusEnv(t, rows...)

	rc, out, errb := gapRun(t, "gap", "idea", "ls", "--limit", "2")
	if rc != 0 {
		t.Fatalf("`gap idea ls --limit 2` 应 rc=0，得 %d（stderr=%q）", rc, errb)
	}
	got := gapLimitRows(out, "CAND-")
	if len(got) != 2 {
		t.Fatalf("`--limit 2` 应只回 2 条，实得 %d：%v", len(got), got)
	}
	if got[0] != "CAND-20261106-04" || got[1] != "CAND-20261106-05" {
		t.Fatalf("保尾砍头应留最后两条（04/05），实得 %v", got)
	}
	if !strings.Contains(errb, "砍掉前 3 条") {
		t.Fatalf("砍掉的条数必须自报（✗ 静默截断），stderr=%q", errb)
	}

	// `--limit 0` = 不分页：5 条全出（本族既有口径，✗ 另造）。
	rc, out, errb = gapRun(t, "gap", "idea", "ls", "--limit", "0")
	if rc != 0 {
		t.Fatalf("`--limit 0` 应 rc=0，得 %d（stderr=%q）", rc, errb)
	}
	if got := gapLimitRows(out, "CAND-"); len(got) != 5 {
		t.Fatalf("`--limit 0` 应不分页（5 条），实得 %d：%v", len(got), got)
	}
}
