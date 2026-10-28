// gate_freshness_tier_test.go —— 两档制（2026-10-28 · Mr2109 拍板）的**成对**断言。
//
// 这一组判据件只钉三件事，全部是**反例探针**（防「变快」把阻断档弄哑）：
//
//	① 档位归属：只有显式 `--fast` 记提交档；空/拼错的档名按**全量档**读（取严）；
//	② 提交档必需集：缺步 / FAIL / BLOCKED / 指纹差一字节 ⇒ 一律拒，且**点名到那一格**；
//	③ 审计口径格：逐字「本笔只过提交档（快速档 N 步），未过全量档」，且进 `commit_audit.jsonl` 的两格真在 JSON 里。
package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func tfCand(stage, fp string, kv ...[2]string) gateFreshnessCandidate {
	rows := make([]gateResultsRow, 0, len(kv))
	for _, p := range kv {
		rows = append(rows, gateResultsRow{Status: p[1], Name: p[0]})
	}
	return gateFreshnessCandidate{
		Dir: "/合成/" + stage, Rows: rows, HasFP: true,
		Rec: gateFreshnessRecord{Head: "deadbee", Fingerprint: fp, Stage: stage},
	}
}

func TestGateStageNormalizeTreatsMissingAndUnknownAsFull(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", gateStageFull},     // 旧记录（131 趟）⇒ 全量档
		{"full", gateStageFull}, //
		{"commit", gateStageCommit},
		{"comit", gateStageFull}, // 拼错 ⇒ 取严
		{"FULL", gateStageFull},  // 大小写不认 ⇒ 取严
	} {
		got, _ := gateStageNormalize(tc.in)
		if got != tc.want {
			t.Errorf("gateStageNormalize(%q) = %q，期望 %q", tc.in, got, tc.want)
		}
	}
	if _, known := gateStageNormalize("comit"); known {
		t.Errorf("拼错的档名必须报 known=false（不许静默当正确值）")
	}
}

func TestGateStageOfRunTailOnlyFastIsCommit(t *testing.T) {
	for _, tc := range []struct {
		tail []string
		want string
	}{
		{[]string{"--fast"}, gateStageCommit},
		{[]string{"--outdir", "/tmp/x", "--fast"}, gateStageCommit},
		{[]string{}, gateStageFull},
		{[]string{"--no-fast"}, gateStageFull},
		{[]string{"--scope", "docs"}, gateStageFull},
		{[]string{"--step", "gofmt -l core", "--only-step"}, gateStageFull},
		// `--` 之后是**透传给单步脚本**的旗标 ⇒ 不算这一趟的档
		{[]string{"--step", "x", "--only-step", "--", "--fast"}, gateStageFull},
	} {
		if got := gateStageOfRunTail(tc.tail); got != tc.want {
			t.Errorf("gateStageOfRunTail(%v) = %q，期望 %q", tc.tail, got, tc.want)
		}
	}
}

func TestGateStepModeBlockingClosedSet(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		block bool
		known bool
	}{
		{"rc", true, true}, {"empty", true, true}, {"tri", true, true},
		{"tri-report", false, true},
		{"rc-report", false, false}, {"", false, false},
	} {
		b, k := gateStepModeBlocking(tc.mode)
		if b != tc.block || k != tc.known {
			t.Errorf("gateStepModeBlocking(%q) = (%v,%v)，期望 (%v,%v)", tc.mode, b, k, tc.block, tc.known)
		}
	}
}

// TestCommitStageVerdictPaired —— 提交档的**四格反例**：全 PASS 过；FAIL / BLOCKED / 缺步 / 指纹差一字节一律拒。
func TestCommitStageVerdictPaired(t *testing.T) {
	fp := strings.Repeat("a", 64)
	other := fp[:63] + "b"
	req := []string{"gofmt -l core", "core: darwin build ./...", "门① 覆盖（阻断）"}
	allPass := [][2]string{{"gofmt -l core", "PASS"}, {"core: darwin build ./...", "PASS"}, {"门① 覆盖（阻断）", "PASS"}}

	if ok, ds := gateFreshnessVerdict(tfCand("commit", fp, allPass...), gateStageCommit, req, nil, fp); !ok {
		t.Fatalf("正控：全 PASS + 指纹符应过，实测不过：%v", ds)
	}
	// FAIL ⇒ 拒 + 点名
	bad := [][2]string{{"gofmt -l core", "PASS"}, {"core: darwin build ./...", "FAIL"}, {"门① 覆盖（阻断）", "PASS"}}
	if ok, ds := gateFreshnessVerdict(tfCand("commit", fp, bad...), gateStageCommit, req, nil, fp); ok ||
		!strings.Contains(strings.Join(ds, " "), "core: darwin build ./...") {
		t.Errorf("负控：阻断步 FAIL 必须拒且点名，实测 ok=%v diffs=%v", ok, ds)
	}
	// BLOCKED ⇒ 拒 + 点名（不给结论 ≠ 绿）
	blk := [][2]string{{"gofmt -l core", "BLOCKED"}, {"core: darwin build ./...", "PASS"}, {"门① 覆盖（阻断）", "PASS"}}
	if ok, ds := gateFreshnessVerdict(tfCand("commit", fp, blk...), gateStageCommit, req, nil, fp); ok ||
		!strings.Contains(strings.Join(ds, " "), "gofmt -l core") {
		t.Errorf("负控：阻断步 BLOCKED 必须拒且点名，实测 ok=%v diffs=%v", ok, ds)
	}
	// 缺步 ⇒ 拒 + 点名缺哪一步
	if ok, ds := gateFreshnessVerdict(tfCand("commit", fp, allPass[:2]...), gateStageCommit, req, nil, fp); ok ||
		!strings.Contains(strings.Join(ds, " "), "门① 覆盖") {
		t.Errorf("负控：缺步必须拒且点名，实测 ok=%v diffs=%v", ok, ds)
	}
	// 指纹差一字节 ⇒ 拒
	if ok, ds := gateFreshnessVerdict(tfCand("commit", other, allPass...), gateStageCommit, req, nil, fp); ok ||
		!strings.Contains(strings.Join(ds, " "), "指纹不符") {
		t.Errorf("负控：指纹差一字节必须拒，实测 ok=%v diffs=%v", ok, ds)
	}
	// 只报告步 FAIL 不在必需集 ⇒ 仍过
	rep := append(append([][2]string{}, allPass...), [2]string{"docs: glossary（只报告）", "REPORT"})
	if ok, ds := gateFreshnessVerdict(tfCand("commit", fp, rep...), gateStageCommit, req, nil, fp); !ok {
		t.Errorf("只报告步不在必需集里 ⇒ 提交档仍该过，实测不过：%v", ds)
	}
}

