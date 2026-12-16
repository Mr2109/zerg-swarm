// cli_impact_steps_test.go —— `B1` 步名真源与探针的判据（任务单-影响面实施-20260922 §三 `B1` 判据 ①–④）。
//
// 落点：`package main_test`（`RunForTest` 跑真命令 + 只读桥读真源 —— 判的是**当前源码**的行为）。
//
// 成对负控（每条判据都配一枚反面 · 防自欺）：
//
//	· 判据①（全名 + **恰好命中 1 条**）：**合成门禁**里放一对子串撞车（`cargo test` ⊂ `ui: cargo test`）
//	  ⇒ 短的那个一次打 **2** 条、长的那个 **1** 条 ⇒ 判据① 不成立的那个**不许**被投影；
//	· 判据②（负控）：塞一个不存在的名字 ⇒ `--emit-cmd` **必须 `rc=2`**（真门禁 + 合成门禁各一枚）；
//	· 判据③（步数**不许写常量**）：合成门禁自报 **4** 步 ⇒ 报出来的就是 **4**（不是真门禁那个 N）；
//	· 判据④（join 不到 ⇒ 「未接步」）：合成里 `S-y` 的 gate 只有「由 `X`: go test 覆盖」⇒ 必须未接步；
//	  真仓里 `S-a` 的 gate 写 `（CLI 门 check-compat-manifest）`⇒ 必须 join 上**那一步**（M2 后门件是
//	  `.go`，步命令串里只有门名、没有 `.go` 路径 ⇒ join 键 = 门名，见 `impactStepScriptTokens`）；
//	· 「不许把估计写成必红」：那一格必须出现「预测」，且**不许**出现「必红」。
package main_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// stepCountRe —— 「本跑 N 步」的形态（判据③：那个 N 只能来自**现跑** ⇒ 测试不许自己写它）。
var stepCountRe = regexp.MustCompile(`本跑 \d+ 步`)

// stepFixtureScript —— **合成门禁**（只为判据用：只实现 `--list` / `--emit-cmd` 两条只读入口）。
// 它故意与真门禁**不同源**：步数 4、名字里带一对子串撞车、其中一步的命令串里没有那条脚本路径。
const stepFixtureScript = `#!/usr/bin/env bash
# 合成门禁（B1 判据夹具）：4 步 · 只读两入口。
names=("门S 合成门一（阻断）" "gofmt -l core" "cargo test" "ui: cargo test")
cmds=("python3 scripts/gates/check-x.py" "gofmt -l ." "cargo test" "cd ui && cargo test")
case "${1:-}" in
  --list)
    echo "── 步骤清单（scope 模式 名称）──"
    echo "   gates tri    门S 合成门一（阻断）"
    echo "   go    empty  gofmt -l core"
    echo "   ui    rc     cargo test"
    echo "   ui    rc     ui: cargo test"
    echo "共 4 步"
    ;;
  --emit-cmd)
    hit=0
    for i in "${!names[@]}"; do
      case "${names[$i]}" in *"$2"*) echo "${cmds[$i]}"; hit=$((hit + 1)) ;; esac
    done
    if [ "${hit}" -eq 0 ]; then echo "✗ 步骤名里没有匹配 $2 的" >&2; exit 2; fi
    ;;
  *) echo "✗ 合成夹具只认 --list / --emit-cmd" >&2; exit 2 ;;
esac
`

// stepFixtureRegistry —— 合成契约登记表：`S-x` 的 gate 指脚本（能 join 上）· `S-y` 只有粗步表述。
const stepFixtureRegistry = `{
  "schema": "zerg-contract-registry/1",
  "entries": [
    {"id": "S-x", "name": "合成契约一", "truth": "core/x.go", "gate": "scripts/gates/check-x.py",
     "change_class": "B", "change_note": "合成"},
    {"id": "S-y", "name": "合成契约二", "truth": "core/y.go", "gate": "（由 core: go test 覆盖）",
     "change_class": "B", "change_note": "合成"}
  ]
}`

// stepFixtureRoot 造一棵**合成仓**（只放门禁脚本 + 契约登记表 ⇒ 判据全在这两件上）。
func stepFixtureRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"scripts/gates", "core/internal/contract"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatalf("合成目录造不出来：%v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "gates", "precommit-gates.sh"), []byte(stepFixtureScript), 0o755); err != nil {
		t.Fatalf("合成门禁脚本写不出来：%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "internal", "contract", "registry.json"), []byte(stepFixtureRegistry), 0o644); err != nil {
		t.Fatalf("合成契约登记表写不出来：%v", err)
	}
	return root
}

