// cli_impact_layers_test.go —— `zerg impact` 的**六层取数**（`A2`）判据
// （任务单-影响面实施-20260922 §二 `A2` 判据①–③ · 设计-变更影响面-v1.6 §二/§3.7/§九 判据⑥）。
//
// 落在 `package main_test`（§九 M17 三层测试落点的层①②）：`RunForTest` 跑的是**当前源码**的
// 运行期行为，不是盘上旧制品。
//
// 四条判据的机检口（**都在本文件里真跑**）：
//
//	① 层规三件(`head_sha` + `layer` + `该层口径值`) + 层序三判据 —— 判定口 `judgeImpactLayerLines`，
//	   带成对负控（少 `口径=` / 少 `head_sha=` / ② 层少 `algo=` ⇒ **必须报错**）；
//	② 第 ⑤ 层在位判据三条子句可测 —— 判定口 `impactSemanticGate`（**纯函数** ⇒ 三枚坏输入直接喂）；
//	③ 第 ⑥ 层正控 + 负控（`v1.6` §九 判据⑥）—— 命中生效面 ⇒ **必带**那一行（口径三件齐）；
//	   不在 ⇒ **必须不打**（证明它不是恒返回一行）；
//	④ 第 ⑥ 层的「该不该公开」**判不了**（人判）—— 不可机检，照实标（写在注释里，不假装有判据）。
package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// impactZeroHitTarget —— **零命中**的件目标（现跑 rc=1）：在**仓内**落一件**未跟踪**的合成小件
// （④ 词法层走 git 的 `grep -w`，只搜 tracked 面 ⇒ 未跟踪件的件名在面里无人提 ⇒ 三层都空才是真零命中）。
//
// ★ 用**合成件**而不是钉一枚真源件：旧靶钉在 `core/internal/plugin/runtime/` 下那一件上（靠它当时
// 恰好零命中），正常开发一碰那件就翻成有命中 ⇒ 前提失效（本件就是这么红的）。合成件的件名连同随机
// 临时目录名一起随机 ⇒ 与任何真源件都不撞名，谁的正常开发都改不到它。
// 靶的落地与 `t.Cleanup` 回收复用同包的 `truncatedZeroHitTarget`（不另造第二套）。
func impactZeroHitTarget(t *testing.T) string {
	t.Helper()
	return truncatedZeroHitTarget(t, repoRootFromCLI(t))
}

// impactLayerLineRe —— 层表一行的形状（判据①：`layer=` + `口径=` + `head_sha=` 三件**必在**）。
// 层名与粒度里都可能有空格（例：`④词法 + 形近层` · `文件级 + 名字级`）⇒ 非贪婪取值。
var impactLayerLineRe = regexp.MustCompile(`^  层([①-⑥]) layer=([①-⑥])(.+?) 粒度=(.+?) 口径=(.+) 状态=(\S+) 耗时=(\S+) head_sha=(\S+) 时刻=(\S+)$`)

// judgeImpactLayerLines —— 判据①的**唯一判定口**：层表六行，三件必在、层序固定、② 层必带 `algo`。
// 抽出来的目的：负控能直接喂坏行（把「三件」里任一件摘掉 ⇒ 必须报错）。
func judgeImpactLayerLines(stderr string) error {
	lines := []string{}
	for _, ln := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(ln, "  层") && strings.Contains(ln, "layer=") {
			lines = append(lines, ln)
		}
	}
	if len(lines) != 6 {
		return errStr("层表不是六层（实得 " + itoaSafe(len(lines)) + " 行）")
	}
	wantSeq := []string{"①", "②", "③", "④", "⑤", "⑥"}
	for i, ln := range lines {
		m := impactLayerLineRe.FindStringSubmatch(ln)
		if m == nil {
			return errStr("层表第 " + itoaSafe(i+1) + " 行缺三件之一（layer=/口径=/head_sha=）：" + ln)
		}
		if m[1] != wantSeq[i] || m[2] != wantSeq[i] {
			return errStr("层序不对：第 " + itoaSafe(i+1) + " 行是 " + m[1] + "（要 " + wantSeq[i] + "）")
		}
		if m[8] == "" || m[8] == "（取不到）" {
			return errStr("层 " + m[1] + " 缺 head_sha")
		}
		if m[5] == "" {
			return errStr("层 " + m[1] + " 缺该层口径值")
		}
		if m[2] == "②" && !strings.Contains(m[5], "algo=") {
			return errStr("② 符号层的口径里没带 algo —— 不带算法名的边数不可比（`R13` 必填）")
		}
		if m[7] == "" {
			return errStr("层 " + m[1] + " 缺耗时（单层成本要能单独量）")
		}
	}
	return nil
}

func itoaSafe(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		s = "-" + s
	}
	return s
}