// TestFullStageStillRequiresChainAndUnit —— 全量档口径**一字未改**：缺单测 / 单测红 / 只跑快速档 都不是全量档。
func TestFullStageStillRequiresChainAndUnit(t *testing.T) {
	fp := strings.Repeat("c", 64)
	unit := []string{"core: go test ./... -count=1"}
	req := []string{"gofmt -l core", "core: go test ./... -count=1"}
	pass := [][2]string{{"gofmt -l core", "PASS"}, {"core: go test ./... -count=1", "PASS"}}

	if ok, ds := gateFreshnessVerdict(tfCand("full", fp, pass...), gateStageFull, req, unit, fp); !ok {
		t.Fatalf("正控：全链在场 + 单测 PASS 应过：%v", ds)
	}
	badUnit := [][2]string{{"gofmt -l core", "PASS"}, {"core: go test ./... -count=1", "BLOCKED"}}
	if ok, ds := gateFreshnessVerdict(tfCand("full", fp, badUnit...), gateStageFull, req, unit, fp); ok ||
		!strings.Contains(strings.Join(ds, " "), "单测步未全通过") {
		t.Errorf("负控：单测步 BLOCKED 必须拒，实测 ok=%v diffs=%v", ok, ds)
	}
	// 只跑了快速档那一批（没有单测步）⇒ 全量档判拒
	fastOnly := [][2]string{{"gofmt -l core", "PASS"}}
	if ok, ds := gateFreshnessVerdict(tfCand("commit", fp, fastOnly...), gateStageFull, req, unit, fp); ok ||
		!strings.Contains(strings.Join(ds, " "), "全量档缺步") {
		t.Errorf("负控：缺单测步的全量档必须拒，实测 ok=%v diffs=%v", ok, ds)
	}
}

// TestCommitTierCellsSentenceAndAuditJSON —— 审计「一格」逐字 + 真进 JSON 两格。
func TestCommitTierCellsSentenceAndAuditJSON(t *testing.T) {
	stage, note := commitTierCells(gateFreshnessInfo{Stage: gateStageCommit, Required: 41})
	if stage != gateStageCommit {
		t.Errorf("口径格 stage = %q，期望 commit", stage)
	}
	if want := "本笔只过提交档（快速档 41 步），未过全量档"; note != want {
		t.Errorf("口径格逐字不对：\n 实得 %q\n 期望 %q", note, want)
	}
	// 读不到必需集步数时也要明写（不许静默成「0 步」）
	if _, n := commitTierCells(gateFreshnessInfo{Stage: gateStageCommit}); !strings.Contains(n, "未过全量档") || strings.Contains(n, "0 步") {
		t.Errorf("读不到步数时的口径格不对：%q", n)
	}
	b, err := json.Marshal(commitAuditLine{
		Event: "commit", Mode: "file", GateStage: stage, GateStageNote: note, AuditPath: "/tmp/a.jsonl",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"gate_stage":"commit"`, `"gate_stage_note":"本笔只过提交档（快速档 41 步），未过全量档"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("审计行 JSON 缺 %s：%s", want, b)
		}
	}
}

// TestLegacyRecordNeverCountsAsCommit —— 旧记录（无 stage）⇒ 全量档；提交档**不认**它（兼容不等于变绿）。
func TestLegacyRecordNeverCountsAsCommit(t *testing.T) {
	if got := tfCand("", strings.Repeat("a", 64), [2]string{"gofmt -l core", "PASS"}).stage(); got != gateStageFull {
		t.Errorf("旧记录应读成全量档，实测 %q", got)
	}
	// 没有指纹随件的趟也不许算提交档（它连指纹都比不了）
	c := tfCand("commit", "x", [2]string{"gofmt -l core", "PASS"})
	c.HasFP = false
	if got := c.stage(); got != gateStageFull {
		t.Errorf("无随件的趟应读成全量档，实测 %q", got)
	}
}
