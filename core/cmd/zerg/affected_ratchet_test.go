// affected_ratchet_test.go —— affected-map 棘轮 U1–U4 的**成对判据**（q17 · GAP-20261101-11）。
//
// 每格断言的不是「函数没崩」，而是**结论**：放行 / 拦下 + 原因行里点到该点的那一条。
// 反面（✗ 恒绿）：把 U4 的上限写成 1000 就不会红了 —— 所以这里必须有一条
// 「无条目步 1 条也红」的负控。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// afmRatchetFix —— 造一份仓根：基线 + 声明表（2 条目 / 3 步 / 1 个无条目步）。
func afmRatchetFix(t *testing.T, baseline string, mapJSON string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, pathScriptsGates), 0o755); err != nil {
		t.Fatal(err)
	}
	if baseline != "" {
		if err := os.WriteFile(filepath.Join(root, pathScriptsGates, "affected-map-baseline.json"), []byte(baseline), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if mapJSON != "" {
		if err := os.WriteFile(filepath.Join(root, afmMapDefault), []byte(mapJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// U1 的现读分母：三件未声明脚本（✗ 不许靠表里 undeclared.count 的自述顶替）。
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"u1", "u2", "u3"} {
		if err := os.WriteFile(filepath.Join(root, "scripts", n+".sh"), []byte("#!/usr/bin/env bash\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, afmSrcCoverage),
		[]byte(`{"scan":{"script_globs":["scripts/*.sh"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// U4 的现读分母：步表 add_step（从 faces 生成 —— 门的读数只认这里，不认 faces）。
	var probe struct {
		Faces map[string][]string `json:"faces"`
	}
	if mapJSON != "" {
		_ = json.Unmarshal([]byte(mapJSON), &probe)
	}
	var tbl strings.Builder
	tbl.WriteString("#!/usr/bin/env bash\n")
	for _, ns := range probe.Faces {
		for _, n := range ns {
			fmt.Fprintf(&tbl, "add_step repo %q rc \"${REPO_ROOT}\" \"true\"\n", n)
		}
	}
	if err := os.WriteFile(filepath.Join(root, afmSrcStepTbl), []byte(tbl.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// 基础声明表：faces 三个步名，files 点到其中两个 ⇒ 无条目步 = 1（「步-没条目」）。
const afmRatchetMapBase = `{
 "schema": "affected-map/2",
 "undeclared": {"count": 3},
 "faces": {"repo": ["步-甲", "步-乙", "步-没条目"]},
 "files": [
  {"pattern": "a.go", "steps": [{"step": "步-甲"}]},
  {"pattern": "b.go", "steps": ["步-乙"]}
 ]
}`

func TestAFMRatchetCheck(t *testing.T) {
	cases := []struct {
		name     string
		baseline string
		mapJSON  string
		wantRC   int
		wantMsg  string
	}{
		{
			name:     "全绿（U4 恰好等于上限）",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   0,
			wantMsg:  "无条目步 1 ≤ 1",
		},
		{
			name:     "U1 未声明件超上限",
			baseline: `{"undeclared_max":2,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U1 未声明脚本件 3 > 上限 2",
		},
		{
			name:     "U2 条目被删",
			baseline: `{"undeclared_max":3,"files_min":3,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U2 声明条目 2 < 下限 3",
		},
		{
			name:     "U3 步映射被删",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":4,"steps_uncovered_max":1}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U3 steps 合计 2 < 下限 4",
		},
		{
			// 负控：无条目步从 1 涨到 1 条以上就红 —— 不许「反正没多几个」。
			name:     "U4 无条目步超上限（1 > 0 也红）",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":0}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   1,
			wantMsg:  "U4 无条目步 1 > 上限 0",
		},
		{
			name:     "U4 未登记（老基线）⇒ 不拦也不假装量过",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2}`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   0,
			wantMsg:  "无条目步 未登记",
		},
		{
			name:     "无基线 ⇒ 首次上线前不拦",
			baseline: "",
			mapJSON:  afmRatchetMapBase,
			wantRC:   0,
		},
		{
			name:     "基线坏 ⇒ 判不了（✗ 当 0）",
			baseline: `{`,
			mapJSON:  afmRatchetMapBase,
			wantRC:   2,
			wantMsg:  "基线解析失败",
		},
		{
			name:     "声明表读不到 ⇒ 判不了",
			baseline: `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`,
			mapJSON:  "",
			wantRC:   2,
			wantMsg:  "声明表读不到",
		},
		{
			// steps 元素读不出步名 ⇒ 无条目步读数不完整 ⇒ 判不了（✗ 拿半份读数冒充全量）。
			name:     "steps 元素读不出 ⇒ 判不了",
			baseline: `{"undeclared_max":3,"files_min":1,"steps_min":1,"steps_uncovered_max":9}`,
			mapJSON:  `{"undeclared":{"count":3},"faces":{"repo":["步-甲","步-乙"]},"files":[{"pattern":"a.go","steps":[{"nosuch":"x"}]}]}`,
			wantRC:   2,
			wantMsg:  "steps 元素读不出步名",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := afmRatchetFix(t, c.baseline, c.mapJSON)
			var out, errb bytes.Buffer
			rc := afmRatchetCheck(&out, &errb, root, "")
			if rc != c.wantRC {
				t.Fatalf("rc = %d，期望 %d\nstdout: %s\nstderr: %s", rc, c.wantRC, out.String(), errb.String())
			}
			if c.wantMsg != "" {
				msg := out.String() + errb.String()
				if !strings.Contains(msg, c.wantMsg) {
					t.Fatalf("输出缺 %q\nstdout: %s\nstderr: %s", c.wantMsg, out.String(), errb.String())
				}
			}
		})
	}
}

// TestAFMRatchetUncovered —— 无条目步口径：faces − files[].steps（含字符串旧形），排序去重。
func TestAFMRatchetUncovered(t *testing.T) {
	var live afmRatchetLive
	if err := json.Unmarshal([]byte(`{
 "faces": {"repo": ["b", "a", "c", "a"], "core": ["d"]},
 "files": [{"steps": [{"step": "a"}, "c"]}]
}`), &live); err != nil {
		t.Fatal(err)
	}
	got, skipped := afmRatchetUncovered(live)
	if skipped != 0 {
		t.Fatalf("skipped = %d，期望 0", skipped)
	}
	want := []string{"b", "d"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("无条目步 = %v，期望 %v", got, want)
	}
}

// ── GAP-20261101-11：U5 两类声明同时有牙 ─────────────────────────────────────────────
//
// 正控：A 真抽到件 + B inline 理由齐 ⇒ 两条都**扣掉 U4**（uncovered_max=0 也绿）。
// 负控：A 空口声明（没边 / 件不在）/ B 缺 inline / B 缺理由 / B 被派生边反驳 /
// 幽灵声明 / 声明步查无 / 同一步重复声明 ⇒ 全红，且原因行点到该条。
// ★ 反恒绿：把 B 的 inline 置 false 这一格，就是「inline 不是免检章」的负控本身。

const afmRatchetBaselineZero = `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":0}`

const afmRatchetMapDecls = `{
 "undeclared": {"count": 3},
 "faces": {"repo": ["步-甲", "步-A", "步-B"]},
 "files": [
  {"pattern": "a.go", "steps": [{"step": "步-甲"}]},
  {"pattern": "impl.go", "steps": [{"step": "步-A", "via": "closure_cli:1"}]}
 ],
 "_unmapped_steps": {"steps": [
  {"step": "步-A", "kind": "A", "impl": "impl.go"},
  {"step": "步-B", "kind": "B", "inline": true, "reason": "纯内联命令链"}
 ]}
}`

func afmRatchetDeclFix(t *testing.T, mapJSON string) string {
	t.Helper()
	root := afmRatchetFix(t, afmRatchetBaselineZero, mapJSON)
	if err := os.WriteFile(filepath.Join(root, "impl.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAFMRatchetDecls(t *testing.T) {
	edgeRow := `{"pattern": "impl.go", "steps": [{"step": "步-A", "via": "closure_cli:1"}]}`
	bRow := `{"step": "步-B", "kind": "B", "inline": true, "reason": "纯内联命令链"}`
	cases := []struct {
		name    string
		mapJSON string
		wantRC  int
		wantMsg string
	}{
		{
			name:    "A 真抽到件 + B inline 理由齐 ⇒ 无条目步归零",
			mapJSON: afmRatchetMapDecls,
			wantRC:  0,
			wantMsg: "无条目步 0 ≤ 0 · 声明 A 1 / B 1",
		},
		{
			name:    "A 声明但表里没有派生边 ⇒ 红",
			mapJSON: strings.Replace(afmRatchetMapDecls, `"via": "closure_cli:1"`, `"via": "direct"`, 1),
			wantRC:  1,
			wantMsg: "A 类声明没抽到真边",
		},
		{
			name:    "A 声明的件盘上查无 ⇒ 红（空口声明）",
			mapJSON: strings.Replace(afmRatchetMapDecls, `"impl": "impl.go"`, `"impl": "gone.go"`, 1),
			wantRC:  1,
			wantMsg: "A 类声明的件盘上查无",
		},
		{
			name:    "B 缺 inline ⇒ 红",
			mapJSON: strings.Replace(afmRatchetMapDecls, `"inline": true`, `"inline": false`, 1),
			wantRC:  1,
			wantMsg: "B 类声明缺 inline: true",
		},
		{
			name:    "B 理由为空 ⇒ 红",
			mapJSON: strings.Replace(afmRatchetMapDecls, `"reason": "纯内联命令链"`, `"reason": "  "`, 1),
			wantRC:  1,
			wantMsg: "B 类声明理由为空",
		},
		{
			name: "B 声明被派生边反驳（弱证据不许盖强证据）⇒ 红",
			mapJSON: strings.Replace(afmRatchetMapDecls, edgeRow,
				edgeRow+`,
  {"pattern": "b.go", "steps": [{"step": "步-B", "via": "closure:1"}]}`, 1),
			wantRC:  1,
			wantMsg: "B 类声明被现读反驳",
		},
		{
			name:    "幽灵声明（步名不在 faces）⇒ 红",
			mapJSON: strings.Replace(afmRatchetMapDecls, `["步-甲", "步-A", "步-B"]`, `["步-甲", "步-A", "步-C"]`, 1),
			wantRC:  1,
			wantMsg: "幽灵声明",
		},
		{
			name: "声明步在步表查无（skipped_missing）⇒ 红 · ✗ 静默漂移",
			mapJSON: strings.Replace(afmRatchetMapDecls, `"_unmapped_steps": {"steps": [`,
				`"_unmapped_steps": {"skipped_missing": ["步-旧"], "steps": [`, 1),
			wantRC:  1,
			wantMsg: "声明步在步表查无",
		},
		{
			name:    "同一步重复声明 ⇒ 红",
			mapJSON: strings.Replace(afmRatchetMapDecls, bRow, bRow+`,{"step": "步-B", "kind": "B", "inline": true, "reason": "再一遍"}`, 1),
			wantRC:  1,
			wantMsg: "同一步重复声明",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := afmRatchetDeclFix(t, c.mapJSON)
			var out, errb bytes.Buffer
			rc := afmRatchetCheck(&out, &errb, root, "")
			if rc != c.wantRC {
				t.Fatalf("rc = %d，期望 %d\nstdout: %s\nstderr: %s", rc, c.wantRC, out.String(), errb.String())
			}
			if msg := out.String() + errb.String(); !strings.Contains(msg, c.wantMsg) {
				t.Fatalf("输出缺 %q\nstdout: %s\nstderr: %s", c.wantMsg, out.String(), errb.String())
			}
		})
	}
}

// TestAFMRatchetUncoveredInline —— 扣减只认「自洽的 B 类声明」：A 类不扣（它靠真边），
// B 类缺 inline / 缺理由也不扣（✗ 靠零值蒙过）。
func TestAFMRatchetUncoveredInline(t *testing.T) {
	var live afmRatchetLive
	if err := json.Unmarshal([]byte(`{
 "faces": {"repo": ["b", "c", "d", "e"]},
 "files": [{"steps": []}],
 "_unmapped_steps": {"steps": [
  {"step": "b", "kind": "B", "inline": true, "reason": "纯内联"},
  {"step": "c", "kind": "B", "inline": false, "reason": "没 inline"},
  {"step": "d", "kind": "B", "inline": true, "reason": ""},
  {"step": "e", "kind": "A", "impl": "x.go"}
 ]}
}`), &live); err != nil {
		t.Fatal(err)
	}
	got, skipped := afmRatchetUncovered(live)
	if skipped != 0 {
		t.Fatalf("skipped = %d，期望 0", skipped)
	}
	want := []string{"c", "d", "e"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("无条目步 = %v，期望 %v（只有自洽的 B 类声明扣减）", got, want)
	}
}

// ── GAP-20261101-11 负控：U1/U4 的读数必须来自**现读**，不是表里的自述 ──────────────
//
// ★ 这两格是「拆牙」证据本身：把 U1 改回读 `undeclared.count`、把 U4 改回读 `faces`，
//   下面「加一件 / 加一步 ⇒ 必红」就会变绿 —— 恒绿正是本缺口要治的病。

// TestAFMRatchetU1LiveOnlyShrinks —— 加一件未声明件（不跑 --emit）⇒ 必红；删回 ⇒ 复绿。
func TestAFMRatchetU1LiveOnlyShrinks(t *testing.T) {
	base := `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":1}`
	// 表里自述 count=0（谎言）：棘轮若读它，「加一件」永远看不见。
	mp := `{"undeclared":{"count":0},"faces":{"repo":["步-甲","步-乙","步-没条目"]},
 "files":[{"pattern":"a.go","steps":[{"step":"步-甲"}]},{"pattern":"b.go","steps":["步-乙"]}]}`
	root := afmRatchetFix(t, base, mp)
	run := func(want int) string {
		var out, errb bytes.Buffer
		if rc := afmRatchetCheck(&out, &errb, root, ""); rc != want {
			t.Fatalf("rc = %d，期望 %d\nstdout: %s\nstderr: %s", rc, want, out.String(), errb.String())
		}
		return out.String() + errb.String()
	}
	if msg := run(0); !strings.Contains(msg, "未声明 3 ≤ 3") {
		t.Fatalf("现读应为 3（不是表里自述的 0）：%s", msg)
	}
	extra := filepath.Join(root, "scripts", "u4.sh")
	if err := os.WriteFile(extra, []byte("#!/usr/bin/env bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg := run(1); !strings.Contains(msg, "U1 未声明脚本件 4 > 上限 3") {
		t.Fatalf("加一件未声明件必须红且点名该读数：%s", msg)
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	run(0) // 删回 ⇒ 复绿（证明红来自那一件，不是恒红）
}

// TestAFMRatchetU4LiveOnlyShrinks —— 步表加一步而映射没接 ⇒ 必红；补最小条目 ⇒ 归零。
func TestAFMRatchetU4LiveOnlyShrinks(t *testing.T) {
	base := `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":0}`
	mp := `{"faces":{"repo":["步-甲","步-乙"]},
 "files":[{"pattern":"a.go","steps":["步-甲"]},{"pattern":"b.go","steps":["步-乙"]}]}`
	root := afmRatchetFix(t, base, mp)
	run := func(want int) string {
		var out, errb bytes.Buffer
		if rc := afmRatchetCheck(&out, &errb, root, ""); rc != want {
			t.Fatalf("rc = %d，期望 %d\nstdout: %s\nstderr: %s", rc, want, out.String(), errb.String())
		}
		return out.String() + errb.String()
	}
	if msg := run(0); !strings.Contains(msg, "无条目步 0 ≤ 0") {
		t.Fatalf("起点应无条目步 0：%s", msg)
	}
	tbl := filepath.Join(root, afmSrcStepTbl)
	old, err := os.ReadFile(tbl)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tbl, append(old, []byte("add_step repo \"步-新\" rc \"${REPO_ROOT}\" \"true\"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg := run(1); !strings.Contains(msg, "U4 无条目步 1 > 上限 0") {
		t.Fatalf("新步没接映射必须红：%s", msg)
	}
	// 补一条最小条目（件面「待声明」不算已声明件，但步→条目必须存在）⇒ 归零。
	mp2 := strings.Replace(mp, `{"pattern":"b.go","steps":["步-乙"]}`,
		`{"pattern":"b.go","steps":["步-乙"]},{"pattern":"待声明","steps":["步-新"]}`, 1)
	if err := os.WriteFile(filepath.Join(root, afmMapDefault), []byte(mp2), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg := run(0); !strings.Contains(msg, "无条目步 0 ≤ 0") {
		t.Fatalf("补条目后应归零：%s", msg)
	}
}

// TestAFMRatchetStepTableUnreadable —— 步表读不到 ⇒ 判不了（✗ 退回 faces 假装量过）。
func TestAFMRatchetStepTableUnreadable(t *testing.T) {
	base := `{"undeclared_max":3,"files_min":2,"steps_min":2,"steps_uncovered_max":0}`
	mp := `{"faces":{"repo":["步-甲"]},"files":[{"pattern":"a.go","steps":["步-甲"]}]}`
	root := afmRatchetFix(t, base, mp)
	if err := os.Remove(filepath.Join(root, afmSrcStepTbl)); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if rc := afmRatchetCheck(&out, &errb, root, ""); rc != 2 {
		t.Fatalf("rc = %d，期望 2\n%s%s", rc, out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "U4 判不了") {
		t.Fatalf("应点名 U4 判不了：%s", errb.String())
	}
}