// TestImpactLayers_LayerTableAndTier —— 判据① 正控 + 成对负控：
//
//	正控：默认档跑一件 ⇒ stderr 层表**六行**、三件齐、层序 ①–⑥、② 层带 `algo=rta`；
//	判据（b）**前层不依赖后层**：② 在默认档**未跑**，而 ③④⑤⑥ 仍然**取值**（一层没跑不拖累别层）；
//	负控：三枚坏行（摘 `口径=` / 摘 `head_sha=` / ② 层摘 `algo=`）喂进判定口 ⇒ **必须报错**。
func TestImpactLayers_LayerTableAndTier(t *testing.T) {
	requireDeep(t) // 贵档闸 · 现读见本件头：ZERG_DEEP=1 才跑
	// ★ 「③④⑤⑥ 在前层没跑时**也取值**」这一格**不许**挂在「此刻机器快不快」上（2026-10-27 实测）：
	//   原先这里跑的是**真仓默认上限**（`repoRootFromCLI` ⇒ 契约件已定值 9.992s）。整机负载一高，
	//   `charged`（② 判档 + ③④）就越线 ⇒ ④⑤⑥ 被**超预算降级**成 `状态=未跑（超预算降级）`，
	//   而 `:127` 那圈断言的语义是「前层（②）没跑不拖累别层」⇒ 降级被读成「前层依赖后层」= **假红**。
	//   不是偶发：满载时必红 / 空载时全绿（同一天两跑两个结论）—— 这把尺量的是机器忙闲，不是产品。
	// ⇒ 改跑**降级不可能发生**的根：`impactNoDegradeRootCompilable`（真仓可编译镜像 + 定值 3600s）。
	//   判的还是同一棵真语料、同一个件、同一批断言；变的只是「机器忙闲」从判据里被摘出去了。
	// ★ 判据一格**不放宽**：另加**硬判**「本跑未降级」，并把两道**前提闸**先立住（钉值真生效 /
	//   树可编译）—— 任何一道不立住就**先红**，不许在默认上限（或编译不了的镜像）下继续判。
	const pinSec = 3600.0
	root := impactNoDegradeRootCompilable(t, pinSec)
	t.Setenv("ZERG_REPO", root)
	// `A5`：`zerg impact` 自本批起**会落盘缓存**（落点在状态目录）⇒ 测试一律把状态目录改到合成目录，
	// **不碰真状态目录**（本件判据一个字不动；不这么做就是「测试有副作用」）。
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	tgt := "core/cmd/zerg/main.go"

	// `--yes` 不可省：`impact` 是 D2 档、默认档真写缓存件（`GAP-20260927-140` ①），闸在
	// `writeGuardYes` —— 不给就 rc=2、六层一层都不跑（读到的是「缺 --yes」而不是层表）。
	rc, out, errb := runCapture("impact", tgt, "--yes")
	if rc != 0 {
		t.Fatalf("有影响面的件 ⇒ 期望 rc=0，得到 %d · stderr=%s", rc, errb)
	}
	// ---- 两道前提闸（先立住，再判判据）------------------------------------------------------
	// 闸①：钉值**真生效** —— 预算块里读到的本跑上限必须是 3600s。读到 9.992s（或读不到）⇒ 镜像根的
	//   契约件替换没生效 ⇒ 这一格又回到「看机器快不快」上，必须先红。
	pinText := fmt.Sprintf("%.3f s", pinSec)      // 已定值行：`**3600.000 s**`
	acctText := fmt.Sprintf("上限 = %.3fs", pinSec) // 本跑账行：`上限 = 3600.000s`
	pinLine := lineOf(errb, "  已定值（契约件 `cap.上限定值`")
	// ★ 锚要挑**预算块**那一行（`本跑账：已计时层 = …`）：缓存块里也有一行「本跑账：命中 N 层」，
	//   先命中它就会把「上限」那一格读成空 ⇒ 闸① 假红。
	acctLine := lineOf(errb, "  本跑账：已计时层 = ")
	if !strings.Contains(pinLine, pinText) || !strings.Contains(acctLine, acctText) {
		t.Fatalf("闸① 不立：本跑上限没钉在 %.0fs（已定值行=%q · 本跑账行=%q）—— "+
			"`impactNoDegradeRootCompilable` 的契约件替换没生效，本件会退化成「看机器忙闲」", pinSec, pinLine, acctLine)
	}
	// 闸②：树**可编译** —— ① 编译层必须是「取值」。镜像树编译不了时 ① 静默退成空读数、
	//   charged 掉到 1s 以下 ⇒ 上限再低也不越线 ⇒「不降级」变成恒真（**换个地方的假绿**）。
	if l1 := lineOf(errb, "  层① layer="); !strings.Contains(l1, "状态=取值") {
		t.Fatalf("闸② 不立：① 编译层不是「取值」（%q）—— 镜像树编译不了，「不降级」会变成恒真", l1)
	}
	// ★ 硬判（**不再有「判不了」这一档**）：上限钉在 3600s ⇒ 本跑不可能越线 ⇒ 降级只能来自产品退化。
	//   降级会让下面那圈断言判的变成「超预算」，而不再是「前层不依赖后层」。
	if strings.Contains(acctLine, "已降级") || strings.Contains(errb, "未跑（超预算降级）") {
		t.Fatalf("上限已钉 %.0fs（本跑账=%q）却**降级**了 ⇒ 下面「前层不跑也不拖累别层」会被降级遮住；先查产品，不许当偶发",
			pinSec, acctLine)
	}
	if err := judgeImpactLayerLines(errb); err != nil {
		t.Fatalf("判据① 破：%v", err)
	}
	if !strings.Contains(errb, "结果随仓变而变") || !strings.Contains(errb, "head_sha=") {
		t.Errorf("时效声明没打（§3.1「没带 head_sha 的卡片不许出」）：%s", tail(errb, 400))
	}
	// （b）前层不依赖后层：② 未跑，③④⑤⑥ 仍取值。
	if !strings.Contains(errb, "状态=未跑") {
		t.Errorf("默认档里贵层应写「未跑」（不许悄悄少给几层）：%s", tail(errb, 600))
	}
	for _, seq := range []string{"③", "④", "⑤", "⑥"} {
		if !strings.Contains(errb, "层"+seq+" layer="+seq) || strings.Contains(lineOf(errb, "  层"+seq+" "), "状态=未跑") {
			t.Errorf("层 %s 在前层未跑时也应取值（前层不依赖后层）：%s", seq, lineOf(errb, "  层"+seq+" "))
		}
	}
	// 负控：三枚坏行必红。
	good := lineOf(errb, "  层① layer=")
	if good == "" {
		t.Fatalf("拿不到 ① 层行（准备态不对）")
	}
	noCaliber := strings.Replace(good, "口径=", "口径X=", 1)
	noSHA := strings.Replace(good, "head_sha=", "headX_sha=", 1)
	l2 := lineOf(errb, "  层② layer=")
	noAlgo := strings.Replace(l2, "algo=", "algox=", 1)
	if err := judgeImpactLayerLines(strings.Replace(errb, good, noCaliber, 1)); err == nil {
		t.Error("负控失败：① 层摘掉 `口径=` 竟判过 —— 「三件」这一格没牙")
	}
	if err := judgeImpactLayerLines(strings.Replace(errb, good, noSHA, 1)); err == nil {
		t.Error("负控失败：① 层摘掉 `head_sha=` 竟判过")
	}
	if l2 != "" {
		if err := judgeImpactLayerLines(strings.Replace(errb, l2, noAlgo, 1)); err == nil {
			t.Error("负控失败：② 层摘掉 `algo=` 竟判过 —— 「不带算法名的边数不可比」这一格没牙")
		}
	}
	// 判据③（负控）：main.go **不在**七件生效面上 ⇒ 人面**必须不打**「公开面」那一行。
	if strings.Contains(out, "公开面：") {
		t.Errorf("负控失败：不在生效面上的件竟打了公开面行 —— 它是恒返回一行就废了：%s", out)
	}
	if n := countNonEmpty(out); n != 3 {
		t.Errorf("人面不是三行（实得 %d 行 —— 没命中就不许多带行）：%s", n, out)
	}
}

