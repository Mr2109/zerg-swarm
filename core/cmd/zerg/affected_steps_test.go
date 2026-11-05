package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// affected_steps_test.go —— `affectedStepsGateMain` 的**成对负控**用例（M2 路 A 续5）。
//
// 纪律：正控（声明齐 + 有命中 ⇒ rc=0 + 点名 ▶）+ 负控（少声明 ⇒ rc=2「静默漏选」·
// 缺指纹/基线 ⇒ rc=2「取不到输入基线」· 步表件缺 ⇒ rc=2 · 集合不等 ⇒ rc=2）
// 一律落 `t.TempDir()` 夹具，**不碰真目标**；负控有牙（哑化对应判据分支 ⇒ 用例 FAIL）。

const asTestList = "── 步骤清单（scope 模式 名称）──\n" +
	"   go     rc     a-step\n" +
	"   rust   empty  b-step\n" +
	"   docs   tri    c-step\n" +
	"共 3 步\n"

func asTestWrite(t *testing.T, p, body string) string {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("写夹具失败 %s：%v", p, err)
	}
	return p
}

func asTestRun(argv []string) (int, string, string) {
	var out, errb bytes.Buffer
	rc := affectedStepsGateMain(&out, &errb, argv)
	return rc, out.String(), errb.String()
}

