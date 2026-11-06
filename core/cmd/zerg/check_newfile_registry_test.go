// check_newfile_registry_test.go —— 门76 Go 真搬的**成对负控**定向单测（M2 新口径 · 外部树走显式旋钮）。
//
// ✗ 禁恒绿：本件同时断言「必然判绿」「必然出红明细」「不给结论」三态，并钉住**退码档的牙**：
// 报告档含缺登记 ⇒ rc=0（只报告）⟷ 阻断档同树 ⇒ rc=1 ⟷ 分母 0 / 真源不在 ⇒ rc=2。
// 另钉机器面（`--json faces,self`）与写面（`--dump-baseline` 默认干跑 ⟷ `--yes` 才落）。
// 用例名：TestCheckNewfileRegistryGatePort（定向：go test -run 'TestCheckNewfileRegistryGatePort'）。
//
//	TestCheckNewfileRegistryMachineFace（定向：go test -run 'TestCheckNewfileRegistryMachineFace'）。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func gnrRunT(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := checkNewfileRegistryGateMain(&out, &errb, argv)
	return rc, out.String(), errb.String()
}

// gnrMkFixture —— 造一棵合成夹具（仓外 · t.TempDir）。
func gnrMkFixture(t *testing.T, register map[string]bool) string {
	t.Helper()
	tmp := t.TempDir()
	gnrBuildFixture(t, tmp, gnrProbeRel, register)
	return tmp
}