// TestImpactLayers_SemanticGateThreeClauses —— 判据②（第 ⑤ 层**在位判据可测**）：
// 三条子句（`/api/tags` 非空 · `capabilities` 含 `embedding` · `embedding_length` 有值）
// 由纯函数判 —— 正控一 + 负控三（各摘一条子句 ⇒ 必须判「不在位」）。
func TestImpactLayers_SemanticGateThreeClauses(t *testing.T) {
	requireDeep(t) // 贵档闸 · 现读见本件头：ZERG_DEEP=1 才跑
	// `A5`：本用例也要**现跑**一次 `impact`（判据③的现读面）⇒ 状态目录同样改到合成目录。
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	ok := []byte(`{"models":[{"name":"all-minilm:latest","capabilities":["embedding"],"details":{"embedding_length":384}}]}`)
	if pass, model, detail := zerg.ImpactSemanticGateForTest(ok); !pass || model != "all-minilm:latest" {
		t.Errorf("正控破：在位判据竟判「不在位」（model=%q · %s）", model, detail)
	}
	empty := []byte(`{"models":[]}`)
	if pass, _, _ := zerg.ImpactSemanticGateForTest(empty); pass {
		t.Error("负控①失败：`/api/tags` 空（0 个模型）竟判「在位」")
	}
	noCap := []byte(`{"models":[{"name":"m","capabilities":["completion"],"details":{"embedding_length":384}}]}`)
	if pass, _, _ := zerg.ImpactSemanticGateForTest(noCap); pass {
		t.Error("负控②失败：`capabilities` 不含 `embedding` 竟判「在位」")
	}
	noDim := []byte(`{"models":[{"name":"m","capabilities":["embedding"],"details":{"embedding_length":0}}]}`)
	if pass, _, _ := zerg.ImpactSemanticGateForTest(noDim); pass {
		t.Error("负控③失败：`embedding_length` 无值竟判「在位」")
	}
	if pass, _, _ := zerg.ImpactSemanticGateForTest([]byte(`{`)); pass {
		t.Error("负控④失败：解不开的响应竟判「在位」")
	}
	// 现跑（真端点 · 只读）：层表 ⑤ 行**三子句**都要打出来（判不了就照实说不在位）。
	// ★ 端点**自己起**（仓外 · 随机端口 · 用完即关）：原先这一格读的是**本机默认 ollama**
	//   （`127.0.0.1:11434`）。本机没起 ollama 时产品照实打「三子句**一条都没过**：连不上」——
	//   于是这一格读到的是「环境不在场」，不是「三子句没逐条打」= 假红（2026-10-27 实测：本机
	//   ollama 未起，rc=0 但 ⑤ 行没有子句①）。
	//   产品侧有正当的读数接口（`ZERG_OLLAMA`）⇒ 用合成端点上位，判据一字不改：要判的是
	//   「在位判据三子句**逐条**打出来」，不是「本机装没装模型」。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"models":[{"name":"all-minilm:latest","capabilities":["embedding"],`+
			`"details":{"embedding_length":384}}]}`)
	}))
	defer srv.Close()
	t.Setenv("ZERG_OLLAMA", srv.URL)
	// `--yes` 不可省：`impact` 是 D2 档、默认档真写缓存件 ⇒ 缺它 rc=2、六层一层都不跑，
	// 本件读到的是闸的拒因（不是层表 ⑤ 行）。
	// ★ ⑤ 的 ollama 现读带 **1.5s 硬超时**（`impactOllamaTags` · 产品口径，本件不改它）。合成端点本身
	//   <1ms，但整机满载（16 路满载 / 并发跑同一包的门）时一次往返会被调度延迟打穿 ⇒ 那一跑 ⑤ 只写
	//   「连不上」而不打三子句。**那不是产品不打三子句，是这一格又被「机器忙闲」咬了**（2026-10-27 实测：
	//   满载跑三次红一次）。
	//   ⇒ 最多取三轮（每轮都**真跑**、都判）；三轮都拿不到三子句 ⇒ 红。**判据一格不放宽**，只是把
	//   「一次的调度抖动」与「产品不打三子句」分开；重取过就 `t.Logf` 照实记（不静默吞）。
	var rc int
	var errb string
	for attempt := 1; attempt <= 3; attempt++ {
		rc, _, errb = runCapture("impact", "core/cmd/zerg/main.go", "--yes")
		if rc != 0 {
			t.Fatalf("准备态不对：rc=%d", rc)
		}
		if strings.Contains(errb, "子句①") && strings.Contains(errb, "子句②") && strings.Contains(errb, "子句③") {
			if attempt > 1 {
				t.Logf("⑤ 现读第 %d 轮才拿到三子句（前 %d 轮被 1.5s 硬超时/调度抖动打穿 · 照实记，不放过判据）",
					attempt, attempt-1)
			}
			break
		}
	}
	if !strings.Contains(errb, "子句①") || !strings.Contains(errb, "子句②") || !strings.Contains(errb, "子句③") {
		t.Errorf("层表 ⑤ 行的在位判据三子句没逐条打：%s", lineOf(errb, "    读数：在位判据"))
	}
}

