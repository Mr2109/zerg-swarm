// cli_gate_results_test.go —— `zerg gate results --last [--json]` 的判据（缺口 `Q-111` / `B-8`）。
//
// 为什么落在这里（不是真二进制那一层）：本批**不重建 `bin/`**（换件要另走七步）⇒ 新面的棘轮
// 必须落进程内 `RunForTest`（读的是**当前源码**）。
//
// 钉住六件（全走**合成趟** —— 不碰真门禁产物、不跑任何步骤）：
//
//	① 人面四数 + 步数 + 总退码（口径逐字对齐脚本 `_exit_rc`）· 非 PASS 逐条带日志路径；
//	② `--json` 六键包封 + `items` 逐条含步名/状态/退码/耗时/日志路径 —— 且**逐条值不同**
//	   （负控：专治 `help export --json` 那种「一坨同一个值」）；
//	③ 总退码三档：有 FAIL ⇒ 1 · 只有 BLOCKED ⇒ 2 · 全 PASS ⇒ 0（与脚本 `_exit_rc` 同一条）；
//	④ 三态齐：能（0）· 不给结论（8：读不到/空表）· 错（2：两个来源 / 字段表外 / 多余位置参数）；
//	⑤ 结果表里有**认不出状态**的行 ⇒ 退 1 + `warnings` 非空（判不出不许当绿）；
//	⑥ **只读**：跑前/跑后整个趟目录逐件 `sha256` + 清单逐字相同（不删不改任何日志）。
package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// gateResultsTSVName —— 结果表文件名（逐字取自脚本 `results=${outdir}/results.tsv`）。
const gateResultsTSVName = "results.tsv"