// stepProbeLines 探针输出有几条（空输出 ⇒ 0）。
func stepProbeLines(out string) int {
	if strings.TrimSpace(out) == "" {
		return 0
	}
	return len(strings.Split(strings.TrimRight(out, "\n"), "\n"))
}

// TestImpactSteps_SyntheticFixtureJudgesAllFour —— **合成夹具**上把判据①–④ 逐条判掉。
//
// 为什么用合成件而不是真门禁：判据③ 要证的是「步数**随真源**」—— 只有把真源换成另一份
// **条数不同**的表，才能把「写常量」这件事判出来（真门禁那一个 N 天天在变 ⇒ 拿它当常量
// 反而看不出来）。判据①②④ 同理：夹具能把「子串撞车」「没有一步调用它」摆成定局。
func TestImpactSteps_SyntheticFixtureJudgesAllFour(t *testing.T) {
	root := stepFixtureRoot(t)

	// 判据①②：三枚探针（正控 1 条 · 子串撞车 2 条 · 不存在 ⇒ rc=2）。
	out, rc := zerg.ImpactStepProbeForTest(root, "门S 合成门一（阻断）")
	if rc != 0 || stepProbeLines(out) != 1 || !strings.Contains(out, "scripts/gates/check-x.py") {
		t.Errorf("判据①（正控）：全名 `门S 合成门一（阻断）` 该恰好 1 条命令串，实得 rc=%d · %d 条 · %q",
			rc, stepProbeLines(out), out)
	}
	outShort, rcShort := zerg.ImpactStepProbeForTest(root, "cargo test")
	outLong, rcLong := zerg.ImpactStepProbeForTest(root, "ui: cargo test")
	if rcShort != 0 || rcLong != 0 {
		t.Fatalf("探针退码不该非 0：短=%d · 长=%d", rcShort, rcLong)
	}
	if stepProbeLines(outShort) != 2 || stepProbeLines(outLong) != 1 {
		t.Errorf("判据①（成对负控）：子串撞车那一对应该是 短=%d 条 / 长=%d 条（实得 短=%d / 长=%d）—— "+
			"这就是「必须按全名 + 命中数判」的那一格",
			2, 1, stepProbeLines(outShort), stepProbeLines(outLong))
	}
	outNeg, rcNeg := zerg.ImpactStepProbeForTest(root, zerg.ImpactStepNegativeProbeForTest())
	if rcNeg != 2 || stepProbeLines(outNeg) != 0 {
		t.Errorf("判据②（负控）：不存在的名字 ⇒ 必须 rc=2 且 0 条，实得 rc=%d · %d 条", rcNeg, stepProbeLines(outNeg))
	}

	// 判据③④：把两条契约 id 投影到步名（按需档 = 真拉真源）。
	p := zerg.ImpactStepProjectionForTest(root, true, "S-x", "S-y")
	if p.Status != "取值" {
		t.Fatalf("合成件上该取到数，实得 status=%s · reason=%s", p.Status, p.Reason)
	}
	if p.Total != 4 {
		t.Errorf("判据③：步数该**随真源**（合成门禁自报 4 步），实得 %d —— 写常量就会在这里露出来", p.Total)
	}
	if strings.Join(p.Steps, ",") != "门S 合成门一（阻断）" {
		t.Errorf("join（真同源键 = 脚本路径）：该只接上那一步，实得 %v", p.Steps)
	}
	if got := strings.Join(p.ByID["S-x"], ","); got != "门S 合成门一（阻断）" {
		t.Errorf("S-x 该接到合成门一，实得 %q", got)
	}
	if len(p.ByID["S-y"]) != 0 {
		t.Errorf("S-y 的 gate 只有粗步表述 ⇒ 不该接上任何一步，实得 %v", p.ByID["S-y"])
	}
	if why := p.Unjoined["S-y"]; !strings.Contains(why, "没有门脚本路径") || !strings.Contains(why, "粗步") {
		t.Errorf("判据④：S-y 该写「未接步（gate 里没有门脚本路径 · 不许拿粗步冒充）」，实得 %q", why)
	}
	if p.NegRC != 2 {
		t.Errorf("判据②：投影里那条负控退码该是 2，实得 %d", p.NegRC)
	}
	// 判据①：名字不唯一的那一步**必须**标不可机检（不许猜成哪一步）。
	if len(p.Uncheck) != 1 || !strings.Contains(p.Uncheck[0], "名字不唯一") {
		t.Errorf("判据①：名字不唯一的那一步该进「不可机检」清单，实得 %v", p.Uncheck)
	}
	// 措辞：这一格是**预测**，不许写成「必红」。
	if !strings.Contains(p.Line, "预测") || strings.Contains(p.Line, "必红") {
		t.Errorf("措辞判据：门步那一格必须写「预测」、不许写「必红」，实得 %q", p.Line)
	}

	// 档位成对负控（§4.4「贵项按需」）：**同一条 id** 换档 ⇒ 两个不同的态，不许混成一个
	// —— ① 有候选 + 默认档 = **未机检**（不是「没有」）② 没有候选 + 默认档 = **未接步**（照样能判）。
	cheapX := zerg.ImpactStepProjectionForTest(root, false, "S-x")
	if cheapX.Status != "未机检" || !strings.Contains(cheapX.Line, "--all") {
		t.Errorf("默认档遇上候选该写「未机检 + 怎么拉（--all）」，实得 status=%s · %q", cheapX.Status, cheapX.Line)
	}
	if stepCountRe.MatchString(cheapX.Line) {
		t.Errorf("默认档**不拉**真源 ⇒ 不许出现「本跑 N 步」（不许把没跑的编成数），实得 %q", cheapX.Line)
	}
	cheapY := zerg.ImpactStepProjectionForTest(root, false, "S-y")
	if cheapY.Status != "未拉" || !strings.Contains(cheapY.Line, "未接步") {
		t.Errorf("没有候选的那一条在默认档也该判「未接步」（不用拉真源），实得 status=%s · %q", cheapY.Status, cheapY.Line)
	}
}