// TestImpactLayers_PublicFacePositiveAndNegative —— 判据③（`v1.6` §九 判据⑥）成对：
//
//	正控：改一个**在生效面上**的件（`scripts/公开标记.tsv` 就是七件之一）⇒ 卡片**必带**
//	      「公开面：此改动会改变公开产出树 +N / −M 件」行，且**口径三件齐**（件计数口径 ·
//	      产出树路径 + 扫的时刻 · `head_sha`）；
//	负控：不在生效面上的件 ⇒ **必须不打**（在另一件里已判，这里再判一次「打没打」的成对）。
func TestImpactLayers_PublicFacePositiveAndNegative(t *testing.T) {
	requireDeep(t) // 贵档闸 · 现读见本件头：ZERG_DEEP=1 才跑
	// 与 `TestImpactLayers_PublicLineThreePieces` 同一条纪律：⑥ 归挂钟预算管 ⇒ 正控**不许**跑在
	// 「此刻机器快不快」上；上限钉高的镜像根（真仓镜像 + 已定值 3600s）让降级不可能发生。
	t.Setenv("ZERG_REPO", impactNoDegradeRoot(t))
	// `A5`：`zerg impact` 自本批起**会落盘缓存**（落点在状态目录）⇒ 测试一律把状态目录改到合成目录，
	// **不碰真状态目录**（本件判据一个字不动；不这么做就是「测试有副作用」）。
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	// ★ 产出树**自己造**（与 `TestImpactLayers_PublicLineThreePieces` 同一条纪律）：这一格原先是靠
	//   环境变量 `ZERG_PUB_TREE` 从外面喂进来的 ⇒ 没导这一格时正控拿到的是「未取数」，判据报的是
	//   「环境不在场」，**不是**产品行为（同一类假红）。夹具在仓外 · `t.TempDir`。
	pubTree := t.TempDir()
	for _, rel := range []string{"README.md", "docs/index.md"} {
		abs := filepath.Join(pubTree, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("铺夹具产出树失败：%v", err)
		}
		if err := os.WriteFile(abs, []byte("laneB317 fixture\n"), 0o644); err != nil {
			t.Fatalf("铺夹具产出树失败：%v", err)
		}
	}
	t.Setenv("ZERG_PUB_TREE", pubTree)
	rc, out, errb := runCapture("impact", "scripts/公开标记.tsv", "--yes")
	if rc != 0 {
		t.Fatalf("生效面上的件 ⇒ 期望 rc=0，得到 %d · stderr=%s", rc, errb)
	}
	// 正控前提：本跑未降级（读机读行 · 「读不到」不许当「没降级」）。
	if sig, why := impactBudgetSignalOf(errb); why != "" || sig.Degraded {
		t.Fatalf("正控前提破了：%s（cap=%.3fs · charged=%.3fs · %s）", why, sig.CapSec, sig.ChargedSec, sig.Trigger)
	}
	line := lineOf(out, "公开面：")
	if line == "" {
		t.Fatalf("正控破：命中七件生效面却没打公开面行 · out=%s", out)
	}
	if !strings.Contains(line, "此改动会改变公开产出树") || !strings.Contains(line, "+") || !strings.Contains(line, "−") {
		t.Errorf("公开面行的字面不合 §3.7（`+N / −M 件`）：%s", line)
	}
	// 口径三件齐：件计数口径（-type f · 排 .git/vendor）· 产出树路径 + 扫的时刻 · head_sha。
	for _, want := range []string{"-type f", "扫的时刻", "head_sha", "件（口径"} {
		if !strings.Contains(line, want) {
			t.Errorf("公开面行缺口径三件之一（%q）：%s", want, line)
		}
	}
	if len(strings.Split(line, "公开面：")) != 2 {
		t.Errorf("公开面行不止一行：%s", line)
	}
	// 负控（成对 · 真跑）：普通件 ⇒ 一行都不许有。
	// `--yes` 必给（不给 ⇒ rc=2 用法错，`out2` 天然没有那一行 ⇒ 负控会因为**错的理由**变绿）。
	rcN, out2, errN := runCapture("impact", "core/cmd/zerg/main.go", "--yes")
	if rcN != 0 {
		t.Fatalf("负控前提破了：普通件这一跑该 rc=0，得到 %d · stderr=%s", rcN, tail(errN, 300))
	}
	if strings.Contains(out2, "公开面：") {
		t.Errorf("负控破：普通件也打了公开面行：%s", out2)
	}
}

// ---- 层⑥「该不该在这跑」的确定性判据（挂钟预算面）------------------------------------------

// impactBudgetSignalView —— `zerg impact` stderr 上那枚**预算机读行**（`{"signal":"impact.budget"…}`）
// 的结构投影。
//
// 为什么用它、不对人话做正则：降级的人话散在预算块三处（`本跑账 ⇒ 已降级` / 层行状态 / `warnings[]`），
// 正则一歪就同时能造成**假红**（把降级读成正控破）与**假绿**（把「没读到」读成「没降级」）。机读行是
// 同一份取值的定序投影（`family_impact_budget.go` 的 `impactBudgetSignal`）⇒ 读一格就够。
type impactBudgetSignalView struct {
	Signal     string   `json:"signal"`
	Armed      bool     `json:"armed"`
	Degraded   bool     `json:"degraded"`
	CapSec     float64  `json:"cap_sec"`
	ChargedSec float64  `json:"charged_sec"`
	Allow      []string `json:"allow"`
	Trigger    string   `json:"trigger"`
	NotRunSeqs []string `json:"not_run_seqs"`
	NotRun     []string `json:"not_run"`
}

// impactBudgetSignalOf 从 stderr 摘机读行并解开；摘不到 / 解不开 ⇒ 第二值给原因
// （**不许**把「读不到」当「没降级」—— 那正是这次假红的来路）。
func impactBudgetSignalOf(stderr string) (impactBudgetSignalView, string) {
	var v impactBudgetSignalView
	raw := ""
	for _, ln := range strings.Split(stderr, "\n") {
		if i := strings.Index(ln, `{"signal":"impact.budget"`); i >= 0 {
			raw = strings.TrimSpace(ln[i:])
			break
		}
	}
	if raw == "" {
		return v, "stderr 里没有预算机读行（`{\"signal\":\"impact.budget\"…}`）⇒ 降级有没有发生**读不到**"
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return v, "预算机读行解不开：" + err.Error()
	}
	return v, ""
}

// judgeBudgetDegradePairing —— 降级留痕的**成对判据**（判据② 「不许悄悄少给」的机检口）。
//
// 判三处**同声**：机读行（`degraded` / `not_run_seqs`）· 层表逐行（`状态=未跑（超预算降级）`）·
// `warnings[]` 那一行。任一处说「跳过」而另一处没跟上 ⇒ 报错（**跳过而不报就是悄悄少给**）。
func judgeBudgetDegradePairing(stderr string, sig impactBudgetSignalView) error {
	rows := map[string]string{} // 层序 → 层表那一行
	warnLine := ""
	rowRe := regexp.MustCompile(`(?m)^\s*层(.) layer=`)
	for _, ln := range strings.Split(stderr, "\n") {
		if m := rowRe.FindStringSubmatch(ln); m != nil {
			rows[m[1]] = ln
		}
		if strings.Contains(ln, "`warnings[]`（判据②") {
			warnLine = ln
		}
	}
	if sig.Degraded && strings.TrimSpace(sig.Trigger) == "" {
		return errStr("机读行说**已降级**却没给触发点（`trigger` 空）")
	}
	if len(sig.NotRunSeqs) > 0 && !sig.Degraded {
		return errStr("机读行 `not_run_seqs` 非空却写 `degraded=false`（两格互相打架）")
	}
	// 正向：机读行点名「降级跳过」的层 ⇒ 层表那一行必须是那一档状态、`warnings[]` 必须逐条写上。
	for _, seq := range sig.NotRunSeqs {
		row, ok := rows[seq]
		if !ok {
			return errStr("机读行点名层" + seq + " 被降级跳过，层表里却没有这一行（形状该恒六行）")
		}
		if !strings.Contains(row, "状态="+zerg.ImpactBudgetDegradedStatusForTest()) {
			return errStr("层" + seq + " 在机读行里是「降级跳过」，层表却写：" + tail(row, 200))
		}
		if warnLine == "" || !strings.Contains(warnLine, seq+" ") {
			return errStr("层" + seq + " 没在 `warnings[]` 那一行里点名（判据②：写明**哪几层**没跑）")
		}
	}
	// 反向（**「跳过而不报」的牙**）：层表说某层因降级没跑 ⇒ 机读行必须点名它。
	for seq, row := range rows {
		if !strings.Contains(row, "状态="+zerg.ImpactBudgetDegradedStatusForTest()) {
			continue
		}
		named := false
		for _, s := range sig.NotRunSeqs {
			if s == seq {
				named = true
			}
		}
		if !sig.Degraded {
			return errStr("层" + seq + " 因降级没跑，机读行却写 `degraded=false` —— **跳过而不报**")
		}
		if !named {
			return errStr("层" + seq + " 层表标「未跑（超预算降级）」，机读行 `not_run_seqs` 里却没有它 —— **跳过而不报**")
		}
	}
	return nil
}

