package main

// gap_judge_kind_test.go —— 判词必须点名**真因**（2026-12-08 · 治本）。
//
// 病：`gap add --verify-cmd` 的拒词只有一句固定标签「解析不到命令树」，而 `gapJudgeArgv` 会把
// 写面 / 危险档 / 自递归 / 假旗标的判词一并塞进同一个 why ⇒ 实测 `zerg repo commit --json log_dir`
// 的真因是「写面（commit）无 --dry-run」（`repo commit` 在命令树里是危险档），回执却指命令树
// ⇒ 三条执行路（R2 / Q2 / R13）全部去挖命令树、挖空。
//
// 牙：
//
//	〔一〕类别分隔：写面 ⇒ "write"、命令树里没有 ⇒ "tree"、合格 ⇒ ""
//	〔二〕CLI 面：写面命令的拒词必须说「解析得到 …… 落在写面」，✗ 不许顶着「解析不到命令树：」开头

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGapJudgeArgvKindSeparatesWriteFromTree(t *testing.T) {
	cases := []struct{ cmd, wantKind string }{
		{"zerg repo commit --json log_dir", "write"}, // 危险档 + 无 --dry-run
		{"zerg 不存在族 不存在动作", "tree"},                  // 真·解析不到
		{"zerg gap ls", ""},                          // 合格
	}
	for _, c := range cases {
		_, why, kind := gapJudgeArgvKind(c.cmd)
		if kind != c.wantKind {
			t.Errorf("%q：类别 want=%q got=%q（why=%q）", c.cmd, c.wantKind, kind, why)
		}
		if c.wantKind != "" && why == "" {
			t.Errorf("%q：不合格必须同时给 why，got 空", c.cmd)
		}
	}
}

func TestGapAddWriteFaceRejectNamesWriteFace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "zerg-cli-gaps.jsonl"), nil, 0o644); err != nil {
		t.Fatalf("造空账失败：%v", err)
	}
	base := []string{
		"gap", "add",
		"--symptom", "写面判据（合成测试，不入真账）",
		"--handmade", "手搓对照：该命令能解析到、但属危险档",
		"--impact", "命令面",
		"--want-family", "gap",
		"--want-action", "add",
		"--repro-cmd", "zerg gap add --verify-cmd 'zerg repo commit --json log_dir'",
		"--dry-run",
	}
	argv := append(append([]string{}, base...), "--verify-cmd", "zerg repo commit --json log_dir")
	rc, _, errS := gapVerifyAbsentRun(t, argv...)
	if rc != 2 {
		t.Fatalf("写面判据必须拒收 2（实测 rc=%d · stderr=%q）", rc, errS)
	}
	if !strings.Contains(errS, "解析得到") || !strings.Contains(errS, "写面") {
		t.Errorf("拒词要点名「解析得到 …… 落在写面/危险档」（stderr=%q）", errS)
	}
	first := strings.SplitN(strings.TrimSpace(errS), "\n", 2)[0]
	if strings.Contains(first, "解析不到命令树：") {
		t.Errorf("写面被拒时**不许**顶着「解析不到命令树：」这个标签（首行=%q）", first)
	}
	if !strings.Contains(errS, "出路") {
		t.Errorf("拒词要给下一步（stderr=%q）", errS)
	}
	t.Logf("逐字：%q", first)
}