// TestImpactSteps_LiveTruthSourceAndRedLine —— **真门禁**上的判据③ + 「会红」接真面（现跑）。
//
// 三跑（目标各不相同，判的是不同一格）：
//
//	① `S-g`（契约态 · 4 条 gate 路径全接得上）⇒ 人面「会红」那一行里出现**现跑的 N**；
//	② `agent/internal/enclosure/contract.go`（③ 命中 `S-b`＋`S-g`：`S-b` 只有粗步表述、
//	   `S-g` 带 `（CLI 门 …）` 门名）⇒ 同一跑里**既有候选也有粗步** ⇒ 默认档该写「未机检」
//	   （**不是**「未接步」：有候选而贵项没拉是两件事），且仍**不编**步数；
//	③ `core/cmd/zerg/check_compat_manifest.go`（③ 命中 `S-a`：gate 里写 `（CLI 门 check-compat-manifest）`）
//	   ⇒ 按需档必须 **join 上那一步**（`scripts/gates/check-compat-manifest.py` 已随 M2 退役：
//	   join 键 = `（CLI 门 …）` 的门名，`.go` 件路径不进步命令串）。
func TestImpactSteps_LiveTruthSourceAndRedLine(t *testing.T) {
	requireDeep(t) // 贵档闸 · 现读见本件头：ZERG_DEEP=1 才跑
	root := repoRootFromCLI(t)
	t.Setenv("ZERG_REPO", root)
	state := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)

	// 真源现跑（含逐名探针）：本跑步数 / 解析条数 / 负控退码 —— 三样都不许由测试写常量。
	snap := zerg.ImpactStepTableOfForTest(root, true)
	if snap.Status != "取值" {
		t.Fatalf("步名真源取不到（%s）：%s", snap.Status, snap.Detail)
	}
	if snap.Total <= 0 || snap.Listed != snap.Total {
		t.Fatalf("`--list` 现跑自报 %d 步 / 解析出 %d 条 —— 不对称就不许拿来当结论", snap.Total, snap.Listed)
	}
	if snap.HeadSHA == "" {
		t.Error("`head_sha` 取不到 ⇒ 按 §7.4 只许当参考（本跑该取得到）")
	}
	if snap.NegRC != 2 {
		t.Errorf("判据②：真门禁上的负控该 rc=2，实得 %d", snap.NegRC)
	}
	if snap.Resolved+snap.Ambiguous+snap.Unresolv != snap.Listed {
		t.Errorf("逐名分类不齐：恰好 1 条 %d + 名字不唯一 %d + 取不到 %d ≠ 清单 %d",
			snap.Resolved, snap.Ambiguous, snap.Unresolv, snap.Listed)
	}
	if len(snap.AmbigNames) != snap.Ambiguous {
		t.Errorf("名字不唯一清单与计数不符：%v vs %d", snap.AmbigNames, snap.Ambiguous)
	}

	// ⓪ 默认档（吃紧档）那一格：有候选但**不拉贵项** ⇒ 必须写「未机检」并给出 `--all`
	//   （同一目标换档 ⇒ 两个不同的态；这一跑**不拉真源**，所以它也是「档位纪律」的现跑证据）。
	// `--yes` 不可省（本件四跑都给）：`impact` 是 D2 档、默认档真写缓存件（`GAP-20260927-140` ①），
	// 闸在 `writeGuardYes` ⇒ 缺它一律 rc=2、六层一层都不跑；本件读的是「会红」行 / 步名真源块，
	// 少了 `--yes` 读到的是闸的拒因（`--dry-run` 不能替代：它提前 return，只出计划件）。
	rc, out, errb := runCapture("impact", "core/cmd/zerg/main.go", "--yes")
	if rc != 0 {
		t.Fatalf("`impact core/cmd/zerg/main.go`（默认档）该退 0，实得 %d · stderr=%s", rc, errb)
	}
	red := lineOf(out, "预测会红：")
	if !strings.Contains(red, "未机检") || !strings.Contains(red, "--all") {
		t.Errorf("默认档遇上候选该写「未机检 + 按需档 --all」，实得 %q", red)
	}
	if stepCountRe.MatchString(red) {
		t.Errorf("默认档不拉真源 ⇒ 不许出现「本跑 N 步」，实得 %q", red)
	}

	// ① 契约目标（**按需档 `--all`**）：人面「会红」那一行必须带**现跑的 N** + 门步（预测）。
	rc, out, errb = runCapture("impact", "S-g", "--all", "--yes")
	if rc != 0 {
		t.Fatalf("`impact S-g` 该退 0，实得 %d · stderr=%s", rc, errb)
	}
	if err := judgeImpactHuman(out, impactHeads); err != nil {
		t.Errorf("人面仍须恒三行：%v · stdout=%q", err, out)
	}
	red = lineOf(out, "预测会红：")
	if !strings.Contains(red, fmt.Sprintf("本跑 %d 步", snap.Total)) {
		t.Errorf("判据③：「会红」行该带**本跑 %d 步**（现跑 · 不许写常量），实得 %q", snap.Total, red)
	}
	if !strings.Contains(red, "门步") || !strings.Contains(red, "预测") || strings.Contains(red, "必红") {
		t.Errorf("「会红」行的门步那一格：要写「预测」、不许写「必红」，实得 %q", red)
	}
	if !strings.Contains(red, "`--list` 现跑") {
		t.Errorf("那一格要明写真源（`--list` 现跑），实得 %q", red)
	}
	// stderr 的步名真源块：判据①②③④ 的可读落点（`warnings[]` 那一格今天落不进去 —— 缺口照实点名）。
	for _, want := range []string{"步名真源与探针", "判据②（负控）", "rc=2", "未接步", "只报数量不报步名", "零副作用"} {
		if !strings.Contains(errb, want) {
			t.Errorf("stderr 的步名真源块里没有 %q", want)
		}
	}

	// ② 同一跑里既有候选（`S-g` 的 `（CLI 门 …）` 门名）也有粗步（`S-b`）：默认档该写「未机检」。
	rc, out, errb = runCapture("impact", "agent/internal/enclosure/contract.go", "--yes")
	if rc != 0 {
		t.Fatalf("`impact agent/internal/enclosure/contract.go` 该退 0，实得 %d · stderr=%s", rc, errb)
	}
	red = lineOf(out, "预测会红：")
	if !strings.Contains(red, "未机检") || !strings.Contains(red, "--all") {
		t.Errorf("同跑里既有候选也有粗步 ⇒ 该写「未机检 + 按需档 --all」（`S-g` 有门名 ⇒ 不是「未接步」），实得 %q", red)
	}
	if strings.Contains(red, "门步：**未接步**") {
		t.Errorf("那一跑有可 join 的候选（`S-g`）⇒ 不许写成「未接步」，实得 %q", red)
	}
	if stepCountRe.MatchString(red) {
		t.Errorf("没有候选就不许编「本跑 N 步」（那一格该只写「未机检」的理由），实得 %q", red)
	}

	// ③ `（CLI 门 …）` 门名那一格（`S-a` · 按需档）：join 键 = 门名（`.go` 件路径不进步命令串）。
	rc, out, errb = runCapture("impact", "core/cmd/zerg/check_compat_manifest.go", "--all", "--yes")
	if rc != 0 {
		t.Fatalf("`impact core/cmd/zerg/check_compat_manifest.go` 该退 0，实得 %d · stderr=%s", rc, errb)
	}
	red = lineOf(out, "预测会红：")
	if !strings.Contains(red, "兼容清单") {
		t.Errorf("`S-a` 该 join 上「门㊺ 兼容清单…」（键 = `（CLI 门 check-compat-manifest）` 的门名），实得 %q", red)
	}
	if strings.Contains(red, "门步：**未接步**") {
		t.Errorf("`S-a` 已 join ⇒ 那一格不许再写「未接步」，实得 %q", red)
	}
	if !strings.Contains(errb, "check-compat-manifest ⇒ ") {
		t.Errorf("stderr 的 join 块里该有 `S-a · check-compat-manifest ⇒ <那一步>` 那一行，stderr=%s", tailOf(errb, 12))
	}
	if !strings.Contains(red, fmt.Sprintf("本跑 %d 步", snap.Total)) {
		t.Errorf("这一跑拉过真源 ⇒ 那一格该带本跑 %d 步，实得 %q", snap.Total, red)
	}
	// 零副作用：三跑都不许在状态目录里落审计件（只读探针 · 不落审计）。
	assertNoAuditWrites(t, state)
}