// impactPinCapHigh —— 镜像根上的契约件：把**已定值**（上限的第一来路）抬到 3600s。
//
// 只动这一格：两式与实测输入一个字不动 ⇒ 预算块里「对拍」照旧成立，只是上限高到本跑不可能触到。
func impactPinCapHigh(m map[string]any) {
	if fx, ok := m["cap"].(map[string]any)["上限定值"].(map[string]any); ok {
		fx["值秒"] = 3600.0
	}
}

// impactNoDegradeRoot —— 「降级**不可能**发生」的根（真仓镜像 + 上限钉 3600s）。
//
// 为什么判据要用它：层⑥ 归 §4.4 的**挂钟预算**管（到点即停；降级档名单 = ①④，⑥ 不在名单里 ⇒
// 降级时它不跑、也就不出公开面行）。正控若跑在真仓默认上限上，判的其实是「此刻机器快不快」：
// 整包并行满载时 charged 越过 9.992s 就把 ⑥ 降级掉 ⇒ 正控假红（2026-10-27 实测）。钉高上限后，
// 正控只判「命中生效面 ⇒ 必出这一行」，与机器快慢无关；降级面另由 `budgetPushCap` 那条**确定性**
// 分支去判（必定降级 ⇒ 必跳过 ⑥ ⇒ 跳过必须被看见）。
func impactNoDegradeRoot(t *testing.T) string {
	t.Helper()
	return budgetMirror(t, impactPinCapHigh)
}

