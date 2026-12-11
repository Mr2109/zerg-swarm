// cli_help_twostate_test.go —— `--help` **分两态**（缺口 `Q-137` / `Q-141` · 组A）的机检。
//
// 判据（设计稿 `设计-CLI机器读面-v1.0` §1.3 坑 1/2 · §3.2 两条迁法 · §4 第 18/20 行）：
//
//	① 命令**在册** + `--help` ⇒ 退 `0`，stdout 出**该条用法串**，且**不含**全局头行；
//	② 命令**不在册** + `--help` ⇒ 退 `2`（usage），stderr 首行逐字 `未知命令`；
//	③ **同族同码**：`zerg frobnicate --help` 与 `zerg frobnicate` 退码相同、stderr 首行逐字相同；
//	④ 对照：`zerg --help` / `zerg help` 仍是全局树（裸帮助面没被改坏）。
//
// 为什么四格必须成对钉：坑 1 的病根是「两个不同真值被并成同一个形状」——只钉①或只钉②都证明不了
// 两态**分得开**；只有把「在册」「不在册」「裸 `--help`」三条并排比，才判得出「探针能不能拿
// `--help` 当存在性判据」（修前 `frobnicate --help` ⇒ `rc=0` + 全局头行 = 假绿）。
//
// 落点：`package main_test` + `zerg.RunForTest` —— 跑的是**当前源码**的行为（不是盘上旧制品），
// 与 `cli_gap_test.go` / `cli_matrix_test.go` 同一条路；全程只读，不起子进程、不碰状态目录。
package main_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// helpGlobalHeader —— 全局头行（`helpText()` 第 1 行）的逐字前缀。它出现在 stdout 里 ⇒ 这条问法
// 又把「命令存在」与「没给命令」混成一个形状了（坑 1/2 判词）。
const helpGlobalHeader = "zerg —— 虫族命令面（唯一入口）"

func helpRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := zerg.RunForTest(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

// helpFirstLine 取首行（判「首行逐字」用）。
func helpFirstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// TestCLIHelpTwoState_KnownCommandGetsOwnUsage —— 正控：在册命令的 `--help` ⇒ 该条用法串。
func TestCLIHelpTwoState_KnownCommandGetsOwnUsage(t *testing.T) {
	for _, c := range []struct{ path, wantUsage string }{
		{"gate show", "zerg gate show <步名> [--json <字段>]"},
		{"model ls", "zerg model ls [--json <字段>]"},
	} {
		argv := append(strings.Split(c.path, " "), "--help")
		rc, out, errb := helpRun(t, argv...)
		if rc != 0 {
			t.Errorf("`zerg %s --help` ⇒ 在册命令应退 0，得到 %d · stderr=%q", c.path, rc, errb)
		}
		if got := helpFirstLine(out); got != c.wantUsage {
			t.Errorf("`zerg %s --help` 首行应为该条用法串 %q，得到 %q", c.path, c.wantUsage, got)
		}
		if strings.Contains(out, helpGlobalHeader) {
			t.Errorf("`zerg %s --help` 的 stdout **不该**含全局头行（那正是坑 1/2 的假绿形状）：%q", c.path, out)
		}
	}
}

// TestCLIHelpTwoState_UnknownCommandIsUsageError —— 反控：不在册命令的 `--help` ⇒ 退 2 + 首行「未知命令」。
// ★ GAP-20260927-400（2026-10-04 · 本批）：首词是真族名的节点（族名/中间节点）**首行分家**（不再说
//
//	「未知命令」）⇒ 原「未知命令」格里两个样本按**真值**分家：「非族名」（`frobnicate`）留在「未知命令」格；
//	「真族名的节点」（`model` / `model zz-无此动作-zz`）移到下面的节点格（仍退 2 · 仍 stdout 0 字节）。
func TestCLIHelpTwoState_UnknownCommandIsUsageError(t *testing.T) {
	// 甲·真未知命令（首词**不是**族名）⇒ 首行逐字「未知命令」（一字不动）。
	for _, argv := range [][]string{
		{"frobnicate", "--help"},
	} {
		rc, out, errb := helpRun(t, argv...)
		if rc != 2 {
			t.Errorf("`zerg %v` ⇒ 不在册应退 2（usage），得到 %d · stderr=%q", argv, rc, errb)
		}
		if out != "" {
			t.Errorf("`zerg %v` ⇒ 不在册不许往 stdout 打任何东西（尤其不许打全局树），得到 %q", argv, out)
		}
		if !strings.HasPrefix(helpFirstLine(errb), "zerg: 未知命令") {
			t.Errorf("`zerg %v` ⇒ stderr 首行应为「未知命令」，得到 %q", argv, helpFirstLine(errb))
		}
	}
	// 乙·节点（首词是**真族名**）+ **打错的动作** ⇒ 首行**分家**（不再说「未知命令」）· 仍 rc=2 ·
	//   仍 stdout 0 字节。★ T69（2026-11-06）：本格**只留打错动作**那一种 ——
	//   `--help` **正好停在节点上**（`model --help` / `gap idea --help` / `wall --help`）已改判 rc=0，
	//   见下面 `TestCLIHelpTwoState_NodeHelpIsOK`（✗ 删断言：改判不删，只是移到它真正的那一格）。
	for _, argv := range [][]string{
		{"model", "zz-无此动作-zz", "--help"},
	} {
		rc, out, errb := helpRun(t, argv...)
		if rc != 2 {
			t.Errorf("`zerg %v` ⇒ 节点下**不存在的动作** --help 仍应退 2，得到 %d · stderr=%q", argv, rc, errb)
		}
		if out != "" {
			t.Errorf("`zerg %v` ⇒ 不许往 stdout 打任何东西，得到 %q", argv, out)
		}
		if strings.HasPrefix(helpFirstLine(errb), "zerg: 未知命令") {
			t.Errorf("`zerg %v` ⇒ 首词是真族名的节点，首行**不该**是「未知命令」（GAP-20260927-400）：%q",
				argv, helpFirstLine(errb))
		}
	}
}

// TestCLIHelpTwoState_NodeHelpIsOK —— T69（2026-11-06）退码统一：**中间节点吃 `--help` 一律 rc=0**，
// 且打出「可用动作清单 + 三条可照抄命令」（形状照改前 `gap idea --help` 那一段，✗ 新造格式）。
//
// 钉的三格（改前三种形态并存 = 病根：同一件事给了三种退码）：
//
//	① `zerg gap idea --help` —— 改前 rc=2 却照样吐动作清单；
//	② `zerg wall --help`      —— 改前 rc=2 且**空输出**（最坏那格：既报错又什么都不给）；
//	③ `zerg model --help`     —— 单字族名，与它上面的 `zerg model`（族页 rc=0）对齐；
//
// 面在 **stdout**（帮助不是错误），stderr 不再出现任何判词。
func TestCLIHelpTwoState_NodeHelpIsOK(t *testing.T) {
	for _, node := range []string{"gap idea", "wall", "model", "dev"} {
		argv := append(strings.Split(node, " "), "--help")
		rc, out, errb := helpRun(t, argv...)
		if rc != 0 {
			t.Errorf("`zerg %s --help` ⇒ 中间节点帮助应退 0，得到 %d · stderr=%q", node, rc, errb)
		}
		if !strings.Contains(out, "下可用动作") {
			t.Errorf("`zerg %s --help` ⇒ stdout 要给**可用动作清单**，得到 %q", node, out)
		}
		if !strings.Contains(out, "可照抄（三条") {
			t.Errorf("`zerg %s --help` ⇒ 要给「可照抄（三条…）」那段，得到 %q", node, out)
		}
		// 三条可照抄：逐行 `  · zerg …` —— 数得出来才叫「可照抄」，✗ 只写一句「看看 help」。
		n := 0
		for _, ln := range strings.Split(out, "\n") {
			if strings.HasPrefix(ln, "  · zerg ") {
				n++
			}
		}
		if n != 3 {
			t.Errorf("`zerg %s --help` ⇒ 可照抄命令要正好 3 条，得到 %d 条 · stdout=%q", node, n, out)
		}
		if strings.Contains(errb, "未知命令") || strings.Contains(errb, "族名/中间节点") {
			t.Errorf("`zerg %s --help` ⇒ 帮助面不许在 stderr 留判词，得到 %q", node, errb)
		}
	}
}

// TestCLIHelpTwoState_SameFamilySameCode —— 同族同码：加不加 `--help` 不许改变一条不在册命令的真值。
func TestCLIHelpTwoState_SameFamilySameCode(t *testing.T) {
	rcA, outA, errA := helpRun(t, "frobnicate")
	rcB, outB, errB := helpRun(t, "frobnicate", "--help")
	if rcA != 2 || rcB != 2 {
		t.Errorf("`frobnicate`(rc=%d) 与 `frobnicate --help`(rc=%d) 应同为 2", rcA, rcB)
	}
	if helpFirstLine(errA) != helpFirstLine(errB) {
		t.Errorf("两条的 stderr 首行应逐字相同：%q vs %q", helpFirstLine(errA), helpFirstLine(errB))
	}
	if outA != "" || outB != "" {
		t.Errorf("两条都不许往 stdout 打东西：%q / %q", outA, outB)
	}
}

// ---- 组A 续（本批 · 2026-09-24）：`Q-154` 多余位置参数 · `Q-156` 用法串旗标 · `Q-149` 族级出口 ----
//
// 三格与上面四格**同一条纪律**：命令面不许把两种不同的真值并成同一个形状 ——
// `Q-154`「多给了」不许读成「给对了」· `Q-156`「用法串写的旗标」必须＝「真能用的旗标」·
// `Q-149` 族这一层此前**根本没有出口**（`model --help` 退 2 · `help model` 也退 2）。
// 每格都配**成对负控**（修前形态必须红）：只钉「改后对」证明不了「改前错」。

// noPosCommands —— 「声明不收位置参数」的**纯本机**代表集（`Q-154` 判据口那一格的样本）。
// 挑本机件是为了**公开面档**（仓根没有 `bin/`、没有主控）也照样跑得动 —— 样本只取可离线复现的。
var noPosCommands = []string{"version", "context ls", "calib ls", "plugin ls", "propose ls", "approve ls"}

// TestCLIQ154_ExtraPositionalIsUsageError —— 正控：多余位置参数 ⇒ 退 2 + stderr 首行逐字报出来。
// 病灶（修前现读实据）：`zerg version extraarg` 退 **0** —— 多余的那一枚被**静默吞**。
func TestCLIQ154_ExtraPositionalIsUsageError(t *testing.T) {
	for _, cmd := range noPosCommands {
		argv := append(strings.Split(cmd, " "), "zz-多余的")
		rc, out, errb := helpRun(t, argv...)
		if rc != 2 {
			t.Errorf("`zerg %s zz-多余的` ⇒ 要用法错 2，得到 %d · stderr=%q", cmd, rc, errb)
		}
		if first := helpFirstLine(errb); !strings.Contains(first, "多余位置参数") {
			t.Errorf("`zerg %s zz-多余的` 的 stderr 首行要逐字报「多余位置参数」，得到 %q", cmd, first)
		}
		if out != "" {
			t.Errorf("`zerg %s zz-多余的` 的 stdout 要 0 字节（执行前判 · 零副作用），得到 %q", cmd, out)
		}
	}
}

// TestCLIQ154_NegativeControl_NoExtraPositionalStillWorks —— 成对负控：**不给**多余位置参数时，
// 同一个判据口不许乱开火（否则新判据会把好输入一起拒掉 ⇒ 比原病更坏）。
func TestCLIQ154_NegativeControl_NoExtraPositionalStillWorks(t *testing.T) {
	for _, cmd := range noPosCommands {
		rc, _, errb := helpRun(t, strings.Split(cmd, " ")...)
		if rc == 2 && strings.Contains(errb, "多余位置参数") {
			t.Errorf("`zerg %s`（**没给**多余位置参数）不该被判成那一条：rc=%d · stderr=%q", cmd, rc, errb)
		}
	}
}

// TestCLIQ154_WaiverFace_DangerAndPassthroughUntouched —— 边界面：**危险档与透传型不在**这条判据里。
// 危险档的目标语义在 `guard.go` 一处（位置参数可当目标），透传型的位置参数逐字交脚本（§6.3 S3）
// ⇒ 它们**不许**报「多余位置参数」（本批一条都不动 · 逐条在案）。
// 这一格是**成对负控的正身**：证明改的是「声明不收位置参数」那一格，不是「所有命令一律拒」。
func TestCLIQ154_WaiverFace_DangerAndPassthroughUntouched(t *testing.T) {
	for _, argv := range [][]string{
		{"itask", "start", "zz-目标"}, // 危险档（D2 · `guard.go` 的 target 口）
		{"core", "reload", "zz-目标"}, // 危险档（D2）
		{"gate", "show", "zz-步名"},   // 透传型（位置参数交脚本）
	} {
		_, _, errb := helpRun(t, argv...)
		if strings.Contains(errb, "多余位置参数") {
			t.Errorf("`zerg %s` 落在豁免面（危险档/透传型）上，**不许**报「多余位置参数」：stderr=%q",
				strings.Join(argv, " "), errb)
		}
	}
}

// TestCLIQ156_UsageStringFlagsAreRealFlags —— `Q-156`：用法串里的旗标必须**真能用**（解析器认）。
// 判据值不写死：用法串从命令树真源现读（`CommandInfoOfForTest`），与 `--help` 首行逐字比；
// 那一枚旗标真给一次，不许落「未知旗标」。
func TestCLIQ156_UsageStringFlagsAreRealFlags(t *testing.T) {
	info, ok := zerg.CommandInfoOfForTest("context ls")
	if !ok {
		t.Fatal("命令树里找不到 `context ls`（判据不可判）")
	}
	if !strings.Contains(info.Usage, "--resume") {
		t.Errorf("`context ls` 的用法串要含真旗标 `--resume`（修前漏声明 ⇒ 公开面引它被判假红），得到 %q", info.Usage)
	}
	rc, out, errb := helpRun(t, "context", "ls", "--help")
	if rc != 0 {
		t.Fatalf("`zerg context ls --help` 要退 0，得到 %d · stderr=%q", rc, errb)
	}
	if got := helpFirstLine(out); got != strings.TrimSpace(info.Usage) {
		t.Errorf("`--help` 首行要逐字 = 该条用法串 %q，得到 %q", strings.TrimSpace(info.Usage), got)
	}
	if _, _, errb2 := helpRun(t, "context", "ls", "--resume"); strings.Contains(errb2, "未知旗标") {
		t.Errorf("`--resume` 是**真旗标**（`readonly.go` 的续做面）不许落「未知旗标」：stderr=%q", errb2)
	}
}

// TestCLIQ156_NegativeControl_UnknownFlagStillRefused —— 成对负控：**没写在用法串里的**旗标照旧退 2
// （补了一枚真旗标，不许把未知旗标那一格一起松掉）。
func TestCLIQ156_NegativeControl_UnknownFlagStillRefused(t *testing.T) {
	rc, _, errb := helpRun(t, "context", "ls", "--nosuchflag-zz")
	if rc != 2 || !strings.Contains(errb, "未知旗标") {
		t.Errorf("`zerg context ls --nosuchflag-zz` 要退 2 + 「未知旗标」，得到 rc=%d · stderr=%q", rc, errb)
	}
}

// TestCLIQ149_FamilyHelpHasExit —— 正控：`zerg help <族>` 退 0，且列出该族下**全部动作**的用法行
// （内容真源 = 命令树 ⇒ 用法行逐字同 `--help`）。
func TestCLIQ149_FamilyHelpHasExit(t *testing.T) {
	for _, c := range []struct{ family, wantLine string }{
		{"model", "zerg model show <模型 id> [--json <字段>]"},
		{"calib", "zerg calib ls [--json <字段>]"},
	} {
		rc, out, errb := helpRun(t, "help", c.family)
		if rc != 0 {
			t.Errorf("`zerg help %s` ⇒ 族级帮助要有出口（退 0），得到 %d · stderr=%q", c.family, rc, errb)
			continue
		}
		if !strings.Contains(out, "zerg "+c.family+" —— 族级用法") {
			t.Errorf("`zerg help %s` 首部要逐字报族级用法，得到 %q", c.family, helpFirstLine(out))
		}
		if !strings.Contains(out, c.wantLine) {
			t.Errorf("`zerg help %s` 要列出成员用法行 %q：%q", c.family, c.wantLine, out)
		}
	}
}

// TestCLIQ149_NegativeControl_TwoStatesAndPrecedenceUntouched —— 成对负控三条（`Q-149` 的边界）：
//
//	① `zerg <族> --help` 首行**分家**（GAP-20260927-400）：族名不是「真的未知命令」⇒ 首行不再说
//	   「未知命令」；★ T69（2026-11-06）退码统一后 `--help` 停在节点上 ⇒ **rc=0 + 动作清单在 stdout**
//	   （改前 rc=2；`model` 与 `model --help` 两态**各自**都退 0、都不说「未知命令」）；
//	② **主题表先判**：`version` 既是族名又是主题名 ⇒ 主题面赢（`help version` 出的仍是专题）；
//	③ 族名认不出 ⇒ 仍走「未知帮助主题」（退 2 · 不新增第三种错误形状）。
func TestCLIQ149_NegativeControl_TwoStatesAndPrecedenceUntouched(t *testing.T) {
	// ★ GAP-20260927-400：族名 `model` 的 `--help` 首行**分家**（换掉原来那条**测错的样本** ——
	//   它把一条**真族名**绑死在「未知命令」上）。T69 起：rc=0（节点帮助）· 面在 stdout ·
	//   「未知命令」那一格由 `frobnicate` 单独覆盖（真未知命令首行逐字仍冻）。
	rcA, outA, errA := helpRun(t, "model")
	rcB, outB, errB := helpRun(t, "model", "--help")
	// ★ 2026-11-05 契约变更：单字族名走**族路由** ⇒ `zerg model` 出族页 rc=0。
	// ★ T69（2026-11-06）退码统一：`zerg model --help` 也归 **rc=0**（中间节点吃 `--help` 一律 0，
	//   面在 stdout：动作清单 + 三条可照抄）—— 改前它退 2，与「族名不是错误」的族页口径自相矛盾。
	if rcA != 0 || rcB != 0 {
		t.Errorf("`zerg model`(rc=%d) 与 `zerg model --help`(rc=%d) 都应 0（族页 / 节点帮助）", rcA, rcB)
	}
	// 两态都给**可用的面**（不是空、也不是「未知命令」）：族页在 stdout，节点帮助在 stdout。
	_ = outA
	if !strings.Contains(outB, "下可用动作") {
		t.Errorf("`zerg model --help` 要给动作清单（stdout），得到 %q · stderr=%q", outB, errB)
	}
	if strings.HasPrefix(helpFirstLine(errA), "zerg: 未知命令") || strings.HasPrefix(helpFirstLine(errB), "zerg: 未知命令") {
		t.Errorf("族名两态都不该说「未知命令」（GAP-20260927-400），得到 %q / %q",
			helpFirstLine(errA), helpFirstLine(errB))
	}
	// 另补一个**非族名**样本覆盖「未知命令」那一格（真未知命令首行逐字仍冻）。
	rcN, _, errN := helpRun(t, "frobnicate", "--help")
	if rcN != 2 || !strings.HasPrefix(helpFirstLine(errN), "zerg: 未知命令") {
		t.Errorf("真未知命令 `zerg frobnicate --help` 首行仍应逐字「未知命令」，得到 rc=%d · stderr=%q", rcN, errN)
	}
	rc, out, errb := helpRun(t, "help", "version")
	if rc != 0 || strings.Contains(out, "族级用法") {
		t.Errorf("`zerg help version` 要走**主题表**（`version` 是既有主题名），得到 rc=%d · stdout=%q · stderr=%q",
			rc, helpFirstLine(out), errb)
	}
	rc, _, errb = helpRun(t, "help", "zz-没有这个族-zz")
	if rc != 2 || !strings.HasPrefix(helpFirstLine(errb), "zerg: 未知帮助主题") {
		t.Errorf("认不出的名字要照旧退 2 + 首行 `未知帮助主题`（不新增第三种形状），得到 rc=%d · stderr=%q", rc, errb)
	}
}

// TestCLIQ149_NegativeControl_TreeCountUnchanged —— `Q-149` 只**加出口**、不**加命令**：
// 命令树计数与**基线登记的那一格**（`scripts/gates/cli-contract-baseline.json` 的 `commands`）逐字一致
// —— 「随动计数」的口径同 `cli_approve_e4_ttl_test.go` 的 E4 ④（★ 2026-09-24：原写死常量 `119`，
// 组1 序12 落 `zerg metrics` 时**真加了一条命令** ⇒ 断言改成读基线那一格：任何一次「加了命令却忘了
// 登记」都会被这条拦住，而**故意新增**只需把基线那一格随动 +1）。
func TestCLIQ149_NegativeControl_TreeCountUnchanged(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "scripts", "gates", "cli-contract-baseline.json"))
	if err != nil {
		t.Fatalf("基线读不到（判据不可判）：%v", err)
	}
	var b struct {
		Commands int `json:"commands"`
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatalf("基线解不动（判据不可判）：%v", err)
	}
	if n := len(zerg.CommandPathsForTest()); n != b.Commands {
		t.Errorf("命令树计数要等于基线登记的 %d（`zerg help <族>` 不是一条新命令；真加命令要同批把基线那一格随动），得到 %d",
			b.Commands, n)
	}
}