// TestImpactSteps_SameOutputAndNoSideEffects —— `M8`：同一目标两跑 ⇒ 人面与 `items` **逐字节相同**；
// 且两跑都不许落任何件（干跑那一条 discipline 的四条在 `B1` 这一档同样成立）。
func TestImpactSteps_SameOutputAndNoSideEffects(t *testing.T) {
	requireDeep(t) // 贵档闸 · 现读见本件头：ZERG_DEEP=1 才跑
	root := repoRootFromCLI(t)
	t.Setenv("ZERG_REPO", root)
	state := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)

	// 四跑都给 `--yes`：缺它一律 rc=2（D2 档闸），两跑「逐字相同」就成了「两条拒因相同」= 假绿。
	rc1, out1, _ := runCapture("impact", "S-g", "--all", "--yes")
	rc2, out2, errb2 := runCapture("impact", "S-g", "--all", "--yes")
	if rc1 != rc2 {
		t.Fatalf("同一口令两跑退码不同：%d vs %d", rc1, rc2)
	}
	if out1 != out2 {
		t.Errorf("同一目标两跑人面不逐字相同（`M8`）：\n① %q\n② %q", out1, out2)
	}
	if !strings.Contains(errb2, "步名真源与探针") {
		t.Errorf("第二跑没有步名真源块 ⇒ 两跑不是同一条路：%s", errb2)
	}
	rc3, out3, _ := runCapture("impact", "S-g", "--json", "what,why,how,red", "--yes")
	rc4, out4, _ := runCapture("impact", "S-g", "--json", "what,why,how,red", "--yes")
	if rc3 != rc4 || out3 != out4 {
		t.Errorf("机器面两跑不逐字相同（`M8`）：rc %d/%d", rc3, rc4)
	}
	if !strings.Contains(out3, "\"red\"") {
		t.Errorf("`items` 里该有四字段（`red` 是「会红」闭集那一格）：%q", out3)
	}
	assertNoAuditWrites(t, state)
}