func gnrWriteInv(t *testing.T, tmp, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(tmp, "inv.tsv"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckNewfileRegistryGatePort(t *testing.T) {
	allFive := map[string]bool{"①": true, "②": true, "③": true, "⑤": true}

	// ── 正控（必然判绿）：五表齐（阻断档）⇒ rc=0 ─────────────────────────
	fx := gnrMkFixture(t, allFive)
	gnrWriteInv(t, fx, "件\n"+gnrProbeRel+"\n")
	rcG, outG, errG := gnrRunT(t, "--repo", fx, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--strict")
	if rcG != 0 || errG != "" {
		t.Fatalf("正控失败：五表齐应 rc=0/stderr 空，得 rc=%d stderr=%q out=%s", rcG, errG, outG)
	}
	for _, want := range []string{
		"门76 新件登记完整性", "判到了 —— 五张登记表逐面 **0 条缺登记**",
		"面① 公开标记表缺登记：0", "面② 干跑登记缺件：0", "面③ 门① 两张真源缺件：0",
		"面④ 脚本台账缺登记：0", "面⑤ 公开链两器排除表：0",
	} {
		if !strings.Contains(outG, want) {
			t.Fatalf("正控失败：缺 %q\nout=%s", want, outG)
		}
	}

	// ── 负控①（有红明细 · 报告档不改码）：未登记 ⇒ rc=0 但逐条点名 ────────────
	fxU := gnrMkFixture(t, nil)
	gnrWriteInv(t, fxU, "件\n"+gnrProbeRel+"\n")
	rcR, outR, _ := gnrRunT(t, "--repo", fxU, "--new-file", gnrProbeRel, "--inventory", "inv.tsv")
	if rcR != 0 {
		t.Fatalf("负控①：报告档命中不改码 ⇒ 应 rc=0，得 rc=%d", rcR)
	}
	if !strings.Contains(outR, "面① 公开标记表缺登记：1") ||
		!strings.Contains(outR, "← 表里无此行") ||
		!strings.Contains(outR, "面③ 门① 两张真源缺件：1") ||
		!strings.Contains(outR, "3 条缺登记") {
		t.Fatalf("负控①失败：应点名 3 条缺登记，得 out=%s", outR)
	}
	// 成对（✗ 禁恒绿）：绿 ↔ 红 正文必须不同
	if outR == outG {
		t.Fatalf("成对断言失败：负控①正文与正控逐字相同 ⇒ 判据无鉴别力")
	}

	// ── 负控②（退码档的牙）：同树阻断档 ⇒ rc=1（≠ 报告档 0）───────────────
	rcB, outB, _ := gnrRunT(t, "--repo", fxU, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--strict")
	if rcB != 1 {
		t.Fatalf("负控②失败：阻断档应 rc=1，得 rc=%d out=%s", rcB, outB)
	}
	if rcB == rcR {
		t.Fatalf("成对断言失败：报告档 rc=%d 与阻断档 rc=%d 同码 ⇒ 退码档无牙", rcR, rcB)
	}
	if !strings.Contains(outB, "判据结论：**3 条缺登记**") {
		t.Fatalf("负控②失败：应逐条点名，得 out=%s", outB)
	}

	// ── 不给结论①（分母 0 件）⇒ rc=2 ────────────────────────────────────
	rc0, out0, _ := gnrRunT(t, "--repo", fxU, "--new-file", "")
	if rc0 != 2 || !strings.Contains(out0, "不给结论（rc=2）") {
		t.Fatalf("判不了①失败：分母 0 应 rc=2，得 rc=%d out=%s", rc0, out0)
	}
	if rc0 == rcR || rc0 == rcB {
		t.Fatalf("成对断言失败：判不了 rc=2 与报告/阻断档同码")
	}

	// ── 不给结论②（外部树显式旋钮取不到）⇒ rc=2 ─────────────────────────
	rcL, outL, _ := gnrRunT(t, "--repo", fxU, "--new-file", gnrProbeRel, "--inventory", "路径不存在.tsv")
	if rcL != 2 || !strings.Contains(outL, "面④ 脚本台账") {
		t.Fatalf("判不了②失败：仓外台账取不到应 rc=2 并照实打印，得 rc=%d out=%s", rcL, outL)
	}
	// 成对（新口径的牙）：单棵缺席照判在场那棵 ⇒ 台账在场（inv.tsv）⇒ rc=0 ≠ 都取不到 2
	rcOne, _, _ := gnrRunT(t, "--repo", fxU, "--new-file", gnrProbeRel, "--inventory", "inv.tsv")
	if rcOne != 0 {
		t.Fatalf("退2边界失败：台账在场 ⇒ 应 rc=0，得 rc=%d", rcOne)
	}
	if rcOne == rcL {
		t.Fatalf("成对断言失败：台账在场 rc=%d 与取不到 rc=%d 同码 ⇒ 边界无牙", rcOne, rcL)
	}

	// ── 不给结论③（基线不在盘）⇒ rc=2 ───────────────────────────────────
	rcBase, outBase, _ := gnrRunT(t, "--repo", fxU, "--baseline", "no-such-baseline.tsv")
	if rcBase != 2 || !strings.Contains(outBase, "冻结基线不在盘") {
		t.Fatalf("判不了③失败：基线不在盘应 rc=2，得 rc=%d out=%s", rcBase, outBase)
	}

	// ── 弱挂载档不判红 ──────────────────────────────────────────────────
	fxW := gnrMkFixture(t, map[string]bool{"①": true, "②": true, "⑤": true})
	f, err := os.OpenFile(filepath.Join(fxW, gnrStepsRel), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("add_step \"build\" tri \"构建\" bash scripts/build/new-probe.sh\n")
	f.Close()
	gnrWriteInv(t, fxW, "件\n"+gnrProbeRel+"\n")
	rcW, outW, _ := gnrRunT(t, "--repo", fxW, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--strict")
	if rcW != 0 || !strings.Contains(outW, "弱挂载 1 件") {
		t.Fatalf("弱挂载失败：应 rc=0 且计弱挂载 1 件，得 rc=%d out=%s", rcW, outW)
	}

	// ── 写面（新口径）：--dump-baseline **默认干跑不写** ⟷ 带 --yes 才真落 ─────────
	// （旧断言「不带 --yes 就打印『基线已写：』」已被 py 新版废弃 ⇒ 断言改为判「干跑未写 + 零字节」。）
	dump := filepath.Join(t.TempDir(), "base.tsv")
	rcD, outD, _ := gnrRunT(t, "--repo", fx, "--dump-baseline", dump)
	if rcD != 0 || !strings.Contains(outD, "冻结基线生成档（**干跑** · 未写件）") ||
		strings.Contains(outD, "基线已写：") {
		t.Fatalf("--dump-baseline 干跑失败：应 rc=0 且打印计划、✗ 不打印『基线已写』，得 rc=%d out=%s", rcD, outD)
	}
	if _, err := os.Stat(dump); !os.IsNotExist(err) {
		t.Fatalf("--dump-baseline 干跑失败：**一个字节都不该写**（%s 竟在盘 · err=%v）", dump, err)
	}
	// 成对（写面的牙）：加 --yes 才真落 + 逐字保留「基线已写：%s（%d 件）」
	rcDY, outDY, _ := gnrRunT(t, "--repo", fx, "--dump-baseline", dump, "--yes")
	if rcDY != 0 || !strings.Contains(outDY, "基线已写：") || !strings.Contains(outDY, "（6 件）") {
		t.Fatalf("--dump-baseline --yes 失败：应 rc=0 且逐字打印『基线已写：…（6 件）』，得 rc=%d out=%s", rcDY, outDY)
	}
	if _, err := os.Stat(dump); err != nil {
		t.Fatalf("--dump-baseline --yes 失败：应真落盘，得 %v", err)
	}
	if rcD == rcDY && outD == outDY {
		t.Fatalf("成对断言失败：干跑与真落同文 ⇒ 写面无牙")
	}
	// ★ 甲/乙 成对（新口径）：打当前树（面非空 ∖ 在盘基线 = 0 件）⇒ **甲态 rc=0**（正常态）；
	//   基线不在盘 ⇒ **乙态 rc=2**（零执行 / 真源拿不到 ✗ 不放宽）。
	rcAfter, outAfter, _ := gnrRunT(t, "--repo", fx, "--inventory", "inv.tsv", "--baseline", dump)
	if rcAfter != 0 || !strings.Contains(outAfter, "全树扫过、确定性无新件") {
		t.Fatalf("甲态失守：生成口打当前树后应分母 0 ⇒ rc=0（正常态），得 rc=%d out=%s", rcAfter, outAfter)
	}
	rcMiss, outMiss, _ := gnrRunT(t, "--repo", fx, "--inventory", "inv.tsv", "--baseline", filepath.Join(t.TempDir(), "no-such-base.tsv"))
	if rcMiss != 2 || !strings.Contains(outMiss, "冻结基线不在盘") {
		t.Fatalf("乙态失守：基线不在盘应 rc=2，得 rc=%d out=%s", rcMiss, outMiss)
	}

	// ── 读不了的件：公开标记表 chmod 000 ⇒ 面① 判不了 ⇒ rc=2（fail-closed）────
	fxX := gnrMkFixture(t, allFive)
	os.Chmod(filepath.Join(fxX, gnrMarksRel), 0)
	rcX, outX, _ := gnrRunT(t, "--repo", fxX, "--new-file", gnrProbeRel, "--baseline", "no-base.tsv")
	if rcX != 2 || !strings.Contains(outX, "面①公开标记表 判不了") {
		t.Fatalf("读不了的件失败：应 rc=2 且点名面① 判不了，得 rc=%d out=%s", rcX, outX)
	}

	// ── 清单 / 自检 / 帮助 / 用法错 ─────────────────────────────────────
	rcST, outST, _ := gnrRunT(t, "--self-test")
	if rcST != 0 || !strings.Contains(outST, "自检结论: 全过（断言 56 条 · 失败 0）") {
		t.Fatalf("--self-test 失败：得 rc=%d out=%s", rcST, outST)
	}
	rcH, outH, _ := gnrRunT(t, "-h")
	if rcH != 0 || !strings.Contains(outH, "usage: check-newfile-registry.py [-h] [--repo REPO]") {
		t.Fatalf("-h 失败：得 rc=%d out=%s", rcH, outH)
	}
	// 帮助面须含新两旗标（逐字）
	if !strings.Contains(outH, "[--json SECTIONS] [--yes]") ||
		!strings.Contains(outH, "机器面 JSON（逗号分隔断面：faces") ||
		!strings.Contains(outH, "写面确认：只有 `--dump-baseline` 会写件") {
		t.Fatalf("-h 失败：帮助面未见新旗标 --json/--yes，得 out=%s", outH)
	}
	rcZ, outZ, errZ := gnrRunT(t, "--zzz")
	if rcZ != 2 || outZ != "" || !strings.Contains(errZ, "unrecognized arguments: --zzz") {
		t.Fatalf("未知旗标失败：得 rc=%d stdout=%q stderr=%q", rcZ, outZ, errZ)
	}
	rcM, _, errM := gnrRunT(t, "--repo")
	if rcM != 2 || !strings.Contains(errM, "argument --repo: expected one argument") {
		t.Fatalf("缺值失败：得 rc=%d stderr=%q", rcM, errM)
	}
}

// TestCheckNewfileRegistryMachineFace —— 机器面（--json）与写面用法错的定向单测。
func TestCheckNewfileRegistryMachineFace(t *testing.T) {
	allFive := map[string]bool{"①": true, "②": true, "③": true, "⑤": true}
	fx := gnrMkFixture(t, allFive)
	gnrWriteInv(t, fx, "件\n"+gnrProbeRel+"\n")
	base := []string{"--repo", fx, "--new-file", gnrProbeRel, "--inventory", "inv.tsv"}

	// ── faces,self：rc=0 · 人面向零输出 · JSON 形状齐 ────────────────────
	rc, out, errS := gnrRunT(t, append(append([]string{}, base...), "--json", "faces,self")...)
	if rc != 0 || errS != "" {
		t.Fatalf("--json faces,self 失败：应 rc=0/stderr 空，得 rc=%d stderr=%q", rc, errS)
	}
	if strings.Contains(out, "（件级 × 六张登记表 · **只报告**）") {
		t.Fatalf("--json 失败：人面向 stdout 未让位，得 out=%s", out)
	}
	var obj map[string]interface{}
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatalf("--json 失败：输出不是合法 JSON：%v\nout=%s", err, out)
	}
	for _, k := range []string{"schema", "tool", "gate", "repo", "selector", "strict", "rc",
		"expected_faces", "reported_faces", "face_states", "face_records", "counts",
		"host_required_faces", "host_required_count", "missing_faces", "missing_count",
		"fully_exercised", "all_green", "verdict", "faces", "self"} {
		if _, ok := obj[k]; !ok {
			t.Fatalf("--json 失败：缺顶层键 %q", k)
		}
	}
	if ef, _ := obj["expected_faces"].([]interface{}); len(ef) != 11 {
		t.Fatalf("--json 失败：expected_faces 应 11 面，得 %v", obj["expected_faces"])
	}
	fs, _ := obj["face_states"].(map[string]interface{})
	if len(fs) != 11 {
		t.Fatalf("--json 失败：face_states 应 11 键，得 %v", fs)
	}
	cnt, _ := obj["counts"].(map[string]interface{})
	for _, s := range []string{"PASS", "FAIL", "BLOCKED", "REPORT", "UNKNOWN", "HOST-REQUIRED"} {
		if _, ok := cnt[s]; !ok {
			t.Fatalf("--json 失败：counts 缺六态键 %q（得 %v）", s, cnt)
		}
	}
	// ★ 面⑧ host-bound：单列 HOST-REQUIRED · 不计 pass/fail · 暴露计数
	fr, _ := obj["face_records"].(map[string]interface{})
	if fr == nil || len(fr) != 11 {
		t.Fatalf("--json 失败：face_records 应 11 面，得 %v", fr)
	}
	r8, _ := fr["⑧家目录批准件"].(map[string]interface{})
	if r8 == nil || r8["state"] != "HOST-REQUIRED" || r8["reason_code"] != "SKIPPED-HOST-BOUND" || r8["decided"] != false {
		t.Fatalf("--json 失败：面⑧ 记录应 HOST-REQUIRED/SKIPPED-HOST-BOUND/decided=false，得 %v", r8)
	}
	if hf, _ := obj["host_required_faces"].([]interface{}); len(hf) != 1 || hf[0] != "⑧家目录批准件" {
		t.Fatalf("--json 失败：host_required_faces 应 [⑧家目录批准件]，得 %v", obj["host_required_faces"])
	}
	if obj["host_required_count"] != float64(1) {
		t.Fatalf("--json 失败：host_required_count 应 1，得 %v", obj["host_required_count"])
	}
	if mf, _ := obj["missing_faces"].([]interface{}); len(mf) != 0 {
		t.Fatalf("--json 失败：missing_faces 应空，得 %v", obj["missing_faces"])
	}
	if obj["missing_count"] != float64(0) {
		t.Fatalf("--json 失败：missing_count 应 0，得 %v", obj["missing_count"])
	}
	// ★ fully_exercised = (missing==0 且 host_bound==0)；有 host-bound 面 ⇒ false
	if obj["fully_exercised"] != false {
		t.Fatalf("--json 失败：有 host-bound 面 ⇒ fully_exercised 应 false，得 %v", obj["fully_exercised"])
	}
	if obj["all_green"] != true {
		t.Fatalf("--json 失败：全绿夹具应 all_green=true，得 %v", obj["all_green"])
	}
	// ★ 键序（输出行序的决定者 = 插入序，非 map 迭代）：钉顶层与 face_states 的插入序。
	// 用 `\"k\":` 形态（带冒号）以区分「键」与 selector/数组里的同名字符串值。
	order := []string{`"expected_faces":`, `"reported_faces":`, `"face_states":`, `"face_records":`,
		`"counts":`, `"host_required_faces":`, `"host_required_count":`, `"missing_faces":`,
		`"missing_count":`, `"fully_exercised":`, `"all_green":`, `"verdict":`, `"faces":`, `"self":`}
	last := -1
	for _, k := range order {
		i := strings.Index(out, k)
		if i < 0 || i < last {
			t.Fatalf("--json 失败：键序错（%s 位置 %d < 前 %d）\nout=%s", k, i, last, out)
		}
		last = i
	}
	fsOrder := []string{`"①公开标记表":`, `"②干跑登记":`, `"③门①两张真源":`, `"④脚本台账":`,
		`"⑤两器排除表":`, `"⑥失败文案面":`, `"⑧家目录批准件":`, `"⑨.sh门面清册":`, `"⑩三列对拍":`, `"口径差栏":`, `"自指":`}
	last = -1
	for _, k := range fsOrder {
		i := strings.Index(out, k)
		if i < 0 || i < last {
			t.Fatalf("--json 失败：face_states 键序错（%s）\nout=%s", k, out)
		}
		last = i
	}

	// ── 断面单选：faces 无 self · self 无 faces ─────────────────────────
	_, outF, _ := gnrRunT(t, append(append([]string{}, base...), "--json", "faces")...)
	if !strings.Contains(outF, `"faces"`) || strings.Contains(outF, `"self"`) {
		t.Fatalf("--json faces 失败：应含 faces、✗ 不含 self，得 out=%s", outF)
	}
	_, outS, _ := gnrRunT(t, append(append([]string{}, base...), "--json", "self")...)
	if !strings.Contains(outS, `"self"`) || strings.Contains(outS, `"faces":`) {
		t.Fatalf("--json self 失败：应含 self、✗ 不含 faces 详情，得 out=%s", outS)
	}
	// 成对（断面真的有牙）：faces,self 比只 faces 多出 self 段 ⇒ 两文不同
	if outF == outS {
		t.Fatalf("成对断言失败：faces 与 self 断面同文 ⇒ 断面无牙")
	}

	// ── 负控：红件（未登记）机器面 ⇒ rc=0（报告）· fail 面计 FAIL ─────────
	fxU := gnrMkFixture(t, nil)
	gnrWriteInv(t, fxU, "件\n"+gnrProbeRel+"\n")
	rcU, outU, _ := gnrRunT(t, "--repo", fxU, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--json", "faces,self")
	if rcU != 0 {
		t.Fatalf("机器面负控：报告档应 rc=0，得 rc=%d", rcU)
	}
	var oU map[string]interface{}
	if err := json.Unmarshal([]byte(outU), &oU); err != nil {
		t.Fatalf("机器面负控：JSON 解析失败 %v", err)
	}
	if oU["all_green"] != false {
		t.Fatalf("机器面负控：缺登记应 all_green=false，得 %v", oU["all_green"])
	}
	if cU, _ := oU["counts"].(map[string]interface{}); cU["FAIL"].(float64) == 0 {
		t.Fatalf("机器面负控：应至少一面 FAIL，得 counts=%v", cU)
	}
	// 成对（退码档的牙）：同件阻断档机器面 ⇒ rc=1
	rcUS, _, _ := gnrRunT(t, "--repo", fxU, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--json", "faces,self", "--strict")
	if rcUS != 1 {
		t.Fatalf("机器面负控：阻断档应 rc=1，得 rc=%d", rcUS)
	}

	// ── 用法错（rc=2 · 与 py 逐字同）：断面名不认 / 为空 / --json 与 dump / --yes 单独 ─
	rcBog, outBog, errBog := gnrRunT(t, append(append([]string{}, base...), "--json", "bogus")...)
	if rcBog != 2 || outBog != "" || !strings.Contains(errBog, "只认断面 faces,self；不认：bogus") {
		t.Fatalf("--json bogus 失败：得 rc=%d out=%q err=%q", rcBog, outBog, errBog)
	}
	rcEmp, _, errEmp := gnrRunT(t, append(append([]string{}, base...), "--json", "")...)
	if rcEmp != 2 || !strings.Contains(errEmp, "需要断面（faces,self 任一）") {
		t.Fatalf("--json 空失败：得 rc=%d err=%q", rcEmp, errEmp)
	}
	rcNoVal, _, errNoVal := gnrRunT(t, append(append([]string{}, base...), "--json")...)
	if rcNoVal != 2 || !strings.Contains(errNoVal, "argument --json: expected one argument") {
		t.Fatalf("--json 缺值失败：得 rc=%d err=%q", rcNoVal, errNoVal)
	}
	rcJD, _, errJD := gnrRunT(t, append(append([]string{}, base...), "--json", "faces", "--dump-baseline", filepath.Join(t.TempDir(), "b.tsv"))...)
	if rcJD != 2 || !strings.Contains(errJD, "只跟报告档连用（不与 `--dump-baseline` 同用）") {
		t.Fatalf("--json 与 dump 同用失败：得 rc=%d err=%q", rcJD, errJD)
	}
	rcY, _, errY := gnrRunT(t, "--yes")
	if rcY != 2 || !strings.Contains(errY, "只跟 `--dump-baseline`/`--sync` 连用") {
		t.Fatalf("--yes 单独失败：得 rc=%d err=%q", rcY, errY)
	}
	// 成对：合法组合不被误杀
	rcOK, _, errOK := gnrRunT(t, append(append([]string{}, base...), "--json", "faces,self")...)
	if rcOK != 0 || errOK != "" {
		t.Fatalf("成对失败：合法 --json 组合被误杀 rc=%d err=%q", rcOK, errOK)
	}
}

// gnrMkGitFixture —— 造一棵**真 git 夹具**（含被跟踪件 scripts/a.sh 并提交）· 仓外 t.TempDir。
func gnrMkGitFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "a.sh"), []byte("#!/usr/bin/env bash\necho a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	for _, a := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", root}, a...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败：%v\n%s", a, err, out)
		}
	}
	return root
}

// TestCheckNewfileRegistryCheckMissing —— ③ 查缺档（三合并式 · 隔离工作树）
// ＋ ④ 缺面合成 UNKNOWN 退码 2（直接单测聚合器 · 注入一枚不存在的面）。
// ✗ 禁恒绿：每一格都配了成对负控（干净 ⟷ 红 ⟷ 判不了 三态各成对）。
func TestCheckNewfileRegistryCheckMissing(t *testing.T) {
	root := gnrMkGitFixture(t)

	// ── ③① 干净工作树 ⇒ rc=0（三合并式逐条 0 件）─────────────────────────
	rc0, out0, err0 := gnrRunT(t, "--check-missing", "--repo", root)
	if rc0 != 0 || err0 != "" {
		t.Fatalf("查缺档干净档失败：应 rc=0/stderr 空，得 rc=%d err=%q out=%s", rc0, err0, out0)
	}
	for _, want := range []string{"门76 查缺档（三合并式 · 只读 · 隔离工作树）",
		"三合并式：① tracked 改动 0 · ② untracked 0 · ③ ignored 0", "三合并式逐条 0 件", "工作树已清 是"} {
		if !strings.Contains(out0, want) {
			t.Fatalf("查缺档干净档缺 %q\nout=%s", want, out0)
		}
	}

	// ── ③② 未跟踪新件（不 git add）⇒ 红 rc=1（git diff 看不见它 ⇒ ② 那条腿补洞）──
	if err := os.WriteFile(filepath.Join(root, "scripts", "new-probe.sh"), []byte("#!/usr/bin/env bash\necho new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rcU, outU, _ := gnrRunT(t, "--check-missing", "--repo", root)
	if rcU != 1 || !strings.Contains(outU, "② untracked 1") ||
		!strings.Contains(outU, "✗ untracked scripts/new-probe.sh") || !strings.Contains(outU, "⇒ **红**") {
		t.Fatalf("查缺档未跟踪档失败：应 rc=1 且点名 untracked，得 rc=%d out=%s", rcU, outU)
	}
	if outU == out0 {
		t.Fatalf("成对断言失败：干净档与红档正文逐字相同 ⇒ 判据无鉴别力")
	}
	if drc, dout, _ := gnrGit(root, "diff", "--name-only", "--exit-code", "HEAD", "--", "scripts"); drc != 0 || len(dout) != 0 {
		t.Fatalf("① git diff 单用竟看见 untracked（洞没被 ② 补）：rc=%d out=%v", drc, dout)
	}
	os.Remove(filepath.Join(root, "scripts", "new-probe.sh"))

	// ── ③③ .gitignore 命中 ⇒ 红（ignored 捕获）· 绝不 rc=0 ────────────────
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("scripts/ignored/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts", "ignored"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "ignored", "x.sh"), []byte("#!/usr/bin/env bash\necho x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rcI, outI, _ := gnrRunT(t, "--check-missing", "--repo", root)
	if rcI != 1 || !strings.Contains(outI, "③ ignored 1") {
		t.Fatalf("查缺档 ignored 档失败：应 rc=1 且 ignored 1，得 rc=%d out=%s", rcI, outI)
	}
	os.RemoveAll(filepath.Join(root, "scripts", "ignored"))
	os.Remove(filepath.Join(root, ".gitignore"))

	// ── ③④ 零执行探针（空件集）⇒ rc=2 · 非绿 ────────────────────────────
	rcE, outE, _ := gnrRunT(t, "--check-missing", "--repo", root, "--paths", "scripts-nonexistent")
	if rcE != 2 || !strings.Contains(outE, "零执行探针") {
		t.Fatalf("查缺档空件集档失败：应 rc=2，得 rc=%d out=%s", rcE, outE)
	}
	if rcE == rc0 {
		t.Fatalf("成对断言失败：空件集 rc=2 与干净 rc=0 同码 ⇒ no_data 无牙")
	}

	// ── ③⑤ 非 git 工作树 ⇒ 不适用 rc=0 ─────────────────────────────────
	rcN, outN, _ := gnrRunT(t, "--check-missing", "--repo", t.TempDir())
	if rcN != 0 || !strings.Contains(outN, "三合并式**不适用**（非 git 工作树）") {
		t.Fatalf("查缺档非 git 档失败：应 rc=0 且不适用，得 rc=%d out=%s", rcN, outN)
	}

	// ── ③⑥ 真源不可读（.git 破损）⇒ rc=2 ───────────────────────────────
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: /nonexistent-gnr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rcX, outX, _ := gnrRunT(t, "--check-missing", "--repo", broken)
	if rcX != 2 || !strings.Contains(outX, "真源不可读") {
		t.Fatalf("查缺档真源不可读档失败：应 rc=2，得 rc=%d out=%s", rcX, outX)
	}

	// ── ③⑦ 隔离 + 生成前清空输出目录（--outdir · 报告件字节与 JSON 键）──────
	outd := t.TempDir()
	if err := os.WriteFile(filepath.Join(outd, "旧件残留.txt"), []byte("stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rcO, outO, _ := gnrRunT(t, "--check-missing", "--repo", root, "--outdir", outd)
	if rcO != 0 {
		t.Fatalf("查缺档 --outdir 失败：应 rc=0，得 rc=%d out=%s", rcO, outO)
	}
	if _, err := os.Stat(filepath.Join(outd, "旧件残留.txt")); !os.IsNotExist(err) {
		t.Fatalf("生成前未清空输出目录：旧件残留.txt 仍在（err=%v）", err)
	}
	for _, f := range []string{"查缺档.json", "查缺档.tsv"} {
		if _, err := os.Stat(filepath.Join(outd, f)); err != nil {
			t.Fatalf("查缺档 --outdir 未生成 %s：%v", f, err)
		}
	}
	// 写盘件 JSON 是 sort_keys=True ⇒ 顶层键按码位升序（appl… 在 file… 前）
	if raw, err := os.ReadFile(filepath.Join(outd, "查缺档.json")); err == nil {
		s := string(raw)
		if strings.Index(s, `"applicable":`) > strings.Index(s, `"file_set_size":`) {
			t.Fatalf("写盘件未按 sort_keys=True 排序：applicable 应在 file_set_size 之前\n%s", s)
		}
	}
	// worktree 退出必清：git worktree list 仅 1 条（主树）
	if lrc, lout, _ := gnrGit(root, "worktree", "list"); lrc != 0 || len(lout) != 1 {
		t.Fatalf("worktree 未清干净：rc=%d list=%v", lrc, lout)
	}

	// ── ③⑧ --json chk（机器面）＋ 用法错（逐字）─────────────────────────
	rcJ, outJ, errJ := gnrRunT(t, "--check-missing", "--repo", root, "--json", "chk")
	if rcJ != 0 || errJ != "" {
		t.Fatalf("查缺档 --json chk 失败：应 rc=0/stderr 空，得 rc=%d err=%q", rcJ, errJ)
	}
	var cobj map[string]interface{}
	if err := json.Unmarshal([]byte(outJ), &cobj); err != nil {
		t.Fatalf("查缺档 --json chk 不是合法 JSON：%v\nout=%s", err, outJ)
	}
	for _, k := range []string{"schema", "tool", "gate", "repo", "paths", "rc", "applicable", "red",
		"no_data", "unreadable", "reason", "tracked_modified", "untracked", "ignored",
		"file_set_size", "head_tracked_count", "worktree", "worktree_cleaned", "outdir"} {
		if _, ok := cobj[k]; !ok {
			t.Fatalf("查缺档 --json 缺顶层键 %q", k)
		}
	}
	if cobj["applicable"] != true || cobj["red"] != false || cobj["no_data"] != false || cobj["unreadable"] != false {
		t.Fatalf("查缺档 --json 干净档四标志应 true/false/false/false，得 %v/%v/%v/%v",
			cobj["applicable"], cobj["red"], cobj["no_data"], cobj["unreadable"])
	}
	// 用法错：断面只认 chk
	rcJB, _, errJB := gnrRunT(t, "--check-missing", "--repo", root, "--json", "bogus")
	if rcJB != 2 || !strings.Contains(errJB, "只认断面 chk；不认：bogus") {
		t.Fatalf("查缺档 --json bogus 失败：得 rc=%d err=%q", rcJB, errJB)
	}
	// 用法错：--outdir 只跟 --check-missing
	rcOD, _, errOD := gnrRunT(t, "--repo", root, "--outdir", t.TempDir())
	if rcOD != 2 || !strings.Contains(errOD, "`--outdir` 只跟 `--check-missing` 连用") {
		t.Fatalf("--outdir 单独失败：得 rc=%d err=%q", rcOD, errOD)
	}
	// 用法错：--check-missing 不与 --dump-baseline 同用
	rcCD, _, errCD := gnrRunT(t, "--check-missing", "--repo", root, "--dump-baseline", filepath.Join(t.TempDir(), "b.tsv"))
	if rcCD != 2 || !strings.Contains(errCD, "`--check-missing` 不与 `--dump-baseline` 同用") {
		t.Fatalf("--check-missing 与 dump 同用失败：得 rc=%d err=%q", rcCD, errCD)
	}
	// 缺值：--paths / --outdir
	if _, _, errP := gnrRunT(t, "--check-missing", "--paths"); !strings.Contains(errP, "argument --paths: expected one argument") {
		t.Fatalf("--paths 缺值失败：err=%q", errP)
	}
	if _, _, errO := gnrRunT(t, "--check-missing", "--outdir"); !strings.Contains(errO, "argument --outdir: expected one argument") {
		t.Fatalf("--outdir 缺值失败：err=%q", errO)
	}

	// ── ④ 缺面合成 UNKNOWN · 退码钉 2（直接单测聚合器 · 注入一枚不存在的面）──
	fx := gnrMkFixture(t, map[string]bool{"①": true, "②": true, "③": true, "⑤": true})
	gnrWriteInv(t, fx, "件\n"+gnrProbeRel+"\n")
	resA := gnrAudit(fx, []string{gnrProbeRel}, true, "inv.tsv", true, "")
	recs := gnrFaceRecords(resA, nil, nil)
	r8 := gnrRecValue(recs, "⑧家目录批准件")
	if s := gnrJRecField(r8, "state"); s != "HOST-REQUIRED" {
		t.Fatalf("面⑧ state 应 HOST-REQUIRED，得 %q", s)
	}
	if s := gnrJRecField(r8, "reason_code"); s != "SKIPPED-HOST-BOUND" {
		t.Fatalf("面⑧ reason_code 应 SKIPPED-HOST-BOUND，得 %q", s)
	}
	if gnrJRecBool(r8, "decided") {
		t.Fatalf("面⑧ decided 应 false（既不当绿也不当红）")
	}
	// 注入缺面 ⇒ MISSING_FACE 合成 · 退码钉 2
	bogusFace := "⑨合成缺面"
	facesB := append(gnrExpectedFaces(), bogusFace)
	recsB := gnrFaceRecords(resA, nil, facesB)
	rb := gnrRecValue(recsB, bogusFace)
	if s := gnrJRecField(rb, "state"); s != "UNKNOWN" {
		t.Fatalf("缺面 state 应 UNKNOWN，得 %q", s)
	}
	if s := gnrJRecField(rb, "reason_code"); s != "MISSING_FACE" {
		t.Fatalf("缺面 reason_code 应 MISSING_FACE，得 %q", s)
	}
	if gnrJRecBool(rb, "decided") {
		t.Fatalf("缺面 decided 应 false")
	}
	if mf := gnrMissingFaces(resA, facesB); len(mf) != 1 || mf[0] != bogusFace {
		t.Fatalf("missing_faces 应 [%s]，得 %v", bogusFace, mf)
	}
	if rcM, _, _ := gnrVerdict(resA, true, facesB); rcM != 2 {
		t.Fatalf("缺面注入 ⇒ 退码应钉 2，得 rc=%d", rcM)
	}
	if rcOK, _, _ := gnrVerdict(resA, true, nil); rcOK != 0 {
		t.Fatalf("正控·无缺面 ⇒ 不应因聚合器变 rc，得 rc=%d", rcOK)
	}
}

// TestCheckNewfileRegistryShGatesFace —— ⑨ `.sh` 门面清册（盘上 `scripts/gates/*.sh` ⇄ `real-gates.sh` 的 `SH_GATES` 双向差集）。
// ✗ 禁恒绿：正控（相等 ⇒ PASS）⟷ 负控甲（盘上多一件 ⇒ FAIL·缺登记）⟷ 负控乙（清册点名盘上无 ⇒ FAIL·悬空）
// ⟷ 真源缺（real-gates.sh 不在盘 ⇒ BLOCKED·rc=2 不给结论）四态成对。
func TestCheckNewfileRegistryShGatesFace(t *testing.T) {
	allFive := map[string]bool{"①": true, "②": true, "③": true, "⑤": true}

	// 正控：夹具桩（SH_GATES 逐只 == 盘上 scripts/gates/*.sh）⇒ 面⑨ PASS · strict rc=0 · 机器面 PASS
	fxP := gnrMkFixture(t, allFive)
	gnrWriteInv(t, fxP, "件\n"+gnrProbeRel+"\n")
	rcP, outP, _ := gnrRunT(t, "--repo", fxP, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--strict")
	if rcP != 0 || !strings.Contains(outP, "面⑨ .sh 门面清册") || !strings.Contains(outP, "：0") {
		t.Fatalf("⑨ 正控失败：应 rc=0 且面⑨ 计 0，得 rc=%d out=%s", rcP, outP)
	}
	_, outJP, _ := gnrRunT(t, "--repo", fxP, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--json", "faces")
	var oP map[string]interface{}
	if err := json.Unmarshal([]byte(outJP), &oP); err != nil {
		t.Fatalf("⑨ 正控机器面非 JSON：%v", err)
	}
	if fs, _ := oP["face_states"].(map[string]interface{}); fs["⑨.sh门面清册"] != "PASS" {
		t.Fatalf("⑨ 正控 face_states 面⑨ 应 PASS，得 %v", fs["⑨.sh门面清册"])
	}

	// 负控甲：盘上多一件（未进 SH_GATES）⇒ FAIL（缺登记）· 报告档 rc=0 ⟷ 阻断档 rc=1（成对）
	fxE := gnrMkFixture(t, allFive)
	gnrWriteInv(t, fxE, "件\n"+gnrProbeRel+"\n")
	if err := os.WriteFile(filepath.Join(fxE, gnrShGatesDir, "ghost-on-disk.sh"), []byte("#!/usr/bin/env bash\necho g\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rcEr, outEr, _ := gnrRunT(t, "--repo", fxE, "--new-file", gnrProbeRel, "--inventory", "inv.tsv")
	if rcEr != 0 || !strings.Contains(outEr, "ghost-on-disk.sh") || !strings.Contains(outEr, "盘上有但没进") {
		t.Fatalf("⑨ 负控甲（报告档）失败：应 rc=0 且点名 ghost-on-disk.sh，得 rc=%d out=%s", rcEr, outEr)
	}
	rcEs, _, _ := gnrRunT(t, "--repo", fxE, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--strict")
	if rcEs != 1 {
		t.Fatalf("⑨ 负控甲（阻断档）失败：应 rc=1，得 rc=%d", rcEs)
	}
	if rcEr == rcEs {
		t.Fatalf("⑨ 成对断言失败：报告档 rc=%d 与阻断档 rc=%d 同码 ⇒ 退码档无牙", rcEr, rcEs)
	}

	// 负控乙：清册点名一件而盘上无 ⇒ FAIL（悬空登记）· strict rc=1 · 与正控正文不同（有牙）
	fxM := gnrMkFixture(t, allFive)
	gnrWriteInv(t, fxM, "件\n"+gnrProbeRel+"\n")
	if err := os.WriteFile(filepath.Join(fxM, gnrShGatesRel), []byte("SH_GATES=(precommit-gates.sh real-gates.sh ghost-in-roster.sh)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rcMs, outMs, _ := gnrRunT(t, "--repo", fxM, "--new-file", gnrProbeRel, "--inventory", "inv.tsv", "--strict")
	if rcMs != 1 || !strings.Contains(outMs, "ghost-in-roster.sh") || !strings.Contains(outMs, "悬空登记") {
		t.Fatalf("⑨ 负控乙失败：应 rc=1 且点名悬空，得 rc=%d out=%s", rcMs, outMs)
	}
	if outMs == outP {
		t.Fatalf("⑨ 成对断言失败：负控乙正文与正控逐字相同 ⇒ 判据无鉴别力")
	}

	// BLOCKED：真源 real-gates.sh 不在盘 ⇒ 面⑨ 判不了 · rc=2（不给结论 · fail-closed）
	fxB := gnrMkFixture(t, allFive)
	gnrWriteInv(t, fxB, "件\n"+gnrProbeRel+"\n")
	if err := os.Remove(filepath.Join(fxB, gnrShGatesRel)); err != nil {
		t.Fatal(err)
	}
	rcB, outB, _ := gnrRunT(t, "--repo", fxB, "--new-file", gnrProbeRel, "--inventory", "inv.tsv")
	if rcB != 2 || !strings.Contains(outB, "面⑨.sh门面清册 判不了") {
		t.Fatalf("⑨ 真源缺失败：应 rc=2 且面⑨ 判不了，得 rc=%d out=%s", rcB, outB)
	}
}

// TestGnrRefParity —— 与 py 新版**逐字节对拍**的挂钩（仓外驱动注入环境变量；不设则跳过）。
// 环境：GNR_MANIFEST=清单 JSON（[{name, argv[], out, err, rc}]）。
func TestGnrRefParity(t *testing.T) {
	man := os.Getenv("GNR_MANIFEST")
	if man == "" {
		// ★ 前提不存在（2026-11-05 空转治理）：本件对拍样本由**仓外驱动**注入，仓内无默认清单、
		//   也不许自带（自带即自己对自己）。取不到 ⇒ 显式拒绝并点名证据，✗ 不得静默 PASS。
		//   缺口账：GAP 已记「py 侧逐字节对拍在本仓恒不可自给 ⇒ 证据链永久降级为 Go 内侧三源对拍」。
		t.Skipf("前提不存在：环境变量 GNR_MANIFEST 未设，仓内无默认样本清单（对拍样本须由仓外驱动注入）⇒ 本格无两侧可比，拒绝出结论")
	}
	raw, err := os.ReadFile(man)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string   `json:"name"`
		Argv []string `json:"argv"`
		Out  string   `json:"out"`
		Err  string   `json:"err"`
		RC   string   `json:"rc"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("清单解析失败：%v", err)
	}
	if len(cases) == 0 {
		t.Fatal("清单为空 ⇒ 假绿")
	}
	// ★ 退化样本拦截（2026-11-05）：每条须带 rc 与至少一面正文，否则该格「比了个空」也算过。
	for i, c := range cases {
		if strings.TrimSpace(c.Name) == "" {
			t.Fatalf("清单第 %d 条无 name ⇒ 红明细点不了名", i)
		}
		if c.RC == "" {
			t.Fatalf("[%s] 清单缺 rc ⇒ 该格只比正文不比退码（样本退化）", c.Name)
		}
		if c.Out == "" && c.Err == "" {
			t.Fatalf("[%s] 清单既无 out 也无 err ⇒ 该格无两侧可比（样本退化）", c.Name)
		}
	}
	nonEmpty := 0
	for _, c := range cases {
		var out, errb bytes.Buffer
		rc := checkNewfileRegistryGateMain(&out, &errb, c.Argv)
		if c.Out != "" {
			if want, e := os.ReadFile(c.Out); e != nil {
				t.Errorf("[%s] 读期望 stdout 失败：%v", c.Name, e)
			} else if len(want) == 0 {
				t.Errorf("[%s] 期望 stdout 是 0 字节空件 ⇒ 该格「空 == 空」不算比过", c.Name)
			} else {
				nonEmpty++
				if !bytes.Equal(out.Bytes(), want) {
					t.Errorf("[%s] stdout 与 py 不一致：\n--- go ---\n%s\n--- py ---\n%s", c.Name, out.String(), string(want))
				}
			}
		}
		if c.Err != "" {
			if want, e := os.ReadFile(c.Err); e != nil {
				t.Errorf("[%s] 读期望 stderr 失败：%v", c.Name, e)
			} else if len(want) == 0 {
				t.Errorf("[%s] 期望 stderr 是 0 字节空件 ⇒ 该格「空 == 空」不算比过", c.Name)
			} else if !bytes.Equal(errb.Bytes(), want) {
				t.Errorf("[%s] stderr 与 py 不一致：\n--- go ---\n%s\n--- py ---\n%s", c.Name, errb.String(), string(want))
			}
		}
		if c.RC != "" && strconv.Itoa(rc) != c.RC {
			t.Errorf("[%s] 退码与 py 不一致：go=%d py=%s", c.Name, rc, c.RC)
		}
	}
	if nonEmpty == 0 {
		t.Fatalf("清单 %d 条里没有一条带非空期望 stdout ⇒ 样本退化（全是空件对空件）", len(cases))
	}
}

// TestGnrDryStepCliFormFallback —— 2026-10-07 检查点4：步骤表直调 py 改走 CLI 形
// `zerg gate check <键>` ⇒ 门76 面② 的干跑判据解析器须按**键名**落到已搬 Go 的进程内判据件
// （✗ 不因行里没有 `.py` 落点而「判不了」= fail-closed）。★ 成对负控：键名不认 + 行里无 `.py` ⇒ fail-closed。
// ★ 哑化负控：抽掉 `gnrLoadDryJudge` 里的 CLI 分支 ⇒ 本用例第①格 FAIL（带行号）。
func TestGnrDryStepCliFormFallback(t *testing.T) {
	key := "check-" + "dry" + "run" + "-semantics" // 拼串构造（✗ 不落连续令牌字面 · 门⑩ 自扫面）
	tok := "dry" + "run"
	mk := func(root, rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	build := func(cliKey string) string {
		root := t.TempDir()
		mk(root, "core/probe.go", "// "+tok+" site\npackage x\n")
		mk(root, "scripts/gates/precommit-gates.sh",
			"#!/usr/bin/env bash\n"+
				"add_step \"gates\" tri \"门⑩ 干跑：一套语义\" \"${REPO_ROOT}\" \"zerg gate check "+cliKey+"\"\n")
		mk(root, "core/internal/contract/"+tok+"-semantics.json",
			"{\"件\": [{\"file\": \"core/probe.go\"}, {\"file\": \"scripts/gates/precommit-gates.sh\"}]}")
		return root
	}
	// ① CLI 形键名认（行里无 `.py`）⇒ 落到进程内判据，取到命中集与登记集。
	d := gnrLoadDryJudge(build(key))
	if d.problem != "" {
		t.Fatalf("CLI 形干跑步该按键名落到进程内判据（✗ 判不了）：%q", d.problem)
	}
	if !d.hitsOK || !d.regOK {
		t.Fatalf("CLI 形该取到命中集与登记集：hitsOK=%v regOK=%v", d.hitsOK, d.regOK)
	}
	// ② 负控：键名不认 + 行里无 `.py` ⇒ fail-closed（不给结论 · ✗ 静默绿）。
	d2 := gnrLoadDryJudge(build("check-unknown-xyz"))
	if d2.problem == "" {
		t.Fatal("键名不认 + 无 .py ⇒ 该 fail-closed（✗ 静默绿）")
	}
}

// ═════════════════════════════════════════════════════════════════════════════
// ③ 根定位（与 py `__file__` 同语义 · 与 cwd 无关）＋ ④ help 跨语言逐字对拍机械拦阻
//    —— 对应主件件头 (a) 与未覆盖面①②。✗ 禁恒绿：以下每一格都配了成对负控。
//
// 退路声明（④ · 取舍照实写）：主路 = **运行时逐字对拍**（现跑 `/usr/bin/python3 <py 件> -h`，
// 本仓测试环境恒有该解释器 —— 多个既有测件已依赖它）。若某机无 python3 ⇒ 退路 = **钉住 py 正文
// sha256**（`gnrHelpPySha256` ⇔ `gnrHelpGoSha256` 互等断言）：仍能抳住「Go 副本漂了」，
// 但「py 正文漂了而钉子没跟着刷」需靠**重生成正门**刷（`GNR_REGEN_HELP_SHA=1 go test …`）才可见。
// 该退路必红条件：Go 帮助面字节/sha 一变、或两常量被改成不等 ⇒ 当场红。
// ═════════════════════════════════════════════════════════════════════════════

// gnrTSha256 —— 帮助面指纹（本测件内唯一）。
func gnrTSha256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// gnrTRootMarkerFixture —— 造一棵「像仓根」的夹具（只放本件认根用的两处标记）。
func gnrTRootMarkerFixture(t *testing.T) string {
	t.Helper()
	fx := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fx, "scripts", "gates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fx, gnrStepsRel), []byte("# 夹具步表（只作仓根标记）\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fx
}

// gnrRepoRootForTest —— 与本件源码同栖的仓根（独立于 gnrDefaultRoot 的推导 · 供期望值用）。
func gnrRepoRootForTest(t *testing.T) string {
	t.Helper()
	_, f, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller 不可用")
	}
	d := filepath.Dir(f)
	for i := 0; i < 12; i++ {
		if gnrIsRootDir(d) {
			return d
		}
		p := filepath.Dir(d)
		if p == d {
			break
		}
		d = p
	}
	t.Fatalf("从 %s 上溯找不到仓根标记", f)
	return ""
}

// TestGnrRootMappingParity —— ③「两边文件住不同深度」的映射现读对拍：
//
//	py  REPO = dirname^3(<root>/scripts/gates/<件>.py) == <root>
//	Go  gnrRootFromExe(<root>/bin/<名>)                == <root>（上溯两级）
//
// ★ 成对负控：无仓根标记的临时目录**不得**被认成仓根（测试二进制住临时目录时的防误判）。
func TestGnrRootMappingParity(t *testing.T) {
	fx := gnrTRootMarkerFixture(t)

	pyRoot := filepath.Dir(filepath.Dir(filepath.Dir(
		filepath.Join(fx, "scripts", "gates", "check-newfile-registry.py"))))
	if pyRoot != fx {
		t.Fatalf("py 映射不符：dirname^3 = %s 期望 %s", pyRoot, fx)
	}
	goRoot, ok := gnrRootFromExe(filepath.Join(fx, "bin", "zerg"))
	if !ok || goRoot != fx {
		t.Fatalf("go 映射不符：gnrRootFromExe(%s) = (%q,%v) 期望 (%s,true)",
			filepath.Join(fx, "bin", "zerg"), goRoot, ok, fx)
	}
	if goRoot != pyRoot {
		t.Fatalf("两侧根定位语义不同：go=%s py=%s", goRoot, pyRoot)
	}

	// 负控（防误判）：临时目录（无标记）⇒ ok=false
	if r, ok := gnrRootFromExe(filepath.Join(t.TempDir(), "bin", "zerg.test")); ok {
		t.Fatalf("负控失败：无仓根标记的临时目录被认成仓根 %s", r)
	}
	// 正控对照：同一「空目录」补上标记后转 ok ⇒ 判的是「标记」而非「路径形态」（负控有牙）
	bare := t.TempDir()
	if r, ok := gnrRootFromExe(filepath.Join(bare, "bin", "zerg")); ok {
		t.Fatalf("正控前：空目录竟被判成仓根 %s", r)
	}
	if err := os.MkdirAll(filepath.Join(bare, "scripts", "gates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bare, gnrStepsRel), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, ok := gnrRootFromExe(filepath.Join(bare, "bin", "zerg")); !ok || r != bare {
		t.Fatalf("正控失败：补上标记后应判为仓根 %s，得 (%q,%v)", bare, r, ok)
	}
}

// TestGnrCwdProbe —— 子进程探针：由 TestGnrDefaultRootIndependentOfCwd 以 `-test.run` 起，
// cwd 由父进程设成不同目录 ⇒ 即「在非仓根 cwd 下跑 Go 入口」。直接把入口三面写到真实
// stdout/stderr 并以入口退码退出（✗ 不经 testing 缓冲 ⇒ 子进程读数 = 入口读数 · 不受 -test.v 噪声干扰）。
func TestGnrCwdProbe(t *testing.T) {
	if os.Getenv("GNR_CWD_PROBE") != "1" {
		t.Skip("仅由 TestGnrDefaultRootIndependentOfCwd 以子进程方式起（GNR_CWD_PROBE=1）")
	}
	rc := checkNewfileRegistryGateMain(os.Stdout, os.Stderr,
		[]string{"--dump-baseline", os.Getenv("GNR_CWD_DUMP")})
	os.Exit(rc)
}

// TestGnrDefaultRootIndependentOfCwd —— ③ 的验收负控：同一 Go 入口在「非仓根 cwd」与「仓根 cwd」下，
// stdout / stderr / rc 三面**逐字相同**（同一条命令在任何目录同结果）；py 侧同格对照 + Go↔py 逐字。
// 三档 cwd：临时目录（非仓根）· 仓根 · 仓根子目录 core/。
func TestGnrDefaultRootIndependentOfCwd(t *testing.T) {
	wantRoot := gnrRepoRootForTest(t)
	if got := gnrDefaultRoot(); got != wantRoot {
		t.Fatalf("默认根 = %q，期望仓根 %q", got, wantRoot)
	}
	if !gnrIsRootDir(gnrDefaultRoot()) {
		t.Fatalf("默认根 %q 非仓根", gnrDefaultRoot())
	}
	// ★ 退役稳态（B轨 · 2026-10-07）：只硬要求 Go 半在盘；同族 py（gnrSelfRel）是退役候选 ⇒
	//   在盘时顺带核一次、✗ 不在盘不 fail（退役态合法 · 件退役后本件照常出结论）。
	for _, rel := range []string{"core/cmd/zerg/check_newfile_registry.go"} {
		if _, err := os.Stat(filepath.Join(wantRoot, rel)); err != nil {
			t.Fatalf("仓根 %s 下缺 %s：%v", wantRoot, rel, err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(t.TempDir(), "probe-base.tsv")
	runGo := func(dir string) (int, string, string) {
		t.Helper()
		cmd := exec.Command(exe, "-test.run", "^TestGnrCwdProbe$")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GNR_CWD_PROBE=1", "GNR_CWD_DUMP="+dump)
		var ob, eb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &ob, &eb
		err := cmd.Run()
		rc := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				rc = ee.ExitCode()
			} else {
				t.Fatalf("探针起不来 @%s：%v", dir, err)
			}
		}
		return rc, ob.String(), eb.String()
	}
	nonRoot := t.TempDir()
	rcA, outA, errA := runGo(nonRoot)
	rcB, outB, errB := runGo(wantRoot)
	rcC, outC, errC := runGo(filepath.Join(wantRoot, "core"))
	if outA != outB || errA != errB || rcA != rcB {
		t.Fatalf("非仓根 cwd 与仓根 cwd 结果不一致：\n[cwd=%s] rc=%d\n--stdout--\n%s\n--stderr--\n%s\n[cwd=%s] rc=%d\n--stdout--\n%s\n--stderr--\n%s",
			nonRoot, rcA, outA, errA, wantRoot, rcB, outB, errB)
	}
	if outA != outC || errA != errC || rcA != rcC {
		t.Fatalf("core/ cwd 与临时 cwd 结果不一致：rcA=%d rcC=%d", rcA, rcC)
	}
	// 该档真跑在仓根上（非「扫面不在盘」的 rc=2）⇒ 证上面三面同的是**真读数**
	if rcA != 0 || !strings.Contains(outA, "冻结基线生成档") {
		t.Fatalf("探针未在仓根上真跑：rc=%d stdout=%s stderr=%s", rcA, outA, errA)
	}

	// ── py 侧同格对照：py 默认根 = `__file__` 推导 ⇒ 异 cwd 同结果（并顺带与 Go 逐字比）──
	pyExe := gnrTHelpPython()
	if pyExe == "" {
		// ★ 空绿治理（2026-10-26）：无 python3 时若只 Logf+return，用例打 PASS 而断言从未执行。
		// 改 Skipf ⇒ 读数诚实（Go 侧三档已证，未放松）。
		t.Skipf("无 /usr/bin/python3 ⇒ py 侧同格对照跳过（Go 侧三档已证）")
		return
	}
	pyFile := filepath.Join(wantRoot, gnrSelfRel)
	if _, err := os.Stat(pyFile); err != nil {
		// ★ 退役态（B轨 · 2026-10-07）：同族 py 退役（不在盘）⇒ py 侧同格对照不适用；Go 侧三档已证 ⇒
		//   ✗ 不 fail（件退役后本件照常出结论，✗ 不得 fail-closed）。
		// ★ 空绿治理（2026-10-26）：退役态若只 Logf+return，用例打 PASS 而断言从未执行。
		// 改 Skipf ⇒ 读数诚实（Go 侧三档已证，未放松）。
		t.Skipf("同族 py 退役（不在盘）⇒ py 侧同格对照跳过：%s", pyFile)
		return
	}
	runPy := func(dir string) (int, string, string) {
		t.Helper()
		cmd := exec.Command(pyExe, pyFile, "--dump-baseline", dump)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "COLUMNS=80")
		var ob, eb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &ob, &eb
		err := cmd.Run()
		rc := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				rc = ee.ExitCode()
			} else {
				t.Fatalf("py 起不来 @%s：%v", dir, err)
			}
		}
		return rc, ob.String(), eb.String()
	}
	prcA, poutA, perrA := runPy(nonRoot)
	prcB, poutB, perrB := runPy(wantRoot)
	if poutA != poutB || perrA != perrB || prcA != prcB {
		t.Fatalf("py 异 cwd 结果不一致：rcA=%d rcB=%d outA=%q outB=%q", prcA, prcB, poutA, poutB)
	}
	// Go ↔ py 逐字（同一 cwd=仓根 · 默认根两侧同为仓根）
	if outB != poutB || errB != perrB || rcB != prcB {
		t.Fatalf("Go↔py 默认根读数不同：\n-- go rc=%d --\n%s\nstderr=%q\n-- py rc=%d --\n%s\nstderr=%q",
			rcB, outB, errB, prcB, poutB, perrB)
	}
}

// gnrTHelpPython —— 钉死的 py 解释器（GAP-20261001-61：✗ 不用 PATH 上的 python3）；
// 无 /usr/bin/python3 ⇒ 返回空串（走钉 sha256 的退路）。
func gnrTHelpPython() string {
	p := "/usr/bin/python3"
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// gnrTRunPyHelp —— 现跑 py 件某档（COLUMNS=80 钉住折行），返回 rc/stdout/stderr 三面。
func gnrTRunPyHelp(t *testing.T, pyExe, pyFile string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(pyExe, append([]string{pyFile}, args...)...)
	cmd.Env = append(os.Environ(), "COLUMNS=80")
	var ob, eb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &ob, &eb
	err := cmd.Run()
	rc := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			rc = ee.ExitCode()
		} else {
			t.Fatalf("py 起不来：%v", err)
		}
	}
	return rc, ob.String(), eb.String()
}

// gnrHelpGoSha256 = sha256(gnrHelp) —— Go 现行帮助面正文（COLUMNS=80 · 见 gnrHelpBytes）。
const gnrHelpGoSha256 = "f638023e6f41b4d8e3b680c32d9f2d809ef8849dd816a769a5a83cf6bb2c199c"

// gnrHelpPySha256 = 同一正文 —— py 原件 `COLUMNS=80 /usr/bin/python3 <py 件> -h` 的 stdout 全串。
// ★ 机械拦阻的核心：两者不等即红（py 正文一改 / Go 副本一改，都当场点名）。
// 重生成正门（现读打印两值 · 不落任何件）：
//
//	GNR_REGEN_HELP_SHA=1 go test ./cmd/zerg -run '^TestGnrHelpParityWithPy$' -v
const gnrHelpPySha256 = "f638023e6f41b4d8e3b680c32d9f2d809ef8849dd816a769a5a83cf6bb2c199c"

// gnrHelpBytes —— 帮助面正文字节数（2420 · 与 COLUMNS=80 的 py 现跑一致）。
const gnrHelpBytes = 2420

// TestGnrHelpParityWithPy —— ④ 机械拦阻：Go 的 help 输出 == py 的 --help 输出（stdout+stderr+rc 三面）。
//
//	① Go 侧三面 + 字节数 + sha256（钉 gnrHelpGoSha256）；
//	② 两个 sha256 常量必须互等（py 面漂了而 Go 没跟 ⇒ 必红）；
//	③ py 在场：现跑 `-h` / `--help` / `--zzz`，与 Go 逐字节对拍；
//	④ py 缺席：退路 = 只校验①（并在日志声明）。
func TestGnrHelpParityWithPy(t *testing.T) {
	// ── ① Go 侧三面（-h 与 --help 同文）──────────────────────────────
	goOut := map[string]string{}
	for _, flag := range []string{"-h", "--help"} {
		rc, out, errs := gnrRunT(t, flag)
		if rc != 0 || errs != "" {
			t.Fatalf("Go %s：rc=%d stderr=%q 期望 rc=0/空", flag, rc, errs)
		}
		if len(out) != gnrHelpBytes {
			t.Fatalf("Go %s 字节数 = %d 期望 %d ⇒ Go 帮助面已漂", flag, len(out), gnrHelpBytes)
		}
		if got := gnrTSha256(out); got != gnrHelpGoSha256 {
			t.Fatalf("Go %s 帮助面 sha256 = %s 期望 %s ⇒ Go 侧副本已漂（改 gnrHelp 后须同批刷新本常量）", flag, got, gnrHelpGoSha256)
		}
		goOut[flag] = out
	}
	if goOut["-h"] != goOut["--help"] {
		t.Fatalf("-h 与 --help 输出不同（argparse 两侧应同文）")
	}
	// ── ② 两常量互等（py 正文漂了却没跟 Go ⇒ 必红）─────────────────────
	if gnrHelpGoSha256 != gnrHelpPySha256 {
		t.Fatalf("Go 帮助面 sha256 ≠ 钉住的 py 帮助面 sha256 ⇒ py 正文已改而 Go 副本未同批跟：go=%s py=%s",
			gnrHelpGoSha256, gnrHelpPySha256)
	}

	// ── 重生成正门（现读打印 · 不落件）──────────────────────────────────
	if os.Getenv("GNR_REGEN_HELP_SHA") == "1" {
		pyExe := gnrTHelpPython()
		if pyExe == "" {
			t.Fatalf("无 /usr/bin/python3 ⇒ 无 py 侧现读值可回填")
		}
		pyFile := filepath.Join(gnrRepoRootForTest(t), gnrSelfRel)
		_, out, _ := gnrTRunPyHelp(t, pyExe, pyFile, "-h")
		fmt.Printf("GNR_HELP_REGEN go_sha256=%s py_sha256=%s bytes=%d\n", gnrHelpGoSha256, gnrTSha256(out), len(out))
		return
	}

	// ── ③ py 在场：现跑三面逐字对拍 ─────────────────────────────────────
	pyExe := gnrTHelpPython()
	if pyExe == "" {
		// ★ 空绿治理（2026-11-05）：原为 Logf+return ⇒ 对侧取不到却打 PASS。
		// 无 py 解释器 ⇒ 逐字对拍这一格**前提不存在**，改 Skipf（Go 侧 sha/字节已真比过，未放松）。
		t.Skipf("前提不存在：无 /usr/bin/python3 ⇒ py 侧三面现跑取不到（Go 侧 sha256/字节数已真比）")
	}
	pyFile := filepath.Join(gnrRepoRootForTest(t), gnrSelfRel)
	gnrHelpParityOrRetired(t, pyExe, pyFile)
}

// TestGnrHelpRetiredNoPy —— 退役态（B轨 · 2026-10-07）：同族 py 原件**不在盘** ⇒ 帮助面只走 Go 侧 +
// 钉 sha256（✗ 不得 fail-closed / t.Fatalf）。本件（Go 半）不读该 py ⇒ 退役不改 Go 侧结论。
// ★ 哑化负控：把 `gnrHelpParityOrRetired` 退役分支改成 `t.Fatalf("py 件不在盘")` ⇒ 本用例红（带行号）。
func TestGnrHelpRetiredNoPy(t *testing.T) {
	gnrHelpParityOrRetired(t, gnrTHelpPython(), filepath.Join(t.TempDir(), "no-such-check-newfile-registry.py"))
}

// gnrHelpParityOrRetired —— pyExe 空 ⇒ 只走钉 sha256；py 原件**不在盘（退役）** ⇒ 跳过 py 侧逐字对拍
// （Go 侧 sha256/字节数已由调用方钉过）；在盘 ⇒ 三面逐字对拍。
func gnrHelpParityOrRetired(t *testing.T, pyExe, pyFile string) {
	t.Helper()
	if pyExe == "" {
		// ★ 空绿治理（2026-10-26）：无 python3 时若只 Logf+return，用例打 PASS 而断言从未执行。
		// 改 Skipf ⇒ 读数诚实（Go 侧 sha256/字节数仍由调用方钉住，未放松）。
		t.Skipf("无 /usr/bin/python3 ⇒ 只走钉 sha256 的退路（py 正文漂移需靠重生成正门刷 gnrHelpPySha256 才可见）")
		return
	}
	if _, err := os.Stat(pyFile); err != nil {
		// ★ 退役态：同族 py 退役（不在盘）⇒ py 侧逐字对拍不适用；Go 侧 sha256/字节数已由调用方钉住 ⇒ ✗ 不 fail。
		// ★ 空绿治理（2026-10-26）：退役态若只 Logf+return，用例会打 PASS 而断言从未执行。
		// 改 Skipf ⇒ 读数诚实（Go 侧 sha256/字节数仍由调用方钉住，未放松）。
		t.Skipf("同族 py 退役（不在盘）⇒ py 侧帮助面逐字对拍不适用：%s", pyFile)
	}
	for _, flag := range []string{"-h", "--help"} {
		prc, pout, perr := gnrTRunPyHelp(t, pyExe, pyFile, flag)
		if prc != 0 || perr != "" {
			t.Fatalf("py %s：rc=%d stderr=%q 期望 rc=0/空", flag, prc, perr)
		}
		if got := gnrTSha256(pout); got != gnrHelpPySha256 {
			t.Fatalf("py %s 帮助面 sha256 = %s ≠ 钉住的 %s ⇒ py 正文已改：把 gnrHelp 改成现读正文并同批刷新本常量", flag, got, gnrHelpPySha256)
		}
		rc, gout, gerr := gnrRunT(t, flag)
		if pout != gout || perr != gerr || prc != rc {
			t.Fatalf("help 逐字对拍失败（%s）：\n-- go rc=%d --\n%s\nstderr=%q\n-- py rc=%d --\n%s\nstderr=%q",
				flag, rc, gout, gerr, prc, pout, perr)
		}
	}
	// 帮助面家族第三格（未知旗标 usage 正文 · 逐字保留）：stderr + rc
	prc, pout, perr := gnrTRunPyHelp(t, pyExe, pyFile, "--zzz")
	rc, gout, gerr := gnrRunT(t, "--zzz")
	if pout != gout || perr != gerr || prc != rc {
		t.Fatalf("未知旗标 usage 对拍失败：\n-- go rc=%d out=%q err=%q\n-- py rc=%d out=%q err=%q",
			rc, gout, gerr, prc, pout, perr)
	}
}

// ═════════════════════════════════════════════════════════════════════════════
// ═════════════════════════════════════════════════════════════════════════════
// ④″ py 金样对拍 —— 「Go 副本 vs py 正文」在 py 退役后仍逐行可判（2026-11-06）
//
// 实测事实（非推测）：py 原件 `scripts/gates/check-newfile-registry.py` 已于 e5b151aa1
// 「M2 退役检查点」摘除 ⇒ **不在盘**，`TestGnrHelpParityWithPy` 的 py 侧因此只剩 SKIP；
// `TestGnrHelpVerbatimVsRetiredPyBaseline` 靠 `git show e5b151aa1^:<py>` 取回原件，但**无历史/无 python3
// 的机器上它只能 SKIP** ⇒ 该格恒跑：正文另有在仓载体（金样），无 git 历史也照样对拍。
// 取它在 e5b151aa1^ 的最后一版（1856 行 · 未删 py 源语义）真跑
// `COLUMNS=80 /usr/bin/python3 <py 件> -h` ⇒ stdout **2397 B · sha256 e6b04dba…**
// 该 stdout 原样钉进 `testdata/gnr_help_retired_py.txt`（金样）⇒ py 正文不再随退役蒸发。
//
// 实测差异：Go 现行 `-h` 与金样**恰好差 1 行**——py「需人签」→ Go「仅需 `--yes`（无批准件）」。
// 该行是 py 退役**之后**的审批模型变更（面④ 写入口 `zerg script inventory sync` 只需 `--yes`，
// 见 check_newfile_registry.go 面④ 两处逐字「仅需 `--yes`（无批准件）」）⇒ **有意变更，不是陈旧副本**，
// 故不反向改回「需人签」（那会让帮助面对用户撒谎）。此处把它写成**具名白名单**（整行逐字钉住）：
// 白名单长度 > 1 ⇒ 当场红（✗ 不允许例外长大）；其余任何一行不同 ⇒ FAIL 并打 diff 首 20 行。
//
// py 若回到盘上 ⇒ 先比 py ⇄ 金样（金样不得陈旧冒充权威）。
// ═════════════════════════════════════════════════════════════════════════════

// 金样与 `TestGnrHelpVerbatimVsRetiredPyBaseline`（git 取回 py 现跑）是**同一枚正文**：
// 字节/sha 只认那一格已有的 `gnrHelpPyBaselineHelp{Bytes,Sha256}`（✗ 不另立一套字面量 ⇒ 两套即两套漂移面）。
const gnrHelpGoldenRel = "testdata/gnr_help_retired_py.txt"

// gnrHelpKnownDeltas —— 「金样行 → Go 行」的有意差异白名单（每格整行逐字钉住 · 只准 1 条）。
var gnrHelpKnownDeltas = []struct{ py, goLine string }{{
	py:     "                        面④ 仓外台账 tsv（不给 ⇒ 面④ 判不了 · 需人签）",
	goLine: "                        面④ 仓外台账 tsv（不给 ⇒ 面④ 判不了 · 仅需 `--yes`（无批准件））",
}}

// gnrLineDiff —— 行级 LCS 差异：removed = 金样有而 Go 无；added = Go 有而金样无（各按出现序）。
func gnrLineDiff(golden, goLines []string) (removed, added []string) {
	n, m := len(golden), len(goLines)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case golden[i] == goLines[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case golden[i] == goLines[j]:
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			removed = append(removed, golden[i])
			i++
		default:
			added = append(added, goLines[j])
			j++
		}
	}
	removed = append(removed, golden[i:]...)
	added = append(added, goLines[j:]...)
	return removed, added
}

// gnrDiffHead —— 差异首 n 行（`- py` / `+ go`），供失败信息点名。
func gnrDiffHead(removed, added []string, n int) string {
	var b strings.Builder
	emit := 0
	for _, l := range removed {
		if emit >= n {
			fmt.Fprintf(&b, "… 余 %d 行未列（diff 只打首 %d 行）\n", len(removed)+len(added)-n, n)
			return b.String()
		}
		fmt.Fprintf(&b, "- %s\n", l)
		emit++
	}
	for _, l := range added {
		if emit >= n {
			fmt.Fprintf(&b, "… 余 %d 行未列（diff 只打首 %d 行）\n", len(removed)+len(added)-n, n)
			return b.String()
		}
		fmt.Fprintf(&b, "+ %s\n", l)
		emit++
	}
	return b.String()
}

// TestGnrHelpVsRetiredPyGolden —— 与 py 正文逐行对拍（py 退役 ⇒ 对侧换成仓内金样，✗ 不因此变空绿）。
//
//	① 金样自校验：字节 2397 · sha256 e6b04dba…（金样被手改 ⇒ 红）；
//	② py 回到盘上 ⇒ py 现跑 ⇄ 金样逐字（金样陈旧 ⇒ 红）；
//	③ Go `-h` ⇄ 金样：差异集必须**恰好**等于 gnrHelpKnownDeltas 那一条（其余漂移 ⇒ 红 + diff 首 20 行）。
func TestGnrHelpVsRetiredPyGolden(t *testing.T) {
	goldenB, err := os.ReadFile(gnrHelpGoldenRel)
	if err != nil {
		t.Fatalf("读金样 %s 失败：%v（它是 py 正文的唯一在仓载体 · ✗ 不许缺）", gnrHelpGoldenRel, err)
	}
	if len(goldenB) != gnrHelpPyBaselineHelpBytes || gnrTSha256(string(goldenB)) != gnrHelpPyBaselineHelpSha256 {
		t.Fatalf("金样自校验失败：bytes=%d 期望 %d · sha256=%s 期望 %s ⇒ 金样被改（刷新须真跑 py 现读）",
			len(goldenB), gnrHelpPyBaselineHelpBytes, gnrTSha256(string(goldenB)), gnrHelpPyBaselineHelpSha256)
	}
	goldenUp := strings.Split(strings.TrimSuffix(string(goldenB), "\n"), "\n")

	// ② py 回到盘上：金样 ⇄ py 现跑必须逐字（✗ 陈旧金样冒充权威）
	if pyExe := gnrTHelpPython(); pyExe != "" {
		pyFile := filepath.Join(gnrRepoRootForTest(t), gnrSelfRel)
		if _, statErr := os.Stat(pyFile); statErr == nil {
			prc, pout, perr := gnrTRunPyHelp(t, pyExe, pyFile, "-h")
			if prc != 0 || perr != "" {
				t.Fatalf("py -h：rc=%d stderr=%q 期望 rc=0/空", prc, perr)
			}
			if pout != string(goldenB) {
				r, a := gnrLineDiff(goldenUp, strings.Split(strings.TrimSuffix(pout, "\n"), "\n"))
				t.Fatalf("py 已回到盘上且正文 ≠ 金样 ⇒ 金样陈旧（py 一改，金样必须同批刷）：\n%s", gnrDiffHead(r, a, 20))
			}
		}
	}

	// ③ Go 现行 -h ⇄ 金样
	rc, goOut, goErr := gnrRunT(t, "-h")
	if rc != 0 || goErr != "" {
		t.Fatalf("Go -h：rc=%d stderr=%q 期望 rc=0/空", rc, goErr)
	}
	removed, added := gnrLineDiff(goldenUp, strings.Split(strings.TrimSuffix(goOut, "\n"), "\n"))
	if len(gnrHelpKnownDeltas) != 1 {
		t.Fatalf("有意差异白名单必须恰好 1 条（现有 %d 条）⇒ ✗ 让例外长大", len(gnrHelpKnownDeltas))
	}
	want := gnrHelpKnownDeltas[0]
	if len(removed) != 1 || len(added) != 1 || removed[0] != want.py || added[0] != want.goLine {
		t.Fatalf("Go 帮助面 ⇄ py 金样差异 ≠ 唯一白名单那条（removed=%d added=%d）⇒ Go 副本已漂或白名单陈旧：\n%s",
			len(removed), len(added), gnrDiffHead(removed, added, 20))
	}
}

// ④′ 帮助面 ⇄ 解析器 ⇄ 现跑行为 —— 三源往返对拍（空转治理 · 2026-11-05）
//
// 为什么另起一格：`TestGnrHelpParityWithPy` 的对侧是**退役 py 件**（不在盘）⇒ 现只剩 SKIP；
// 而 `gnrHelpGoSha256 == gnrHelpPySha256` 是两个同值字面量自比（恒真 · 证不了 py 语义）。
// 于是「help 声明了哪些旗标」与「入口到底认哪些旗标」这两件事**从没被比过**：
// 把解析器里一条 `case a == "--x"` 删掉，整族用例照绿（-overlay 实测 · 见任务交付）。
// 本格把三侧接上，任一侧取不到即 Fatal（✗ 不 Skip、✗ 不空比）：
//
//	A 面（人读面）：现跑 `-h` 的 stdout —— 用户真正看到的帮助正文
//	B 面（源码面）：go/ast 解析 check_newfile_registry.go 入口 argv switch 的 case 条件
//	C 面（行为面）：黑盒探针 —— 每旗标配一个**必然未识别**的哨兵，未识别列表必须**恰好**只有哨兵
//	                （旗标若不被解析器认，它自己也会被列进去 ⇒ 当场点名）
//
// 断言：① 样本下界 |A|、|B| ≥ 12 且各含 ≥3 吃值 / ≥3 裸旗标（防「两侧都空也相等」）；
//      ② A ⇄ B 双向（名字集 + 是否吃值）；
//      ③ C 覆盖 A 全员并逐条认（含 `--x=V` 形与「缺值必点名」两格 · 证明值真被读）；
//      ④ 负控：帮助正文删一条 ⇒ 比较器必点名；合成源码多一条幽灵 ⇒ 必点名。
// ═════════════════════════════════════════════════════════════════════════════

// gnrFlagSpec —— 单条旗标声明（名字 + 是否吃一个值）。
type gnrFlagSpec struct {
	Name       string
	TakesValue bool
}

// gnrIsMetavar —— argparse 元变量形态（首字母大写 · 其余大写/数字/下划线）。
func gnrIsMetavar(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		ok := (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
		if !ok {
			return false
		}
		if i == 0 && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// gnrHelpFlagSpecs —— A 面：从现读帮助正文的 `optional arguments:` 段抽旗标表。
// 取不到（段不在 / 一行两义 / 0 条）⇒ 返回 error（调用方 Fatal · ✗ 空集当相等）。
func gnrHelpFlagSpecs(helpText string) (map[string]gnrFlagSpec, error) {
	out := map[string]gnrFlagSpec{}
	inSec := false
	for i, line := range strings.Split(helpText, "\n") {
		tr := strings.TrimSpace(line)
		if tr == "optional arguments:" {
			inSec = true
			continue
		}
		if !inSec || tr == "" {
			continue
		}
		// 只认 2 格缩进的「旗标声明行」；24 格缩进的折行说明、usage 折算行一律不看
		if len(line)-len(strings.TrimLeft(line, " ")) != 2 {
			continue
		}
		t := strings.TrimLeft(line, " ")
		if strings.HasPrefix(t, "-h,") {
			t = strings.TrimSpace(strings.TrimPrefix(t, "-h,"))
		}
		if !strings.HasPrefix(t, "--") {
			continue
		}
		name := strings.Fields(t)[0]
		rest := strings.TrimPrefix(t, name)
		var takes bool
		if strings.HasPrefix(rest, "  ") {
			takes = false // 两格以上 ⇒ 后面直接是说明文字
		} else {
			fs := strings.Fields(rest)
			if len(fs) == 0 || !gnrIsMetavar(fs[0]) {
				return nil, fmt.Errorf("帮助面第 %d 行 %q：旗标 %s 后既无两格分隔也无大写元变量 ⇒ arity 取不到", i+1, line, name)
			}
			takes = true
		}
		if prev, dup := out[name]; dup && prev.TakesValue != takes {
			return nil, fmt.Errorf("帮助面第 %d 行：旗标 %s 的 arity 前后矛盾", i+1, name)
		}
		out[name] = gnrFlagSpec{Name: name, TakesValue: takes}
	}
	if len(out) == 0 {
		return nil, errors.New("帮助面 optional arguments 段里 0 个旗标 ⇒ 样本为 0")
	}
	return out, nil
}

// gnrFlagNamesInCond —— 从 case 条件表达式里抽旗标名：
//
//	`a == "--x"` ⇒ {--x} · `a == "-h" || a == "--help"` ⇒ {-h, --help}
//	`strings.HasPrefix(a, "--x=")` ⇒ {--x}
func gnrFlagNamesInCond(e ast.Expr) []string {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LOR:
			return append(gnrFlagNamesInCond(x.X), gnrFlagNamesInCond(x.Y)...)
		case token.EQL:
			id, ok1 := x.X.(*ast.Ident)
			lit, ok2 := x.Y.(*ast.BasicLit)
			if ok1 && ok2 && id.Name == "a" && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(s, "-") && s != "-" {
					return []string{s}
				}
			}
		}
	case *ast.CallExpr:
		sel, ok1 := x.Fun.(*ast.SelectorExpr)
		if !ok1 || sel.Sel.Name != "HasPrefix" || len(x.Args) != 2 {
			return nil
		}
		id, ok2 := sel.X.(*ast.Ident)
		lit, ok3 := x.Args[1].(*ast.BasicLit)
		if ok2 && ok3 && id.Name == "strings" && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(s, "--") && strings.HasSuffix(s, "=") {
				return []string{strings.TrimSuffix(s, "=")}
			}
		}
	}
	return nil
}

// gnrCaseCallsNeed —— 该 case 体里是否调了 `need(...)`（⇒ 该旗标吃一个值）。
func gnrCaseCallsNeed(body []ast.Stmt) bool {
	found := false
	for _, st := range body {
		ast.Inspect(st, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "need" {
					found = true
				}
			}
			return true
		})
	}
	return found
}

// gnrParserFlagSpecs —— B 面：从生产源码 AST 抽入口 argv switch 认的旗标表。
// 源码不在 / 解析失败 / 找不到入口 / 找不到 switch / 0 个 case ⇒ error（调用方 Fatal）。
func gnrParserFlagSpecs(srcPath string) (map[string]gnrFlagSpec, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, srcPath, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("go/ast 解析 %s 失败：%w", srcPath, err)
	}
	var fn *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "checkNewfileRegistryGateMain" {
			fn = fd
			break
		}
	}
	if fn == nil {
		return nil, fmt.Errorf("%s 里找不到入口 checkNewfileRegistryGateMain ⇒ 取不到源码面", srcPath)
	}
	var sw *ast.SwitchStmt
	ast.Inspect(fn, func(n ast.Node) bool {
		if s, ok := n.(*ast.SwitchStmt); ok && s.Tag == nil && sw == nil {
			sw = s
		}
		return true
	})
	if sw == nil {
		return nil, errors.New("入口里找不到无标签 switch（argv 解析器形态已变）⇒ 取不到源码面")
	}
	out := map[string]gnrFlagSpec{}
	cases := 0
	for _, st := range sw.Body.List {
		cc, ok := st.(*ast.CaseClause)
		if !ok || cc.List == nil {
			continue
		}
		cases++
		takes := gnrCaseCallsNeed(cc.Body)
		var names []string
		for _, e := range cc.List {
			names = append(names, gnrFlagNamesInCond(e)...)
		}
		for _, nm := range names {
			spec := out[nm]
			spec.Name = nm
			if takes {
				spec.TakesValue = true
			}
			out[nm] = spec
		}
	}
	if cases == 0 {
		return nil, errors.New("argv switch 里 0 个 case ⇒ 样本为 0")
	}
	return out, nil
}

// gnrFlagDiff —— 两侧对差（onlyA = 只在 a 有；arity = 两侧都吃/都不吃不一致）。
func gnrFlagDiff(a, b map[string]gnrFlagSpec) (onlyA, onlyB, arityMismatch []string) {
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			onlyA = append(onlyA, k)
			continue
		}
		if va.TakesValue != vb.TakesValue {
			arityMismatch = append(arityMismatch, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			onlyB = append(onlyB, k)
		}
	}
	sort.Strings(onlyA)
	sort.Strings(onlyB)
	sort.Strings(arityMismatch)
	return
}

// gnrUnrecList —— 从 stderr 取 `unrecognized arguments:` 后的名单（无该行 ⇒ 空串）。
func gnrUnrecList(stderr string) string {
	const mark = "unrecognized arguments: "
	for _, ln := range strings.Split(stderr, "\n") {
		if i := strings.Index(ln, mark); i >= 0 {
			return strings.TrimSpace(ln[i+len(mark):])
		}
	}
	return ""
}

// TestGnrHelpFlagsParityThreeWay —— ④′ 验收（定向：-run '^TestGnrHelpFlagsParityThreeWay$'）。
// ★ 无 Skip 路径：三侧任一取不到 / 样本低于下界 ⇒ Fatal（fail-closed）。
// ★ 哑化负控（本格自带 · 恒跑）：帮助正文删一条 ⇒ 比较器必点名；合成源码多一条幽灵 ⇒ 必点名。
func TestGnrHelpFlagsParityThreeWay(t *testing.T) {
	const minFlags = 12

	// ── A 面：现跑 -h 的 stdout ────────────────────────────────────────────
	rcH, helpText, errH := gnrRunT(t, "-h")
	if rcH != 0 || errH != "" {
		t.Fatalf("A 面取不到：Go -h rc=%d stderr=%q", rcH, errH)
	}
	if strings.TrimSpace(helpText) == "" {
		t.Fatal("A 面取不到：帮助正文为空 ⇒ 空转（✗ 允许空集与空集相等）")
	}
	helpFlags, err := gnrHelpFlagSpecs(helpText)
	if err != nil {
		t.Fatalf("A 面取不到：%v", err)
	}

	// ── B 面：生产源码 AST ────────────────────────────────────────────────
	src := filepath.Join(gnrRepoRootForTest(t), "core", "cmd", "zerg", "check_newfile_registry.go")
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("B 面取不到（生产源码不在盘 · fail-closed）：%v", err)
	}
	parserFlags, err := gnrParserFlagSpecs(src)
	if err != nil {
		t.Fatalf("B 面取不到：%v", err)
	}
	if _, ok := parserFlags["-h"]; !ok {
		t.Fatalf("B 面缺短旗标 -h（解析器已不认 `-h`）")
	}
	delete(parserFlags, "-h") // 短旗标只做上格存在性断言，长旗标集两侧同格比

	// ── ① 样本下界（防「两侧都空也相等」的假绿）────────────────────────────
	countBy := func(m map[string]gnrFlagSpec) (val, bare int) {
		for _, s := range m {
			if s.TakesValue {
				val++
			} else {
				bare++
			}
		}
		return
	}
	av, ab := countBy(helpFlags)
	bv, bb := countBy(parserFlags)
	t.Logf("样本：A(帮助面) 共 %d（吃值 %d / 裸 %d）· B(源码 AST) 共 %d（吃值 %d / 裸 %d）",
		len(helpFlags), av, ab, len(parserFlags), bv, bb)
	if len(helpFlags) < minFlags || len(parserFlags) < minFlags {
		t.Fatalf("样本下界失败：|A|=%d |B|=%d 需各 ≥ %d ⇒ 取到的不是真表（空转）", len(helpFlags), len(parserFlags), minFlags)
	}
	if av < 3 || ab < 3 || bv < 3 || bb < 3 {
		t.Fatalf("非默认值断言失败：两侧须各含 ≥3 吃值且 ≥3 裸旗标（A %d/%d · B %d/%d）⇒ 只取到单一形态，判据无鉴别力", av, ab, bv, bb)
	}

	// ── ② A ⇄ B 双向（名字集 + arity）────────────────────────────────────
	onlyHelp, onlyParser, arityBad := gnrFlagDiff(helpFlags, parserFlags)
	if len(onlyHelp) > 0 {
		t.Fatalf("help ⊆ parser 失败：帮助面声明了但解析器不认 %v（help 写了、跑起来 rc=2）", onlyHelp)
	}
	if len(onlyParser) > 0 {
		t.Fatalf("parser ⊆ help 失败：解析器认了但帮助面无登记 %v（暗中旗标 · 用户看不见）", onlyParser)
	}
	if len(arityBad) > 0 {
		t.Fatalf("arity 对拍失败：以下旗标「帮助面是否带元变量」与「解析器是否 need(值)」不一致 %v", arityBad)
	}

	// ── ③ C 面：黑盒 argv 探针（哨兵法）───────────────────────────────────
	const probeVal = "GNRPROBEVAL"
	const sentinel = "--gnr-unrec-sentinel" // 必然未识别：作「列表只该有它」的刻度
	// 探「两侧并集」：A 面有而编译后的解析器不认 ⇒ 红；B 面（盘上源码）有而编译后的
	// 解析器不认（盘上源码 ≠ 现跑二进制 · 如 -overlay 造出的漂移）⇒ 也当场红。
	union := map[string]gnrFlagSpec{}
	for k, v := range helpFlags {
		union[k] = v
	}
	for k, v := range parserFlags {
		if prev, ok := union[k]; ok {
			v.TakesValue = v.TakesValue || prev.TakesValue
		}
		union[k] = v
	}
	names := make([]string, 0, len(union))
	for k := range union {
		names = append(names, k)
	}
	sort.Strings(names)
	probed := 0
	for _, name := range names {
		spec := union[name]
		if name == "--help" {
			// help 旗标在 unrec 判序**之前**短路 ⇒ 另格：直接现跑，须 rc=0 且出帮助正文
			rc, out, errs := gnrRunT(t, "--help")
			if rc != 0 || out != helpText || errs != "" {
				t.Fatalf("--help 现跑与 -h 不同文：rc=%d stderr=%q", rc, errs)
			}
			probed++
			continue
		}
		argvList := [][]string{{name, probeVal, sentinel}, {name + "=" + probeVal, sentinel}}
		if !spec.TakesValue {
			argvList = [][]string{{name, sentinel}}
		}
		for _, argv := range argvList {
			rc, _, errs := gnrRunT(t, argv...)
			if rc != 2 {
				t.Fatalf("%s：argv=%q 应因哨兵未识别而 rc=2（✗ 执行动作），得 rc=%d stderr=%q", name, argv, rc, errs)
			}
			if got := gnrUnrecList(errs); got != sentinel {
				t.Fatalf("%s：argv=%q 未识别列表 = %q，期望恰好 %q ⇒ 该旗标未被解析器按声明形态（吃值/裸）接受（help 有 / parser 无 或 arity 漂）",
					name, argv, got, sentinel)
			}
		}
		if spec.TakesValue {
			// 缺值必点名 ⇒ 证「值真的从下一格被读走」（非默认分支 · 不是只认个前缀）
			rc, _, errs := gnrRunT(t, name)
			if rc != 2 || !strings.Contains(errs, "argument "+name+": expected one argument") {
				t.Fatalf("%s：缺值应 rc=2 且点名 expected one argument，得 rc=%d stderr=%q", name, rc, errs)
			}
		}
		probed++
	}
	if probed != len(union) || probed < minFlags {
		t.Fatalf("C 面覆盖率不足：探了 %d / 并集 %d（下界 %d）", probed, len(union), minFlags)
	}
	t.Logf("C 面：%d 条旗标逐格现跑认过（含 =形 与 缺值点名）", probed)

	// ── ④ 负控甲：帮助正文删一条 ⇒ 比较器必点名该条 ──────────────────────
	var victim string
	var victimLine string
	for _, ln := range strings.Split(helpText, "\n") {
		tr := strings.TrimSpace(ln)
		if !strings.HasPrefix(tr, "--") || len(ln)-len(strings.TrimLeft(ln, " ")) != 2 {
			continue
		}
		nm := strings.Fields(tr)[0]
		if strings.HasPrefix(strings.TrimPrefix(tr, nm), "  ") { // 只挑单行条目（好删）
			victim, victimLine = nm, ln
			break
		}
	}
	if victim == "" {
		t.Fatal("负控甲构造失败：帮助面找不到单行条目")
	}
	mutated := strings.Replace(helpText, victimLine+"\n", "", 1)
	mutFlags, err := gnrHelpFlagSpecs(mutated)
	if err != nil {
		t.Fatalf("负控甲：删一行后帮助面竟解析失败：%v", err)
	}
	if _, still := mutFlags[victim]; still {
		t.Fatalf("负控甲失败：删掉 %s 行后仍解析出该旗标 ⇒ A 面抽取不是真读正文", victim)
	}
	mOnlyHelp, mOnlyParser, _ := gnrFlagDiff(mutFlags, parserFlags)
	if !gnrHasStr(mOnlyParser, victim) || len(mOnlyHelp) != 0 {
		t.Fatalf("负控甲失败：删 %s 后应只报 parser 独有 [%s]，得 onlyHelp=%v onlyParser=%v",
			victim, victim, mOnlyHelp, mOnlyParser)
	}

	// ── 负控乙：合成源码多一条幽灵 ⇒ AST 侧必点名（证 B 面不是硬编码）─────
	ghostSrc := filepath.Join(t.TempDir(), "ghost_switch.go")
	ghost := "package main\n\nfunc checkNewfileRegistryGateMain(argv []string) int {\n	a := \"\"\n	switch {\n	case a == \"--gnr-ghost-flag\":\n		return 0\n	}\n	return 0\n}\n"
	if err := os.WriteFile(ghostSrc, []byte(ghost), 0o644); err != nil {
		t.Fatal(err)
	}
	ghostFlags, err := gnrParserFlagSpecs(ghostSrc)
	if err != nil {
		t.Fatalf("负控乙：合成源码竟抽不到 ⇒ B 面抽取失效：%v", err)
	}
	gOnlyHelp, gOnlyParser, _ := gnrFlagDiff(helpFlags, ghostFlags)
	if gnrHasStr(gOnlyHelp, "--gnr-ghost-flag") || !gnrHasStr(gOnlyParser, "--gnr-ghost-flag") {
		t.Fatalf("负控乙失败：合成幽灵旗标应只出现在 parser 独有侧，得 onlyHelp=%v onlyParser=%v", gOnlyHelp, gOnlyParser)
	}

	// ── ⑤ fail-closed 自检：三侧取不到 ⇒ 必须 error（✗ 返回空集让其「相等」）─────
	if _, err := gnrParserFlagSpecs(filepath.Join(t.TempDir(), "no-such-src.go")); err == nil {
		t.Fatal("fail-closed 失效：源码不在盘竟返回 nil 错（空集会被当成与另一侧相等）")
	}
	if _, err := gnrHelpFlagSpecs("门76 无旗标段\n"); err == nil {
		t.Fatal("fail-closed 失效：帮助面缺 optional arguments 段竟返回 nil 错")
	}
	if _, err := gnrHelpFlagSpecs(strings.Repeat(" ", 8)); err == nil {
		t.Fatal("fail-closed 失效：空帮助正文竟返回 nil 错")
	}
}

// gnrHasStr —— 小工具（✗ 依赖 map 顺序 · 判据可读）。
func gnrHasStr(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// ═════════════════════════════════════════════════════════════════════════════
// ④″ 内嵌正文 ⇄ **退役 py 原件**（从 git 对象取回的基准）—— 逐字节对拍（B1-1 · 2026-11-05）
//
// 为什么另起一格：`gnrHelpPySha256` 与 `gnrHelpGoSha256` 现为**同值字面量**（互比恒真 · 证不了
// py 语义），而 py 原件已退役（`e5b151aa1` 摘除）⇒「内嵌正文是否等于旧版输出」从没被真比过。
// 本格把基准从 **git 对象**取回（落 t.TempDir · 不写仓、不新造第二份真源）：
//
//	基准出处：`git show e5b151aa1^:scripts/gates/check-newfile-registry.py`
//	          （e5b151aa1 = M2 退役检查点「甲组退役 57 件」那笔；基准 = 它的父提交）
//	基准件 sha256 ：25b3e307cea0451501a8eec9e5617bcc9e9eb925a614433ec486edc7945bb4a5
//	基准 -h stdout：2397 字节 · sha256 e6b04dba6dc821bf1b88d5a12826761319daee59ba57b5860267c9b2f45aed49
//	                （`COLUMNS=80 /usr/bin/python3 … -h` · prog 名用 check-newfile-registry.py ⇒ 折行对齐）
//
// 断言：① 内嵌正文 self-lock（字节数 / sha256 与钉住的常量一致）；
//      ② 取回的件 sha256 必须等于钉住的**基准件** sha256（防认错版本 · 认错即 Fatal）；
//      ③ py 现跑 `-h` 的 sha256 必须等于钉住的**基准输出** sha256；
//      ④ 逐字节对拍：py 输出经**已登记改写处**（下表 · 每条必须恰好命中 1 次）改写后，必须与
//         内嵌正文**完全相同**（任何别的差异 ⇒ Fatal 并打出首个分歧行）；
//      ⑤ 非空证：py 原始输出 ≠ 内嵌正文（否则 ④ 是自比），且基准改一个字节 ⇒ 比较器必判不等。
//
// 基准取不到（无 git / 无 python3 / 对象不在 / 无网络盘）⇒ **Skipf 并给出恢复命令**，
// ✗ 不默默放过、✗ 不拿「两常量相等」充数。
// ═════════════════════════════════════════════════════════════════════════════

// gnrHelpPyBaselineRev —— 基准所在的退役笔（其父提交仍持有 py 原件）。
const gnrHelpPyBaselineRev = "e5b151aa1"

// gnrHelpPyBaselineBlobSha256 —— 该 py 原件的字节指纹（取回来的东西必须正是这一版）。
const gnrHelpPyBaselineBlobSha256 = "25b3e307cea0451501a8eec9e5617bcc9e9eb925a614433ec486edc7945bb4a5"

// gnrHelpPyBaselineHelpSha256 / gnrHelpPyBaselineHelpBytes —— 该原件 `COLUMNS=80 -h` 的 stdout 指纹。
const gnrHelpPyBaselineHelpSha256 = "e6b04dba6dc821bf1b88d5a12826761319daee59ba57b5860267c9b2f45aed49"
const gnrHelpPyBaselineHelpBytes = 2397

// gnrHelpPyDeltas —— 移植时**有意**改的面（非逐字 · 逐条登记，改一处即本表要跟着改）。
//
// 唯一一条：`--inventory` 那行的「写入口」口径。py 原件写「需人签」，而写入口早已是
// `zerg script inventory sync`（危险档 D2 · 只需 `--yes`，无批准件）⇒ Go 侧与本件**报告面 ④
// 那句**同口径改了（两处必须同口径，否则帮助面与报告面自相矛盾）。
// ⇒ 这条差异不是漂移，而是**需要人看过的改写**；compare 时按表抹平，抹平后必须逐字节相同。
var gnrHelpPyDeltas = []struct{ Py, Go, Why string }{
	{
		Py: "                        面④ 仓外台账 tsv（不给 ⇒ 面④ 判不了 · 需人签）",
		Go: "                        面④ 仓外台账 tsv（不给 ⇒ 面④ 判不了 · 仅需 `--yes`（无批准件））",
		Why: "写入口已是 `zerg script inventory sync`（D2 写面 · 只需 --yes）⇒ 与报告面 ④ 同口径改" +
			"（py 的「需人签」已过时）",
	},
}

// gnrHelpAlignPyToGo —— 按已登记改写处把 py 输出抹平成 Go 口径；命中次数不为 1 ⇒ 返回错（fail-closed）。
func gnrHelpAlignPyToGo(pyOut string) (string, error) {
	cur := pyOut
	for i, d := range gnrHelpPyDeltas {
		if n := strings.Count(cur, d.Py); n != 1 {
			return "", fmt.Errorf("已登记改写处 #%d 在 py 输出里命中 %d 次（要恰好 1 次）⇒ 基准或改写处已变", i+1, n)
		}
		cur = strings.Replace(cur, d.Py, d.Go, 1)
	}
	return cur, nil
}

// gnrFirstDiffLine —— 首个分歧行的定位串（✗ 只报「不等」· 不给可核读数）。
func gnrFirstDiffLine(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) && i < len(bl); i++ {
		if al[i] != bl[i] {
			return fmt.Sprintf("第 %d 行\n  py=%q\n  go=%q", i+1, al[i], bl[i])
		}
	}
	return fmt.Sprintf("行数不同：py=%d 行 / go=%d 行", len(al), len(bl))
}

// TestGnrHelpVerbatimVsRetiredPyBaseline —— 内嵌正文 ⇄ 退役 py 原件（git 取回）逐字节对拍。
func TestGnrHelpVerbatimVsRetiredPyBaseline(t *testing.T) {
	// ── ① 内嵌正文 self-lock（与 gnrHelpGoSha256 同源 ⇒ 任何一字符改动当场红）──────────
	if got := len(gnrHelp); got != gnrHelpBytes {
		t.Fatalf("内嵌 gnrHelp 字节数 = %d 期望 %d ⇒ 内嵌正文已漂", got, gnrHelpBytes)
	}
	if got := gnrTSha256(gnrHelp); got != gnrHelpGoSha256 {
		t.Fatalf("内嵌 gnrHelp sha256 = %s 期望 %s ⇒ 内嵌正文已漂", got, gnrHelpGoSha256)
	}

	// ── ② 基准取回（git 对象 · 落 t.TempDir）──────────────────────────────────────
	pyExe := gnrTHelpPython()
	if pyExe == "" {
		t.Skipf("基准对拍不适用：无 /usr/bin/python3 ⇒ py 原件跑不起来（内嵌 sha256/字节数已真比）。"+
			"补法：装好 /usr/bin/python3 后重跑本格；基准件可由 `%s` 取回",
			gnrHelpPyRestoreHint())
	}
	root := gnrRepoRootForTest(t)
	blob, err := gnrHelpGitShow(root, gnrHelpPyBaselineRev+"^", gnrSelfRel)
	if err != nil {
		t.Skipf("基准取不到：`git show %s^:%s` 失败（%v）⇒ 本格无法逐字节对拍（内嵌 sha256/字节数已真比）。"+
			"补法：%s", gnrHelpPyBaselineRev, gnrSelfRel, err, gnrHelpPyRestoreHint())
	}
	// 认错版本比不比对更危险 ⇒ 这里 fail-closed（不是 skip）
	if got := gnrTSha256(string(blob)); got != gnrHelpPyBaselineBlobSha256 {
		t.Fatalf("取回的基准件 sha256 = %s 期望 %s ⇒ 认到的不是钉住的那版 py 原件（基准身份被破）",
			got, gnrHelpPyBaselineBlobSha256)
	}

	// prog 名决定 argparse 的折行宽度 ⇒ 必须以原文件名落盘
	pydir := filepath.Join(t.TempDir(), "scripts", "gates")
	if err := os.MkdirAll(pydir, 0o755); err != nil {
		t.Fatal(err)
	}
	pyFile := filepath.Join(pydir, "check-newfile-registry.py")
	if err := os.WriteFile(pyFile, blob, 0o644); err != nil {
		t.Fatal(err)
	}

	// ── ③ py 现跑 `-h` 三面 + 基准输出指纹 ──────────────────────────────────────
	rc, pyOut, pyErr := gnrTRunPyHelp(t, pyExe, pyFile, "-h")
	if rc != 0 || pyErr != "" {
		t.Fatalf("基准件 -h：rc=%d stderr=%q 期望 rc=0/空（基准件跑不起来 ⇒ 本格读数不可用）", rc, pyErr)
	}
	if got := len(pyOut); got != gnrHelpPyBaselineHelpBytes {
		t.Fatalf("基准件 -h 字节数 = %d 期望 %d ⇒ 基准输出已变（非内嵌侧漂移，先查取回件）",
			got, gnrHelpPyBaselineHelpBytes)
	}
	if got := gnrTSha256(pyOut); got != gnrHelpPyBaselineHelpSha256 {
		t.Fatalf("基准件 -h sha256 = %s 期望 %s ⇒ 基准输出已变（先查取回件/环境 COLUMNS）",
			got, gnrHelpPyBaselineHelpSha256)
	}

	// ── ④ 逐字节对拍（按已登记改写处抹平后必须完全相同）───────────────────────────
	aligned, err := gnrHelpAlignPyToGo(pyOut)
	if err != nil {
		t.Fatalf("%v（漂移方向：内嵌正文或 py 基准被改，逐条核 gnrHelpPyDeltas）", err)
	}
	if aligned != gnrHelp {
		t.Fatalf("内嵌正文 ≠ 退役 py 原件（按 %d 条已登记改写处抹平后仍不同）⇒ 移植非逐字：\n%s",
			len(gnrHelpPyDeltas), gnrFirstDiffLine(aligned, gnrHelp))
	}

	// ── ⑤ 非空证（防「自比恒真」）─────────────────────────────────────────────────
	if pyOut == gnrHelp {
		t.Fatal("py 原始输出与内嵌正文逐字相同 ⇒ ④ 是自比（gnrHelpPyDeltas 应已清空而不是留一条空改写）")
	}
	mutated := strings.Replace(pyOut, "门76 新件登记完整性", "门77 新件登记完整性", 1)
	if mutated == pyOut {
		t.Fatal("非空证造样失败：基准输出里找不到「门76 新件登记完整性」⇒ 比较器无法自证敏感")
	}
	mutAligned, err := gnrHelpAlignPyToGo(mutated)
	if err != nil {
		t.Fatalf("非空证造样后抹平失败：%v", err)
	}
	if mutAligned == gnrHelp {
		t.Fatal("比较器无牙：基准改一个字符后仍判相等 ⇒ ④ 的断言恒真")
	}
}

// gnrHelpGitShow —— 从 git 对象取一份历史件（✗ 不碰工作树 · 不 checkout）。
func gnrHelpGitShow(root, rev, rel string) ([]byte, error) {
	cmd := exec.Command("git", "-C", root, "show", rev+":"+rel)
	var ob, eb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &ob, &eb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%v · stderr=%s", err, strings.TrimSpace(eb.String()))
	}
	return ob.Bytes(), nil
}

// gnrHelpPyRestoreHint —— 基准恢复命令（Skip 时逐字给出 · 让人一眼能补上）。
func gnrHelpPyRestoreHint() string {
	return "git show " + gnrHelpPyBaselineRev + "^:" + gnrSelfRel
}
