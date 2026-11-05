// gate_freshness_reuse_test.go —— 改1「同指纹复用」五格定向单测（2026-11-05）。
//
// 口径（设计稿《门禁与提交提速》§4 改1 / §5.1 负控 N1）：
//
//	① 同指纹复用       指纹逐字相符 + 该趟阻断步全 PASS + 结果件在盘 ⇒ Reuse=true（不重跑）
//	② 指纹变 ⇒ 现跑    改一个**非源文件**（fixture）⇒ 指纹立刻变 ⇒ 必须拒绝复用（N1 反例）
//	③ 结果件缺 ⇒ 现跑  候选只收「有 results.tsv」的趟；一份都没有 ⇒ 判词「无候选」
//	④ 该趟有红 ⇒ 不复用 同指纹但阻断步 FAIL ⇒ 判词「该趟有红」并点名那一步
//	⑤ 审计字段齐       只追加四格（gate_reuse / gate_reuse_run / gate_reuse_fp / gate_reuse_why），旧字段一字不改
//
// ★ 本件只碰仓外临时目录（`TMPDIR` 指到 `t.TempDir()`）—— 不读真仓门跑产物、不写真账。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const grFixtureFP = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// grWriteFakeGate —— 假根：只造「提交档必需集」要的那一件事（`--list --json --fast` 机读面）。
func grWriteFakeGate(t *testing.T, root string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(gateScriptRel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("建假门禁目录：%v", err)
	}
	script := "#!/bin/bash\n" +
		`printf '%s\n' '{"count":3,"steps":[` +
		`{"scope":"core","mode":"rc","name":"core: gofmt -l","fast":true},` +
		`{"scope":"core","mode":"rc","name":"core: go build ./...","fast":true},` +
		`{"scope":"docs","mode":"tri-report","name":"docs: report","fast":true}]}'` + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatalf("写假门禁脚本：%v", err)
	}
}

// grFakeRoot —— 只有假门禁脚本的根（判据面不需要真仓）。
func grFakeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	grWriteFakeGate(t, root)
	return root
}

// grMkRun —— 造一趟「提交档」门跑产物（`results.tsv` + `freshness.json`）。
// rows 每条 = {状态, 步名, 耗时秒}；日志列补一条占位路径（脚本原样五行）。
func grMkRun(t *testing.T, tmp, stamp, fp string, rows ...[3]string) string {
	t.Helper()
	dir := filepath.Join(tmp, gateRunPrefix+stamp)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建趟目录：%v", err)
	}
	var body strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&body, "%s\t%s\t0\t%s\t%s/step.log\n", r[0], r[1], r[2], dir)
	}
	if err := os.WriteFile(filepath.Join(dir, gateResultsTSV), []byte(body.String()), 0o644); err != nil {
		t.Fatalf("写 results.tsv：%v", err)
	}
	rec := fmt.Sprintf(`{"head":"head0","worktree_fp":%q,"at":"2026-11-05T10:10:10Z","stage":%q}`, fp, gateStageCommit)
	if err := os.WriteFile(filepath.Join(dir, gateFreshnessFile), []byte(rec+"\n"), 0o644); err != nil {
		t.Fatalf("写 freshness.json：%v", err)
	}
	return dir
}