// assertNoAuditWrites 状态目录里**不许落审计/新建的旁路件**（`zerg impact` 只读：探针也只读）。
// 注意：`A5` 的落盘缓存（`impact-cache/`）是**设计内的写**（那一档本就落盘）⇒ 不在这条判据里。
func assertNoAuditWrites(t *testing.T, state string) {
	t.Helper()
	ents, err := os.ReadDir(state)
	if err != nil {
		t.Fatalf("状态目录读不到：%v", err)
	}
	for _, e := range ents {
		name := e.Name()
		if strings.Contains(name, "audit") || strings.Contains(name, "backfill") {
			t.Errorf("只读面落了审计/回填件：%s（`impact` 不落审计 · 回填属 `B3`）", name)
		}
	}
}

// ── 本片 A：join 的门名键改成**整名相等**（前缀相撞不许错连）──────────────────────────

// stepPrefixScript —— 合成门禁：两步，命令串分别是 `zerg gate check 门1` / `zerg gate check 门135`
// （`门1` ⊂ `门135`：**子串口径必然错连**，整名口径必须互不连通）。
const stepPrefixScript = `#!/usr/bin/env bash
# 合成门禁（前缀相撞夹具）：2 步 · 只读两入口。
names=("门P 前缀一（阻断）" "门P 前缀二（阻断）")
cmds=("zerg gate check 门1" "zerg gate check 门135")
case "${1:-}" in
  --list)
    echo "── 步骤清单（scope 模式 名称）──"
    echo "   gates tri    门P 前缀一（阻断）"
    echo "   gates tri    门P 前缀二（阻断）"
    echo "共 2 步"
    ;;
  --emit-cmd)
    hit=0
    for i in "${!names[@]}"; do
      case "${names[$i]}" in *"$2"*) echo "${cmds[$i]}"; hit=$((hit + 1)) ;; esac
    done
    if [ "${hit}" -eq 0 ]; then echo "✗ 步骤名里没有匹配 $2 的" >&2; exit 2; fi
    ;;
  *) echo "✗ 合成夹具只认 --list / --emit-cmd" >&2; exit 2 ;;
esac
`

