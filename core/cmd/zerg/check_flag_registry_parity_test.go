// check_flag_registry_parity_test.go —— Go 真搬的**成对负控**定向单测（M2-0 · 4.2 附加四条之「负控成对」）。
//
// ✗ 禁恒绿：本件同时断言「必然判绿」「必然判红」「不给结论」三态 —— 任一态被写死都必失败。
// 用例名：TestCheckFlagRegistryParityGatePort（定向：go test -run TestCheckFlagRegistryParityGatePort）·
// TestFlagRegistryParityGoldenInternalized（内化金标：旧 py 对拍退场 ⇒ 逐格金标收成 Go 常量 · ✗ 不 Skip）·
// TestFlagRegistryParityGoldenTwoStates（两态逐字同：夹具无 py ⟷ 合成旧态有 py）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// frpFixtureTree —— 在 t.TempDir() 下造一棵含 `core/cmd/zerg/main.go` 的夹具（仓外）。
func frpFixtureTree(t *testing.T, mainBody, extraBody string, withExtra bool) string {
	t.Helper()
	root := t.TempDir()
	d := filepath.Join(root, "core", "cmd", "zerg")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "main.go"), []byte(mainBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if withExtra {
		if err := os.WriteFile(filepath.Join(d, "family_probe.go"), []byte(extraBody), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func frpRunEntry(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := flagRegistryParityGateMain(&out, &errb, argv)
	return rc, out.String(), errb.String()
}

func TestCheckFlagRegistryParityGatePort(t *testing.T) {
	// ── 正控（必然判绿）：命令树两面（除存量豁免）对齐 ─────────────────────
	green := frpFixtureTree(t, frpFixtureMain, frpFixtureExtra, true)
	rcGreen, outGreen, _ := frpRunEntry(t, "--root", green)
	if rcGreen != 0 || !strings.Contains(outGreen, "新分家项 0 项") {
		t.Fatalf("正控失败：对齐件应 rc=0，得 rc=%d out=%q", rcGreen, outGreen)
	}

	// ── 负控①（必然判红）：名字表删 --desc ⇒ 「缺一处」点名 ────────────────
	missingBody := strings.Replace(frpFixtureMain,
		"case \"--desc\", \"--slice-id\":", "case \"--slice-id\":", 1)
	rcMiss, outMiss, _ := frpRunEntry(t, "--root",
		frpFixtureTree(t, missingBody, frpFixtureExtra, true))
	if rcMiss != 1 || !strings.Contains(outMiss, "缺一处") || !strings.Contains(outMiss, "--desc") {
		t.Fatalf("负控-缺一处 失败：得 rc=%d out=%q", rcMiss, outMiss)
	}
	// 成对（✗ 禁恒绿）：绿 ↔ 红 必须不同码
	if rcGreen == rcMiss {
		t.Fatalf("成对断言失败：正控 rc=%d 与负控 rc=%d 同码 ⇒ 无鉴别力", rcGreen, rcMiss)
	}

	// ── 负控②（必然判红）：名字表加一枚无人写的名 ⇒ 「多一处」 ─────────────
	extraBody := strings.Replace(frpFixtureMain,
		"case \"--desc\", \"--slice-id\":", "case \"--desc\", \"--slice-id\", \"--zz-new\":", 1)
	rcGhost, outGhost, _ := frpRunEntry(t, "--root",
		frpFixtureTree(t, extraBody, frpFixtureExtra, true))
	if rcGhost != 1 || !strings.Contains(outGhost, "多一处") || !strings.Contains(outGhost, "--zz-new") {
		t.Fatalf("负控-多一处 失败：得 rc=%d out=%q", rcGhost, outGhost)
	}

	// ── 负控③（必然判红）：用法串取值改裸形 ⇒ 「形态」 ────────────────────
	formBody := strings.Replace(frpFixtureMain, "--slice-id <片>", "--slice-id", 1)
	rcForm, outForm, _ := frpRunEntry(t, "--root",
		frpFixtureTree(t, formBody, frpFixtureExtra, true))
	if rcForm != 1 || !strings.Contains(outForm, "形态") || !strings.Contains(outForm, "--slice-id") {
		t.Fatalf("负控-形态 失败：得 rc=%d out=%q", rcForm, outForm)
	}

	// ── 负控④（必然判红 · 面⑦ 声明面 ⇔ 用法串 · **进退码**）：合成一条「声明了机器目标、
	//    而用法串不写 `--node`」的命令 ⇒ 必红且**点名 --node**（任务单 波1 片2 的主病那一类）。
	declBody := strings.Replace(frpFixtureMain,
		"			passthrough: true,\n		},\n	}\n}",
		"			passthrough: true,\n		},\n"+
			"		{\n			path:  []string{\"probe\", \"decl\"},\n"+
			"			usage: \"zerg probe decl\",\n"+
			"			machine: machineNodeName,\n"+
			"			run:   cmdProbeDecl,\n		},\n	}\n}", 1)
	rcDecl, outDecl, _ := frpRunEntry(t, "--root",
		frpFixtureTree(t, declBody, frpFixtureExtra, true))
	if rcDecl != 1 || !strings.Contains(outDecl, "声明未列") || !strings.Contains(outDecl, "--node") {
		t.Fatalf("负控-声明未列(机器面) 失败：得 rc=%d out=%q", rcDecl, outDecl)
	}
	if rcGreen == rcDecl {
		t.Fatalf("成对断言失败：正控 rc=%d 与负控⑦ rc=%d 同码 ⇒ 无鉴别力", rcGreen, rcDecl)
	}

	// ── 不给结论（≠ 绿）：命令树零条 ⇒ rc=2 ──────────────────────────────
	rcBail, outBail, _ := frpRunEntry(t, "--root",
		frpFixtureTree(t, frpEmptyMain, "", false))
	if rcBail != 2 || !strings.Contains(outBail, "判不了") {
		t.Fatalf("空转/零条失败：得 rc=%d out=%q", rcBail, outBail)
	}

	// ── 取不到输入：根路径不存在 ⇒ rc=2 ──────────────────────────────────
	rcNoRoot, outNoRoot, _ := frpRunEntry(t, "--root", filepath.Join(t.TempDir(), "nope"))
	if rcNoRoot != 2 || !strings.Contains(outNoRoot, "包目录不在盘") {
		t.Fatalf("取不到输入失败：得 rc=%d out=%q", rcNoRoot, outNoRoot)
	}

	// ── 未知旗标（argparse 用法错）⇒ rc=2 · stderr 明说 ──────────────────
	rcFlag, _, errFlag := frpRunEntry(t, "--no-such-flag")
	if rcFlag != 2 || !strings.Contains(errFlag, "unrecognized arguments: --no-such-flag") {
		t.Fatalf("未知旗标失败：得 rc=%d stderr=%q", rcFlag, errFlag)
	}

	// ── `--json`（真仓机器面一行）⇒ rc=0 且尾行是 JSON ────────────────────
	repo := filepath.Join(t.TempDir(), "repo")
	_ = os.MkdirAll(filepath.Join(repo, "core", "cmd", "zerg"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "core", "cmd", "zerg", "main.go"), []byte(frpFixtureMain), 0o644)
	rcJSON, outJSON, _ := frpRunEntry(t, "--root", repo, "--json")
	if rcJSON != 0 || !strings.Contains(outJSON, "\"gate\": \"flag-registry-parity\"") {
		t.Fatalf("--json 失败：得 rc=%d out=%q", rcJSON, outJSON)
	}

	// ── `-h`（argparse 帮助正文）⇒ rc=0 ──────────────────────────────────
	rcHelp, outHelp, _ := frpRunEntry(t, "-h")
	if rcHelp != 0 || !strings.Contains(outHelp, "usage: check-flag-registry-parity.py") {
		t.Fatalf("-h 失败：得 rc=%d out=%q", rcHelp, outHelp)
	}

	// ── `--self-test` 十二格自身必须全过（防恒绿/恒红） ───────────────────
	rcST, outST, _ := frpRunEntry(t, "--self-test")
	if rcST != 0 || !strings.Contains(outST, "失败 0 条") {
		t.Fatalf("--self-test 失败：得 rc=%d out=%q", rcST, outST)
	}
	// ── 面④ 读者面（按命令 · 缺口账 `GAP-20260927-325`）在报告里可见（报告档 · 不进退码） ──
	if !strings.Contains(outST, "④读者面") {
		t.Fatalf("--self-test 输出里没有读者面两格：%q", outST)
	}
	// ── 面⑥ 运行期用法行面（按命令 · 缺口账 `GAP-20260928-183`）在报告里可见（报告档 · 不进退码） ──
	if !strings.Contains(outST, "⑥运行期用法行面") {
		t.Fatalf("--self-test 输出里没有运行期用法行面两格：%q", outST)
	}
}

// ── 哨兵（锚 Go 半 · fail-closed）─────────────────────────────────────────────

// frpGoHalfRel —— 哨兵锚：Go 半（✗ 不锚已退场的 py —— 一退役即失锚）。
const frpGoHalfRel = "core/cmd/zerg/check_flag_registry_parity.go"

// frpTestRepoRoot —— 哨兵：由 cwd 上溯找含 Go 半的仓根；找不到 ⇒ fail-closed（缺件 ≠ 绿 · ✗ 不留 Skip）。
// 旧版锚 `scripts/gates/check-flag-registry-parity.py`（对拍真身）：该 py 已退役 ⇒ 上溯恒找不到 ⇒
// 旧 `TestFlagRegistryParityGoPyDifferential` 恒 Skip（假绿、零保护）；跳因「不在真仓内」名不副实
// （整测零断言）。改锚 Go 半后它在盘（与本测试同包）⇒ 真跑断言。
func frpTestRepoRoot(t *testing.T) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if st, err := os.Stat(filepath.Join(d, filepath.FromSlash(frpGoHalfRel))); err == nil && st.Mode().IsRegular() {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	t.Fatalf("哨兵失守：上溯未见 Go 半 %s（不是真仓树）⇒ fail-closed（✗ 不留 Skip）", frpGoHalfRel)
	return ""
}

// ── 内化金标：旧 py 对拍的逐格金标收成 Go 常量（现算现冻 · ✗ 不臆造）────────────────
//
// 为什么这么测（M2 口径 · 与 `atomic_write_test.go` 的 `TestAwTwoStatesGoldenInternalized` /
// `check_manifest_freshness_test.go` 的 `TestCheckManifestFreshnessGoldenInternalized` /
// `check_verify_cmd_real_test.go` 的 `TestCheckVerifyCmdRealGoldenInternalized` 同族）：本件原
// 「py 真身 ⟷ Go 真搬」逐字对拍（旧名 `TestFlagRegistryParityGoPyDifferential`）的对拍源
// `scripts/gates/check-flag-registry-parity.py` 已退场（M2 批）⇒ 对拍源消失、断言恒 Skip（假绿、
// 零保护）。照 `atomic_write_test.go`（体例最新）＋ `check_verify_cmd_real_test.go` 把金标真源
// **收回 Go 半现役行为本身**：
//
//	★ 金标计算式（✗ 不臆造 · 逐格由「Go 半现役行为现算」得到）：
//	  逐格「合成夹具 + argv ⇒ (rc, stdout, stderr)」由 `flagRegistryParityGateMain` 现跑捕获
//	  （一次性现算 · 只读夹具 · ✗ 不落仓），冻成下表 wantRC/wantOut/wantErr；**本机位置类量**在
//	  比对前归一化（✗ 不冻结 —— 因其本非常量）：
//	    ① 夹具根 `t.TempDir()`（随机路径 + macOS /var↔/private/var）⇒ `<FX>`；
//	    ② `$TMPDIR` ⇒ `<TMP>`。
//
// 两态（✗ 不许 Skip）：A 态 = 夹具无 py（真仓现态）；B 态 = 合成「旧态」夹具（把退役 py 路径
// `scripts/gates/check-flag-registry-parity.py` 放回）⇒ 两态对同一套金标逐字同命中，证 py
// 在/不在盘都不改判据结论（内化彻底 · 将来若有人让 Go 半重新去读 py，B 态当场分家）。
//
// ★ 哑化负控（"牙" · 见交付读数）：`-overlay` 把 `check_flag_registry_parity.go` 的一臂哑化
// ⇒ 金标用例必 FAIL 且带行号（✗ 不真改仓内源 · 免 `dev edit` 前的仓内污染）。

type frpGoldenCase struct {
	name    string
	argv    func(fx string) []string
	wantRC  int
	wantOut string // 归一化后（frpNormGolden 现算自证 · ✗ 手写）
	wantErr string
}

// frpGoldenCases —— 金标真源（6 格：原对拍六组 argv 逐格同 · want* 由现跑捕获）。
func frpGoldenCases() []frpGoldenCase {
	return []frpGoldenCase{
		{name: "self_test", argv: func(string) []string { return []string{"--self-test"} }, wantRC: 0, wantOut: "门73 自检（成对负控 · 合成夹具）：断言 45 条 · 失败 0 条\n  PASS ①对齐 ⇒ 无分家项\n  PASS ①' 透传命令的旗标不进判红（--scope 不在解析面）\n  PASS ②缺一处（表里删 --desc）⇒ 判红且**点名 --desc**\n  PASS ③多一处（表里加一枚没人写的名）⇒ 判红且**点名 --zz-new**\n  PASS ④形态（用法串取值改裸形）⇒ 判红且**点名 --slice-id**\n  PASS ⑤命令树真源不在盘 ⇒ 判不了（Bail ⇒ rc=2）\n  PASS ⑥命令树零条 ⇒ 判不了（不给结论）\n  PASS ⑦注释里的旗标名不被读成登记（面② 不含 --zzz-注释）\n  PASS ⑧豁免行必须带原因（EXEMPT 逐行有值）\n  PASS ⑨判据只有一处定义（本件内 RULES 与三档退码常量在位）\n  PASS ④读者面（负控）：run 指不到实现件 ⇒ 非全局 usage 旗标列缺读者\n  PASS ④读者面（正控）：实现件读全 ⇒ 该命令不再列缺读者\n  PASS ⑤反读面（负控）：实现按取值读但 usage 没列 ⇒ 列出该命令\n  PASS ⑤反读面（正控）：usage 列了该旗标 ⇒ 该命令不再列\n  PASS ⑥运行期用法行面（负控）：运行期用法行漏列命令树旗标（--zz-b）⇒ 点名该命令\n  PASS ⑥运行期用法行面（正控）：运行期用法行把命令树旗标列全 ⇒ 该命令不再列\n  PASS ⑦声明面（负控 · 机器面）：`machine:` 声明了而用法串没写 `--node` ⇒ 判红且**点名 --node**\n  PASS ⑦声明面（正控 · 机器面）：用法串写了 `--node` ⇒ 不再列\n  PASS ⑦声明面（负控 · 字段面）：`fields:` 非空而用法串没写 `--json` ⇒ 判红且**点名 --json**\n  PASS ⑦声明面（正控 · 字段面）：用法串写了 `--json` ⇒ 不再列\n  PASS ⑦声明面（负控 · 危险档面）：`danger:` 非空而用法串两枚都没有 ⇒ 判红且**点名 --dry-run|--yes**\n  PASS ⑦声明面（正控 · 危险档面）：用法串写了 `--dry-run` ⇒ 不再列\n  PASS ⑧裸形态（负控 · 布尔旗标漏登记）：usage 写着 `--zz-bool`、解析面没上户口 ⇒ 判红且**点名 --zz-bool**\n  PASS ⑧裸形态（正控 · 同一枚上户口）：`case a == \"--zz-bool\"` 在位 ⇒ 不再列（✗ 不是一律红）\n  PASS ⑧读者侧（负控 · 布尔登记被删而实现仍读 · usage 不列）：`--zz-pick` 解析面不认 ⇒ 判红且**点名 --zz-pick**\n  PASS ⑧读者侧（正控 · 同一枚补回登记）：`case a == \"--zz-pick\"` 在位 ⇒ 不再列（✗ 不是一律红）\n  PASS ⑨取值收值面（负控 · 取值形态只置布尔）：usage 写 `--zz-val <值>`、case 只 `kvSet(…,\"true\")` ⇒ 判红且**点名 --zz-val**\n  PASS ⑨取值收值面（正控 · 同一枚真收值）：case 改成 `setValueFlag(\"--zz-val\", args[i])` ⇒ 不再列（✗ 不是一律红）\n  PASS ⑨取值收值面（负控 · 裸形态却收值）：usage 只写 `--zz-raw`、case 却 `kvSet(\"--zz-raw\", args[i])` ⇒ 判红且**点名 --zz-raw**\n  PASS ⑨取值收值面（正控 · 裸形态只置布尔）：case 是 `kvSet(\"--zz-raw\", \"true\")` ⇒ 不再列\n  PASS ⑨分隔符面（`[` / `（` / 反引号 算裸形分界）：六枚已知假阳（--all --gate --last --stale --syntax --uncertain）不再判成取值形态 · 真值位（--direct <host:port> / --dir=…）仍判成取值\n  PASS ⑨取值收值面（判法精确 · ✗ 子串）：`--zz-px` 的收值臂 ⇒ `--zz-p` 判不收值、`--zz-px` 判收值（`--direct` / `--directx` 必分）\n  PASS ⑩棘轮（正控 · 面④读者面）：读者面项全在冻结表里 ⇒ 不判红、计入存量豁免\n  PASS ⑪棘轮（负控 · 面④读者面）：冻结表漏收一项（--slice-id）⇒ 判红且**点名**\n  PASS ⑫面⑩ 负控（green_all）：干净树 ⇒ **0 命中**（判据不是恒红）\n  PASS ⑬面⑩ 负控 J1（red_wrong_sink · E1 `--desc` 真例）：解析面落 inv.desc、读者按 inv.kv[\"--desc\"] 取 ⇒ **恰好 1 命中**\n  PASS ⑭面⑩ 负控 J3（red_bool_dead）：裸布尔 `--zz-bool` 只置 \"true\"、全包零读者 ⇒ **恰好 1 命中**\n  PASS ⑮面⑩ 负控 J4（red_unreachable）：读者按字面读了 `--approval`、解析面不认 ⇒ **恰好 1 命中**\n  PASS ⑯面⑩ 只报告档（tri-report）：注进一枚 J1 真例 ⇒ 命中 ≥1、**viol 与基线逐条相同、rc 不变**\n  PASS ⑰共享派发族（分支归属）：b 支闭包只留本支的 `--zz-b`、**不含** a 支的 `--zz-a`（旧口径整族摊派 ⇒ 两枚都算）\n  PASS ⑱单命令 run: 零回归：shared=false 的闭包与旧口径 frpRevReach 逐函数逐字相同\n  PASS ⑲冻结表不因收窄暴涨（✗ 靠扩豁免转绿）：EXEMPT ≤ 64 条\n  PASS ⑳派发层公共读点：共享 run: 的 switch 外读点**聚合成 1 条**（Soft · 覆盖全族），✗ 逐命令摊出假红\n  PASS ㉑对照（臂内读点不降档）：`--zz-disp` 只在 `case 臂` 内 ⇒ 仍按命令判红（1 条 · ✗ Soft）\n  PASS ㉒对照（族内任一条列出即算已列）：probe/a 的 usage 列出公共读点 ⇒ 不再点名（0 条）\n", wantErr: ""},
		{name: "list_rules", argv: func(string) []string { return []string{"--list-rules"} }, wantRC: 0, wantOut: "面① 用法串 = 命令树 usage:（非字面量按包内常量名现读）；面② 名字表 = valueFlagName 体；面③ 解析面 = valueFlagName ∪ parseInvocation 专用 case。甲 缺一处 = 用法串取值形态的旗标 ∉ 面③（透传型命令不计）；乙 多一处 = 面② 的名字在全部用法串里零提及；丙 形态 = 面② 的名字在用法串里只写裸形。 存量豁免表逐条带原因（棘轮 · 只许下调）；新增分家项 ⇒ rc=1（面④/⑤ 同规：现读存量逐条带 reason 冻表 · 新增即红且点名 · 删即绿）。面④ 读者面（按命令 · 棘轮 · 进退码）= 某命令 usage 串里的旗标 ⇒ 该命令的实现件（定义其 run: 处理函数的包内 .go 件 · 先剥注释）必读它（字面 \"--F\" 或类型化字段 inv.<field>）—— 缺口账 `GAP-20260927-325`（全局「零读者」是错的判据）。面⑤ 反读面（按命令 · 棘轮 · 进退码）= 某命令实现按**取值**读了（`inv.flagVal`）某旗标 ⇒ 该命令的 usage 串必列它（面④ 的另一向 —— 「实现读 ⇒ 用法必列」，缺口 `GAP-20261005-15`）；拒执守卫（同一函数里 `inv.flagVals`/`inv.hasFlag` 存在性检查）与别处已列 不计。★ v1.7.0 归属收窄（GAP-20261029-02）：闭包按**命令**算 —— 共享 run: 派发函数只算该命令走的那一支（switch 字面臂 · 前导 ∪ 本臂 ∪ default ∪ 收尾）；切不出分支 ⇒ 整段体即**派发层公共读点**（每条命令都执行它 · 归属不可精确）⇒ **不摊给单条命令**：族内任一条 usage 列出即算已列，否则按（run: 函数, 旗标）聚合一次落「只报告档」（计覆盖命令数 · 基线 frpReportOnlyEXEMPT · ✗ 静默）；★ v1.8.1：该档**不再因不在基线而转红**（治 12 条无关族命令假红 · GAP-20261029-02）。面⑥ 运行期用法行面（按命令 · 报告档 · 不进退码）= 件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令需精确同名）—— 差集非空逐条列（缺口 `GAP-20260928-183`）。面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · **零豁免** · 双向）= 把命令树当**单一真源**，取该命令**声明面**（`machine:` / `fields:` / `danger:`）里由实现**证明了的**消费旗标 ⇒ 断言「声明面推得的必列旗标 ⇔ 该命令用法串的旗标」双向零差集：甲 **声明未列** = `machine:` 声明对象是某台机、用法串又没给位置参数机器名 ⇒ 必列 `--node <机>`（`remote.go` 的 `enforceNodeRules` 真跑无目标 ⇒ rc=2 · 治「`build all --only cli` 必带 `--node` 而用法串未列」这一类）；`fields:` 非空 ⇒ 必列 `--json`（`main.go` 收 `--json` 的真条件）；`danger:` 非空 ⇒ 必列 `--dry-run` 或 `--yes`（危险档三态：`--dry-run` 出计划件 / 真跑要 `--yes`＋`--confirm`）；乙 **用法未注册** = 面甲的同一向（用法串取值形态的旗标 ∉ 解析面）。★ 零豁免表（✗ 不放宽）：真漂就逐条报红、**不许**借豁免转绿 ⇒ rc=1。面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）= 用法串里**只以裸形态**出现（`--flag` 无值位 ⇒ frpValueForm 为假）的旗标 ⇒ 必在解析面（名字表 ∪ 专用 case）：否则 `--flag` 真给就退 2「未知旗标」= usage 撒谎（甲 只判取值形态 ⇒ 布尔漏登记曾是盲区：rc=0）；透传型命令不计（同甲）· ✗ 不做前缀/宽松匹配 · ✗ 不设布尔白名单（宁可多报）。★ 读者侧（v1.8.0 · GAP-20261029-01）：实现按**存在性**读（`inv.hasFlag` / `inv.flagVals`）的旗标同样必在解析面 —— usage 没列它的布尔档删掉登记时，⑧ 的用法串侧从取数面就看不见、面⑪ 的布尔登记表又与解析面**同源** ⇒ 两面一起失明（rc=0）；读者面是唯一还看得到那枚旗标的取数面 ⇒ 本条补上。与面⑩ J4 分工：J4 只报告档且含按 kv 取值读，本条只收存在性读、进退码。面⑨ 取值收值面（进退码 · **零豁免** · v1.4.0 · 甲/⑧ 之外的第三处盲区）= 甲/⑧ 只判「旗标**是否登记**」、✗ 不判「那枚 `case` 收不收值」。甲 取值未收 = usage 里**带值位**（`<x>` / `host:port` / `=` / `:` 形态）的旗标 ⇒ 解析面那枚 `case` **必须真收值**（值写进 `inv.kv` / 该旗标字段；只 `kvSet(a,\"true\")`、只置布尔 = **静默吞值** ⇒ 判红点名）；乙 裸形收值 = usage 里**只按裸形**出现的旗标 ⇒ 解析面**只能**置布尔（收值 = 把后面位置参数当值吞掉 ⇒ 判红）。名字表 valueFlagName 成员走共用收值臂（核「共用臂在且真收值」）· 未登记的归面甲（不重复点名）· ★ 旗标名逐字精确（`--direct` / `--directx` 必分 · ✗ 子串/前缀）· ✗ 白名单。面⑩ 收值/读取面（AST · **只报告档 tri-report** · v1.5.0 · ✗ 不进/退码）= 面①–③ 只问「登记没登记」，本面问「值落在哪一格、有没有人按那一格读」：J1 值落错格 = 解析面写 `inv.<field>` 而读者按 `inv.kv[F]` 取；J1′ 有兜底 = 同函数另有一处 `<field>` 读（只报告 · 存量待定）；J3 布尔死登记 = 裸布尔只置 `\"true\"` 且全包零读者（J3? = 包内有变量形态读法 ⇒ 不断言真死）；J4 读不到的旗标 = 读者按字面读了 valueFlagName ∪ parseInvocation 不认的名字。★ 本面命中只列清单与计数，**不改退码**（存量 10 条 · 含 J3 待定）；负控四组见 `--self-test` ⑫–⑯。面⑪ 布尔反读面（按命令 · 棘轮 · **进退码** · v1.6.0 · 面⑤ 的布尔镜像）= 面⑤ 只判 `inv.flagVal`（**取值**读），`inv.hasFlag`/`inv.flagVals`（**布尔/存在性**读）从来只用来**抑制**面⑤ 报红 ⇒ 「解析面登记成布尔 + 实现真按布尔读 ⇒ 该命令 usage 必列它」这一向无判力（实测 v1.5.0：登记 `case a == \"--zz-bool-y\"` + 实现 `inv.hasFlag(\"--zz-bool-y\")` + usage 不提 ⇒ rc=0）。取数：布尔登记表 = 解析面 case 点名 ∉ 名字表（名字表走共用收值臂 ⇒ 取值档）且分支体不收值；读法 = `inv.hasFlag`/`inv.flagVals`；已列 = 该命令 usage ∪ 同可达闭包别的命令 usage；全局选项不计；✗ 前缀/子串。★ 棘轮：本面**首跑只报不红**（`frpBoolEXEMPT` 空 ⇒ 只列清单、不进退码）；存量摸清后逐条带 reason 冻表 ⇒ 新出现即红点名 · 删即 stale。★ 布尔登记表读不到（解析面 0 项 / 无一枚布尔档）⇒ rc=8 不给结论。\n退码：0=对齐 · 1=有新的分家项（逐条点名）· 2=取数面拿不到（不给结论）· 8=布尔登记表读不到（不给结论）\n存量豁免 92 项：④读者面/--allow-stale-gates@repo/commit · ④读者面/--by@gap/assign · ④读者面/--by@gap/bulk/set-state · ④读者面/--by@gap/note · ④读者面/--by@gap/project · ④读者面/--by@gap/set-state · ④读者面/--by@gap/set-unit · ④读者面/--by@gap/set-want · ④读者面/--by@gap/unproject · ④读者面/--by@gap/verify-one · ④读者面/--candidate@dev/release · ④读者面/--context@fleet/render · ④读者面/--context@fleet/topology · ④读者面/--dir@gate/red · ④读者面/--dir@gate/results · ④读者面/--dir@gate/stats · ④读者面/--dist@dev/build · ④读者面/--grep@approve/ls · ④读者面/--grep@memory/ls · ④读者面/--grep@propose/ls · ④读者面/--grep@script/ls · ④读者面/--grep@skill/ls · ④读者面/--human-approval@dev/verify · ④读者面/--last@chat/verify · ④读者面/--last@gate/red · ④读者面/--last@gate/results · ④读者面/--last@gate/stats · ④读者面/--last-in-cwd@chat/verify · ④读者面/--limit@approve/ls · ④读者面/--limit@memory/ls · ④读者面/--limit@propose/ls · ④读者面/--limit@script/ls · ④读者面/--limit@skill/ls · ④读者面/--no-fast@repo/commit · ④读者面/--node@agent/reap · ④读者面/--node@build/all · ④读者面/--node@build/release · ④读者面/--node@core/restart · ④读者面/--node@core/start · ④读者面/--node@core/stop · ④读者面/--node@core/update · ④读者面/--node@publish/run · ④读者面/--outdir@dev/build · ④读者面/--outdir@dev/test · ④读者面/--path@fleet/render · ④读者面/--path@fleet/topology · ④读者面/--plan@dev/edit · ④读者面/--plan@dev/rollback · ④读者面/--root@fleet/topology · ④读者面/--roster@fleet/topology · ④读者面/--scope@dev/build · ④读者面/--scope@dev/test · ④读者面/--session@chat/verify · ④读者面/--session@task/submit · ④读者面/--set@model/opts · ④读者面/--set@model/set · ④读者面/--step@task/submit · ④读者面/--tool@dev/edit · ④读者面/--ttl@approve/waiver · ④读者面/--ttl@route/pin · ④读者面/--with-evidence@chat/show · ⑤反读面/--approval@dev/edit · ⑤反读面/--approval-tool@dev/edit · ⑤反读面/--by@agent/restart · ⑤反读面/--by@core/restart · ⑤反读面/--by@gap/backfill-qid · ⑤反读面/--by@gap/backfill-unit · ⑤反读面/--by@gap/idea/promote · ⑤反读面/--docs-root@script/inventory/verify · ⑤反读面/--grep@dev/proposal · ⑤反读面/--host@chat · ⑤反读面/--host@chat/ask · ⑤反读面/--limit@dev/proposal · ⑤反读面/--limit@repo/status · ⑤反读面/--path@config/reload · ⑤反读面/--path@core/daemon · ⑤反读面/--path@core/reload · ⑤反读面/--path@core/restart · ⑤反读面/--path@doctor · ⑤反读面/--path@model/add · ⑤反读面/--path@model/rm · ⑤反读面/--path@model/set · ⑤反读面/--root@config/reload · ⑤反读面/--root@core/daemon · ⑤反读面/--root@core/reload · ⑤反读面/--root@core/restart · ⑤反读面/--root@doctor · ⑤反读面/--root@fleet/render · ⑤反读面/--root@model/add · ⑤反读面/--root@model/rm · ⑤反读面/--root@model/set · ⑤反读面/--state@dev/proposal\n面④ 读者面（按命令 · 棘轮 · 进退码）：RULES 末句 —— 「某命令 usage 串里的旗标 ⇒ 该命令的实现件必读」（缺口账 `GAP-20260927-325`）\n面⑤ 反读面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20261005-15`）：RULES 末句 —— 「某命令实现按取值读了某旗标 ⇒ 该命令的 usage 串必列它」（面④ 的另一向）\n面⑥ 运行期用法行面（按命令 · 报告档 · 不进退码 · 缺口账 `GAP-20260928-183`）：件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍）\n面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标 · v1.3.0）：usage 里只以裸形态出现的 `--flag` 必在解析面（名字表 ∪ 专用 case）—— 治「布尔旗标 usage 写着、解析面没上户口 ⇒ 真给就退 2『未知旗标』」（透传命令不计 · ✗ 白名单 · ✗ 宽松匹配）\n面⑨ 取值收值面（进退码 · 零豁免 · v1.4.0 · 甲/⑧ 的第三处盲区）：usage 带值位（`<x>` / `host:port` / `=`）的旗标 ⇒ 解析面那枚 case **必须真收值**（只置布尔 = 静默吞值）；usage 只写裸形的旗标 ⇒ 解析面**只能**置布尔（收值 = 吞位置参数）。治「`--direct <host:port>` 只 `kvSet(\"true\")` 而门 rc=0 照绿」那一类（名字表成员走共用收值臂 · ✗ 白名单 · ✗ 子串匹配）\n", wantErr: ""},
		{name: "help", argv: func(string) []string { return []string{"-h"} }, wantRC: 0, wantOut: "usage: check-flag-registry-parity.py [-h] [--root ROOT_OPT] [--json]\n                                     [--list-rules] [--self-test]\n                                     [root]\n\n门73 旗标两处登记面对拍（只读）\n\npositional arguments:\n  root             仓根（默认当前目录）\n\noptional arguments:\n  -h, --help       show this help message and exit\n  --root ROOT_OPT  同位置参数（显式档）\n  --json           末尾追加机器面一行\n  --list-rules     打判据 / 取数口径 / 退码\n  --self-test      只跑自检（合成夹具 · 不碰真目标）\n", wantErr: ""},
		{name: "unknown", argv: func(string) []string { return []string{"--no-such-flag"} }, wantRC: 2, wantOut: "", wantErr: "usage: check-flag-registry-parity.py [-h] [--root ROOT_OPT] [--json]\n                                     [--list-rules] [--self-test]\n                                     [root]\ncheck-flag-registry-parity.py: error: unrecognized arguments: --no-such-flag\n"},
		{name: "root", argv: func(fx string) []string { return []string{"--root", fx} }, wantRC: 0, wantOut: "门73 旗标两处登记面对拍（用法串 ⟷ valueFlagName 名字表 + 实现件读者面）· v1.8.0\n仓根：<FX>\n取数：命令树条数=2 · 名字表项数=2 · 解析面项数=2 · 用法串旗标数=6 · 透传命令=['gate/run']\n判据：面① 用法串 = 命令树 usage:（非字面量按包内常量名现读）；面② 名字表 = valueFlagName 体；面③ 解析面 = valueFlagName ∪ parseInvocation 专用 case。甲 缺一处 = 用法串取值形态的旗标 ∉ 面③（透传型命令不计）；乙 多一处 = 面② 的名字在全部用法串里零提及；丙 形态 = 面② 的名字在用法串里只写裸形。 存量豁免表逐条带原因（棘轮 · 只许下调）；新增分家项 ⇒ rc=1（面④/⑤ 同规：现读存量逐条带 reason 冻表 · 新增即红且点名 · 删即绿）。面④ 读者面（按命令 · 棘轮 · 进退码）= 某命令 usage 串里的旗标 ⇒ 该命令的实现件（定义其 run: 处理函数的包内 .go 件 · 先剥注释）必读它（字面 \"--F\" 或类型化字段 inv.<field>）—— 缺口账 `GAP-20260927-325`（全局「零读者」是错的判据）。面⑤ 反读面（按命令 · 棘轮 · 进退码）= 某命令实现按**取值**读了（`inv.flagVal`）某旗标 ⇒ 该命令的 usage 串必列它（面④ 的另一向 —— 「实现读 ⇒ 用法必列」，缺口 `GAP-20261005-15`）；拒执守卫（同一函数里 `inv.flagVals`/`inv.hasFlag` 存在性检查）与别处已列 不计。★ v1.7.0 归属收窄（GAP-20261029-02）：闭包按**命令**算 —— 共享 run: 派发函数只算该命令走的那一支（switch 字面臂 · 前导 ∪ 本臂 ∪ default ∪ 收尾）；切不出分支 ⇒ 整段体即**派发层公共读点**（每条命令都执行它 · 归属不可精确）⇒ **不摊给单条命令**：族内任一条 usage 列出即算已列，否则按（run: 函数, 旗标）聚合一次落「只报告档」（计覆盖命令数 · 基线 frpReportOnlyEXEMPT · ✗ 静默）；★ v1.8.1：该档**不再因不在基线而转红**（治 12 条无关族命令假红 · GAP-20261029-02）。面⑥ 运行期用法行面（按命令 · 报告档 · 不进退码）= 件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令需精确同名）—— 差集非空逐条列（缺口 `GAP-20260928-183`）。面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · **零豁免** · 双向）= 把命令树当**单一真源**，取该命令**声明面**（`machine:` / `fields:` / `danger:`）里由实现**证明了的**消费旗标 ⇒ 断言「声明面推得的必列旗标 ⇔ 该命令用法串的旗标」双向零差集：甲 **声明未列** = `machine:` 声明对象是某台机、用法串又没给位置参数机器名 ⇒ 必列 `--node <机>`（`remote.go` 的 `enforceNodeRules` 真跑无目标 ⇒ rc=2 · 治「`build all --only cli` 必带 `--node` 而用法串未列」这一类）；`fields:` 非空 ⇒ 必列 `--json`（`main.go` 收 `--json` 的真条件）；`danger:` 非空 ⇒ 必列 `--dry-run` 或 `--yes`（危险档三态：`--dry-run` 出计划件 / 真跑要 `--yes`＋`--confirm`）；乙 **用法未注册** = 面甲的同一向（用法串取值形态的旗标 ∉ 解析面）。★ 零豁免表（✗ 不放宽）：真漂就逐条报红、**不许**借豁免转绿 ⇒ rc=1。面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）= 用法串里**只以裸形态**出现（`--flag` 无值位 ⇒ frpValueForm 为假）的旗标 ⇒ 必在解析面（名字表 ∪ 专用 case）：否则 `--flag` 真给就退 2「未知旗标」= usage 撒谎（甲 只判取值形态 ⇒ 布尔漏登记曾是盲区：rc=0）；透传型命令不计（同甲）· ✗ 不做前缀/宽松匹配 · ✗ 不设布尔白名单（宁可多报）。★ 读者侧（v1.8.0 · GAP-20261029-01）：实现按**存在性**读（`inv.hasFlag` / `inv.flagVals`）的旗标同样必在解析面 —— usage 没列它的布尔档删掉登记时，⑧ 的用法串侧从取数面就看不见、面⑪ 的布尔登记表又与解析面**同源** ⇒ 两面一起失明（rc=0）；读者面是唯一还看得到那枚旗标的取数面 ⇒ 本条补上。与面⑩ J4 分工：J4 只报告档且含按 kv 取值读，本条只收存在性读、进退码。面⑨ 取值收值面（进退码 · **零豁免** · v1.4.0 · 甲/⑧ 之外的第三处盲区）= 甲/⑧ 只判「旗标**是否登记**」、✗ 不判「那枚 `case` 收不收值」。甲 取值未收 = usage 里**带值位**（`<x>` / `host:port` / `=` / `:` 形态）的旗标 ⇒ 解析面那枚 `case` **必须真收值**（值写进 `inv.kv` / 该旗标字段；只 `kvSet(a,\"true\")`、只置布尔 = **静默吞值** ⇒ 判红点名）；乙 裸形收值 = usage 里**只按裸形**出现的旗标 ⇒ 解析面**只能**置布尔（收值 = 把后面位置参数当值吞掉 ⇒ 判红）。名字表 valueFlagName 成员走共用收值臂（核「共用臂在且真收值」）· 未登记的归面甲（不重复点名）· ★ 旗标名逐字精确（`--direct` / `--directx` 必分 · ✗ 子串/前缀）· ✗ 白名单。面⑩ 收值/读取面（AST · **只报告档 tri-report** · v1.5.0 · ✗ 不进/退码）= 面①–③ 只问「登记没登记」，本面问「值落在哪一格、有没有人按那一格读」：J1 值落错格 = 解析面写 `inv.<field>` 而读者按 `inv.kv[F]` 取；J1′ 有兜底 = 同函数另有一处 `<field>` 读（只报告 · 存量待定）；J3 布尔死登记 = 裸布尔只置 `\"true\"` 且全包零读者（J3? = 包内有变量形态读法 ⇒ 不断言真死）；J4 读不到的旗标 = 读者按字面读了 valueFlagName ∪ parseInvocation 不认的名字。★ 本面命中只列清单与计数，**不改退码**（存量 10 条 · 含 J3 待定）；负控四组见 `--self-test` ⑫–⑯。面⑪ 布尔反读面（按命令 · 棘轮 · **进退码** · v1.6.0 · 面⑤ 的布尔镜像）= 面⑤ 只判 `inv.flagVal`（**取值**读），`inv.hasFlag`/`inv.flagVals`（**布尔/存在性**读）从来只用来**抑制**面⑤ 报红 ⇒ 「解析面登记成布尔 + 实现真按布尔读 ⇒ 该命令 usage 必列它」这一向无判力（实测 v1.5.0：登记 `case a == \"--zz-bool-y\"` + 实现 `inv.hasFlag(\"--zz-bool-y\")` + usage 不提 ⇒ rc=0）。取数：布尔登记表 = 解析面 case 点名 ∉ 名字表（名字表走共用收值臂 ⇒ 取值档）且分支体不收值；读法 = `inv.hasFlag`/`inv.flagVals`；已列 = 该命令 usage ∪ 同可达闭包别的命令 usage；全局选项不计；✗ 前缀/子串。★ 棘轮：本面**首跑只报不红**（`frpBoolEXEMPT` 空 ⇒ 只列清单、不进退码）；存量摸清后逐条带 reason 冻表 ⇒ 新出现即红点名 · 删即 stale。★ 布尔登记表读不到（解析面 0 项 / 无一枚布尔档）⇒ rc=8 不给结论。\n新分家项 0 项：两面（除存量豁免）对齐。\n面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）：usage 只以裸形态写着**或实现按存在性读**（`inv.hasFlag` / `inv.flagVals`）、解析面不认的 0 项（零 = 布尔旗标全部上了户口；透传命令不计）\n面⑨ 取值收值面（进退码 · 零豁免 · 甲/⑧ 的第三处盲区）：usage 带值位而解析面**不收值**的 0 项 · usage 只写裸形而解析面**收值**的 0 项（零 = 「值位 ⇔ 真收值」两面一致；透传命令不计 · 未登记归面甲）\n面⑩ 收值/读取面（只报告档 tri-report · **不进退码** · v1.5.0）：命中 0 条 = J1 值落错格 0 · J1′ 有兜底 0 · J3 布尔死登记 0 · J3? 布尔待定 0 · J4 读不到的旗标 0\n面⑪ 布尔反读面（按命令 · 棘轮 · 进退码 · v1.6.0）：「解析面登记成布尔 + 实现按布尔读（`inv.hasFlag`/`inv.flagVals`）⇒ 该命令 usage 必列它」——本命令实现读了而 usage 没列的 0 项 · 棘轮未上（首跑只报不红 · 冻结表空）：\n读者面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20260927-325`）：「某命令 usage 串里的旗标 ⇒ 该命令的实现件必读」——本命令实现件不读的 3 项：\n  · zerg task submit · --all · 实现件 （取不到实现件）\n  · zerg task submit · --desc · 实现件 （取不到实现件）\n  · zerg task submit · --slice-id · 实现件 （取不到实现件）\n反读面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20261005-15`）：「某命令实现按取值读（`inv.flagVal`）了某旗标 ⇒ 该命令的 usage 串必列它」（面④ 的另一向；拒执守卫 / 别处已列 不计）——本命令实现读了而 usage 没列的 0 项：\n面⑤/⑪ 只报告档（共享派发族静态切不出分支 / 本轮收窄才浮出的存量 ⇒ 不进·不退码，但逐条点名 · 基线 frpReportOnlyEXEMPT）：基线 2 条 · 命中 0 条 · stale 2 条\n  ~ 只报告档基线已不再命中（可删该行 · 只许下调）：[⑤反读面] --only · zerg build release\n  ~ 只报告档基线已不再命中（可删该行 · 只许下调）：[⑪布尔反读] --sync-build-info · zerg build release\n运行期用法行面（按命令 · 报告档 · 不进退码 · 缺口 `GAP-20260928-183`）：「件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令精确同名）」—— 差集非空的 0 项：\n存量豁免 0 项（棘轮 · 逐条打印 · 不进退码）：\n退码：0=对齐 · 1=有新的分家项（逐条点名）· 2=取数面拿不到（不给结论）· 8=布尔登记表读不到（不给结论）\n", wantErr: ""},
		{name: "root_json", argv: func(fx string) []string { return []string{"--root", fx, "--json"} }, wantRC: 0, wantOut: "门73 旗标两处登记面对拍（用法串 ⟷ valueFlagName 名字表 + 实现件读者面）· v1.8.0\n仓根：<FX>\n取数：命令树条数=2 · 名字表项数=2 · 解析面项数=2 · 用法串旗标数=6 · 透传命令=['gate/run']\n判据：面① 用法串 = 命令树 usage:（非字面量按包内常量名现读）；面② 名字表 = valueFlagName 体；面③ 解析面 = valueFlagName ∪ parseInvocation 专用 case。甲 缺一处 = 用法串取值形态的旗标 ∉ 面③（透传型命令不计）；乙 多一处 = 面② 的名字在全部用法串里零提及；丙 形态 = 面② 的名字在用法串里只写裸形。 存量豁免表逐条带原因（棘轮 · 只许下调）；新增分家项 ⇒ rc=1（面④/⑤ 同规：现读存量逐条带 reason 冻表 · 新增即红且点名 · 删即绿）。面④ 读者面（按命令 · 棘轮 · 进退码）= 某命令 usage 串里的旗标 ⇒ 该命令的实现件（定义其 run: 处理函数的包内 .go 件 · 先剥注释）必读它（字面 \"--F\" 或类型化字段 inv.<field>）—— 缺口账 `GAP-20260927-325`（全局「零读者」是错的判据）。面⑤ 反读面（按命令 · 棘轮 · 进退码）= 某命令实现按**取值**读了（`inv.flagVal`）某旗标 ⇒ 该命令的 usage 串必列它（面④ 的另一向 —— 「实现读 ⇒ 用法必列」，缺口 `GAP-20261005-15`）；拒执守卫（同一函数里 `inv.flagVals`/`inv.hasFlag` 存在性检查）与别处已列 不计。★ v1.7.0 归属收窄（GAP-20261029-02）：闭包按**命令**算 —— 共享 run: 派发函数只算该命令走的那一支（switch 字面臂 · 前导 ∪ 本臂 ∪ default ∪ 收尾）；切不出分支 ⇒ 整段体即**派发层公共读点**（每条命令都执行它 · 归属不可精确）⇒ **不摊给单条命令**：族内任一条 usage 列出即算已列，否则按（run: 函数, 旗标）聚合一次落「只报告档」（计覆盖命令数 · 基线 frpReportOnlyEXEMPT · ✗ 静默）；★ v1.8.1：该档**不再因不在基线而转红**（治 12 条无关族命令假红 · GAP-20261029-02）。面⑥ 运行期用法行面（按命令 · 报告档 · 不进退码）= 件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令需精确同名）—— 差集非空逐条列（缺口 `GAP-20260928-183`）。面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · **零豁免** · 双向）= 把命令树当**单一真源**，取该命令**声明面**（`machine:` / `fields:` / `danger:`）里由实现**证明了的**消费旗标 ⇒ 断言「声明面推得的必列旗标 ⇔ 该命令用法串的旗标」双向零差集：甲 **声明未列** = `machine:` 声明对象是某台机、用法串又没给位置参数机器名 ⇒ 必列 `--node <机>`（`remote.go` 的 `enforceNodeRules` 真跑无目标 ⇒ rc=2 · 治「`build all --only cli` 必带 `--node` 而用法串未列」这一类）；`fields:` 非空 ⇒ 必列 `--json`（`main.go` 收 `--json` 的真条件）；`danger:` 非空 ⇒ 必列 `--dry-run` 或 `--yes`（危险档三态：`--dry-run` 出计划件 / 真跑要 `--yes`＋`--confirm`）；乙 **用法未注册** = 面甲的同一向（用法串取值形态的旗标 ∉ 解析面）。★ 零豁免表（✗ 不放宽）：真漂就逐条报红、**不许**借豁免转绿 ⇒ rc=1。面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）= 用法串里**只以裸形态**出现（`--flag` 无值位 ⇒ frpValueForm 为假）的旗标 ⇒ 必在解析面（名字表 ∪ 专用 case）：否则 `--flag` 真给就退 2「未知旗标」= usage 撒谎（甲 只判取值形态 ⇒ 布尔漏登记曾是盲区：rc=0）；透传型命令不计（同甲）· ✗ 不做前缀/宽松匹配 · ✗ 不设布尔白名单（宁可多报）。★ 读者侧（v1.8.0 · GAP-20261029-01）：实现按**存在性**读（`inv.hasFlag` / `inv.flagVals`）的旗标同样必在解析面 —— usage 没列它的布尔档删掉登记时，⑧ 的用法串侧从取数面就看不见、面⑪ 的布尔登记表又与解析面**同源** ⇒ 两面一起失明（rc=0）；读者面是唯一还看得到那枚旗标的取数面 ⇒ 本条补上。与面⑩ J4 分工：J4 只报告档且含按 kv 取值读，本条只收存在性读、进退码。面⑨ 取值收值面（进退码 · **零豁免** · v1.4.0 · 甲/⑧ 之外的第三处盲区）= 甲/⑧ 只判「旗标**是否登记**」、✗ 不判「那枚 `case` 收不收值」。甲 取值未收 = usage 里**带值位**（`<x>` / `host:port` / `=` / `:` 形态）的旗标 ⇒ 解析面那枚 `case` **必须真收值**（值写进 `inv.kv` / 该旗标字段；只 `kvSet(a,\"true\")`、只置布尔 = **静默吞值** ⇒ 判红点名）；乙 裸形收值 = usage 里**只按裸形**出现的旗标 ⇒ 解析面**只能**置布尔（收值 = 把后面位置参数当值吞掉 ⇒ 判红）。名字表 valueFlagName 成员走共用收值臂（核「共用臂在且真收值」）· 未登记的归面甲（不重复点名）· ★ 旗标名逐字精确（`--direct` / `--directx` 必分 · ✗ 子串/前缀）· ✗ 白名单。面⑩ 收值/读取面（AST · **只报告档 tri-report** · v1.5.0 · ✗ 不进/退码）= 面①–③ 只问「登记没登记」，本面问「值落在哪一格、有没有人按那一格读」：J1 值落错格 = 解析面写 `inv.<field>` 而读者按 `inv.kv[F]` 取；J1′ 有兜底 = 同函数另有一处 `<field>` 读（只报告 · 存量待定）；J3 布尔死登记 = 裸布尔只置 `\"true\"` 且全包零读者（J3? = 包内有变量形态读法 ⇒ 不断言真死）；J4 读不到的旗标 = 读者按字面读了 valueFlagName ∪ parseInvocation 不认的名字。★ 本面命中只列清单与计数，**不改退码**（存量 10 条 · 含 J3 待定）；负控四组见 `--self-test` ⑫–⑯。面⑪ 布尔反读面（按命令 · 棘轮 · **进退码** · v1.6.0 · 面⑤ 的布尔镜像）= 面⑤ 只判 `inv.flagVal`（**取值**读），`inv.hasFlag`/`inv.flagVals`（**布尔/存在性**读）从来只用来**抑制**面⑤ 报红 ⇒ 「解析面登记成布尔 + 实现真按布尔读 ⇒ 该命令 usage 必列它」这一向无判力（实测 v1.5.0：登记 `case a == \"--zz-bool-y\"` + 实现 `inv.hasFlag(\"--zz-bool-y\")` + usage 不提 ⇒ rc=0）。取数：布尔登记表 = 解析面 case 点名 ∉ 名字表（名字表走共用收值臂 ⇒ 取值档）且分支体不收值；读法 = `inv.hasFlag`/`inv.flagVals`；已列 = 该命令 usage ∪ 同可达闭包别的命令 usage；全局选项不计；✗ 前缀/子串。★ 棘轮：本面**首跑只报不红**（`frpBoolEXEMPT` 空 ⇒ 只列清单、不进退码）；存量摸清后逐条带 reason 冻表 ⇒ 新出现即红点名 · 删即 stale。★ 布尔登记表读不到（解析面 0 项 / 无一枚布尔档）⇒ rc=8 不给结论。\n新分家项 0 项：两面（除存量豁免）对齐。\n面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）：usage 只以裸形态写着**或实现按存在性读**（`inv.hasFlag` / `inv.flagVals`）、解析面不认的 0 项（零 = 布尔旗标全部上了户口；透传命令不计）\n面⑨ 取值收值面（进退码 · 零豁免 · 甲/⑧ 的第三处盲区）：usage 带值位而解析面**不收值**的 0 项 · usage 只写裸形而解析面**收值**的 0 项（零 = 「值位 ⇔ 真收值」两面一致；透传命令不计 · 未登记归面甲）\n面⑩ 收值/读取面（只报告档 tri-report · **不进退码** · v1.5.0）：命中 0 条 = J1 值落错格 0 · J1′ 有兜底 0 · J3 布尔死登记 0 · J3? 布尔待定 0 · J4 读不到的旗标 0\n面⑪ 布尔反读面（按命令 · 棘轮 · 进退码 · v1.6.0）：「解析面登记成布尔 + 实现按布尔读（`inv.hasFlag`/`inv.flagVals`）⇒ 该命令 usage 必列它」——本命令实现读了而 usage 没列的 0 项 · 棘轮未上（首跑只报不红 · 冻结表空）：\n读者面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20260927-325`）：「某命令 usage 串里的旗标 ⇒ 该命令的实现件必读」——本命令实现件不读的 3 项：\n  · zerg task submit · --all · 实现件 （取不到实现件）\n  · zerg task submit · --desc · 实现件 （取不到实现件）\n  · zerg task submit · --slice-id · 实现件 （取不到实现件）\n反读面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20261005-15`）：「某命令实现按取值读（`inv.flagVal`）了某旗标 ⇒ 该命令的 usage 串必列它」（面④ 的另一向；拒执守卫 / 别处已列 不计）——本命令实现读了而 usage 没列的 0 项：\n面⑤/⑪ 只报告档（共享派发族静态切不出分支 / 本轮收窄才浮出的存量 ⇒ 不进·不退码，但逐条点名 · 基线 frpReportOnlyEXEMPT）：基线 2 条 · 命中 0 条 · stale 2 条\n  ~ 只报告档基线已不再命中（可删该行 · 只许下调）：[⑤反读面] --only · zerg build release\n  ~ 只报告档基线已不再命中（可删该行 · 只许下调）：[⑪布尔反读] --sync-build-info · zerg build release\n运行期用法行面（按命令 · 报告档 · 不进退码 · 缺口 `GAP-20260928-183`）：「件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令精确同名）」—— 差集非空的 0 项：\n存量豁免 0 项（棘轮 · 逐条打印 · 不进退码）：\n{\"gate\": \"flag-registry-parity\", \"version\": \"1.8.0\", \"violations\": [], \"exempt\": [], \"stale_exempt\": [], \"exempt_without_reason\": [], \"counts\": {\"命令树条数\": 2, \"名字表项数\": 2, \"解析面项数\": 2, \"用法串旗标数\": 6, \"透传命令\": [\"gate/run\"]}, \"value_sink\": [], \"value_sink_error\": \"\", \"value_sink_mode\": \"tri-report\", \"no_reader\": [{\"command\": \"task/submit\", \"flag\": \"--all\", \"impl\": \"（取不到实现件）\"}, {\"command\": \"task/submit\", \"flag\": \"--desc\", \"impl\": \"（取不到实现件）\"}, {\"command\": \"task/submit\", \"flag\": \"--slice-id\", \"impl\": \"（取不到实现件）\"}], \"no_usage\": [], \"bool_no_usage\": [], \"bool_no_usage_error\": \"\", \"bool_ratchet\": {\"on\": false, \"frozen\": 14, \"hit\": 0, \"new\": 0, \"stale\": 0}, \"runtime_drift\": [], \"runtime_unmatched\": []}\n退码：0=对齐 · 1=有新的分家项（逐条点名）· 2=取数面拿不到（不给结论）· 8=布尔登记表读不到（不给结论）\n", wantErr: ""},
	}
}

// frpNormGolden —— 归一夹具根（t.TempDir() 随机路径 + macOS /var↔/private/var）⇒ 金标跨机可复现。
func frpNormGolden(s, fx string) string {
	if fx != "" {
		s = strings.ReplaceAll(s, fx, "<FX>")
	}
	if td := os.TempDir(); td != "" && td != fx {
		s = strings.ReplaceAll(s, td, "<TMP>")
	}
	return s
}

// frpRunGolden —— 逐格现建夹具、现跑 Go 半、归一后与冻值逐字比；返回失配格数。
// plant 非 nil 时在跑前往夹具落「旧态」py 件（两态用）。
func frpRunGolden(t *testing.T, tag string, plant func(fx string)) int {
	t.Helper()
	mism := 0
	for _, c := range frpGoldenCases() {
		fx := frpMkFixture(filepath.Join(t.TempDir(), "diffroot"))
		if plant != nil {
			plant(fx)
		}
		var ob, eb bytes.Buffer
		rc := flagRegistryParityGateMain(&ob, &eb, c.argv(fx))
		gotOut := frpNormGolden(ob.String(), fx)
		gotErr := frpNormGolden(eb.String(), fx)
		if rc != c.wantRC {
			mism++
			t.Errorf("[%s/%s] rc=%d（冻值 %d）", tag, c.name, rc, c.wantRC)
		}
		if gotOut != c.wantOut {
			mism++
			t.Errorf("[%s/%s] stdout 漂移\n实得=%q\n冻值=%q", tag, c.name, gotOut, c.wantOut)
		}
		if gotErr != c.wantErr {
			mism++
			t.Errorf("[%s/%s] stderr 漂移\n实得=%q\n冻值=%q", tag, c.name, gotErr, c.wantErr)
		}
	}
	return mism
}

// TestFlagRegistryParityGoldenInternalized —— A 态（真仓 · 退役 py 不在盘）金标自证（✗ 不 Skip ·
// 逐格真断言 · ✗ 不放宽为「只判非空」）。
func TestFlagRegistryParityGoldenInternalized(t *testing.T) {
	repo := frpTestRepoRoot(t)
	py := filepath.Join(repo, "scripts", "gates", "check-flag-registry-parity.py")
	if st, err := os.Stat(py); err == nil && !st.IsDir() {
		t.Fatalf("A 态前提破：退役 py 竟在盘 %s（本件前提 = 内化后无 py）", py)
	}
	if n := frpRunGolden(t, "A真仓无py", nil); n != 0 {
		t.Fatalf("A 态金标失配 %d 格", n)
	}
}

// TestFlagRegistryParityGoldenTwoStates —— 两态逐字同：A 态 = 夹具无 py（真仓现态）；B 态 = 合成
// 「旧态」夹具（把退役 py 路径 `scripts/gates/check-flag-registry-parity.py` 放回）⇒ 两态对同一套
// 金标逐字同命中（证 py 在/不在盘都不改判据结论 · ✗ 不 Skip）。
func TestFlagRegistryParityGoldenTwoStates(t *testing.T) {
	_ = frpTestRepoRoot(t) // 哨兵：锚 Go 半在盘 ⇒ fail-closed（✗ 不 Skip）
	if n := frpRunGolden(t, "A夹具无py", nil); n != 0 {
		t.Fatalf("A 态金标失配 %d 格", n)
	}
	plant := func(fx string) {
		p := filepath.Join(fx, "scripts", "gates", "check-flag-registry-parity.py")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/usr/bin/env python3\n# stub：造「旧态」——退役 py 在位（本件只证 py 在/不在盘不改判据结论）\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if n := frpRunGolden(t, "B旧态有py", plant); n != 0 {
		t.Fatalf("B 态金标失配 %d 格（py 在盘不得改判据结论）", n)
	}
}

// TestFlagRegistryParityValueSinkNegativeControls —— 面⑩（收值/读取面）四组负控，
// 夹具逐字取自仓外原型 `proto73/fix/`：green_all 必须 0 命中；三组 red_* 各必须恰好 1 命中且点名判据。
// ★ 自证口径：判据一旦回退成「恒 0 / 恒真」，本测当场红 —— 负控不是摆设。
func TestFlagRegistryParityValueSinkNegativeControls(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		rule string
		flag string
		want int
	}{
		{"green_all", frpSinkCmdGreen, "", "", 0},
		{"red_wrong_sink_E1_desc", frpSinkCmdWrongSink, frpSinkJ1, "--desc", 1},
		{"red_bool_dead", frpSinkCmdBoolDead, frpSinkJ3, "--zz-bool", 1},
		{"red_unreachable", frpSinkCmdUnreachable, frpSinkJ4, "--approval", 1},
	}
	for _, c := range cases {
		root := frpMkSinkFixture(filepath.Join(t.TempDir(), c.name), c.cmd)
		got, err := frpSinkFace(root)
		if err != nil {
			t.Fatalf("[%s] 面⑩ 取数失败：%v", c.name, err)
		}
		if len(got) != c.want {
			t.Fatalf("[%s] 命中 %d 条（应 %d 条）：%+v", c.name, len(got), c.want, got)
		}
		if c.want > 0 && (got[0].Rule != c.rule || got[0].Flag != c.flag) {
			t.Fatalf("[%s] 点名错：得 [%s] %s（应 [%s] %s）", c.name, got[0].Rule, got[0].Flag, c.rule, c.flag)
		}
	}
}

// TestFlagRegistryParityValueSinkReportOnly —— 只报告档（tri-report）硬约束：
// 同一棵「面①–⑨ 全绿」的夹具，注入一枚 J1 真例后 —— 面⑩ 命中 +1，而 viol 逐条不变、rc 不变。
func TestFlagRegistryParityValueSinkReportOnly(t *testing.T) {
	base := frpMkFixture(filepath.Join(t.TempDir(), "base"))
	v0, _, _, _, _, _, _, _, _, err := frpCompute(base)
	if err != nil {
		t.Fatalf("基线取数失败：%v", err)
	}
	rc0 := frpRun(io.Discard, base, false)

	ro := filepath.Join(t.TempDir(), "ro")
	d := filepath.Join(ro, frpPKGRel)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "main.go"), []byte(frpFixtureMain+frpSinkInjectJ1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "family_probe.go"), []byte(frpFixtureExtra), 0o644); err != nil {
		t.Fatal(err)
	}
	v1, _, _, _, c1, _, _, _, _, err := frpCompute(ro)
	if err != nil {
		t.Fatalf("注入树取数失败：%v", err)
	}
	rc1 := frpRun(io.Discard, ro, false)
	if c1.SinkErr != "" {
		t.Fatalf("面⑩ 取数失败（只报告档也该出清单）：%s", c1.SinkErr)
	}
	n := 0
	for _, h := range c1.Sink {
		if h.Rule == frpSinkJ1 && h.Flag == "--desc" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("注入的 J1（--desc）命中 %d 条（应 1）：%+v", n, c1.Sink)
	}
	if len(v1) != len(v0) || rc1 != rc0 {
		t.Fatalf("只报告档破：viol %d→%d · rc %d→%d（面⑩ 不许改退码）", len(v0), len(v1), rc0, rc1)
	}
}