// TestImpactLayers_PublicLineThreePieces —— `C5` 判据①②③（公开面产出树行）：
//
//	① 正控（真仓现跑）：在生效面上的件 ⇒ **必出**这一行，且**三件齐** + 第三方可复算的
//	   同一条命令在行里（`find … | wc -l` + 同相对路径 `test -e`）；
//	② 负控甲（纯函数喂坏输入）：三件**缺一**（`head_sha` / 产出树路径 / 扫的时刻）⇒ 只许写
//	   「公开面：未取数」，且**不许出现数字那一句**；
//	③ 负控乙（纯函数）：不在生效面 ⇒ **空串**（一行都不许打）；
//	④ 负控丙（真跑 · 端到端）：产出树读不到（`ZERG_PUB_TREE` 指一个不存在的目录）⇒ 人面那一行
//	   必须是「未取数」，**不是**去打一个 0 或拿旧数顶上。
func TestImpactLayers_PublicLineThreePieces(t *testing.T) {
	// ★ 正控是「命中生效面 ⇒ **必出**公开面行」，而层⑥ 归 §4.4 的**挂钟预算**管（到点即停；
	//   降级档名单 = ①④，⑥ **不在**名单里 ⇒ 降级时它**不跑**、也就不出行）。拿真仓默认上限现跑
	//   当正控 = 拿「此刻机器快不快」当判据：整包并行（16 核满载 · `GOMAXPROCS=1`）时 `charged`
	//   越过 9.992s 就把 ⑥ 降级掉 ⇒ 正控假红（2026-10-27 实测：满载必红 / 空载 6/6 全绿）。
	//   修法两半（**都不放宽判据**）：
	//     · **正控**跑在「上限钉高的镜像根」上（`impactNoDegradeRoot`：真仓镜像 + 已定值 3600s）
	//       ⇒ 降级不可能发生，判据回到确定性；判的还是同一棵真语料、同一个件；
	//     · **降级面**另立一条**确定性**分支（下方 ⑤：上限压到 0.0005s ⇒ 必降级），判「跳过必须
	//       被看见」三处同声 —— 降级不许静默，但**也不许**被读成「正控破」。
	root := impactNoDegradeRoot(t)
	t.Setenv("ZERG_REPO", root)
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	// ★ 自造夹具产出树（本判据 ✗ 不许依赖仓外写死的固定路径 —— 形如 `/tmp/zerg-pub-final-20260921`
	//   那种**临时目录**早已不在；依赖它 ⇒ 「环境不在场」被误报成 `C5` 正控破 = **判据缺陷** ✗）。
	//   判据②要判的正是「产出树路径 + 扫的时刻 + `head_sha` 三件齐 ⇒ 才出数字那一句」，
	//   这需要一棵**真在**的产出树：测试自己造一棵（仓外 · `t.TempDir`），把产出树路径注入
	//   `ZERG_PUB_TREE`（生产读它的口径一字不动 · 判据一格不放宽）。负控丙（下方）另把
	//   `ZERG_PUB_TREE` 指到一个**不存在**的目录 —— 那才是「读不到 ⇒ 未取数」的负控面。
	pubTree := t.TempDir()
	for _, rel := range []string{"README.md", "docs/index.md"} {
		abs := filepath.Join(pubTree, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("铺夹具产出树失败：%v", err)
		}
		if err := os.WriteFile(abs, []byte("laneB317 fixture\n"), 0o644); err != nil {
			t.Fatalf("铺夹具产出树失败：%v", err)
		}
	}
	t.Setenv("ZERG_PUB_TREE", pubTree)
	rc, out, errb := runCapture("impact", "scripts/公开标记.tsv", "--yes")
	if rc != 0 {
		t.Fatalf("生效面上的件 ⇒ 期望 rc=0，得到 %d · stderr=%s", rc, tail(errb, 300))
	}
	// 正控的**前提**先立住：这一跑确实没降级（读机读行 · 不许拿「读不到」当「没降级」）。
	sig, sigWhy := impactBudgetSignalOf(errb)
	if sigWhy != "" {
		t.Fatalf("正控：%s", sigWhy)
	}
	if sig.Degraded {
		t.Fatalf("正控前提破了：上限钉到 3600s 仍降级（cap=%.3fs · charged=%.3fs · %s）—— 判据要重看",
			sig.CapSec, sig.ChargedSec, sig.Trigger)
	}
	line := lineOf(out, "公开面：")
	if line == "" {
		t.Fatalf("正控破：命中生效面却没打公开面行（本跑**未降级** ⇒ ⑥ 该跑且该出行）· sig=%+v · out=%s", sig, out)
	}
	for _, want := range []string{"此改动会改变公开产出树", "-type f", "排 .git/vendor", "扫的时刻", "head_sha",
		"复算（第三方 · 同一口径）", "find ", "-not -path '*/.git/*'", "test -e ", "不合并"} {
		if !strings.Contains(line, want) {
			t.Errorf("`C5` 正控破：公开面行缺 %q：%s", want, line)
		}
	}

	// ② 三件缺一 ⇒ 未取数（三种缺法各喂一次 —— **纯函数**，不连真仓）。
	for _, tc := range []struct{ name, tree, path, at, head string }{
		{"缺 head_sha", "树（1 件）", "/tmp/t", "2026-09-22T00:00:00+08:00", ""},
		{"缺产出树路径", "树（1 件）", "", "2026-09-22T00:00:00+08:00", "abc123"},
		{"缺扫的时刻", "树（1 件）", "/tmp/t", "", "abc123"},
	} {
		got := zerg.ImpactPublicLineTextForTest(true, "+1 / −0", tc.tree, tc.path, tc.at, tc.head, "")
		if !strings.HasPrefix(got, "公开面：未取数") {
			t.Errorf("负控甲（%s）：该写「未取数」，实得 %q", tc.name, got)
		}
		if strings.Contains(got, "此改动会改变公开产出树") {
			t.Errorf("负控甲（%s）：三件不齐却打出了数字那一句：%q", tc.name, got)
		}
	}
	// 命中但带缺件原因（层里那一路）⇒ 未取数 + 原因逐字带上。
	if got := zerg.ImpactPublicLineTextForTest(true, "", "", "", "", "", "产出树路径读不到（/tmp/没这一棵）"); !strings.Contains(got, "未取数") || !strings.Contains(got, "读不到") {
		t.Errorf("负控甲（层给的原因）：该写未取数并把原因逐字带上，实得 %q", got)
	}
	// ③ 不在生效面 ⇒ 空串。
	if got := zerg.ImpactPublicLineTextForTest(false, "+1 / −0", "树（1 件）", "/tmp/t", "2026-09-22T00:00:00+08:00", "abc123", ""); got != "" {
		t.Errorf("负控乙：不在生效面竟打了一行（这一行不是恒返回一行）：%q", got)
	}
	// ④ 端到端：产出树读不到 ⇒ 未取数（不是 0，也不是不打）。
	t.Setenv("ZERG_PUB_TREE", filepath.Join(t.TempDir(), "没这一棵产出树"))
	rc2, out2, errb2 := runCapture("impact", "scripts/公开标记.tsv", "--yes")
	if rc2 != 0 {
		t.Fatalf("负控丙：退码该仍是 0（这一行不是闸），得到 %d · stderr=%s", rc2, tail(errb2, 300))
	}
	line2 := lineOf(out2, "公开面：")
	if line2 == "" {
		t.Error("负控丙：命中生效面时这一行**必须在**（三件不齐 ⇒ 写未取数，而不是不打）")
	} else {
		if !strings.Contains(line2, "未取数") {
			t.Errorf("负控丙：产出树读不到 ⇒ 该写未取数，实得 %s", line2)
		}
		if strings.Contains(line2, "此改动会改变公开产出树") {
			t.Errorf("负控丙：三件不齐却打出了数字那一句：%s", line2)
		}
	}

	// ⑤ **降级面（确定性 · 与机器快慢无关）**：上限压到 0.0005s ⇒ 起第三层之前必降级 ⇒ ⑥（不在
	//   降级档名单 ①④ 里）**必被跳过**。这里判的不是「⑥ 出不出行」（契约件 `degrade.降级后`：
	//   不在名单里的层一律不跑），而是**跳过必须被看见**：机读行 / 层表 / `warnings[]` 三处同声，
	//   且「行没出」这件事不许**两头都不占**（既没出行、也没被点名跳过 = 静默少给 ⇒ 必红）。
	shortRoot := budgetMirror(t, budgetPushCap(0.0005))
	t.Setenv("ZERG_REPO", shortRoot)
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	t.Setenv("ZERG_PUB_TREE", pubTree)
	rc3, out3, errb3 := runCapture("impact", "scripts/公开标记.tsv", "--yes")
	if rc3 != 0 {
		t.Fatalf("降级不改退码（§7.5 一字不动）：期望 rc=0，得到 %d · stderr=%s", rc3, tail(errb3, 300))
	}
	sig3, why3 := impactBudgetSignalOf(errb3)
	if why3 != "" {
		t.Fatalf("降级面：%s", why3)
	}
	if !sig3.Degraded {
		t.Fatalf("压上限那一跑**必须降级**（cap=%.3fs）：没降级 ⇒ 这条分支没测到降级面", sig3.CapSec)
	}
	if err := judgeBudgetDegradePairing(errb3, sig3); err != nil {
		t.Fatalf("降级留痕不成对（跳过而不报）：%v\nstderr=%s", err, tail(errb3, 1200))
	}
	skipped := false
	for _, s := range sig3.NotRunSeqs {
		if s == "⑥" {
			skipped = true
		}
	}
	line3 := lineOf(out3, "公开面：")
	switch {
	case line3 == "" && !skipped:
		t.Fatalf("静默少给：公开面行没出，⑥ 也没被点名跳过（机读行=%+v）· out=%s", sig3, out3)
	case line3 != "" && skipped:
		t.Fatalf("⑥ 被点名「未跑（超预算降级）」，却仍出了公开面行 —— 两处打架：%s", line3)
	case line3 != "":
		// 降级但 ⑥ 照跑（例如将来把 ⑥ 移出预算控制）⇒ 行必须在，且三件照旧齐。
		for _, want := range []string{"此改动会改变公开产出树", "扫的时刻", "head_sha"} {
			if !strings.Contains(line3, want) {
				t.Errorf("降级但 ⑥ 照跑 ⇒ 这一行该是全的，缺 %q：%s", want, line3)
			}
		}
	}
}

