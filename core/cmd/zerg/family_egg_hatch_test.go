// family_egg_hatch_test.go —— `egg hatch` 输入判据的**拆句**判据（缺口 `GAP-20261101-03`）。
//
// 治的病：卵名 / 引用者 id / 落点三个**不同**原因，过去挤成一句
// 「卵名 / 引用者 id / 目标路径 三者都不许为空」（那句出自 `eggstore.Expand` 深处，
// `egg hatch` 不给 `--dst` 时就会撞上）⇒ 用户看不出到底缺哪个。
//
// 本件钉三格：
//
//	① 三组「只缺一个」⇒ 恰好一句判词，三句**互不相同**（原因码各异）；
//	② 全缺 ⇒ 三条**全列**（✗ 不「第一个缺的就停」）；
//	③ 真跑 `cmdEggHatch` 的拒面 ⇒ rc=`exitUsage`（2）· 逐行「原因码 · 一句话 · 下一步：zerg …」·
//	   且**不出现**那句合并判词。
package main

import (
	"bytes"
	"strings"
	"testing"
)

// ehRun —— 真跑 `cmdEggHatch`（★ 不碰卵库：三档拒面都在 `eggStoreRoot` 之前返回）。
func ehRun(args []string, kv map[string][]string, dryRun bool) (int, string, string) {
	var out, errb bytes.Buffer
	inv := &invocation{path: []string{"egg", "hatch"}, args: args, kv: kv, dryRun: dryRun}
	rc := cmdEggHatch(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// ehMergedPhrase —— 合并判词的特征串（三组正控里**必须**不出现）。
const ehMergedPhrase = "三者都不许为空"

// TestEggHatchNeeds_EachMissingAlone —— ① 三组「只缺一个」各成一句，且三句互不相同。
func TestEggHatchNeeds_EachMissingAlone(t *testing.T) {
	cases := []struct {
		what                string
		eggName, refID, dst string
		wantCode            string
	}{
		{"只缺卵名", "", "ref-1", "/tmp/out", eggHatchNeedEggName},
		{"只缺引用者 id", "Nemotron.egg", "", "/tmp/out", eggHatchNeedRefID},
		{"只缺落点", "Nemotron.egg", "ref-1", "", eggHatchNeedDst},
	}
	seen := map[string]string{}
	for _, c := range cases {
		need := eggHatchNeeds(c.eggName, c.refID, c.dst)
		if len(need) != 1 {
			t.Fatalf("%s：应恰好一句判词，实际 %d 句（%+v）", c.what, len(need), need)
		}
		n := need[0]
		if n.Code != c.wantCode {
			t.Errorf("%s：原因码 = %q，期望 %q", c.what, n.Code, c.wantCode)
		}
		if strings.TrimSpace(n.What) == "" || strings.TrimSpace(n.Next) == "" {
			t.Errorf("%s：判词两格不许空（一句话 / 下一步）：%+v", c.what, n)
		}
		line := eggHatchNeedLine(n)
		if !strings.HasPrefix(line, c.wantCode+" · ") {
			t.Errorf("%s：判词首格必须是原因码：%q", c.what, line)
		}
		if !strings.Contains(line, " · 下一步："+progName+" egg hatch ") {
			t.Errorf("%s：判词末格必须是**可复制**的命令（%s egg hatch …）：%q", c.what, progName, line)
		}
		if prev, dup := seen[line]; dup {
			t.Fatalf("判词重复：%q 同时出现在「%s」与「%s」", line, prev, c.what)
		}
		seen[line] = c.what
	}
	if len(seen) != 3 {
		t.Fatalf("三组只缺一个应得三句不同判词，实际 %d 句", len(seen))
	}
}

// TestEggHatchNeeds_AllMissingListsThree —— ② 全缺 ⇒ 三条全列、顺序固定（卵名 → 引用者 id → 落点）。
func TestEggHatchNeeds_AllMissingListsThree(t *testing.T) {
	need := eggHatchNeeds("", "", "")
	want := []string{eggHatchNeedEggName, eggHatchNeedRefID, eggHatchNeedDst}
	if len(need) != len(want) {
		t.Fatalf("全缺应列 %d 条，实际 %d 条（%+v）", len(want), len(need), need)
	}
	for i, code := range want {
		if need[i].Code != code {
			t.Errorf("第 %d 条原因码 = %q，期望 %q（顺序 = 依赖顺序）", i+1, need[i].Code, code)
		}
		if strings.TrimSpace(need[i].What) == "" || strings.TrimSpace(need[i].Next) == "" {
			t.Errorf("第 %d 条两格不许空：%+v", i+1, need[i])
		}
	}
	// 三格齐全 ⇒ 零判词（✗ 不许把"不缺"也报成一句）。
	if got := eggHatchNeeds("Nemotron.egg", "ref-1", "/tmp/out"); len(got) != 0 {
		t.Fatalf("三格齐全时应零判词，实际 %+v", got)
	}
}

// TestEggHatchCLI_AllMissing——③ 真跑：无参 ⇒ rc=2 且三条全列。
func TestEggHatchCLI_AllMissing(t *testing.T) {
	rc, _, errb := ehRun(nil, nil, false)
	if rc != exitUsage {
		t.Fatalf("rc = %d，期望 %d（exitUsage）", rc, exitUsage)
	}
	for _, code := range []string{eggHatchNeedEggName, eggHatchNeedRefID, eggHatchNeedDst} {
		if !strings.Contains(errb, code+" · ") {
			t.Errorf("stderr 缺第 %s 条判词：\n%s", code, errb)
		}
	}
	if strings.Contains(errb, ehMergedPhrase) {
		t.Errorf("拒面仍出现合并判词（本缺口要治的正是它）：\n%s", errb)
	}
}

// TestEggHatchCLI_OnlyDstMissing —— ③ 真跑：只给卵件路径（**不给 --dst**）⇒ 只出落点一句。
func TestEggHatchCLI_OnlyDstMissing(t *testing.T) {
	rc, _, errb := ehRun([]string{"Nemotron.egg"}, nil, false)
	if rc != exitUsage {
		t.Fatalf("rc = %d，期望 %d（exitUsage）", rc, exitUsage)
	}
	if !strings.Contains(errb, eggHatchNeedDst+" · ") {
		t.Errorf("stderr 缺落点判词：\n%s", errb)
	}
	for _, other := range []string{eggHatchNeedEggName, eggHatchNeedRefID} {
		if strings.Contains(errb, other+" · ") {
			t.Errorf("卵名与引用者 id 都在位，却报了 %s：\n%s", other, errb)
		}
	}
	if strings.Contains(errb, ehMergedPhrase) {
		t.Errorf("拒面仍出现合并判词：\n%s", errb)
	}
}

// TestEggHatchCLI_OnlyRefMissing —— ③ 真跑：卵件 + `--dst` 都在、`--by` 显式空 ⇒ 只出引用者 id 一句。
func TestEggHatchCLI_OnlyRefMissing(t *testing.T) {
	rc, _, errb := ehRun([]string{"Nemotron.egg"}, map[string][]string{
		"--dst": {"/tmp/out"},
		"--by":  {""},
	}, false)
	if rc != exitUsage {
		t.Fatalf("rc = %d，期望 %d（exitUsage）", rc, exitUsage)
	}
	if !strings.Contains(errb, eggHatchNeedRefID+" · ") {
		t.Errorf("stderr 缺引用者 id 判词：\n%s", errb)
	}
	for _, other := range []string{eggHatchNeedEggName, eggHatchNeedDst} {
		if strings.Contains(errb, other+" · ") {
			t.Errorf("卵名与落点都在位，却报了 %s：\n%s", other, errb)
		}
	}
}

// TestEggHatchCLI_DryRunNeedsNoDst —— 干跑零落盘 ⇒ 落点缺不算「孵不了」（rc=0 · 计划里标"未给"）。
func TestEggHatchCLI_DryRunNeedsNoDst(t *testing.T) {
	rc, out, errb := ehRun([]string{"Nemotron.egg"}, nil, true)
	if rc != exitOK {
		t.Fatalf("干跑 rc = %d，期望 0\nstderr:\n%s", rc, errb)
	}
	if !strings.Contains(out, "计划：孵化 Nemotron.egg") || !strings.Contains(out, "未给（真跑必填 --dst）") {
		t.Errorf("干跑计划面应点名落点未给：\n%s", out)
	}
}

// TestEggHatchCLI_DryRunStillNeedsEggPath —— 干跑也不是无门槛：没有卵名照样一句判词（rc=2）。
func TestEggHatchCLI_DryRunStillNeedsEggPath(t *testing.T) {
	rc, _, errb := ehRun(nil, nil, true)
	if rc != exitUsage {
		t.Fatalf("rc = %d，期望 %d（exitUsage）", rc, exitUsage)
	}
	if !strings.Contains(errb, eggHatchNeedEggName+" · ") {
		t.Errorf("干跑缺卵名应点名：\n%s", errb)
	}
	if strings.Contains(errb, eggHatchNeedDst+" · ") {
		t.Errorf("干跑不该为落点缺拒：\n%s", errb)
	}
}

// TestEggHatchHelp_FaceAnswersDstQuestion —— 缺口判据面（`zerg egg hatch --help`）：
// 命令树那两格必须答两问 —— ① `--dst` 真跑必填（干跑才可省）；② 给的是**目标文件路径**，不是目录。
//
// 这两问正是缺口原文的第二半（「单个文件蛋的 `--dst` 语义是落单文件还是落目录也不好猜」）：
// 帮助面过去写「可省：缺省按蛋名派生」，而真跑**根本不派生**、缺了就拒 ⇒ 面与行为对不上。
func TestEggHatchHelp_FaceAnswersDstQuestion(t *testing.T) {
	var c *command
	for _, x := range commands {
		if len(x.path) == 2 && x.path[0] == "egg" && x.path[1] == "hatch" {
			c = x
			break
		}
	}
	if c == nil {
		t.Fatal("命令树里找不到 `egg hatch`（帮助面没登记 ⇒ 判据面取不到）")
	}
	face := c.usage + "\n" + strings.Join(c.args, "\n")
	for _, want := range []string{"--dst <落点文件>", "真跑必填", "干跑可省", "目标文件路径", "不是目录"} {
		if !strings.Contains(face, want) {
			t.Errorf("帮助面缺 %q（判据面要答「必不必填 / 落文件还是落目录」）：\n%s", want, face)
		}
	}
	if strings.Contains(face, "缺省按蛋名派生") {
		t.Errorf("帮助面仍写「缺省按蛋名派生」—— 真跑缺 `--dst` 是拒孵（✗ 不猜落点）：\n%s", face)
	}
}

// TestEggHatchNeedDst_SaysTargetFileNotDir —— 落点判词自己也要能答「文件还是目录」（不靠帮助面）。
func TestEggHatchNeedDst_SaysTargetFileNotDir(t *testing.T) {
	need := eggHatchNeeds("Nemotron.egg", "ref-1", "")
	if len(need) != 1 || need[0].Code != eggHatchNeedDst {
		t.Fatalf("应恰好一条落点判词，实际 %+v", need)
	}
	for _, want := range []string{"目标文件路径", "不是目录", "--dst <落点文件>"} {
		if !strings.Contains(eggHatchNeedLine(need[0]), want) {
			t.Errorf("落点判词缺 %q：%q", want, eggHatchNeedLine(need[0]))
		}
	}
}