// writeGateRun —— 造一趟合成产物：`results.tsv` 逐行照脚本 `run_step` 的落盘式
// （`状态 \t 步名 \t rc \t 耗时 \t 日志路径`）+ 每行一个真日志文件。
func writeGateRun(t *testing.T, rows [][5]string) string {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	for i, r := range rows {
		log := filepath.Join(dir, fmt.Sprintf("%02d-step%d.log", i, i))
		if err := os.WriteFile(log, []byte("合成日志 "+r[0]+" "+r[1]+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", r[0], r[1], r[2], r[3], log)
	}
	if err := os.WriteFile(filepath.Join(dir, gateResultsTSVName), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// resultsRepo —— `gate` 族任何一条动作都要的最小仓（族规：门禁最小入口缺席即硬错 ——
// 只读动作也不放松这一条：`gate results` 照样要看到 `scripts/gates/precommit-gates.sh`）。
func resultsRepo(t *testing.T) string {
	t.Helper()
	return syntheticRepo(t, showGateScript)
}

var gateRunFourStatus = [][5]string{
	{"PASS", "gofmt -l core", "0", "0s", ""},
	{"PASS", "core: go vet ./...", "0", "3s", ""},
	{"FAIL", "core: go test ./... -count=1", "1", "42s", ""},
	{"BLOCKED", "docs: meta --scope formal", "2", "0s", ""},
	{"REPORT", "docs: 悬空引用", "1", "1s", ""},
}

// ① 人面：四数 + 步数 + 总退码 + 非 PASS 逐条（日志路径可点）。
func TestGateResultsHumanFourNumbers(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", dir)
	if rc != 0 {
		t.Fatalf("读通那一趟 ⇒ 退 0（那一趟自身的红绿在数据里，不在本命令退码里），得到 %d · stderr=%s", rc, errb)
	}
	want := []string{"状态计数：PASS 2", "FAIL 1", "BLOCKED(不给结论) 1", "REPORT(只报告) 1", "步数 5", "总退码 1"}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("人面缺 %q：\n%s", w, out)
		}
	}
	if !strings.Contains(out, "core: go test ./... -count=1") || !strings.Contains(out, dir) {
		t.Errorf("非 PASS 逐条要给步名与日志路径：\n%s", out)
	}
}

// ② `--json`：六键 + `items` 逐条五格 + **逐条值不同**（负控）。
func TestGateResultsJSONItemsArePerStep(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", dir, "--json", "step,status,rc,secs,log")
	if rc != 0 {
		t.Fatalf("退 0，得到 %d · stderr=%s", rc, errb)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("不是对象：%v · %q", err, out)
	}
	for _, k := range []string{"schema", "kind", "items", "meta", "warnings", "truncated"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("包封缺键 %q", k)
		}
	}
	var kind string
	_ = json.Unmarshal(doc["kind"], &kind)
	if kind != "GateResults" {
		t.Errorf("kind = %q（要 GateResults）", kind)
	}
	items := envelopeItems(t, out)
	if len(items) != 5 {
		t.Fatalf("items 要 5 条（一步一条），得到 %d：%s", len(items), out)
	}
	// 逐条五格齐 + 值取自各自那一行。
	seen := map[string]bool{}
	for i, it := range items {
		for _, k := range []string{"step", "status", "rc", "secs", "log"} {
			if _, ok := it[k]; !ok {
				t.Errorf("items[%d] 缺 %q 格（要逐条含步名/状态/退码/日志路径）：%+v", i, k, it)
			}
		}
		if !strings.HasPrefix(it["log"], dir) {
			t.Errorf("items[%d].log 要指向那一趟目录里的日志：%+v", i, it)
		}
		seen[it["step"]+"|"+it["status"]+"|"+it["rc"]] = true
	}
	if len(seen) < 4 {
		t.Errorf("items 出现「一坨同一个值」的迹象（只有 %d 种 step/status/rc 组合）—— 那是 `help export --json` 的病：%s", len(seen), out)
	}
	logs := map[string]bool{}
	for _, it := range items {
		logs[it["log"]] = true
	}
	// ★ ② 冻结下限 = 5（棘轮 · 只许增不许减）：夹具五步 ⇒ items 现读 5（上面已钉 == 5）
	//   —— 结构静默变小（抽到的条目 < 5）⇒ 本格判红，✗ 不许静默绿。
	grN := len(items)
	if grN < 5 {
		t.Fatalf("② 冻结下限 5 被破：`items` 只抽到 %d 条（棘轮 · 只许增不许减）", grN)
	}
	if len(logs) != len(items) {
		t.Errorf("items 的日志路径要逐条不同（%d 条 / %d 个），得到 %v", len(items), len(logs), logs)
	}
	// meta 四数 —— 与 `_exit_rc` 同一条口径重算出来的那一份。
	var meta map[string]any
	if err := json.Unmarshal(doc["meta"], &meta); err != nil {
		t.Fatalf("meta 解不动：%v", err)
	}
	for k, want := range map[string]float64{"steps": 5, "pass": 2, "fail": 1, "blocked": 1, "report": 1, "exit_code": 1} {
		if meta[k] != want {
			t.Errorf("meta.%s = %v（要 %v）", k, meta[k], want)
		}
	}
}

// ② 子集投影：点几格给几格。
func TestGateResultsJSONSubsetProjects(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	_, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", dir, "--json", "status,log")
	items := envelopeItems(t, out)
	if len(items) == 0 {
		t.Fatalf("要非空 items · stderr=%s", errb)
	}
	for i, it := range items {
		if len(it) != 2 || it["status"] == "" || it["log"] == "" {
			t.Errorf("items[%d] = %+v（要只有 status/log 两格）", i, it)
		}
	}
	// 不给字段 ⇒ 闭集全量（与 K2 通例不同之处：文件头写了理由）。
	_, outAll, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", dir, "--json")
	all := envelopeItems(t, outAll)
	// ★ 2026-09-29 随动（门新鲜度闸 `GAP-20260928-194`）：字段表从五格续到**七格**
	//   （步名/状态/退码/耗时/日志 + 跑级 `worktree_fp`/`head`）。
	// ★ 2026-10-12 随动（缺口 `GAP-20260927-286`）：再续**两格逐规则读数** `per_rule`/`examples`
	//   （取自那一行点名的日志件 · 0 新运行）⇒ 不给字段那一档出的是**九格**。
	if len(all) == 0 || len(all[0]) != 9 {
		t.Fatalf("`--json` 不给字段 ⇒ 出全部九格（步名/状态/退码/耗时/日志 + 跑级 worktree_fp/head + per_rule/examples），得到 %+v", all)
	}
}

// ③ 总退码三档：口径与脚本 `_exit_rc` 逐字对齐。
func TestGateResultsExitCodeMirrorsScriptRule(t *testing.T) {
	cases := []struct {
		name string
		rows [][5]string
		want int
	}{
		{"有 FAIL ⇒ 1", [][5]string{{"PASS", "a", "0", "0s", ""}, {"FAIL", "b", "1", "1s", ""}, {"BLOCKED", "c", "2", "0s", ""}}, 1},
		{"只有 BLOCKED ⇒ 2", [][5]string{{"PASS", "a", "0", "0s", ""}, {"BLOCKED", "c", "2", "0s", ""}, {"REPORT", "d", "1", "1s", ""}}, 2},
		{"全 PASS（REPORT 不算）⇒ 0", [][5]string{{"PASS", "a", "0", "0s", ""}, {"REPORT", "d", "1", "1s", ""}}, 0},
	}
	for _, c := range cases {
		dir := writeGateRun(t, c.rows)
		rc, out, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", dir)
		if rc != 0 {
			t.Fatalf("%s：读通就该退 0，得到 %d", c.name, rc)
		}
		if !strings.Contains(out, fmt.Sprintf("总退码 %d", c.want)) {
			t.Errorf("%s：人面要印「总退码 %d」：\n%s", c.name, c.want, out)
		}
	}
}

// ④ 三态 + ⑤ 认不出状态。
func TestGateResultsStatesAndUnknownStatus(t *testing.T) {
	// 能（0）已在上面几件里；这里是「不给结论」与「错」两档。
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", "/nonexistent-zerg-zz")
	if rc != 8 || !strings.Contains(errb, "不给结论") {
		t.Errorf("读不到那一趟 ⇒ 退 8 + 明说「不给结论」，得到 %d · stderr=%q", rc, errb)
	}
	if out != "" {
		t.Errorf("人面那一档失败时 stdout 不许出半份（四数一个都没数出来）：%q", out)
	}
	// 同一档给 `--json`：包封里 `error.kind` 要是 blocked（`8` 的 kind 唯一）。
	_, jout, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", "/nonexistent-zerg-zz", "--json", "step")
	if !strings.Contains(jout, "\"kind\":\"blocked\"") || !strings.Contains(jout, "\"exit_code\":8") {
		t.Errorf("不给结论那一档的 error 块要是 kind=blocked · exit_code=8：%q", jout)
	}
	// 空表 ⇒ 8。
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, gateResultsTSVName), []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc, _, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", empty); rc != 8 {
		t.Errorf("空表 ⇒ 退 8（空转不是绿），得到 %d", rc)
	}
	// 错（2）：两个来源 / 字段表外 / 多余位置参数。
	dir := writeGateRun(t, gateRunFourStatus)
	if rc, _, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--last", "--dir", dir); rc != 2 || !strings.Contains(errb, "两个来源") {
		t.Errorf("`--last` 与 `--dir` 同给 ⇒ 2 + 明说「两个来源」，得到 %d · stderr=%q", rc, errb)
	}
	if rc, _, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", dir, "--json", "nosuchfield-zz"); rc != 2 || !strings.Contains(errb, "step,status,rc,secs,log") {
		t.Errorf("字段表外 ⇒ 2 + stderr 列字段表，得到 %d · stderr=%q", rc, errb)
	}
	if rc, _, errb := runZergRepo(t, resultsRepo(t), "gate", "results", dir); rc != 2 || !strings.Contains(errb, "不收位置参数") {
		t.Errorf("多余位置参数 ⇒ 2，得到 %d · stderr=%q", rc, errb)
	}
	// ⑤ 认不出状态 ⇒ 退 1 + `warnings` 非空 + 那几行不进计数。
	bad := writeGateRun(t, [][5]string{{"PASS", "a", "0", "0s", ""}})
	f, err := os.OpenFile(filepath.Join(bad, gateResultsTSVName), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("WAT\t怪状态步\t7\t0s\t/tmp/nope.log\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	rc2, out2, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", bad)
	if rc2 != 1 {
		t.Errorf("认不出状态的行 ⇒ 退 1（判不出不许当绿），得到 %d", rc2)
	}
	if !strings.Contains(out2, "状态计数：PASS 1") {
		t.Errorf("认得的那一行仍要计数：%q", out2)
	}
	_, jout2, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--dir", bad, "--json", "step,status")
	var env struct {
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(jout2), &env); err != nil {
		t.Fatalf("解不动：%v · %q", err, jout2)
	}
	if len(env.Warnings) == 0 {
		t.Errorf("认不出状态必须进 warnings（不许静默吞掉）：%q", jout2)
	}
}