// TestImpactLayers_MachineFaceItemsCarryLayerWhy —— 判据①在**机器面**上的那一半：
// `--json` 的 `items[]` 每条都要有 `why`，且取值落在**层名闭集**里（来路不明的东西进不来）。
func TestImpactLayers_MachineFaceItemsCarryLayerWhy(t *testing.T) {
	requireDeep(t) // 贵档闸 · 现读见本件头：ZERG_DEEP=1 才跑
	t.Setenv("ZERG_REPO", repoRootFromCLI(t))
	// `A5`：`zerg impact` 自本批起**会落盘缓存**（落点在状态目录）⇒ 测试一律把状态目录改到合成目录，
	// **不碰真状态目录**（本件判据一个字不动；不这么做就是「测试有副作用」）。
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	rc, out, errb := runCapture("impact", "core/cmd/zerg/main.go", "--json", "what,why,how,red", "--yes")
	if rc != 0 {
		t.Fatalf("期望 rc=0，得到 %d · stderr=%s", rc, errb)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("机器面不是对象：%v", err)
	}
	for _, k := range impactEnvelopeKeys {
		if _, ok := doc[k]; !ok {
			t.Fatalf("六键形状破：缺 %s", k)
		}
	}
	var items []map[string]string
	if err := json.Unmarshal(doc["items"], &items); err != nil {
		t.Fatalf("items 不是数组：%v", err)
	}
	if len(items) == 0 {
		t.Fatal("有影响面的件 ⇒ items 不该空（这正是 `A2` 要接的：骨架期的三个 0 是「未取数」）")
	}
	closed := map[string]bool{"包反向": true, "调用边": true, "契约": true, "词法": true, "形近": true, "义近": true, "公开面": true}
	for i, it := range items {
		if it["why"] == "" {
			t.Errorf("第 %d 条没有 why（「没有 why 的条目不进卡片」）：%+v", i, it)
			continue
		}
		if !closed[it["why"]] {
			t.Errorf("第 %d 条的 why = %q 不在闭集里：%+v", i, it["why"], it)
		}
		if !strings.Contains(it["what"], ":") {
			t.Errorf("第 %d 条的 what 没带粒度前缀（`R40`：`what` 恒带前缀）：%+v", i, it)
		}
	}
}