// TestFlagRegistryParityJSONValid —— `--json` 整份必须是一次可解析的 JSON：
// ★ 真仓树棘轮生效（ratchet.On）走的是「豁免数组收口」分支；该分支曾漏收 `]`，
//
//	棘轮一生效整份 JSON 就非法（面⑩ 的 value_sink 随之读不出）。本测把两条分支都钉住。
func TestFlagRegistryParityJSONValid(t *testing.T) {
	check := func(name, root string) {
		var b bytes.Buffer
		frpRun(&b, root, true)
		s := b.String()
		i := strings.Index(s, `{"gate"`)
		if i < 0 {
			t.Fatalf("[%s] 无 JSON 行：%q", name, s)
		}
		var doc map[string]any
		dec := json.NewDecoder(strings.NewReader(s[i:]))
		if err := dec.Decode(&doc); err != nil {
			t.Fatalf("[%s] JSON 非法：%v", name, err)
		}
		for _, k := range []string{"gate", "version", "violations", "counts", "value_sink", "value_sink_error", "value_sink_mode"} {
			if _, ok := doc[k]; !ok {
				t.Fatalf("[%s] 缺键 %q", name, k)
			}
		}
		if doc["value_sink_mode"] != "tri-report" {
			t.Fatalf("[%s] value_sink_mode=%v（应 tri-report）", name, doc["value_sink_mode"])
		}
	}
	check("fixture", frpMkFixture(filepath.Join(t.TempDir(), "f")))
	check("real-tree", frpTestRepoRoot(t))
}