// TestCLIHelpTwoState_BareHelpStillGlobalTree —— 对照：裸 `--help` / `help` 仍出全局树。
func TestCLIHelpTwoState_BareHelpStillGlobalTree(t *testing.T) {
	for _, argv := range [][]string{{"--help"}, {"help"}} {
		rc, out, errb := helpRun(t, argv...)
		if rc != 0 {
			t.Errorf("`zerg %v` ⇒ 应退 0，得到 %d · stderr=%q", argv, rc, errb)
		}
		if !strings.Contains(out, helpGlobalHeader) {
			t.Errorf("`zerg %v` ⇒ 全局头行应在（裸帮助面没被改坏），得到首行 %q", argv, helpFirstLine(out))
		}
	}
}

// ── 未知命令/未知动作：最多 3 条**真近**候选 + 固定指路（`task-1793000453495801000`）──────────
//
// 判据（用户口径 · 四格）：
//
//	① 敲错族名（`tsk ls`）⇒ 退 2 + 至多 3 条候选 + 真近的 `zerg task ls` + 固定指路行；
//	② 敲错动作（`chat sedn`）⇒ 退 2 + 同形状 + 真近的 `zerg chat send`（候选只在**本族**动作里找）；
//	③ 毫不相干的词（`frobnicate`）⇒ 退 2 + **零候选**（✗ 硬凑「最像的」）+ 仍给固定指路；
//	④ 正确命令零变化：`help gate` 不多一个字节（✗ 出现「不知道」/指路行）。
//
// 为什么必须钉「零候选」这一格：修前 `nearest` 前缀不中时**必然**回一个名字，`frobnicate` 与
// `tsk ls` 都指到 `agent bench` —— 那是把「没找到」伪装成「找到了」，比不给候选更坏。