// ⑥ `--last`：取 `<TMPDIR>` 下 `zerg-gates-*` 里 `results.tsv` 最新的一趟；没有结果表的不算候选。
func TestGateResultsLastPicksNewest(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("ZERG_GATE_RUN_ROOTS", "")           // 隔离：只扫本用例这一根，别去碰真机 /var/folders（GAP-20261004-05）
	t.Setenv("ZERG_GATE_LANE_ROOTS", t.TempDir()) // 隔离车道面（2026-11-05：默认面已含 lanes/*/tmp）
	old := filepath.Join(base, "zerg-gates-20260101-000000")
	uns := filepath.Join(base, "zerg-gates-20260202-000000") // 没有 results.tsv ⇒ 不是「一趟」
	newer := filepath.Join(base, "zerg-gates-20260303-000000")
	other := filepath.Join(base, "not-a-run") // 前缀不对 ⇒ 不扫
	for _, d := range []string{old, uns, newer, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTSV := func(dir, status string) {
		if err := os.WriteFile(filepath.Join(dir, gateResultsTSVName),
			[]byte(status+"\t"+filepath.Base(dir)+"\t0\t0s\t/tmp/x.log\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTSV(old, "PASS")
	writeTSV(newer, "FAIL")
	writeTSV(other, "PASS")
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--last")
	if rc != 0 {
		t.Fatalf("`--last` ⇒ 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "zerg-gates-20260303-000000") {
		t.Errorf("`--last` 要取最新那一趟（20260303）：\n%s", out)
	}
	if !strings.Contains(out, "FAIL 1") {
		t.Errorf("取到的应当是那份 FAIL 的：\n%s", out)
	}
	// 显式不给旗标 = 默认也取最近一趟（`--last` 是显式化的默认档）。
	if _, out2, _ := runZergRepo(t, resultsRepo(t), "gate", "results"); !strings.Contains(out2, "zerg-gates-20260303-000000") {
		t.Errorf("不给旗标也要取最近一趟：\n%s", out2)
	}
	// 一枚候选都没有 ⇒ 8（没回执不是绿）。
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(newer); err != nil {
		t.Fatal(err)
	}
	if rc, _, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--last"); rc != 8 || !strings.Contains(errb, "读不到那一趟") {
		t.Errorf("本机没有现成产物 ⇒ 8 + 明说读不到，得到 %d · stderr=%q", rc, errb)
	}
}

// ── D05（2026-11-06）：已完成 / 未完成步数拆分 ────────────────────────────────────────────────
//
// 病灶：只说「步数 N」（= 那一趟记了几行）⇒ 全跑完与「只跑 1 步就收工」在人面上长得一样。
// 三格判据（都走合成趟 · 不跑任何门）：
//
//	① 全跑完：步表 3 步全在结果表里 ⇒ `已完成 3 / 总 3 步` · `未完成 0 步` · 不列步名；
//	   `--json` 的 `steps_missing` 是**空数组**（✗ 不是 null、✗ 不是字段缺席）；
//	② 部分跑完：只记到 2 步 ⇒ `已完成 2 / 总 3 步` · `未完成 1 步` ＋ **逐条列步名**，
//	   且列的是**没跑的那一步**（负控：列错成跑过的步 ⇒ 红）；
//	③ 空跑次（没有 results.tsv）：仍 rc=8、stdout 一字不出 —— ✗ 不吐「已完成 0 / 总 3」那种
//	   看着像「全跑完」的假数（「没回执」不是绿）。
//
// ★ 步表真源 = `bash <脚本> --list --json`（与 `gate ls` 同一枚机读面）⇒ 夹具脚本必须给机读面。
const gateResultsStepsScript = `case "${1:-}" in
  --list)
    if [ "${2:-}" = "--json" ]; then
      printf '{"count":3,"gates_total":3,"steps":[{"scope":"go","mode":"rc","name":"go vet ./...","kind":"","fast":true},{"scope":"go","mode":"rc","name":"go test ./cmd","kind":"","fast":false},{"scope":"docs","mode":"tri","name":"docs: 术语","kind":"","fast":true}]}\n'
      exit 0
    fi
    printf '── 步骤清单（scope 模式 名称）──\n'
    echo "共 3 步"
    exit 0 ;;
esac
printf '✗ 未知参数: %s\n' "${1:-}" >&2
exit 2
`

// gateResultsMeta —— `--json` 的 `meta` 三格（D05）。指针用来分辨「字段缺席」与「值为 0」。
type gateResultsMeta struct {
	Meta struct {
		StepsTotal        *int     `json:"steps_total"`
		StepsDone         *int     `json:"steps_done"`
		StepsMissingCount *int     `json:"steps_missing_count"`
		StepsMissing      []string `json:"steps_missing"`
	} `json:"meta"`
}

func gateResultsStepsMeta(t *testing.T, jout string) gateResultsMeta {
	t.Helper()
	var doc gateResultsMeta
	if err := json.Unmarshal([]byte(jout), &doc); err != nil {
		t.Fatalf("`--json` 解不动：%v · %q", err, jout)
	}
	if doc.Meta.StepsTotal == nil || doc.Meta.StepsDone == nil || doc.Meta.StepsMissingCount == nil {
		t.Fatalf("`--json` 缺 `steps_total` / `steps_done` / `steps_missing_count`（D05 四格必须恒有值）：%q", jout)
	}
	if doc.Meta.StepsMissing == nil {
		t.Fatalf("`steps_missing` 要是**数组**（空 ⇒ `[]`，✗ null / ✗ 缺席）：%q", jout)
	}
	if *doc.Meta.StepsMissingCount != len(doc.Meta.StepsMissing) {
		t.Fatalf("`steps_missing_count`=%d 与 `steps_missing` 实有 %d 条对不上：%q",
			*doc.Meta.StepsMissingCount, len(doc.Meta.StepsMissing), jout)
	}
	return doc
}

var gateRunThreeSteps = [][5]string{
	{"PASS", "go vet ./...", "0", "1s", ""},
	{"PASS", "go test ./cmd", "0", "9s", ""},
	{"PASS", "docs: 术语", "0", "0s", ""},
}

// ① 全跑完：3/3，未完成 0，不列步名。
func TestGateResultsStepsAllDone(t *testing.T) {
	dir := writeGateRun(t, gateRunThreeSteps)
	root := syntheticRepo(t, gateResultsStepsScript)
	rc, out, errb := runZergRepo(t, root, "gate", "results", "--dir", dir)
	if rc != 0 {
		t.Fatalf("读通 ⇒ 0，得到 %d · stderr=%s", rc, errb)
	}
	for _, w := range []string{"已完成 3 / 总 3 步", "未完成 0 步"} {
		if !strings.Contains(out, w) {
			t.Errorf("人面缺 %q：\n%s", w, out)
		}
	}
	if strings.Contains(out, "未完成步名") {
		t.Errorf("全跑完不许列未完成步名：\n%s", out)
	}
	_, jout, _ := runZergRepo(t, root, "gate", "results", "--dir", dir, "--json", "step")
	m := gateResultsStepsMeta(t, jout)
	if *m.Meta.StepsTotal != 3 || *m.Meta.StepsDone != 3 || len(m.Meta.StepsMissing) != 0 {
		t.Errorf("全跑完：要 steps_total=3 · steps_done=3 · steps_missing=[]，得到 total=%d done=%d missing=%v",
			*m.Meta.StepsTotal, *m.Meta.StepsDone, m.Meta.StepsMissing)
	}
	if !strings.Contains(jout, `"steps_missing":[]`) {
		t.Errorf("`steps_missing` 的空值必须是 `[]`（✗ null / ✗ 缺席）：%q", jout)
	}
}

// ② 部分跑完：2/3，未完成 1，且**逐条列出没跑的那一步**。
func TestGateResultsStepsPartial(t *testing.T) {
	dir := writeGateRun(t, gateRunThreeSteps[:2]) // 少跑 `docs: 术语`
	root := syntheticRepo(t, gateResultsStepsScript)
	rc, out, errb := runZergRepo(t, root, "gate", "results", "--dir", dir)
	if rc != 0 {
		t.Fatalf("读通 ⇒ 0（少了步不改本命令退码，它判的是「读」），得到 %d · stderr=%s", rc, errb)
	}
	for _, w := range []string{"已完成 2 / 总 3 步", "未完成 1 步", "未完成步名"} {
		if !strings.Contains(out, w) {
			t.Errorf("人面缺 %q：\n%s", w, out)
		}
	}
	if !strings.Contains(out, "\n  docs: 术语\n") {
		t.Errorf("未完成那一步要**逐条列名**（缺 `docs: 术语`）：\n%s", out)
	}
	if strings.Contains(out, "\n  go vet ./...\n") {
		t.Errorf("负控：跑过的步不许被列成未完成：\n%s", out)
	}
	_, jout, _ := runZergRepo(t, root, "gate", "results", "--dir", dir, "--json", "step")
	m := gateResultsStepsMeta(t, jout)
	if *m.Meta.StepsTotal != 3 || *m.Meta.StepsDone != 2 {
		t.Errorf("部分跑完：要 steps_total=3 · steps_done=2，得到 total=%d done=%d",
			*m.Meta.StepsTotal, *m.Meta.StepsDone)
	}
	if len(m.Meta.StepsMissing) != 1 || m.Meta.StepsMissing[0] != "docs: 术语" {
		t.Errorf("steps_missing 要恰好是没跑的那一步 [docs: 术语]，得到 %v", m.Meta.StepsMissing)
	}
}

// gateStepsSelfTestSuffix —— 脚本第 5946 行逐字那截尾巴（本文件是 `package main_test`，够不着
// 实现里的同名常量 ⇒ 逐字抄一份：两处都得对得上，改一边另一边就红）。
const gateStepsSelfTestSuffix = " —— 该门脚本自检（--self-test）"

// ②′ 自检档（真实现场就有）：单步 `--self-test` 趟在结果表里给步名追
// ` —— 该门脚本自检（--self-test）` ⇒ 必须按**那一步本人**计入已完成，
// ✗ 不许判成「那一步没跑」＋「步表外多出第 N+1 步」。
func TestGateResultsStepsSelfTestRow(t *testing.T) {
	dir := writeGateRun(t, [][5]string{
		{"PASS", "docs: 术语" + gateStepsSelfTestSuffix, "0", "0s", ""},
	})
	root := syntheticRepo(t, gateResultsStepsScript)
	rc, out, errb := runZergRepo(t, root, "gate", "results", "--dir", dir)
	if rc != 0 {
		t.Fatalf("读通 ⇒ 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "已完成 1 / 总 3 步") || !strings.Contains(out, "未完成 2 步") {
		t.Errorf("自检档要按那一步本人计入（1/3 · 缺 2）：\n%s", out)
	}
	if strings.Contains(out, "\n  docs: 术语\n") {
		t.Errorf("跑过的那一步（自检档）不许再列成未完成：\n%s", out)
	}
	if strings.Contains(errb, "不在现读步表里") {
		t.Errorf("自检尾巴不许被算成「步表外的第 N+1 步」：%s", errb)
	}
	_, jout, _ := runZergRepo(t, root, "gate", "results", "--dir", dir, "--json", "step")
	m := gateResultsStepsMeta(t, jout)
	if *m.Meta.StepsTotal != 3 || *m.Meta.StepsDone != 1 || len(m.Meta.StepsMissing) != 2 {
		t.Errorf("自检档：要 total=3 · done=1 · missing=2，得到 total=%d done=%d missing=%v",
			*m.Meta.StepsTotal, *m.Meta.StepsDone, m.Meta.StepsMissing)
	}
}

// ③ 空跑次：没有 results.tsv ⇒ 仍 rc=8，stdout 一字不出（✗ 吐「已完成 0 / 总 3」的全绿假象）。
func TestGateResultsStepsEmptyRun(t *testing.T) {
	dir := t.TempDir() // 空目录：没有 results.tsv
	root := syntheticRepo(t, gateResultsStepsScript)
	rc, out, errb := runZergRepo(t, root, "gate", "results", "--dir", dir)
	if rc != 8 || !strings.Contains(errb, "不给结论") {
		t.Fatalf("没有 results.tsv ⇒ 8 + 明说「不给结论」，得到 %d · stderr=%q", rc, errb)
	}
	if out != "" {
		t.Errorf("空跑次 stdout 不许出半份（含「已完成 … / 总 3 步」）：%q", out)
	}
	if strings.Contains(out, "已完成") || strings.Contains(out, "全绿") {
		t.Errorf("空跑次不许吐「已完成」/「全绿」：%q", out)
	}
	_, jout, _ := runZergRepo(t, root, "gate", "results", "--dir", dir, "--json", "step")
	if !strings.Contains(jout, `"kind":"blocked"`) || strings.Contains(jout, `"steps_total"`) {
		t.Errorf("空跑次的 `--json` 要 kind=blocked 且**不出** steps_total 假数：%q", jout)
	}
}

// ⑦ 只读：跑前/跑后整个趟目录逐件 sha256 + 清单逐字相同。
func TestGateResultsIsReadOnly(t *testing.T) {
	dir := writeGateRun(t, gateRunFourStatus)
	before := treeFingerprint(t, dir)
	for _, argv := range [][]string{
		{"gate", "results", "--dir", dir},
		{"gate", "results", "--dir", dir, "--json"},
		{"gate", "results", "--dir", dir, "--json", "status"},
		{"gate", "results", "--dir", "/nonexistent-zerg-zz"},
	} {
		_, _, _ = runZergRepo(t, resultsRepo(t), argv...)
	}
	if after := treeFingerprint(t, dir); after != before {
		t.Errorf("只读面跑完那一趟变了（不删不改任何日志那一条破了）：\n前=%s\n后=%s", before, after)
	}
}

// ⑧ 跨趟根（GAP-20261004-05）：`--last` 要扫**全部趟根**，不只本进程 `$TMPDIR` 那一个 —— 门进程用
// **它自己的** `$TMPDIR` 建趟（macOS 默认 `/var/folders/**/T` 一类），只认一个根就看不见它（病灶：
// 有活趟却判「无活趟」）。
// 负控有牙：把加宽根去掉（回落单根）⇒ 只会看见 base 那趟（本用例里 base 为空 ⇒ 退 8）；本用例断言取到 other 那趟。
func TestGateResultsLastScansAllRunRoots(t *testing.T) {
	base, other := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", base)                      // 主根：本进程 `$TMPDIR`
	t.Setenv("ZERG_GATE_RUN_ROOTS", other)        // 加宽根：另一支 TMPDIR（模拟门进程的根）
	t.Setenv("ZERG_GATE_LANE_ROOTS", t.TempDir()) // 隔离车道面（真机 1829 条车道不许漏进来）
	mk := func(root, name string) string {
		d := filepath.Join(root, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	newer := mk(other, "zerg-gates-20260303-000000") // 加宽根里一趟（较新）
	older := mk(base, "zerg-gates-20260101-000000")  // 主根里一趟（较旧）
	writeTSV := func(dir, status string) {
		if err := os.WriteFile(filepath.Join(dir, gateResultsTSVName),
			[]byte(status+"\t"+filepath.Base(dir)+"\t0\t0s\t/tmp/x.log\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTSV(newer, "FAIL")
	writeTSV(older, "PASS")
	// 让主根那趟**更旧**、加宽根那趟**更新**（挑最新跨根才对）。
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(older, gateResultsTSVName), old, old); err != nil {
		t.Fatal(err)
	}
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--last")
	if rc != 0 {
		t.Fatalf("`--last` ⇒ 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "zerg-gates-20260303-000000") {
		t.Errorf("`--last` 要扫到「加宽趟根」里那趟最新的（20260303）—— 只扫一个根就会漏：\n%s", out)
	}
	if !strings.Contains(out, "FAIL 1") {
		t.Errorf("取到的应当是那份 FAIL 的：\n%s", out)
	}
}

// ⑨ 车道趟根（2026-11-05 · 盲区）：子代理/车道把 `$TMPDIR` 落在 `<家>/.hermes/cache/lanes/<lane>/tmp`
// ⇒ 门在**别的车道**里跑出来的那一趟，默认面必须看得见。判据四件：
//
//	① 主根与车道根**各造一趟** ⇒ `--last` 取 results.tsv mtime 最新那份（不按根的顺序）；
//	② 两趟对调 mtime ⇒ 取另一份（证明确实按 mtime，不是碰巧主根优先 / 车道优先）；
//	③ **有界**：车道内再深一层（`<lane>/deep/tmp/zerg-gates-*`）与没有 `tmp` 的半截车道都不许算
//	   —— 只认 `<lane>/tmp` 这一层，且扫不动的目录静默跳（不许把整趟判成「读不动」）；
//	④ 一趟都没有 ⇒ 8 + 明说「读不到那一趟」，✗ 不许吐「全绿」。
func TestGateResultsLastScansLaneRoots(t *testing.T) {
	base, lanes := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", base)                // 主根（模拟查询进程自己的车道）
	t.Setenv("ZERG_GATE_RUN_ROOTS", "")     // 关掉 /tmp ＋ /var/folders 那两面（真机残留不许漏进来）
	t.Setenv("ZERG_GATE_LANE_ROOTS", lanes) // 车道父目录：`<lanes>/<lane>/tmp`

	mkRun := func(dir, status string, mt time.Time) string {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		log := filepath.Join(dir, "00-step.log")
		if err := os.WriteFile(log, []byte("合成日志\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tsv := filepath.Join(dir, gateResultsTSVName)
		if err := os.WriteFile(tsv, []byte(status+"	"+filepath.Base(dir)+"	0	0s	"+log+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(tsv, mt, mt); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	now := time.Now()
	mainRun := mkRun(filepath.Join(base, "zerg-gates-20260101-000000"), "PASS", now.Add(-2*time.Hour))
	laneRun := mkRun(filepath.Join(lanes, "laneA", "tmp", "zerg-gates-20260303-000000"), "FAIL", now.Add(-time.Hour))
	// ③ 有界负控：车道内**再深一层**的趟（mtime 最新）不算 —— 只认 `<lane>/tmp`。
	mkRun(filepath.Join(lanes, "laneC", "deep", "tmp", "zerg-gates-20260909-000000"), "FAIL", now)
	// ③ 半截车道（没有 tmp）：扫不到就静默跳。
	if err := os.MkdirAll(filepath.Join(lanes, "laneB"), 0o755); err != nil {
		t.Fatal(err)
	}

	// ① 车道那趟最新 ⇒ 取车道那趟（修前：只扫主根 ⇒ 只会看见 20260101 那趟）。
	rc, out, errb := runZergRepo(t, resultsRepo(t), "gate", "results", "--last")
	if rc != 0 {
		t.Fatalf("`--last` ⇒ 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "zerg-gates-20260303-000000") || !strings.Contains(out, "FAIL 1") {
		t.Fatalf("`--last` 要扫到**车道趟根**里那趟最新的（20260303 · FAIL）—— 漏了车道面就是修前那个盲区：\n%s", out)
	}
	if strings.Contains(out, "20260909") {
		t.Errorf("车道内深一层的趟不许算（只扫 `<lane>/tmp` 一层）：\n%s", out)
	}
	_, jout, _ := runZergRepo(t, resultsRepo(t), "gate", "results", "--last", "--json", "source")
	var jdoc struct {
		Meta struct {
			RunDir      string `json:"run_dir"`
			RunsScanned int    `json:"runs_scanned"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(jout), &jdoc); err != nil {
		t.Fatalf("解不动：%v · %q", err, jout)
	}
	if jdoc.Meta.RunDir != laneRun {
		t.Errorf("`meta.run_dir` = %q（要车道那趟 %q）", jdoc.Meta.RunDir, laneRun)
	}
	if jdoc.Meta.RunsScanned < 2 {
		t.Errorf("`runs_scanned` = %d（主根与车道根两趟都该在扫面里）", jdoc.Meta.RunsScanned)
	}

	// ② 对调 mtime ⇒ 取另一份（按 mtime，不按根的顺序）。
	if err := os.Chtimes(filepath.Join(laneRun, gateResultsTSVName), now.Add(-3*time.Hour), now.Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(mainRun, gateResultsTSVName), now, now); err != nil {
		t.Fatal(err)
	}
	rc2, out2, errb2 := runZergRepo(t, resultsRepo(t), "gate", "results", "--last")
	if rc2 != 0 || !strings.Contains(out2, "zerg-gates-20260101-000000") || !strings.Contains(out2, "PASS 1") {
		t.Fatalf("两趟对调 mtime 后要取主根那趟（20260101 · PASS）：rc=%d stderr=%s\n%s", rc2, errb2, out2)
	}

	// ④ 一趟都没有 ⇒ 8 + 「读不到那一趟」＋ stdout 空白（✗ 不许吐半份四数当绿）。
	for _, d := range []string{mainRun, laneRun, filepath.Join(lanes, "laneC")} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	rc3, out3, errb3 := runZergRepo(t, resultsRepo(t), "gate", "results", "--last")
	if rc3 != 8 || !strings.Contains(errb3, "读不到那一趟") {
		t.Fatalf("无任何趟 ⇒ 8 + 明说读不到，得到 %d · stderr=%q", rc3, errb3)
	}
	if out3 != "" || strings.Contains(out3, "PASS 0") || strings.Contains(out3, "全绿") {
		t.Errorf("没有那一趟时不许吐四数/「全绿」：%q", out3)
	}
}