func TestAffectedStepsGatePort(t *testing.T) {
	dir := t.TempDir()
	fp := strings.Repeat("f", 64)

	list := asTestWrite(t, filepath.Join(dir, "list.txt"), asTestList)
	chg := asTestWrite(t, filepath.Join(dir, "chg.txt"), "core/cmd/x.go\n")
	chg0 := asTestWrite(t, filepath.Join(dir, "chg0.txt"), "")
	chg7 := asTestWrite(t, filepath.Join(dir, "chg7.txt"), "deploy/unknown.yaml\n")

	m1 := asTestWrite(t, filepath.Join(dir, "m1.json"),
		`{"input_fingerprint":"`+fp+`","source_head":"deadbeef",`+
			`"faces":{"core":["a-step"],"agent":["b-step"],"docs":["c-step"]},`+
			`"files":[{"pattern":"core/**","kind":"prefix","steps":["a-step"]},`+
			`{"pattern":"ui/**","kind":"prefix","steps":["b-step"]},`+
			`{"pattern":"docs/**","kind":"prefix","steps":["c-step"]}]}`)
	// 负控夹具：少声明一步（D=2, N=3）
	m2 := asTestWrite(t, filepath.Join(dir, "m2.json"),
		`{"input_fingerprint":"`+fp+`","source_head":"deadbeef",`+
			`"faces":{"core":["a-step"],"agent":["b-step"]},`+
			`"files":[{"pattern":"core/**","kind":"prefix","steps":["a-step"]}]}`)
	// 负控夹具：D==N 但集合不等（步名改名）
	m3 := asTestWrite(t, filepath.Join(dir, "m3.json"),
		`{"input_fingerprint":"`+fp+`","source_head":"deadbeef",`+
			`"faces":{"core":["a-step"],"agent":["b-step"],"docs":["zzz"]},"files":[]}`)
	// 负控夹具：缺指纹/基线
	m4 := asTestWrite(t, filepath.Join(dir, "m4.json"),
		`{"faces":{"core":["a-step"],"agent":["b-step"],"docs":["c-step"]},"files":[]}`)

	// ① 正控：声明齐 + 有命中 ⇒ rc=0 且点名受影响步
	rc, out, errs := asTestRun([]string{"--list", list, "--map", m1, "--changed", chg})
	if rc != 0 {
		t.Fatalf("① 正控期望 rc=0，实得 rc=%d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "▶ a-step") {
		t.Fatalf("① 正控未点名受影响步：%s", out)
	}
	if !strings.Contains(out, "受影响的步集：1 步") {
		t.Fatalf("① 正控步集计数不对：%s", out)
	}

	// ② 负控：少声明一步 ⇒ rc=2 且点名「静默漏选」
	rc, out, _ = asTestRun([]string{"--list", list, "--map", m2, "--changed", chg})
	if rc != 2 {
		t.Fatalf("② 负控（少声明）期望 rc=2，实得 rc=%d", rc)
	}
	if !strings.Contains(out, "静默漏选") {
		t.Fatalf("② 负控未点名「静默漏选」：%s", out)
	}

	// ③ 负控：D==N 但集合不等 ⇒ rc=2
	rc, out, _ = asTestRun([]string{"--list", list, "--map", m3, "--changed", chg})
	if rc != 2 {
		t.Fatalf("③ 负控（集合不等）期望 rc=2，实得 rc=%d", rc)
	}
	if !strings.Contains(out, "命名集合 ≠ 表集合") {
		t.Fatalf("③ 负控未点名集合不等：%s", out)
	}

	// ④ 负控：缺指纹/基线 ⇒ rc=2 且点名「取不到输入基线」
	rc, out, _ = asTestRun([]string{"--list", list, "--map", m4, "--changed", chg})
	if rc != 2 {
		t.Fatalf("④ 负控（缺指纹）期望 rc=2，实得 rc=%d", rc)
	}
	if !strings.Contains(out, "取不到输入基线") {
		t.Fatalf("④ 负控未点名「取不到输入基线」：%s", out)
	}

	// ⑤ 负控：未声明件 ⇒ 报全量（rc=0 · 受影响 = N = 3）
	rc, out, _ = asTestRun([]string{"--list", list, "--map", m1, "--changed", chg7})
	if rc != 0 {
		t.Fatalf("⑤ 未声明件期望 rc=0，实得 rc=%d", rc)
	}
	if !strings.Contains(out, "未声明件 1 件") || !strings.Contains(out, "受影响的步集：3 步") {
		t.Fatalf("⑤ 未声明件未按全量报：%s", out)
	}

	// ⑥ 负控：空改动 ⇒ rc=0 且「受影响 0 步」
	rc, out, _ = asTestRun([]string{"--list", list, "--map", m1, "--changed", chg0})
	if rc != 0 || !strings.Contains(out, "受影响 0 步") {
		t.Fatalf("⑥ 空改动期望 rc=0 + 「受影响 0 步」，实得 rc=%d：%s", rc, out)
	}

	// ⑦ 负控：步表件缺 / 声明表缺 / 无参 ⇒ rc=2
	if rc, _, _ = asTestRun([]string{"--list", filepath.Join(dir, "nope.txt"), "--map", m1}); rc != 2 {
		t.Fatalf("⑦a 步表件缺期望 rc=2，实得 rc=%d", rc)
	}
	if rc, _, _ = asTestRun([]string{"--list", list, "--map", filepath.Join(dir, "nope.json")}); rc != 2 {
		t.Fatalf("⑦b 声明表缺期望 rc=2，实得 rc=%d", rc)
	}
	if rc, _, errs = asTestRun(nil); rc != 2 || !strings.Contains(errs, "用法：affected-steps.py") {
		t.Fatalf("⑦c 无参期望 rc=2 + 用法行，实得 rc=%d stderr=%s", rc, errs)
	}

	// ⑧ 正控：--json 合法面（rc=0 · 机器面 kind=AffectedSteps）
	rc, out, _ = asTestRun([]string{"--list", list, "--map", m1, "--changed", chg, "--json"})
	if rc != 0 || !strings.Contains(out, `"kind": "AffectedSteps"`) || !strings.Contains(out, `"rc": 0`) {
		t.Fatalf("⑧ --json 面不对 rc=%d out=%s", rc, out)
	}

	// ⑨ 自检档 ⇒ rc=0（7 控全过）
	if rc, out, _ = asTestRun([]string{"--self-test"}); rc != 0 || !strings.Contains(out, "自检通过") {
		t.Fatalf("⑨ --self-test 期望 rc=0 + 「自检通过」，实得 rc=%d out=%s", rc, out)
	}
}

// TestAffectedStepsStepShapes —— `files[].steps` 的**两种形态**（旧裸串 / affects/2 对象）
// ＋ 混合含非法元素的成对用例。
//
// ★ 负控：把 `affected_steps.go` 映回改前态（`go test -overlay`）⇒ ② 必须红。
//
//	旧实现按 `pyStr()` 取对象 ⇒ 常量 ""，受影响步集恒为 0 步 = 门84 下游假绿。
func TestAffectedStepsStepShapes(t *testing.T) {
	dir := t.TempDir()
	fp := strings.Repeat("f", 64)
	list := asTestWrite(t, filepath.Join(dir, "list.txt"), asTestList)
	chg := asTestWrite(t, filepath.Join(dir, "chg.txt"), "core/cmd/x.go\n")
	base := `{"input_fingerprint":"` + fp + `","source_head":"deadbeef",` +
		`"faces":{"core":["a-step"],"agent":["b-step"],"docs":["c-step"]},`

	// ① 旧形态（裸串）：向后兼容 —— 兼容新形态✗ 不许把旧形态弄丢。
	mOld := asTestWrite(t, filepath.Join(dir, "old.json"), base+
		`"files":[{"pattern":"core/**","kind":"prefix","steps":["a-step","b-step"]}]}`)
	rc, out, errs := asTestRun([]string{"--list", list, "--map", mOld, "--changed", chg})
	if rc != 0 {
		t.Fatalf("① 旧裸串形态期望 rc=0，实得 rc=%d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "受影响的步集：2 步") ||
		!strings.Contains(out, "▶ a-step") || !strings.Contains(out, "▶ b-step") {
		t.Fatalf("① 旧裸串形态未读出步名：%s", out)
	}

	// ② affects/2 新形态（对象取 `step` 键）—— 本缺陷的回归牙。
	mNew := asTestWrite(t, filepath.Join(dir, "new.json"), base+
		`"files":[{"pattern":"core/**","kind":"prefix","steps":[`+
		`{"step":"a-step","via":"direct","outputs":[],"runtime":[]},`+
		`{"step":"b-step","via":"direct","outputs":[],"runtime":[]}]}]}`)
	rc, out, errs = asTestRun([]string{"--list", list, "--map", mNew, "--changed", chg})
	if rc != 0 {
		t.Fatalf("② affects/2 对象形态期望 rc=0，实得 rc=%d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "受影响的步集：2 步") ||
		!strings.Contains(out, "▶ a-step") || !strings.Contains(out, "▶ b-step") {
		t.Fatalf("② affects/2 对象形态必须读出 2 步（读成 0 步即「门84 假绿」）：%s", out)
	}

	// ③ 混合 ＋ 非法元素：两种合法形态照读；非法元素**点名告警**、本轮按全量（fail-safe）。
	mMix := asTestWrite(t, filepath.Join(dir, "mix.json"), base+
		`"files":[{"pattern":"core/**","kind":"prefix","steps":["a-step",{"step":"b-step"},123]}]}`)
	rc, out, errs = asTestRun([]string{"--list", list, "--map", mMix, "--changed", chg})
	if rc != 0 {
		t.Fatalf("③ 混合形态期望 rc=0（告警不翻转 rc），实得 rc=%d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "受影响的步集：3 步") {
		t.Fatalf("③ 非法元素 ⇒ 本轮必须按全量 3 步（✗ 静默少跑）：%s", out)
	}
	if !strings.Contains(out, "[警告]") || !strings.Contains(out, "不支持的元素形态") {
		t.Fatalf("③ 非法元素必须点名告警（✗ 不静默）：%s", out)
	}

	// ④ 负控：对象**缺 `step` 键**（affects/3 若把键改名，同族回归）⇒ 不许静默 0 步，
	// 必须点名「对象缺 `step` 键」并回退全量；rc 不翻转（只报告档）。
	mNoKey := asTestWrite(t, filepath.Join(dir, "nokey.json"), base+
		`"files":[{"pattern":"core/**","kind":"prefix","steps":[{"name":"a-step"},{"step":"b-step"}]}]}`)
	rc, out, errs = asTestRun([]string{"--list", list, "--map", mNoKey, "--changed", chg})
	if rc != 0 {
		t.Fatalf("④ 缺 step 键期望 rc=0（告警不翻转 rc），实得 rc=%d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "对象缺 `step` 键") {
		t.Fatalf("④ 缺 `step` 键必须点名（✗ 静默丢步）：%s", out)
	}
	if !strings.Contains(out, "受影响的步集：3 步") {
		t.Fatalf("④ 读不出步名 ⇒ 本轮必须按全量 3 步（✗ 报少或 0 步 = 假绿）：%s", out)
	}
}

// TestFilterRowsByWhere — GAP-20261102-07 判据：等值过滤按 AND 组合，未命中键的行被剔除。

// ── GAP-20261101-12：`--explain`（只读解释「件 → 步」的命中依据）的成对用例 ──────────
//
// 四组硬指标各一格（逐组独立退码，便于逐条复验）：
//
//	① TestAffectedExplainLiteral     literal 命中 ⇒ via=literal 且 evidence 有**真行号**
//	② TestAffectedExplainClosure     closure 继承 ⇒ via=closure 且指向上游（步命令/入口）
//	③ TestAffectedExplainManual      无依据 ⇒ via=manual · evidence 逐字「未注明」
//	④ TestAffectedExplainUndeclared  件不在册 ⇒ rc=1 ＋ 最接近 3 条
//
// ★ 区分性（本档存在的意义）：② 同一件**同时**有 literal 与 closure 两行 ⇒ 把 closure 读成
// literal 的实现必红；① 的行号按夹具原文**反查** ⇒ 编行号的实现必红。
func asTestExplainFixture(t *testing.T) (mp string, lineCore, lineImpl int) {
	t.Helper()
	dir := t.TempDir()
	fp := strings.Repeat("a", 64)
	// 夹具**多行**落盘：行号格才有东西可反查（单行 JSON 会让「编行号」看不出来）。
	body := strings.Join([]string{
		`{`,
		`  "input_fingerprint": "` + fp + `",`,
		`  "source_head": "deadbeef",`,
		`  "faces": {"core": ["build-step", "门X 继承步"], "docs": ["手写步"]},`,
		`  "files": [`,
		`    {"pattern": "core/**", "kind": "prefix", "face": "core",`,
		`     "steps": [{"step": "build-step", "via": "direct"}]},`,
		`    {"pattern": "core/cmd/zerg/gate_impl.go", "kind": "literal", "face": "core",`,
		`     "steps": [`,
		`       {"step": "门X 继承步", "via": "closure:1",`,
		`        "via_rule": "closure:1 · 步命令 zerg gate check x ⇒ core/cmd/zerg/gate_inproc_table.go 的 x → 入口 xGateMain ⇒ 本件 func xGateMain( 唯一命中"}`,
		`     ]},`,
		`    {"pattern": "docs/**", "kind": "prefix", "face": "docs",`,
		`     "steps": [{"step": "手写步"}]}`,
		`  ]`,
		`}`,
	}, "\n")
	mp = asTestWrite(t, filepath.Join(dir, "m.json"), body)
	return mp, asTestLineOf(t, body, `"pattern": "core/**"`), asTestLineOf(t, body, `"pattern": "core/cmd/zerg/gate_impl.go"`)
}

func asTestLineOf(t *testing.T, body, needle string) int {
	t.Helper()
	for i, l := range strings.Split(body, "\n") {
		if strings.Contains(l, needle) {
			return i + 1
		}
	}
	t.Fatalf("夹具里找不到 %q", needle)
	return 0
}

// ① literal：普通源码件只被 `core/**` 前缀条目点到 ⇒ via=literal ＋ 真行号。
func TestAffectedExplainLiteral(t *testing.T) {
	mp, lineCore, _ := asTestExplainFixture(t)
	rc, out, errs := asTestRun([]string{"--map", mp, "--explain", "core/internal/api/x.go"})
	if rc != 0 {
		t.Fatalf("① literal 期望 rc=0，实得 %d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "build-step · literal · affected-map.json:"+strconv.Itoa(lineCore)) {
		t.Fatalf("① literal 行不对（期望 affected-map.json:%d）：%s", lineCore, out)
	}
	if strings.Contains(out, "门X 继承步") {
		t.Fatalf("① 本件没点实现件，却把 closure 步也解释了（越界）：%s", out)
	}
}

// ② closure：实现件同时有 `core/**`（literal 面子集）与自己的 literal 条目（closure:1 步）。
func TestAffectedExplainClosure(t *testing.T) {
	mp, _, lineImpl := asTestExplainFixture(t)
	rc, out, errs := asTestRun([]string{"--map", mp, "--explain", "core/cmd/zerg/gate_impl.go"})
	if rc != 0 {
		t.Fatalf("② closure 期望 rc=0，实得 %d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "门X 继承步 · closure · affected-map.json:"+strconv.Itoa(lineImpl)) {
		t.Fatalf("② closure 行不对（期望 affected-map.json:%d）：%s", lineImpl, out)
	}
	if !strings.Contains(out, "步命令 zerg gate check x") || !strings.Contains(out, "xGateMain") {
		t.Fatalf("② closure 依据没指向上游（步命令/入口）：%s", out)
	}
	// ★ 区分性：同一件里 literal 与 closure 必须**同时**出现且各归各位。
	if !strings.Contains(out, "build-step · literal · ") {
		t.Fatalf("② 同件的 literal 行丢了（✗ 把整件都当继承）：%s", out)
	}
	if strings.Contains(out, "门X 继承步 · literal") {
		t.Fatalf("② **把 closure 继承读成了 literal 命中**（本档存在的意义就是不这么干）：%s", out)
	}
	// --json 与文本同源（机器面也要能分出两种 via）。
	rc, out, _ = asTestRun([]string{"--map", mp, "--explain", "core/cmd/zerg/gate_impl.go", "--json"})
	if rc != 0 || !strings.Contains(out, `"kind": "AffectedExplain"`) ||
		!strings.Contains(out, `"via": "closure"`) || !strings.Contains(out, `"via": "literal"`) {
		t.Fatalf("② --json 面不对 rc=%d out=%s", rc, out)
	}
}

// ③ 无依据：步只有名字、无 via/via_rule ⇒ via=manual · evidence 逐字「未注明」（✗ 编行号）。
func TestAffectedExplainManual(t *testing.T) {
	mp, _, _ := asTestExplainFixture(t)
	rc, out, errs := asTestRun([]string{"--map", mp, "--explain", "docs/note.md"})
	if rc != 0 {
		t.Fatalf("③ manual 期望 rc=0，实得 %d（stderr=%s）", rc, errs)
	}
	if !strings.Contains(out, "手写步 · manual · 未注明") {
		t.Fatalf("③ 无依据的步必须写 manual · 未注明：%s", out)
	}
	if strings.Contains(out, "affected-map.json:") {
		t.Fatalf("③ 手工声明档不许带行号（✗ 编）：%s", out)
	}
}

// ④ 件不在册 ⇒ rc=1 ＋ 最接近 3 条；且不许给出任何伪造依据；声明表读不到另立 rc=8。
func TestAffectedExplainUndeclared(t *testing.T) {
	mp, _, _ := asTestExplainFixture(t)
	rc, out, _ := asTestRun([]string{"--map", mp, "--explain", "data/unknown.txt"})
	if rc != 1 {
		t.Fatalf("④ 件不在册期望 rc=1，实得 %d", rc)
	}
	if !strings.Contains(out, "[不在册]") {
		t.Fatalf("④ 未点名「不在册」：%s", out)
	}
	if n := strings.Count(out, "（prefix · 距离 ") + strings.Count(out, "（literal · 距离 "); n != 3 {
		t.Fatalf("④ 最接近条目应 3 条，实得 %d：%s", n, out)
	}
	// ⑤ 声明表读不到 ⇒ rc=8（与正常档 rc=2 分开，✗ 混成一个数）。
	rc, _, errs := asTestRun([]string{"--map", filepath.Join(t.TempDir(), "nope.json"), "--explain", "core/x.go"})
	if rc != 8 || !strings.Contains(errs, "rc=8") {
		t.Fatalf("⑤ 声明表读不到期望 rc=8，实得 %d（stderr=%s）", rc, errs)
	}
	// ⑥ 旧口径不回退：不带 --explain 的位置参数仍按「未识别参数」拒执（rc=2）。
	rc, _, errs = asTestRun([]string{"core/x.go"})
	if rc != 2 || !strings.Contains(errs, "unrecognized arguments") {
		t.Fatalf("⑥ 非解释档的位置参数应 rc=2，实得 %d（stderr=%s）", rc, errs)
	}
}

func TestFilterRowsByWhere(t *testing.T) {
	rows := []map[string]string{
		{"id": "t1", "status": "queued", "priority": "10"},
		{"id": "t2", "status": "queued", "priority": "8"},
		{"id": "t3", "status": "done", "priority": "10"},
		{"id": "t4", "status": "queued", "priority": "10"},
	}
	clauses, err := whereParse([]string{"status=queued", "priority=10"}, []string{"id", "status", "priority"})
	if err != nil {
		t.Fatalf("合法谓词不应被拒：%v", err)
	}
	got := filterRowsByWhere(rows, clauses)
	if len(got) != 2 || got[0]["id"] != "t1" || got[1]["id"] != "t4" {
		t.Fatalf("AND 过滤结果不对：%v", got)
	}
	if n := len(filterRowsByWhere(rows, nil)); n != 4 {
		t.Fatalf("无 --where 应原样返回 4 行，实得 %d", n)
	}
	// ★ 本笔改口径：未知字段不再「静默零命中」（那与非法谓词返全量同属假绿族），
	//   而由解析档点名拒绝。这里验的是**解析档**，不是过滤结果条数。
	if _, err := whereParse([]string{"nosuchkey=1"}, []string{"id", "status", "priority"}); err == nil ||
		!strings.Contains(err.Error(), "字段不存在") || !strings.Contains(err.Error(), "nosuchkey") {
		t.Fatalf("未知字段必须由解析档点名「字段不存在: nosuchkey」，实得 err=%v", err)
	}
}