// nearCandLines 取 stderr 里的候选行（`  zerg <路径>`）。
func nearCandLines(errb string) []string {
	// ★ 2026-12-10：`下一步（都能直接照抄）` 那一段是**指路**，不是候选。
	//   它里面也以 "  zerg " 开头（如 `zerg help --find <词>`），旧助手会把指路当候选，
	//   于是「候选只许本族」这条判据被指路行误判成跨族瞎指（实测冒 zerg help --find）。
	//   这里遇到该小标题就置 inHint，跳出为止 —— 判据意图不变：**候选**仍只许本族。
	var out []string
	inHint := false
	for _, line := range strings.Split(errb, "\n") {
		if strings.Contains(line, "下一步（都能直接照抄）") {
			inHint = true
			continue
		}
		if inHint {
			continue
		}
		if strings.HasPrefix(line, "  zerg ") {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

// TestUnknownCommand_NearSuggest —— 未知命令/未知动作的候选 + 指路（四格见文件头判据）。
func TestUnknownCommand_NearSuggest(t *testing.T) {
	const hint = "按说法搜：zerg help --find <词>"

	// ① 敲错族名
	rc, out, errb := helpRun(t, "tsk", "ls")
	if rc != 2 {
		t.Fatalf("错族名 ⇒ 退 2（用法错 · 候选不是「成功」），得到 %d", rc)
	}
	if out != "" {
		t.Errorf("错族名 ⇒ stdout 应零字节（候选走 stderr），得到 %q", out)
	}
	if !strings.Contains(errb, "不知道 tsk ls；你是不是要：") {
		t.Errorf("错族名 ⇒ 应给「不知道 tsk ls；你是不是要：」，得到 %q", errb)
	}
	if !strings.Contains(errb, "  zerg task ls\n") {
		t.Errorf("错族名 ⇒ 候选应含真近的 `zerg task ls`，得到 %v", nearCandLines(errb))
	}
	if !strings.Contains(errb, hint) {
		t.Errorf("错族名 ⇒ 应给固定指路 %q，得到 %q", hint, errb)
	}
	if n := len(nearCandLines(errb)); n == 0 || n > 3 {
		t.Errorf("候选条数应落在 1..3，得到 %d（%v）", n, nearCandLines(errb))
	}
	if strings.Contains(errb, "agent bench") {
		t.Errorf("✗ 误报：`tsk ls` 曾指到毫不相干的 `agent bench`，这一格不许回潮")
	}

	// ② 敲错动作（族内自判「不是本族的动作」的那条路）
	rc, out, errb = helpRun(t, "chat", "sedn")
	if rc != 2 {
		t.Fatalf("错动作 ⇒ 退 2，得到 %d", rc)
	}
	if out != "" {
		t.Errorf("错动作 ⇒ stdout 应零字节，得到 %q", out)
	}
	if !strings.Contains(errb, "不知道 chat sedn；你是不是要：") {
		t.Errorf("错动作 ⇒ 应给「不知道 chat sedn；你是不是要：」，得到 %q", errb)
	}
	if !strings.Contains(errb, "  zerg chat send\n") {
		t.Errorf("错动作 ⇒ 候选应含真近的 `zerg chat send`，得到 %v", nearCandLines(errb))
	}
	if !strings.Contains(errb, hint) {
		t.Errorf("错动作 ⇒ 应给固定指路 %q", hint)
	}
	for _, ln := range nearCandLines(errb) {
		if !strings.HasPrefix(ln, "zerg chat ") {
			t.Errorf("错动作 ⇒ 候选只许**本族**动作（✗ 跨族瞎指），冒出 %q", ln)
		}
	}

	// ③ 毫不相干的词 ⇒ 候选为空，但指路必须在
	rc, _, errb = helpRun(t, "frobnicate")
	if rc != 2 {
		t.Fatalf("毫不相干的词 ⇒ 仍退 2，得到 %d", rc)
	}
	if n := len(nearCandLines(errb)); n != 0 {
		t.Errorf("毫不相干的词 ⇒ 候选必须为空（✗ 硬凑「最像的」），得到 %v", nearCandLines(errb))
	}
	if strings.Contains(errb, "你是不是要：") {
		t.Errorf("零候选时 ✗ 不许留「你是不是要：」这个空钩子，得到 %q", errb)
	}
	if !strings.Contains(errb, hint) {
		t.Errorf("零候选时指路行更必须有（那是唯一的下一步），得到 %q", errb)
	}

	// ③b 候选上限：`gapp` 命中一大家子 ⇒ 只出 3 条（✗ 长列表）
	_, _, errb = helpRun(t, "gapp")
	if n := len(nearCandLines(errb)); n != 3 {
		t.Errorf("候选上限 3 条：`gapp` 应恰出 3 条，得到 %d（%v）", n, nearCandLines(errb))
	}

	// ④ 正确命令零变化：一个字都不该多
	rc, out, errb = helpRun(t, "help", "gate")
	if rc != 0 {
		t.Fatalf("`zerg help gate` ⇒ 应退 0，得到 %d", rc)
	}
	if strings.Contains(out+errb, "不知道") || strings.Contains(out+errb, "按说法搜") {
		t.Errorf("正确命令 ⇒ ✗ 不许带任何未知命令指路（正确命令零变化），stderr=%q", errb)
	}
}

// TestUnknownAction_PlanHint —— plan 族敲未知动作 ⇒ 同其余族给「按说法搜：zerg help --find <词」
// （`task-小件`：plan 族此前只给「用法行 + 族.动作」列表、漏了指路格，与 gap/task/chat/egg/gate/
// publish/code 不一致）。退码仍 2；只断言指路行在（✗ 不绑用法串/列表的逐字，那是本族自己的形状）。
func TestUnknownAction_PlanHint(t *testing.T) {
	const hint = "按说法搜：zerg help --find <词>"
	rc, out, errb := helpRun(t, "plan", "zzz")
	if rc != 2 {
		t.Fatalf("敲未知动作 ⇒ 退 2（用法错），得到 %d", rc)
	}
	if out != "" {
		t.Errorf("stdout 应零字节（指路走 stderr），得到 %q", out)
	}
	if !strings.Contains(errb, hint) {
		t.Errorf("应给固定指路 %q，得到 %q", hint, errb)
	}
}

// TestUnknownAction_SpellingAliasListToLs —— 常见整词误写 `list` ⇒ 建议**首条**必须命中
// `<族> ls`（`CAND-20261106-17`）。
//
// 为什么单钉一格：`list`~`ls` 差 2 步、又不是前缀/漏字 ⇒ 编辑距离一律判「不近」，改前实测
// `zerg task list` 只给 `没有找到相近的命令`（泛泛指路），而族里正有 `task ls` —— 这正是
// 用户最常犯的那类记忆错（把 `ls` 记成 `list`）。别名表 `nearSpellingAlias` 命中给 score 0，
// 与「精确」同档 ⇒ 必须排**首条**（✗ 排在后面等着被 3 条上限挤掉）。
func TestUnknownAction_SpellingAliasListToLs(t *testing.T) {
	for _, fam := range []string{"task", "gap"} {
		want := "zerg " + fam + " ls"
		rc, out, errb := helpRun(t, fam, "list")
		if rc != 2 {
			t.Errorf("`zerg %s list` ⇒ 退 2（用法错 · 候选只是指路），得到 %d", fam, rc)
		}
		if out != "" {
			t.Errorf("`zerg %s list` ⇒ stdout 应零字节（候选走 stderr），得到 %q", fam, out)
		}
		if strings.Contains(errb, "没有找到相近的命令") {
			t.Errorf("`zerg %s list` ⇒ ✗ 不许再落到「没有找到相近的命令」（族里有 %s）· stderr=%q", fam, want, errb)
		}
		if !strings.Contains(errb, "不知道 "+fam+" list；你是不是要：") {
			t.Errorf("`zerg %s list` ⇒ 应给「不知道 %s list；你是不是要：」，得到 %q", fam, fam, errb)
		}
		cands := nearCandLines(errb)
		if len(cands) == 0 {
			t.Fatalf("`zerg %s list` ⇒ 候选不许为空（要 %s）· stderr=%q", fam, want, errb)
		}
		if cands[0] != want {
			t.Errorf("`zerg %s list` ⇒ 首条候选必须是 %q，得到 %q（全表 %v）", fam, want, cands[0], cands)
		}
	}
}