// TestImpactLayers_PubTreeEnvOrder —— 生产取树默认的**定向判据**（承 `GAP-20261001-01` 残口）：
// `core/cmd/zerg/family_impact_layers.go` 的取树默认必须与已收口规则逐字一致 ——
// 主名 `ZERG_PUB_TREE` → 兼容别名 `ZERG_PUBLIC_TREE` → 无（默认=空 · 不默写任何路径）。
//
//	① 主名在场：本跑用它（真在的夹具树 ⇒ 出「公开面：…改变公开产出树…」那一行）；
//	② 主名缺席、兼容别名在场：本跑**必须**读别名（旧码不读别名 ⇒ 会误判「未取数」· 本用例判红）；
//	③ 两名都缺席：默认=空 ⇒ 照「读不到 ⇒ 未取数」走（**不打数字那一句** · 不拿 0 / 旧数顶上）。
//
// ★ 2026-10-28 定性（本用例在分片 / 高负载下偶发红：① 格读到**空串**，退码却是 0）：
//
//	层⑥ 归 §4.4 的**挂钟预算**管（到点即停；`档位.降级档.层名单` = ①④，⑥ **不在**名单里）⇒
//	`charged` 越过契约件 `cap.上限定值` 的 9.992s 时，⑥ 被判成 `状态=未跑（超预算降级）`
//	⇒ `impactLayerPublic` 那一支 `PublicHit` 恒 `false` ⇒ `impactPublicLine` 返回空串
//	⇒ **公开面那一行一行都不出**，而退码仍是 0（契约件 `degrade.不改退码`）。
//	⇒ 本用例读到的是「此刻机器忙不忙」，不是「取树次序对不对」= 假红。这不是唯一嫌疑：
//	「rc=0 + 一行不出」在本命令里**只有**这一条路径（目标解析失败 / `--yes` 缺 / 树读不到 都改退码
//	或改内容，只有降级会把整行吞掉且不改退码）。同文件另两格（`PublicLineThreePieces` /
//	`PublicFacePositiveAndNegative`）2026-10-27 已同病同治 —— 都跑在镜像根上，本格当时漏了。
//
// 修法（**判据一格不放宽**，只把「机器忙闲」这个变量从判据里摘出去）：
//
//	· 跑 `impactNoDegradeRoot`（真仓镜像 + 已定值钉 3600s ⇒ 降级不可能发生）：判的还是同一棵树、
//	  同一个件（`scripts/公开标记.tsv` 仍是那七件生效面之一），断言字面一字不改；
//	  降级面另由 `cli_impact_budget_test.go` 的**确定性**分支（`budgetPushCap(0.0005)` ⇒ 必降级）
//	  判「跳过必须被看见」三处同声 —— 降级不许静默，但也不许被读成「主名没生效」；
//	· 每跑**先立两道前提闸**（`requireImpactPubTreeLive`）：上限必须真被钉在 3600s（镜像根的
//	  契约件替换没生效 ⇒ 先红，否则本格又退化成「看机器忙闲」）· 本跑必须没降级（读产品自己的
//	  预算机读行；「读不到」也红，不许当「没降级」）；
//	· ①② 再加一句**硬判**：层表 ⑥ 行必须是 `状态=命中`（证明它真取到数 —— 免得将来用
//	  「未命中 / 三件不齐」冒充「主名没生效」）。
func TestImpactLayers_PubTreeEnvOrder(t *testing.T) {
	const pubPinSec = 3600.0
	t.Setenv("ZERG_REPO", impactNoDegradeRoot(t))
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	// ★ 环境隔离（hermetic · `task-1793011182751072000`）：本格只判「主名 → 别名 → 无」这一个次序，
	//   **不许**被跑者进程里的残留旋钮左右。门禁分片器（`shard-go-test.sh --intra-pkg`）会把本包切成
	//   N 组**并发**跑并 `-shuffle`，外层还会带进 `ZERG_PUBLIC_TREE`（门脚本自己就置它）与
	//   `ZERG_STATE_DIR`（lane 注入）—— 判定口那两枚（仓根 / 状态目录）与产出树两枚已在下面逐格显式写入。
	//   这里再把**别层**的旋钮清成「不在场」：它们不改 ⑥ 的判定，但被继承的坏值（指向黑洞的 ollama 地址 /
	//   不存在的归档根 / 别处的 devdocs 根）会让别层在 ⑥ 之前白等或报错，抢走 ⑥ 的时间片 ——
	//   那正是「单独跑绿、分片并发红」那条假红里**除降级之外**的第二个变量。
	//   ★ 写法：`t.Setenv` 登记原值（`t.Cleanup` 精确还原）＋ `os.Unsetenv` 真删 —— `t.Setenv` 只能设不能撤；
	//   本包**零** `t.Parallel()`（见 `check_cli_contract_test.go:249` 同行口径）⇒ `t.Setenv` 与 `t.Parallel`
	//   的互斥不成立，无需退回「手工 `t.Cleanup` 恢复」那一档。
	for _, k := range []string{"ZERG_OLLAMA", "ZERG_ARCHIVE_ROOT", "ZERG_ARCHIVE_DIR", "ZERG_DEVDOCS_ROOT", "ZERG_DOCS_ROOT"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	// 自造夹具产出树（仓外 · 不依赖任何写死的固定路径）。
	pubTree := t.TempDir()
	if err := os.WriteFile(filepath.Join(pubTree, "README.md"), []byte("laneB376 fixture\n"), 0o644); err != nil {
		t.Fatalf("铺夹具产出树失败：%v", err)
	}
	tgt := "scripts/公开标记.tsv"

	// ① 主名在场。
	t.Setenv("ZERG_PUB_TREE", pubTree)
	t.Setenv("ZERG_PUBLIC_TREE", "")
	rc, out, errb := runCapture("impact", tgt, "--yes")
	if rc != 0 {
		t.Fatalf("① 期望 rc=0，得到 %d · stderr=%s", rc, tail(errb, 300))
	}
	requireImpactPubTreeLive(t, "①", pubPinSec, errb)
	if lay := lineOf(errb, "  层⑥ layer="); !strings.Contains(lay, "状态=命中") {
		t.Fatalf("① 主名在场 + 命中生效面 ⇒ 层⑥ 必须是「命中」（层表那一行说它没真取到数）：%s", tail(lay, 240))
	}
	if line := lineOf(out, "公开面："); !strings.Contains(line, "此改动会改变公开产出树") {
		t.Errorf("① 主名 ZERG_PUB_TREE 在场却没出数字那一行：%q", line)
	}

	// ② 主名缺席、兼容别名在场 ⇒ 必须读别名（这一格就是残口：旧码只认主名）。
	t.Setenv("ZERG_PUB_TREE", "")
	t.Setenv("ZERG_PUBLIC_TREE", pubTree)
	rc2, out2, errb2 := runCapture("impact", tgt, "--yes")
	if rc2 != 0 {
		t.Fatalf("② 期望 rc=0，得到 %d · stderr=%s", rc2, tail(errb2, 300))
	}
	requireImpactPubTreeLive(t, "②", pubPinSec, errb2)
	if lay := lineOf(errb2, "  层⑥ layer="); !strings.Contains(lay, "状态=命中") {
		t.Fatalf("② 别名在场 + 命中生效面 ⇒ 层⑥ 必须是「命中」（层表那一行说它没真取到数）：%s", tail(lay, 240))
	}
	line2 := lineOf(out2, "公开面：")
	if !strings.Contains(line2, "此改动会改变公开产出树") {
		t.Errorf("② 兼容别名 ZERG_PUBLIC_TREE 未被读到（主名为空时应读别名）：%q", line2)
	}

	// ③ 两名都缺席 ⇒ 默认空 ⇒ 未取数（不打数字那一句）。
	t.Setenv("ZERG_PUB_TREE", "")
	t.Setenv("ZERG_PUBLIC_TREE", "")
	rc3, out3, errb3 := runCapture("impact", tgt, "--yes")
	if rc3 != 0 {
		t.Fatalf("③ 期望 rc=0（这一行不是闸），得到 %d · stderr=%s", rc3, tail(errb3, 300))
	}
	requireImpactPubTreeLive(t, "③", pubPinSec, errb3)
	line3 := lineOf(out3, "公开面：")
	if line3 == "" {
		t.Errorf("③ 命中生效面时这一行必须在（三件不齐 ⇒ 写未取数，而不是不打）")
	} else {
		if !strings.Contains(line3, "未取数") {
			t.Errorf("③ 两名都缺席 ⇒ 该写未取数（默认=空 · 不默写路径），实得 %q", line3)
		}
		if strings.Contains(line3, "此改动会改变公开产出树") {
			t.Errorf("③ 三件不齐却打出了数字那一句：%q", line3)
		}
	}
}

// requireImpactPubTreeLive —— `TestImpactLayers_PubTreeEnvOrder` 的**前提闸**：
// 这一跑的上限真被钉在 `pinSec`（镜像根的契约件替换生效了），且本跑**没被降级**（⑥ 真跑过）。
//
// 为什么这是前提、不是放宽：本用例判「主名 → 别名 → 无」的取树次序；而层⑥ 归 §4.4 的**挂钟预算**
// 管（`档位.降级档.层名单` = ①④，⑥ 不在名单里）⇒ 机器忙时 ⑥ 被「到点即停」跳过 ⇒ `PublicHit`
// 恒 false ⇒ 公开面那一行**整个不出**、退码仍 0（`degrade.不改退码`）⇒ 判据读到空串（2026-10-28
// 定性：这是「rc=0 且一行不出」在本命令里的唯一路径）。前提不立住就**先红**并把预算三格（cap /
// charged / 没跑的层）打出来 —— 不许静默当成「主名没生效」，也不许拿「读不到机读行」当「没降级」。
func requireImpactPubTreeLive(t *testing.T, label string, pinSec float64, stderr string) {
	t.Helper()
	sig, why := impactBudgetSignalOf(stderr)
	if why != "" {
		t.Fatalf("%s 预算机读行读不到 ⇒ 「⑥ 有没有被降级」判不了：%s", label, why)
	}
	if sig.CapSec+0.001 < pinSec {
		t.Fatalf("%s 本跑上限没钉在 %.0fs（读到 cap=%.3fs）⇒ `impactNoDegradeRoot` 的契约件替换"+
			"没生效，这一格会退化成「看机器忙闲」（2026-10-28 那条偶发红的机理）", label, pinSec, sig.CapSec)
	}
	if sig.Degraded {
		t.Fatalf("%s 上限已钉 %.0fs 却仍被 §4.4 预算**降级**（charged=%.3fs · 没跑=%v · %s）⇒ ⑥ 没跑"+
			"就没有公开面行；这不是取树次序的结论（降级面另由 `cli_impact_budget_test.go` 的确定性分支判）",
			label, pinSec, sig.ChargedSec, sig.NotRunSeqs, sig.Trigger)
	}
}

// ---- 小工具（只在本文件用）-----------------------------------------------------------------

func countNonEmpty(s string) int {
	n := 0
	for _, ln := range strings.Split(s, "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	return n
}

func lineOf(s, prefix string) string {
	for _, ln := range strings.Split(s, "\n") {
		if strings.Contains(ln, prefix) {
			return ln
		}
	}
	return ""
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}