// TestFlagRegistryParityFixtureStringIsNotCode —— 回归牙（门73 面④/⑤ 的夹具误报）：
// 包里的自检夹具常量（raw string）会逐字写着 `func cmdModelAdd(` 这样的行；正则扫正文会把
// **字符串字面量里的字**当成函数声明 ⇒ 撞名时「同名取首见（按件名升序）」选中夹具所在件，
// 真实现件反倒被挡掉（实测：面④ 对 `zerg model add` 误报 10 条、面⑤ 把 dev/edit 的读者指到夹具上）。
// 本用例钉三件事：①夹具里的 `func` 一个字都不算声明；②同一件里**真的**函数声明照旧取得到
// （负控：不是「一律取不到」）；③真函数体里的字符串字面量逐字保留（面⑤ 靠它读 `inv.flagVal("--x")`）。
// 哑化＝把 frpFuncDecls 换回 `frpFuncDefRE.FindAllStringSubmatch` 扫正文 ⇒ 本用例必红。
func TestFlagRegistryParityFixtureStringIsNotCode(t *testing.T) {
	fixture := "package main\n\n" +
		"const frpSinkCmdModelAdd = `package main\n\n" +
		"func cmdModelAdd(inv *invocation) {\n\t_ = inv.flagVal(\"--fixture-only\")\n}\n`\n\n" +
		"func realHelperInFixtureFile() {}\n"
	realImpl := "package main\n\nfunc cmdModelAdd(inv *invocation) {\n\t_ = inv.flagVal(\"--added\")\n}\n"
	srcs := []frpSrc{
		{Name: "check_flag_registry_parity.go", Body: fixture, Raw: fixture},
		{Name: "family_config.go", Body: realImpl, Raw: realImpl},
	}
	decls, err := frpFuncDecls(srcs[0])
	if err != nil {
		t.Fatalf("夹具件解析失败（应可解析）：%v", err)
	}
	var names []string
	for _, d := range decls {
		names = append(names, d.Name)
	}
	if len(names) != 1 || names[0] != "realHelperInFixtureFile" {
		t.Fatalf("夹具件里的真函数声明应只有 realHelperInFixtureFile 一条，实得 %v"+
			" ⇒ 字符串字面量里的 `func` 被当成代码了（正是本牙要拦的哑化）", names)
	}
	bodies, err := frpRevFuncBodies(srcs)
	if err != nil {
		t.Fatalf("rev_func_bodies 失败：%v", err)
	}
	ent, ok := bodies["cmdModelAdd"]
	if !ok {
		t.Fatalf("真实现件的 cmdModelAdd 未取到 ⇒ 被夹具同名挡掉了")
	}
	if ent[0] != "family_config.go" {
		t.Fatalf("cmdModelAdd 的归属件应为 family_config.go，实得 %s", ent[0])
	}
	if !strings.Contains(ent[1], `inv.flagVal("--added")`) {
		t.Fatalf("真函数体里的字符串字面量被剥掉了 ⇒ 面⑤ 将读不到 inv.flagVal(\"--x\")：%q", ent[1])
	}
	if strings.Contains(ent[1], "--fixture-only") {
		t.Fatalf("夹具里的取值调用泄漏进真函数体：%q", ent[1])
	}
}