// stepPrefixRegistry —— 两条契约的 gate 各写一道门名（`门1` / `门135`）。
const stepPrefixRegistry = `{
  "schema": "zerg-contract-registry/1",
  "entries": [
    {"id": "S-p1", "name": "前缀相撞一", "truth": "core/p1.go", "gate": "core/p1.go（CLI 门 门1）",
     "change_class": "B", "change_note": "合成"},
    {"id": "S-p2", "name": "前缀相撞二", "truth": "core/p2.go", "gate": "core/p2.go（CLI 门 门135）",
     "change_class": "B", "change_note": "合成"}
  ]
}`

// stepPrefixRoot 合成仓（门禁脚本 + 登记表）。
func stepPrefixRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"scripts/gates", "core/internal/contract"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatalf("合成目录造不出来：%v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "gates", "precommit-gates.sh"), []byte(stepPrefixScript), 0o755); err != nil {
		t.Fatalf("合成门禁脚本写不出来：%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "internal", "contract", "registry.json"), []byte(stepPrefixRegistry), 0o644); err != nil {
		t.Fatalf("合成契约登记表写不出来：%v", err)
	}
	return root
}

// TestImpactSteps_GateNameExactMatchNotPrefix —— **门名键按整名相等**：`门1` 只接连 `门1` 那一步，
// 不许把 `门135` 连上（子串口径就会静默错连）。
//
// 负控（同一条断言的反面 · 有牙）：用**子串口径**（= 改前那一版，见
// `zerg.ImpactStepContainsCaliberForTest`）重算同一批行 ⇒ 必须**多连一条** ⇒ 上面那条断言在
// 旧口径下必红。若负控不多连（= 夹具没有前缀相撞），本测试同样判红（探针失去意义）。
func TestImpactSteps_GateNameExactMatchNotPrefix(t *testing.T) {
	root := stepPrefixRoot(t)

	// 结构解析：门名取 `gate check` 后面那**一个** token（不是子串命中）。
	if nm := zerg.ImpactStepCmdGateNameForTest("zerg gate check 门135"); nm != "门135" {
		t.Fatalf("结构解析该取出 `门135`，实得 %q", nm)
	}
	if nm := zerg.ImpactStepCmdGateNameForTest("gofmt -l core"); nm != "" {
		t.Fatalf("不是 `gate check` 的命令串该给空名，实得 %q", nm)
	}
	keys := zerg.ImpactStepJoinKeysForTest(stepPrefixRegistrySpec)
	if len(keys) != 1 || keys[0].Kind != "cli" || keys[0].Value != "门1" {
		t.Fatalf("`（CLI 门 门1）` 该解析出 1 条 cli 键（门1），实得 %+v", keys)
	}

	p := zerg.ImpactStepProjectionForTest(root, true, "S-p1", "S-p2")
	if p.Status != "取值" {
		t.Fatalf("合成件上该取到数，实得 status=%s · reason=%s", p.Status, p.Reason)
	}
	if got := strings.Join(p.ByID["S-p1"], ","); got != "门P 前缀一（阻断）" {
		t.Errorf("`门1` 该只连上「门P 前缀一（阻断）」那一步，实得 %q（连上别的就是**前缀错连**）", got)
	}
	if got := strings.Join(p.ByID["S-p2"], ","); got != "门P 前缀二（阻断）" {
		t.Errorf("`门135` 该只连上「门P 前缀二（阻断）」那一步，实得 %q", got)
	}
	if len(p.Steps) != 2 {
		t.Errorf("两条契约各连一步 ⇒ 投影该 2 步（去重后），实得 %d：%v", len(p.Steps), p.Steps)
	}
	if strings.Contains(p.Line, "未接步") {
		t.Errorf("两条都接上了 ⇒ 那一格不许写「未接步」，实得 %q", p.Line)
	}

	// 负控：子串口径（改前那一版）在**同一批行**上必须把 `门1` 连到两条 ⇒ 旧口径下上面那条断言必红。
	rows := []zerg.ImpactStepRowForTest{
		{Name: "门P 前缀一（阻断）", Cmd: "zerg gate check 门1"},
		{Name: "门P 前缀二（阻断）", Cmd: "zerg gate check 门135"},
	}
	old := zerg.ImpactStepContainsCaliberForTest(rows, "门1")
	if len(old) != 2 {
		t.Fatalf("负控失效：子串口径该把 `门1` 错连到 **2** 步（`门1` ⊂ `门135`），实得 %d 条 %v —— "+
			"夹具没有前缀相撞 ⇒ 这条探针没有牙", len(old), old)
	}
	if old[0] != "门P 前缀一（阻断）" || old[1] != "门P 前缀二（阻断）" {
		t.Fatalf("负控名单不对：%v", old)
	}
	// 同一批行上整名口径必须只给 1 条（这就是实现里那一条判定）。
	n := 0
	for _, r := range rows {
		if zerg.ImpactStepMatchesKeyForTest(r.Cmd, "cli", "门1") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("整名口径在 `门1` 上该只命中 1 步，实得 %d", n)
	}
}