// grGitRepoWithFakeGate —— 真 git 仓（有 HEAD ⇒ 指纹算得出）＋ 假门禁脚本 ＋ 一个 fixture 件。
// fixture 刻意不是源码（`fixture/sample.txt`）：N1 就是「改非源文件也必须拒绝复用」。
func grGitRepoWithFakeGate(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	grWriteFakeGate(t, root)
	if err := os.MkdirAll(filepath.Join(root, "fixture"), 0o755); err != nil {
		t.Fatalf("建 fixture 目录：%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "fixture", "sample.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatalf("写 fixture：%v", err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v：%v（%s）", args, err, strings.TrimSpace(string(out)))
		}
	}
	run("init", "-q")
	run("-c", "user.name=reuse-test", "-c", "user.email=reuse-test@local", "add", "-A")
	run("-c", "user.name=reuse-test", "-c", "user.email=reuse-test@local", "commit", "-qm", "fixture")
	return root
}

// ① 同指纹复用：命中那一趟 ⇒ Reuse=true，趟号/目录/指纹三格齐。
func TestGateFreshnessReuseSameFingerprint(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	root := grFakeRoot(t)
	dir := grMkRun(t, tmp, "20261105-101010", grFixtureFP,
		[3]string{"PASS", "core: gofmt -l", "0.20"},
		[3]string{"PASS", "core: go build ./...", "1.50"})

	info, err := gateFreshnessEvaluate(root, gateStageCommit, grFixtureFP, "head0")
	if err != nil {
		t.Fatalf("判定不该报错：%v", err)
	}
	if !info.OK || !info.Reuse {
		t.Fatalf("同指纹 + 全 PASS + 结果件在盘 ⇒ 应可复用，实得 OK=%v Reuse=%v why=%q note=%q",
			info.OK, info.Reuse, info.ReuseWhy, info.ReuseNote)
	}
	if info.ReuseID != "R-20261105-101010" {
		t.Errorf("趟号 = %q（要 R-20261105-101010）", info.ReuseID)
	}
	if info.ReuseDir != dir {
		t.Errorf("复用目录 = %q（要 %q）", info.ReuseDir, dir)
	}
	if info.ReuseFP != grFixtureFP {
		t.Errorf("复用指纹 = %q（要 %q）", info.ReuseFP, grFixtureFP)
	}
	if !strings.Contains(info.ReuseNote, "复用 R-20261105-101010") {
		t.Errorf("判词要带「复用 R-xxxx」：%q", info.ReuseNote)
	}
}

// ② 指纹变 ⇒ 现跑（负控 N1）：改一个**非源文件**，同指纹复用必须不成立。
func TestGateFreshnessReuseFingerprintChanged(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	root := grGitRepoWithFakeGate(t)

	fp1, _, err := worktreeFingerprint(root)
	if err != nil {
		t.Fatalf("算初始指纹：%v", err)
	}
	grMkRun(t, tmp, "20261105-111111", fp1,
		[3]string{"PASS", "core: gofmt -l", "0.2"},
		[3]string{"PASS", "core: go build ./...", "1.0"})
	if info, err := gateFreshnessEvaluate(root, gateStageCommit, fp1, "head0"); err != nil || !info.Reuse {
		t.Fatalf("正控要先成立（同指纹应可复用）：err=%v info=%+v", err, info)
	}

	// ★ N1：只动 fixture（非源文件）一个字节。
	fixture := filepath.Join(root, "fixture", "sample.txt")
	if err := os.WriteFile(fixture, []byte("v2\n"), 0o644); err != nil {
		t.Fatalf("改 fixture：%v", err)
	}
	fp2, _, err := worktreeFingerprint(root)
	if err != nil {
		t.Fatalf("算改后指纹：%v", err)
	}
	if fp2 == fp1 {
		t.Fatalf("改 fixture 后指纹没变（%s）⇒ 复用判据的输入面漏件", fp1)
	}

	info, err := gateFreshnessEvaluate(root, gateStageCommit, fp2, "head0")
	if err != nil {
		t.Fatalf("判定不该报错：%v", err)
	}
	if info.OK || info.Reuse {
		t.Fatalf("指纹已变（%s ≠ %s）⇒ 必须拒绝复用，实得 OK=%v Reuse=%v", short16(fp1), short16(fp2), info.OK, info.Reuse)
	}
	if info.ReuseWhy != gateReuseWhyFP {
		t.Fatalf("判词 = %q（要 %q）· note=%q", info.ReuseWhy, gateReuseWhyFP, info.ReuseNote)
	}
	if !strings.Contains(info.ReuseNote, "指纹不符") {
		t.Errorf("判词要说「指纹不符」：%q", info.ReuseNote)
	}
}

// ③ 结果件缺 ⇒ 现跑：TMPDIR 下没有可复用产物 ⇒ 判词「无候选」（与「指纹不符」「该趟有红」分开）。
func TestGateFreshnessReuseNoResults(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	root := grFakeRoot(t)

	info, err := gateFreshnessEvaluate(root, gateStageCommit, grFixtureFP, "head0")
	if err != nil {
		t.Fatalf("判定不该报错：%v", err)
	}
	if info.OK || info.Reuse {
		t.Fatalf("一份结果件都没有 ⇒ 不可复用，实得 OK=%v Reuse=%v", info.OK, info.Reuse)
	}
	if info.ReuseWhy != gateReuseWhyNone {
		t.Fatalf("判词 = %q（要 %q）· note=%q", info.ReuseWhy, gateReuseWhyNone, info.ReuseNote)
	}
	if !strings.Contains(info.ReuseNote, "无候选") || !strings.Contains(info.ReuseNote, "TMPDIR") {
		t.Errorf("「结果件被 TMPDIR 清掉」这一态要写清：%q", info.ReuseNote)
	}

	// 只有 freshness.json、没有 results.tsv 的目录**不算候选**（结果件不在盘）。
	half := filepath.Join(tmp, gateRunPrefix+"20261105-121212")
	if err := os.MkdirAll(half, 0o755); err != nil {
		t.Fatalf("建半趟目录：%v", err)
	}
	rec := fmt.Sprintf(`{"head":"head0","worktree_fp":%q,"stage":%q}`, grFixtureFP, gateStageCommit)
	if err := os.WriteFile(filepath.Join(half, gateFreshnessFile), []byte(rec+"\n"), 0o644); err != nil {
		t.Fatalf("写半趟 freshness.json：%v", err)
	}
	info2, err := gateFreshnessEvaluate(root, gateStageCommit, grFixtureFP, "head0")
	if err != nil {
		t.Fatalf("判定不该报错：%v", err)
	}
	if info2.Scanned != 0 || info2.StageHits != 0 || info2.ReuseWhy != gateReuseWhyNone {
		t.Fatalf("缺 results.tsv 的目录不该成为候选：Scanned=%d StageHits=%d why=%q", info2.Scanned, info2.StageHits, info2.ReuseWhy)
	}
}

// ④ 该趟有红 ⇒ 不复用：同指纹但阻断步 FAIL ⇒ 判词「该趟有红」并点名那一步。
func TestGateFreshnessReuseRunRed(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	root := grFakeRoot(t)
	grMkRun(t, tmp, "20261105-131313", grFixtureFP,
		[3]string{"PASS", "core: gofmt -l", "0.2"},
		[3]string{"FAIL", "core: go build ./...", "3.0"})

	info, err := gateFreshnessEvaluate(root, gateStageCommit, grFixtureFP, "head0")
	if err != nil {
		t.Fatalf("判定不该报错：%v", err)
	}
	if info.OK || info.Reuse {
		t.Fatalf("同指纹那一趟有红 ⇒ 不可复用，实得 OK=%v Reuse=%v", info.OK, info.Reuse)
	}
	if info.ReuseWhy != gateReuseWhyRed {
		t.Fatalf("判词 = %q（要 %q）· note=%q", info.ReuseWhy, gateReuseWhyRed, info.ReuseNote)
	}
	if !strings.Contains(info.ReuseNote, "该趟有红") || !strings.Contains(info.ReuseNote, "core: go build ./...") {
		t.Errorf("「该趟有红」要逐条点名红的步：%q", info.ReuseNote)
	}
}

// ⑤ 审计字段齐：四格只追加；复用/现跑两条路各写各的；旧字段一字不改。
func TestGateFreshnessReuseAuditFields(t *testing.T) {
	reused := gateFreshnessInfo{
		Stage: gateStageCommit, Required: 2, CurFP: grFixtureFP,
		OK: true, Reuse: true, ReuseDir: "/tmp/zerg-gates-reused", ReuseID: "R-reused",
		ReuseFP: grFixtureFP, ReuseWhy: gateReuseWhyOK,
	}
	line := commitAuditLine{At: "2026-11-05T10:00:00Z", Event: "commit", By: "t", Mode: "file",
		Only: []string{"a.go"}, GateRC: 0, AuditPath: "/x/commit_audit.jsonl"}
	line.GateStage, line.GateStageNote = commitTierCells(reused)
	line.GateReuse, line.GateReuseRun, line.GateReuseFP, line.GateReuseWhy = commitReuseCells(reused, true, "/tmp/zerg-repo-commit-fresh")

	b, err := json.Marshal(line)
	if err != nil {
		t.Fatalf("审计行序列化：%v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("审计行反解：%v", err)
	}
	for _, k := range []string{"gate_stage", "gate_stage_note", "gate_reuse", "gate_reuse_run", "gate_reuse_fp"} {
		if _, ok := got[k]; !ok {
			t.Fatalf("审计行缺 `%s` 格：%s", k, string(b))
		}
	}
	if got["gate_reuse"] != "复用" {
		t.Errorf("gate_reuse = %v（要 复用）", got["gate_reuse"])
	}
	if got["gate_reuse_run"] != "/tmp/zerg-gates-reused" {
		t.Errorf("复用时应记**被引用那一趟**的路径，实得 %v", got["gate_reuse_run"])
	}
	if got["gate_reuse_fp"] != grFixtureFP {
		t.Errorf("gate_reuse_fp = %v（要 %s）", got["gate_reuse_fp"], grFixtureFP)
	}
	if _, ok := got["gate_reuse_why"]; ok {
		t.Errorf("复用成立不该写 gate_reuse_why：%s", string(b))
	}
	if line.GateStageNote != "本笔只过提交档（快速档 2 步），未过全量档" {
		t.Errorf("旧字段 gate_stage_note 被改了：%q", line.GateStageNote)
	}

	// 现跑那一路：三态判词必须各自落进审计（这里取「该趟有红」）。
	red := gateFreshnessInfo{Stage: gateStageCommit, Required: 2, CurFP: grFixtureFP,
		ReuseWhy: gateReuseWhyRed, ReuseNote: "该趟有红：R-2：core: go build ./...（FAIL）⇒ 不复用，现跑"}
	line2 := commitAuditLine{At: "2026-11-05T10:01:00Z", Event: "commit", AuditPath: "/x/commit_audit.jsonl"}
	line2.GateReuse, line2.GateReuseRun, line2.GateReuseFP, line2.GateReuseWhy = commitReuseCells(red, false, "/tmp/zerg-repo-commit-fresh2")
	b2, _ := json.Marshal(line2)
	var got2 map[string]any
	_ = json.Unmarshal(b2, &got2)
	if got2["gate_reuse"] != "现跑" {
		t.Errorf("gate_reuse = %v（要 现跑）", got2["gate_reuse"])
	}
	if got2["gate_reuse_run"] != "/tmp/zerg-repo-commit-fresh2" {
		t.Errorf("现跑应记本次新趟目录，实得 %v", got2["gate_reuse_run"])
	}
	why, _ := got2["gate_reuse_why"].(string)
	if !strings.Contains(why, "该趟有红") {
		t.Errorf("现跑判词没落进审计：%q（%s）", why, string(b2))
	}
}