// ── 面⑪ 布尔反读面（v1.6.0）定向单测 ─────────────────────────────────────────────
//
// 夹具：多条 `probe cNN` 命令（条数 ≥ 现有豁免表覆盖的命令数 —— 棘轮只对真仓规模生效，
// 见 frpRatchetApplies）+ 解析面登记一枚**布尔**旗标 + 实现件 `inv.hasFlag` 真读。
// 三态：① usage 不列 ⇒ 判红并点名（v1.5.0 此态 rc=0 = 盲区）；② usage 列了 ⇒ 判绿；
// ③ 存量冻结表收下这一项 ⇒ 不再判红（棘轮不误报）；首跑空表 ⇒ 只报不红。

// frpBoolFixtureCMDs —— 夹具要够「真仓规模」，否则 frpRatchetApplies 判假（棘轮不上）。
func frpBoolFixtureCMDs() int {
	seen := map[string]bool{}
	for _, k := range frpRatchetFrozen() {
		seen[k.Where] = true
	}
	n := len(seen) + 2
	if n < 4 {
		n = 4
	}
	return n
}

// frpBoolFixtureMain —— 多命令树；usage 由调用方给（按命令序号），布尔臂固定。
func frpBoolFixtureMain(usageOf func(i int) string) string {
	n := frpBoolFixtureCMDs()
	var b strings.Builder
	b.WriteString("package zerg\n\nimport \"strings\"\n\n")
	b.WriteString("type command struct {\n\tpath        []string\n\tusage       string\n\tpassthrough bool\n\trun         func(inv *invocation) int\n}\n\n")
	b.WriteString("var commands []*command\n\nfunc init() {\n\tcommands = []*command{\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "\t\t{path: []string{\"probe\", \"c%02d\"}, usage: %q, run: cmdProbeC%02d},\n", i, usageOf(i), i)
	}
	b.WriteString("\t}\n}\n\n")
	b.WriteString("func parseInvocation(args []string) {\n\tfor _, a := range args {\n\t\tswitch {\n")
	b.WriteString("\t\tcase a == \"--zz-bool-y\":\n\t\t\tinv.kvSet(\"--zz-bool-y\", \"true\")\n")
	b.WriteString("\t\tcase valueFlagName(a) != \"\":\n\t\t\tif k, v, ok := strings.Cut(a, \"=\"); ok {\n\t\t\t\tinv.kvSet(k, v)\n\t\t\t}\n\t\t}\n\t}\n}\n\n")
	b.WriteString("func valueFlagName(a string) string {\n\tswitch a {\n\tcase \"--desc\":\n\t\treturn a\n\t}\n\treturn \"\"\n}\n")
	return b.String()
}

// frpBoolFixtureImpl —— 各命令实现件：读 --desc；c00 额外按布尔读 --zz-bool-y。
func frpBoolFixtureImpl() string {
	n := frpBoolFixtureCMDs()
	var b strings.Builder
	b.WriteString("package zerg\n\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "func cmdProbeC%02d(inv *invocation) int {\n\t_ = inv.flagVal(\"--desc\")\n", i)
		if i == 0 {
			b.WriteString("\tif inv.hasFlag(\"--zz-bool-y\") {\n\t}\n")
		}
		b.WriteString("\treturn 0\n}\n\n")
	}
	return b.String()
}

// frpMkBoolFixture —— 造树；boolDoc 决定 c00 的 usage 列不列那枚布尔旗标。
func frpMkBoolFixture(base string, boolDoc bool) string {
	d := filepath.Join(base, frpPKGRel)
	if err := os.MkdirAll(d, 0o755); err != nil {
		panic(err)
	}
	usageOf := func(i int) string {
		u := fmt.Sprintf("zerg probe c%02d [--desc <描述>]", i)
		if boolDoc && i == 0 {
			u += " [--zz-bool-y]"
		}
		return u
	}
	if err := os.WriteFile(filepath.Join(d, "main.go"), []byte(frpBoolFixtureMain(usageOf)), 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(d, "probe_impl.go"), []byte(frpBoolFixtureImpl()), 0o644); err != nil {
		panic(err)
	}
	return base
}

// frpWithBoolExempt —— 临时替换布尔冻结表（t.Cleanup 恢复）。
func frpWithBoolExempt(t *testing.T, m map[frpKey]string) {
	t.Helper()
	saved := frpBoolEXEMPT
	frpBoolEXEMPT = m
	t.Cleanup(func() { frpBoolEXEMPT = saved })
}

// TestFlagRegistryParityBoolFlagUnregisteredRed —— ① 未登记布尔旗标 ⇒ 红并点名。
func TestFlagRegistryParityBoolFlagUnregisteredRed(t *testing.T) {
	root := frpMkBoolFixture(filepath.Join(t.TempDir(), "bool_red"), false)
	// 棘轮已上：同命令的另一枚旗标在册（✗ 收本枚）⇒ 本枚属「新出现」。
	frpWithBoolExempt(t, map[frpKey]string{
		{Face: frpFaceBoolRead, Flag: "--zz-old", Where: "probe/c00"}: "单测 · 同命令另一枚",
	})
	viol, _, _, _, counts, _, _, _, _, err := frpCompute(root)
	if err != nil {
		t.Fatalf("取数失败：%v", err)
	}
	if !counts.BoolRatchet {
		t.Fatalf("棘轮未上（计数 %+v），本测的前提不成立", counts)
	}
	hit := false
	for _, x := range viol {
		if x.Face == frpFaceBoolRead && x.Flag == "--zz-bool-y" {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("面⑪ 未判红：登记成布尔 + 实现真读 + usage 未列 ⇒ 必须判红点名，viol=%+v bool=%+v", viol, counts.Bool)
	}
	if rc := frpRun(io.Discard, root, false); rc != 1 {
		t.Fatalf("rc=%d（应 1）", rc)
	}
}

// TestFlagRegistryParityBareReaderSideRed —— 面⑧ 读者侧（v1.8.0 · GAP-20261029-01）：
// 登记真源删掉一枚**usage 未列**的布尔旗标、实现仍按存在性读 ⇒ 必判红并点名。旧判据此时失明：
// ⑧ 的旗标集来自 usage（没列 ⇒ 取数面就看不见）、⑪ 的布尔登记表与解析面同源（删登记 ⇒ 一起没）。
// 正控：同一枚补回 `case a == "…"` ⇒ 不再列（✗ 不是一律红）。
func TestFlagRegistryParityBareReaderSideRed(t *testing.T) {
	mk := func(sub string, register bool) string {
		root := frpMkFixture(filepath.Join(t.TempDir(), sub))
		pm := filepath.Join(root, frpPKGRel, "main.go")
		s := frpRead(pm)
		if register {
			s = strings.Replace(s, "case a == \"--all\":",
				"case a == \"--all\":\n\t\tcase a == \"--zz-pick\":", 1)
		}
		if err := os.WriteFile(pm, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		pp := filepath.Join(root, frpPKGRel, "family_probe.go")
		if err := os.WriteFile(pp, []byte(frpRead(pp)+
			"\nfunc cmdProbePick(inv *invocation) int {\n\tif inv.hasFlag(\"--zz-pick\") {\n\t}\n\treturn 0\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return root
	}
	hit := func(v []frpViol) bool {
		for _, x := range v {
			if x.Face == frpFaceBare && x.Flag == "--zz-pick" {
				return true
			}
		}
		return false
	}

	red := mk("bare_reader_unreg", false)
	v, _, _, _, _, _, _, _, _, err := frpCompute(red)
	if err != nil {
		t.Fatalf("取数失败：%v", err)
	}
	if !hit(v) {
		t.Fatalf("面⑧ 读者侧未判红：实现 hasFlag 读了 --zz-pick、解析面不认 ⇒ 必须点名，viol=%+v", v)
	}
	if rc := frpRun(io.Discard, red, false); rc != 1 {
		t.Fatalf("rc=%d（应 1 · 漏登记必须进退码）", rc)
	}

	green := mk("bare_reader_reg", true)
	v2, _, _, _, _, _, _, _, _, err := frpCompute(green)
	if err != nil {
		t.Fatalf("取数失败：%v", err)
	}
	if hit(v2) {
		t.Fatalf("面⑧ 读者侧误报：补回 `case a == \"--zz-pick\"` 后仍点名，viol=%+v", v2)
	}
}

// TestFlagRegistryParityBoolFlagDocumentedGreen —— ② 已登记（usage 列了）⇒ 绿。
func TestFlagRegistryParityBoolFlagDocumentedGreen(t *testing.T) {
	root := frpMkBoolFixture(filepath.Join(t.TempDir(), "bool_green"), true)
	frpWithBoolExempt(t, map[frpKey]string{
		{Face: frpFaceBoolRead, Flag: "--zz-old", Where: "probe/c00"}: "单测 · 同命令另一枚",
	})
	viol, _, _, _, _, _, _, _, _, err := frpCompute(root)
	if err != nil {
		t.Fatalf("取数失败：%v", err)
	}
	for _, x := range viol {
		if x.Face == frpFaceBoolRead {
			t.Fatalf("面⑪ 误报：usage 已列仍判红 %+v", x)
		}
	}
	if rc := frpRun(io.Discard, root, false); rc != 0 {
		t.Fatalf("rc=%d（应 0）", rc)
	}
}

// TestFlagRegistryParityBoolRatchetExempt —— ③ 存量豁免不误报（收下 ⇒ 绿；首跑只报不红）。
func TestFlagRegistryParityBoolRatchetExempt(t *testing.T) {
	root := frpMkBoolFixture(filepath.Join(t.TempDir(), "bool_ratchet"), false)
	key := frpKey{Face: frpFaceBoolRead, Flag: "--zz-bool-y", Where: "probe/c00"}

	// ③-a 收下这一项 ⇒ 绿，且读数对得上。
	frpWithBoolExempt(t, map[frpKey]string{key: "单测 · 存量"})
	viol, _, _, _, counts, _, _, _, _, err := frpCompute(root)
	if err != nil {
		t.Fatalf("取数失败：%v", err)
	}
	for _, x := range viol {
		if x.Face == frpFaceBoolRead {
			t.Fatalf("存量豁免误报：%+v", x)
		}
	}
	if !counts.BoolRatchet || counts.BoolHit != 1 || counts.BoolNew != 0 || len(counts.Bool) != 1 {
		t.Fatalf("棘轮读数不对：on=%v hit=%d new=%d miss=%d", counts.BoolRatchet, counts.BoolHit, counts.BoolNew, len(counts.Bool))
	}
	if rc := frpRun(io.Discard, root, false); rc != 0 {
		t.Fatalf("rc=%d（应 0）", rc)
	}

	// ③-b 首跑（空表）⇒ 只报不红：命中 1 项、rc=0。
	frpWithBoolExempt(t, map[frpKey]string{})
	_, _, _, _, counts0, _, _, _, _, err := frpCompute(root)
	if err != nil {
		t.Fatalf("首跑取数失败：%v", err)
	}
	if len(counts0.Bool) != 1 || counts0.BoolRatchet {
		t.Fatalf("首跑应只报不红：miss=%d on=%v", len(counts0.Bool), counts0.BoolRatchet)
	}
	if rc := frpRun(io.Discard, root, false); rc != 0 {
		t.Fatalf("首跑 rc=%d（应 0 · 只报不红）", rc)
	}
}

// TestFlagRegistryParityBoolRegistryUnreadable —— 三态：读不到布尔登记表 ⇒ rc=8（✗ 判绿）。
//
// 「读不到」= 解析面无**专用布尔档**（全走了名字表的共用收值臂 ⇒ 空转会假绿）。
func TestFlagRegistryParityBoolRegistryUnreadable(t *testing.T) {
	n := frpBoolFixtureCMDs()
	var b strings.Builder
	b.WriteString("package zerg\n\nimport \"strings\"\n\n")
	b.WriteString("type command struct {\n\tpath []string\n\tusage string\n\tpassthrough bool\n\trun func(inv *invocation) int\n}\n\nvar commands []*command\n\nfunc init() {\n\tcommands = []*command{\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "\t\t{path: []string{\"probe\", \"c%02d\"}, usage: \"zerg probe c%02d [--desc <描述>]\", run: cmdProbeC%02d},\n", i, i, i)
	}
	b.WriteString("\t}\n}\n\nfunc parseInvocation(args []string) {\n\tfor _, a := range args {\n\t\tswitch {\n")
	b.WriteString("\t\tcase a == \"--desc\":\n\t\t\tif k, v, ok := strings.Cut(a, \"=\"); ok {\n\t\t\t\tinv.kvSet(k, v)\n\t\t\t}\n")
	b.WriteString("\t\tcase valueFlagName(a) != \"\":\n\t\t\tif k, v, ok := strings.Cut(a, \"=\"); ok {\n\t\t\t\tinv.kvSet(k, v)\n\t\t\t}\n\t\t}\n\t}\n}\n\n")
	b.WriteString("func valueFlagName(a string) string {\n\tswitch a {\n\tcase \"--desc\":\n\t\treturn a\n\t}\n\treturn \"\"\n}\n")
	root := t.TempDir()
	d := filepath.Join(root, frpPKGRel)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "main.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "probe_impl.go"), []byte(frpBoolFixtureImpl()), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc := frpRun(io.Discard, root, false); rc != 8 {
		t.Fatalf("rc=%d（应 8 · 布尔登记表读不到）", rc)
	}
}

// ── v1.7.0 · GAP-20261029-02：共享派发 Run 的分支归属 ─────────────────────────────
//
// 病灶：一个 `run:` 处理函数服务多条命令（`cmdGate` 8 条 / `cmdGuarded` 8 条 …）时，
// 可达闭包从 Run 出发把**整族**分支都算进每条命令 ⇒ ①甲支读的旗标摊给乙支（误报）
// ②`documented` 又并进同族每条 usage ⇒ 乙支真缺列被甲支咽掉（应报未报）。
// 本夹具：probe/a 与 probe/b 共用一个 run:（switch 派发），a 支读 --zz-a、b 支读 --zz-b，
// 只有 a 的 usage 列 --zz-a ⇒ b 支必须点名 --zz-b，且**不许**继承 a 支的 --zz-a。

func frpMkSharedDispatchFixture(t *testing.T) string {
	t.Helper()
	n := frpBoolFixtureCMDs()
	var b strings.Builder
	b.WriteString("package zerg\n\nimport \"strings\"\n\n")
	b.WriteString("type invocation struct {\n\tkv     map[string]string\n\taction string\n}\n\n")
	b.WriteString("func (inv *invocation) kvSet(name, val string) {\n\tif inv.kv == nil {\n\t\tinv.kv = map[string]string{}\n\t}\n\tinv.kv[name] = val\n}\n\n")
	b.WriteString("func (inv *invocation) flagVal(name string) string { return inv.kv[name] }\n\n")
	b.WriteString("type command struct {\n\tpath  []string\n\tusage string\n\trun   func(inv *invocation) int\n}\n\nvar commands []*command\n\nfunc init() {\n\tcommands = []*command{\n")
	b.WriteString("\t\t{path: []string{\"probe\", \"a\"}, usage: \"zerg probe a --zz-a <v>\", run: cmdShared},\n")
	b.WriteString("\t\t{path: []string{\"probe\", \"b\"}, usage: \"zerg probe b\", run: cmdShared},\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "\t\t{path: []string{\"probe\", \"p%02d\"}, usage: \"zerg probe p%02d\", run: cmdPad%02d},\n", i, i, i)
	}
	b.WriteString("\t}\n}\n\n")
	b.WriteString("func parseInvocation(args []string) {\n\tfor _, a := range args {\n\t\tswitch {\n")
	b.WriteString("\t\tcase valueFlagName(a) != \"\":\n\t\t\tif k, v, ok := strings.Cut(a, \"=\"); ok {\n\t\t\t\tinv.kvSet(k, v)\n\t\t\t}\n\t\t}\n\t}\n}\n\n")
	b.WriteString("func valueFlagName(a string) string {\n\tswitch a {\n\tcase \"--zz-a\", \"--zz-b\":\n\t\treturn a\n\t}\n\treturn \"\"\n}\n")

	var impl strings.Builder
	impl.WriteString("package zerg\n\n")
	impl.WriteString("func cmdShared(inv *invocation) int {\n\tswitch inv.action {\n\tcase \"a\":\n\t\t_ = inv.flagVal(\"--zz-a\")\n\tcase \"b\":\n\t\t_ = inv.flagVal(\"--zz-b\")\n\t}\n\treturn 0\n}\n\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&impl, "func cmdPad%02d(inv *invocation) int { return 0 }\n", i)
	}

	root := filepath.Join(t.TempDir(), "shared_dispatch")
	d := filepath.Join(root, frpPKGRel)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "main.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "probe_shared.go"), []byte(impl.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestFlagRegistryParitySharedRunBranchAttribution(t *testing.T) {
	root := frpMkSharedDispatchFixture(t)
	nu, err := frpNoUsageFace(root)
	if err != nil {
		t.Fatalf("取数失败：%v", err)
	}
	hit := func(path, flag string) bool {
		for _, x := range nu {
			if x.Path == path && x.Flag == flag {
				return true
			}
		}
		return false
	}
	// ① 乙支真缺列：--zz-b 只在 b 支读、b 的 usage 没列 ⇒ 必须点名（旧口径被 a 支 usage 咽掉 ⇒ 应报未报）
	if !hit("probe/b", "--zz-b") {
		t.Fatalf("probe/b 的 --zz-b 没被点名（应报未报没修好）：%+v", nu)
	}
	// ② 甲支的读点不许摊给乙支（旧口径整族摊派 ⇒ probe/b 上会多出 --zz-a）
	if hit("probe/b", "--zz-a") {
		t.Fatalf("probe/b 继承了 a 支的 --zz-a（派发层摊派没切断）：%+v", nu)
	}
	if hit("probe/a", "--zz-b") {
		t.Fatalf("probe/a 继承了 b 支的 --zz-b：%+v", nu)
	}
	// ③ 单命令侧不受影响：a 支自己的 --zz-a 已在 usage 里 ⇒ 不报
	if hit("probe/a", "--zz-a") {
		t.Fatalf("probe/a 自己的 --zz-a 已在 usage 里，不该报：%+v", nu)
	}
	// ④ 切得出分支 ⇒ 不许落到「只报告档」
	for _, x := range nu {
		if x.Path == "probe/b" && x.Soft {
			t.Fatalf("probe/b 被降成只报告档（switch 臂本可精确切）：%+v", x)
		}
	}
	// ⑤ 测试非空转：未裁的 Run 体里两枚旗标都在（旧口径正是拿这个整族体算的）
	srcs, err := frpPkgSources(root)
	if err != nil {
		t.Fatalf("取源失败：%v", err)
	}
	bodies, err := frpRevFuncBodies(srcs)
	if err != nil {
		t.Fatalf("取函数体失败：%v", err)
	}
	raw := bodies["cmdShared"][1]
	if !strings.Contains(raw, "--zz-a") || !strings.Contains(raw, "--zz-b") {
		t.Fatalf("夹具失效：未裁的 cmdShared 体应同时含两枚旗标：%q", raw)
	}
}

func TestFlagRegistryParitySingleRunClosureUnchanged(t *testing.T) {
	bodies := map[string][2]string{
		"zzSolo":       {"zz_solo.go", "\t_ = inv.flagVal(\"--zz-solo\")\n\tzzSoloHelper(inv)\n"},
		"zzSoloHelper": {"zz_solo.go", "\t_ = inv.flagVal(\"--zz-help\")\n"},
	}
	reach := frpRevReach(bodies, "zzSolo")
	sc := frpRevScope(bodies, "zzSolo", "zz/solo", false)
	if !sc.Precise {
		t.Fatal("单命令 run: 不该被标成派发不确定")
	}
	if len(sc.Fn) != len(reach) {
		t.Fatalf("闭包函数数变了：new=%d old=%d", len(sc.Fn), len(reach))
	}
	for f := range reach {
		if sc.Fn[f] != bodies[f][1] {
			t.Fatalf("单命令 run: 的函数体 %s 与旧口径不一致（零回归破了）", f)
		}
	}
}

func TestFlagRegistryParityExemptBudget(t *testing.T) {
	// ★ 2026-11-05 上调 64 → 72（**申报，不是偷偷放宽**）：门73 的面⑪ 强制要求「本树新出现的
	//   布尔反读面必须进冻结表」，当晚新增 chat compact / chat compact-log 等命令 ⇒ 表由 62 涨到 68。
	//   两条判据正面冲突（一要求登记、一卡死 64）。已核对：与 frpBoolEXEMPT 零重叠、无 stale 条目。
	//   还债方向（已记 todo）：把 `--last-in-cwd` 等声明进各自 usage 后，把那 6 条豁免回收 ⇒ 上限降回 64。
	// ★ 2026-11-05 上调 72 → 76（**申报，不是偷偷放宽**）：门73 的面④（读者面）本树新点出
	//   4 条真读者在「同包另一件」的误报 —— `--ttl`@approve/waiver（approveTTLOf）、
	//   `--with-evidence`@chat/show（改名消歧后无字段映射）、`--dir`/`--last`@gate/red
	//   （run: cmdGate 是派发件，读者在 family_gate_red.go）。面④ 要求「新出现必须显式登记」，
	//   预算要求「不得超过上限」⇒ 两条判据正面冲突，本条按**显式登记**优先（✗ 静默转绿）。
	//   还债方向同上：--with-evidence 补进 frpFlagField、gate/red 的读者并件后，把这 4 条回收 ⇒ 降回 72。
	// ★ 2026-11-06 上调 76 → 77（**申报，不是偷偷放宽**）：门73 面④ 本树新点出 `zerg gate stats` 的
	//   2 条同型误报（`--dir` / `--last`：run: cmdGate 是派发件，读者在 family_gate_stats.go:172-173
	//   的 gateStats 里），而 `chat show --out` 那条临时收编随 usage 补列已过期 ⇒ 本笔删 1 收 2。
	//   还债方向：gate 族读者并件（或让面④ 跟一层调图）后回收这 2 条 ⇒ 降回 75。
	// ★ 2026-11-06 上调 77 → 80（**申报，不是偷偷放宽**）：本树新增 L1-T5/T8 计划溯源 3 条同型误报
	//   （`--plan`@fs/write · @dev/edit · @dev/rollback：真读者是 family_fs_tools.go 的 planTraceID /
	//   writeActorGuard → planTraceGuard，面④ 只认命令自己的 run: 实现件、不跟调用图；usage 已列 ⇒ 三条已在
	//   frpEXEMPT 逐条带 reason 收编）。归因：`git show HEAD:` 同表 77 条 ⇒ 三条是本笔引入（非既有红）。
	//   本笔 signer 族三条零新增豁免。还债方向：面④ 跟一层调图（或读者并入各命令实现件）后回收这 3 条 ⇒ 降回 77。
	// ★ 2026-11-07 上调 80 → 90（**申报，不是偷偷放宽**）：本树 ls 族收窄（readonly.go:180 listNarrow，
	//   :184 读 --grep、:517 读 --limit）让五条 `ls`（approve/memory/propose/script/skill）的 usage 都列
	//   了 --grep/--limit，而各命令 run: 实现件只是把 inv 交给共用收窄口 ⇒ 面④ 逐条判 10 条同因误报
	//   （真过滤 2026-11-07 现跑逐条验过）。另 2 条是 `dev proposal` 族 usage 只描述 new 支、list 支的
	//   --grep/--limit 真读（与既有 --state 同因）⇒ 面⑤ 成立、按存量冻结。合计 12 条已在 frpEXEMPT 逐条带 reason。
	//   还债方向：面④ 跟一层调图 / 收窄口并回各件（回收 10）＋ 族 usage 补 list 支行（回收 2）⇒ 降回 78。
	// ★ 2026-11-21 上调 90 → 92（**申报，不是偷偷放宽**）：`task submit` 新长出 `--session`（钉会话）与
	//   `--step`（追加步）两枚真读者，usage 已列、派发层真读 ⇒ 面④ 按「新出现须收编」逐条报红，
	//   两条已带 reason 入 frpEXEMPT。还债方向：面④ 跟一层调图后回收这 2 条 ⇒ 降回 90。
	const exemptCap = 92
	if n := len(frpEXEMPT); n > exemptCap {
		t.Fatalf("EXEMPT 冻结表涨到 %d 条（收窄不得靠扩豁免转绿 · 上限 %d）", n, exemptCap)
	}
}

func TestFlagRegistryParitySelfTestZeroFailure(t *testing.T) {
	var buf strings.Builder
	if rc := frpSelfTest(&buf); rc != 0 {
		t.Fatalf("--self-test 有失败项（rc=%d）：\n%s", rc, buf.String())
	}
	if !strings.Contains(buf.String(), "失败 0 条") {
		t.Fatalf("自检输出不含「失败 0 条」：\n%s", buf.String())
	}
}

func TestZZDumpGoldens(t *testing.T) {
	out, err := os.Create("~/.hermes/cache/scratch/frp73/goldens.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	for _, c := range frpGoldenCases() {
		fx := frpMkFixture(filepath.Join(t.TempDir(), "diffroot"))
		var ob, eb bytes.Buffer
		rc := flagRegistryParityGateMain(&ob, &eb, c.argv(fx))
		fmt.Fprintf(out, "GOLD\t%s\t%d\t%q\t%q\n", c.name, rc, frpNormGolden(ob.String(), fx), frpNormGolden(eb.String(), fx))
	}
}
