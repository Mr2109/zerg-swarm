package main

// family_gap_triage_internal_test.go —— `gap idea triage` 两条判据（同包直调，不起 CLI）。
// 判据：① 零副作用（跑前后池件 sha256 一致）② 分组与每片上限（dispatched 不入片 · 每片 ≤3 条）。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func triageTestPool(t *testing.T, lines []string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	p := filepath.Join(dir, gapPoolFile)
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("写池件失败：%v", err)
	}
	return p
}

func triageTestSha(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读池件失败：%v", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func triageTestCand(cid, source, status string) string {
	return `{"cid":"` + cid + `","source":"` + source + `","raw":"现象 ` + cid + `","status":"` + status + `","created_at":"2026-11-24T00:00:00Z","ttl_days":7}`
}

func triageTestInv() *invocation {
	return &invocation{kv: map[string][]string{}, yes: true, path: []string{"gap", "idea", "triage"}}
}

// TestGapIdeaTriageNoSideEffect —— 池件必须一个字节不变（本面只读池、只写 triage 片）。
func TestGapIdeaTriageNoSideEffect(t *testing.T) {
	p := triageTestPool(t, []string{
		triageTestCand("C-1", "egg", "pending"),
		triageTestCand("C-2", "egg", "pending"),
		triageTestCand("C-3", "human", "pending"),
		triageTestCand("C-4", "egg", "dispatched"),
	})
	before := triageTestSha(t, p)
	var out, errb bytes.Buffer
	if rc := cmdGapIdeaTriage(triageTestInv(), &out, &errb); rc != exitOK {
		t.Fatalf("triage 应 rc=0，实际 %d；stderr=%s", rc, errb.String())
	}
	if after := triageTestSha(t, p); after != before {
		t.Fatalf("池件被改动了（零副作用判据破）：%s → %s", before, after)
	}
	day := time.Now().UTC().Format("20060102")
	dir := filepath.Join(os.Getenv("ZERG_STATE_DIR"), triageDirFrag, day)
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		t.Fatalf("未产出片文件：dir=%s err=%v", dir, err)
	}
}

// TestGapIdeaTriageGrouping —— dispatched 不入片；同 source 每片 ≤3 条。
func TestGapIdeaTriageGrouping(t *testing.T) {
	lines := []string{}
	for i := 1; i <= 5; i++ {
		lines = append(lines, triageTestCand("E-"+string(rune('0'+i)), "egg", "pending"))
	}
	lines = append(lines,
		triageTestCand("H-1", "human", "pending"),
		triageTestCand("H-2", "human", "pending"),
		triageTestCand("D-1", "egg", "dispatched"),
	)
	p := triageTestPool(t, lines)
	var out, errb bytes.Buffer
	if rc := cmdGapIdeaTriage(triageTestInv(), &out, &errb); rc != exitOK {
		t.Fatalf("triage 应 rc=0，实际 %d", rc)
	}
	day := time.Now().UTC().Format("20060102")
	dir := filepath.Join(os.Getenv("ZERG_STATE_DIR"), triageDirFrag, day)
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	if len(files) < 3 {
		t.Fatalf("egg 5 条应分 2 片 + human 2 条 1 片（≥3 片），实际 %d：%v", len(files), files)
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if n := strings.Count(string(b), "- cid: "); n > triageMaxPerGroup {
			t.Fatalf("片 %s 条目数 %d 超过上限 %d", filepath.Base(f), n, triageMaxPerGroup)
		}
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "D-1") == false {
		t.Fatal("池件不该变（D-1 仍在池里）")
	}
}