// stepPrefixRegistrySpec 上面夹具里 `S-p1` 的 gate 原文（取键那一格用自己的真源形态）。
const stepPrefixRegistrySpec = "core/p1.go（CLI 门 门1）"

// ── 本片 B：`covered_by_test`（五条 B 档契约）——接测试面，函数名机验 ─────────────────

// stepTestModGoMod 合成 Go 模块（`go test -list` 的最小可跑面：没有外部依赖 ⇒ 不起网）。
const stepTestModGoMod = "module zergfixture\n\ngo 1.22\n"

// stepTestModMain 合成包（`package main` + 空 main：只为了让 `go test -list` 编得过）。
const stepTestModMain = "package main\n\nfunc main() {}\n"

// stepTestModTest 合成测试件：`TestAlpha` / `TestBeta` 真存在（`TestNotExist` **故意不存在**）。
const stepTestModTest = `package main

import "testing"

func TestAlpha(t *testing.T) {}
func TestBeta(t *testing.T)  {}
`

// stepTestRegistry `covered_by_test` 的四种形态（真名 / 带包前缀 / 假名 / 没写）。
const stepTestRegistry = `{
  "schema": "zerg-contract-registry/1",
  "entries": [
    {"id": "S-t1", "name": "测试面一", "truth": "core/t1.go", "gate": "（由 core: go test 覆盖）",
     "change_class": "B", "change_note": "合成", "covered_by_test": ["TestAlpha"]},
    {"id": "S-t2", "name": "测试面二", "truth": "core/t2.go", "gate": "（由 core: go test 覆盖）",
     "change_class": "B", "change_note": "合成",
     "covered_by_test": ["core/cmd/zerg#TestBeta", "TestAlpha"]},
    {"id": "S-t3", "name": "假名", "truth": "core/t3.go", "gate": "（由 core: go test 覆盖）",
     "change_class": "B", "change_note": "合成", "covered_by_test": ["core/cmd/zerg#TestNotExist"]},
    {"id": "S-t4", "name": "没写测试", "truth": "core/t4.go", "gate": "（由 core: go test 覆盖）",
     "change_class": "B", "change_note": "合成"},
    {"id": "S-t5", "name": "部分未覆盖", "truth": "core/t5.go", "gate": "（由 core: go test 覆盖）",
     "change_class": "B", "change_note": "合成", "covered_by_test": ["TestAlpha"],
     "covered_by_test_gap": "合成：某一条判据没找到测试"}
  ]
}`

// stepTestRoot 合成仓：门禁脚本（本档不该被拉）+ 登记表 + 一个真能跑 `go test -list` 的模块。
func stepTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dirs := []string{"scripts/gates", "core/internal/contract", "core/cmd/zerg"}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatalf("合成目录造不出来：%v", err)
		}
	}
	write := func(rel, body string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(body), mode); err != nil {
			t.Fatalf("%s 写不出来：%v", rel, err)
		}
	}
	write("scripts/gates/precommit-gates.sh", stepPrefixScript, 0o755)
	write("core/internal/contract/registry.json", stepTestRegistry, 0o644)
	write("core/go.mod", stepTestModGoMod, 0o644)
	write("core/cmd/zerg/main.go", stepTestModMain, 0o644)
	write("core/cmd/zerg/x_test.go", stepTestModTest, 0o644)
	return root
}

// TestImpactSteps_CoveredByTestMachineCheck —— `covered_by_test` 的机验（本片 B 的判据）：
//
//	① 函数名在 `go test -list '.*' <包>` 里查得到 ⇒ 那一格是 **已接（测试面）**（`Gate` 里没有 join 键
//	  也能接上 —— 不是「未接步」，也不是假绿：机验面就是真跑那一条 `-list`）；
//	② 函数名查不到 ⇒ **判红并点名**（`Status=不可机检` + 名字逐字进理由）；
//	③ 没写 `covered_by_test` ⇒ 照旧「未接步」（不许拿粗步冒充）；
//	④ 默认档（不带 `--all`）⇒ **未机检**（`go test -list` 也是贵项 ⇒ 与真源探针同一条预算纪律）；
//	⑤ `covered_by_test_gap` 照实带出来（找到一半 ≠ 全覆盖）。
func TestImpactSteps_CoveredByTestMachineCheck(t *testing.T) {
	root := stepTestRoot(t)

	// ① 查得到 ⇒ 已接（测试面）· 不带包前缀的那条走默认包 `core/cmd/zerg`。
	p := zerg.ImpactStepProjectionForTest(root, true, "S-t1", "S-t2")
	if p.Status != "测试面" {
		t.Fatalf("两条都只有测试面接线 ⇒ status 该是「测试面」，实得 %s · reason=%s", p.Status, p.Reason)
	}
	if len(p.TestRed) != 0 {
		t.Fatalf("真函数名不该判红：%v", p.TestRed)
	}
	if got := strings.Join(p.TestCovered["S-t1"], ","); got != "TestAlpha" {
		t.Errorf("S-t1 该接上 `TestAlpha`，实得 %q", got)
	}
	if got := strings.Join(p.TestCovered["S-t2"], ","); got != "core/cmd/zerg#TestBeta,TestAlpha" {
		t.Errorf("S-t2 该接上两条（带包前缀 + 默认包），实得 %q", got)
	}
	if p.TestRan <= 0 {
		t.Errorf("机验必须真跑 `go test -list`（本跑包数该 > 0），实得 %d", p.TestRan)
	}
	if !strings.Contains(p.Line, "已接（测试面）") {
		t.Errorf("人面那一格该写「已接（测试面）」，实得 %q", p.Line)
	}
	if !strings.Contains(p.Line, "TestAlpha") {
		t.Errorf("人面那一格该点名函数（证据面），实得 %q", p.Line)
	}
	if stepCountRe.MatchString(p.Line) {
		t.Errorf("没拉步表 ⇒ 不许编「本跑 N 步」，实得 %q", p.Line)
	}
	if strings.Contains(p.Line, "门步：**未接步**") {
		t.Errorf("已接（测试面）的那几条不许再写「未接步」，实得 %q", p.Line)
	}

	// ② 假函数名 ⇒ 判红 + 点名（**不许**当覆盖到）。
	pRed := zerg.ImpactStepProjectionForTest(root, true, "S-t3")
	if pRed.Status != "不可机检" {
		t.Fatalf("`covered_by_test` 写了查不到的函数名 ⇒ 必须判红（不可机检），实得 %s", pRed.Status)
	}
	if len(pRed.TestRed) == 0 || !strings.Contains(strings.Join(pRed.TestRed, " "), "TestNotExist") {
		t.Errorf("判红必须**点名**那个查不到的函数（TestNotExist），实得 %v", pRed.TestRed)
	}
	if !strings.Contains(pRed.Line, "TestNotExist") || !strings.Contains(pRed.Line, "不可机检") {
		t.Errorf("人面那一格也该点名 + 标不可机检，实得 %q", pRed.Line)
	}
	if strings.Contains(pRed.Line, "已接（测试面）") {
		t.Errorf("判红的那一跑不许出现「已接（测试面）」，实得 %q", pRed.Line)
	}

	// ③ 没写 `covered_by_test` ⇒ 未接步（口径没被放宽）。
	pNone := zerg.ImpactStepProjectionForTest(root, true, "S-t4")
	if pNone.Status != "未拉" || !strings.Contains(pNone.Line, "未接步") {
		t.Errorf("没写 `covered_by_test` 的条目该照旧「未接步」，实得 status=%s · %q", pNone.Status, pNone.Line)
	}

	// ④ 默认档：有测试面候选也**不拉**（贵项纪律不变）。
	pCheap := zerg.ImpactStepProjectionForTest(root, false, "S-t1")
	if pCheap.Status != "未机检" || !strings.Contains(pCheap.Line, "--all") {
		t.Errorf("默认档遇上测试面候选该写「未机检 + --all」，实得 status=%s · %q", pCheap.Status, pCheap.Line)
	}
	if pCheap.TestRan != 0 {
		t.Errorf("默认档一次 `go test -list` 都不许起，实得 %d 个包", pCheap.TestRan)
	}

	// ⑤ 未覆盖面照实带出（找到一半 ≠ 全覆盖）。
	pGap := zerg.ImpactStepProjectionForTest(root, true, "S-t5")
	if got := pGap.TestGap["S-t5"]; !strings.Contains(got, "没找到测试") {
		t.Errorf("`covered_by_test_gap` 该照实带出来，实得 %q", got)
	}
}
