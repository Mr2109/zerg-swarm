// altogo_dump_test.go —— 对拍**出证**件：把三粒的两态输出落到 `$ALTOGO_DUMP`，供 shell 侧
// `diff <(py) <(go)` 逐字节核对（本件只在设了 `ALTOGO_DUMP` 时才跑；平时 `t.Skip`）。
//
// 用法：
//
//	cd core && ALTOGO_DUMP=/tmp/altogo go test ./cmd/zerg -run TestAltoGoDump -count=1
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func adoWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写 %s: %v", path, err)
	}
}

func TestAltoGoDump(t *testing.T) {
	outDir := os.Getenv("ALTOGO_DUMP")
	if outDir == "" {
		t.Skip("ALTOGO_DUMP 未设 ⇒ 不出证（常规 `go test` 不受影响）")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("建出证目录: %v", err)
	}

	// ── 粒 1 · bfcl_scorer ──
	{
		root := bfclRepoRootForTest(t)
		casesPath, resultDir := bfclWriteFixture(t, t.TempDir())
		argv := []string{"--category", "core", "--cases", casesPath, "--result-dir", resultDir, "--task-id", "task1"}
		pyOut, pyErr, _ := bfclRunPy(t, filepath.Join(root, "zerg-evals", "backends", "bfcl_scorer.py"), argv)
		scorePath := filepath.Join(resultDir, "task1_score.json")
		pyScore, _ := os.ReadFile(scorePath)
		_ = os.Remove(scorePath)
		var goOut, goErr bytes.Buffer
		bfclScorerRun(bfclScorerProg, &goOut, &goErr, argv)
		goScore, _ := os.ReadFile(scorePath)
		adoWrite(t, filepath.Join(outDir, "1_bfcl.py.out"), []byte(pyOut))
		adoWrite(t, filepath.Join(outDir, "1_bfcl.go.out"), goOut.Bytes())
		adoWrite(t, filepath.Join(outDir, "1_bfcl.py.err"), []byte(pyErr))
		adoWrite(t, filepath.Join(outDir, "1_bfcl.go.err"), goErr.Bytes())
		adoWrite(t, filepath.Join(outDir, "1_bfcl.py.json"), pyScore)
		adoWrite(t, filepath.Join(outDir, "1_bfcl.go.json"), goScore)
	}

	// ── 粒 2 · make-manifest（py / Go 各用一份**同内容**夹具 · 两档都出证）──
	{
		root := mmRepoRootForTest(t)
		for _, tc := range []struct {
			tag   string
			names []string
			local bool
		}{
			{"local", mmLocalNames, true},
			{"strict", mmStrictNames, false},
		} {
			pyDir := mmMakeFixture(t, tc.names)
			goDir := mmMakeFixture(t, tc.names)
			argvPy := []string{pyDir, "2.5.14", "abc1234", "2026-11-05T00:00:00Z"}
			argvGo := []string{goDir, "2.5.14", "abc1234", "2026-11-05T00:00:00Z"}
			pyOut, pyErr, _ := mmRunPy(t, filepath.Join(root, "scripts", "evals", "make-manifest.py"), argvPy, tc.local)
			var goOut, goErr bytes.Buffer
			makeManifestRun(root, &goOut, &goErr, argvGo, tc.local)
			pyMan, _ := os.ReadFile(filepath.Join(pyDir, "manifest.json"))
			goMan, _ := os.ReadFile(filepath.Join(goDir, "manifest.json"))
			// 成功行的 stdout 不含目录名、manifest 也不含 ⇒ 两态直接逐字节可比。
			adoWrite(t, filepath.Join(outDir, "2_manifest_"+tc.tag+".py.out"), []byte(pyOut))
			adoWrite(t, filepath.Join(outDir, "2_manifest_"+tc.tag+".go.out"), goOut.Bytes())
			adoWrite(t, filepath.Join(outDir, "2_manifest_"+tc.tag+".py.err"), []byte(pyErr))
			adoWrite(t, filepath.Join(outDir, "2_manifest_"+tc.tag+".go.err"), goErr.Bytes())
			adoWrite(t, filepath.Join(outDir, "2_manifest_"+tc.tag+".py.json"), pyMan)
			adoWrite(t, filepath.Join(outDir, "2_manifest_"+tc.tag+".go.json"), goMan)
		}
	}

	// ── 粒 3 · parity-compare（含 `--repo` 档）──
	{
		root := ppcRepoRootForTest(t)
		a, b := t.TempDir(), t.TempDir()
		ppcWriteTree(t, a, map[string]string{"same.txt": "same\n", "diff.txt": "old\n", "only-old.txt": "x\n"}, nil)
		ppcWriteTree(t, b, map[string]string{"same.txt": "same\n", "diff.txt": "new\n", "only-new.txt": "y\n"}, nil)
		contract := filepath.Join(t.TempDir(), "empty.tsv")
		argv := []string{"--old", a, "--new", b, "--contract", contract,
			"--repo", root, "--private-ref", "HEAD", "--json", filepath.Join(outDir, "3_parity.json")}
		pyOut, pyErr, _ := ppcRunPy(t, filepath.Join(root, "publish", "parity-compare.py"), argv)
		pyJSON, _ := os.ReadFile(filepath.Join(outDir, "3_parity.json"))
		_ = os.Remove(filepath.Join(outDir, "3_parity.json"))
		var goOut, goErr bytes.Buffer
		parityCompareRun(root, &goOut, &goErr, argv)
		goJSON, _ := os.ReadFile(filepath.Join(outDir, "3_parity.json"))
		adoWrite(t, filepath.Join(outDir, "3_parity.py.out"), []byte(pyOut))
		adoWrite(t, filepath.Join(outDir, "3_parity.go.out"), goOut.Bytes())
		adoWrite(t, filepath.Join(outDir, "3_parity.py.err"), []byte(pyErr))
		adoWrite(t, filepath.Join(outDir, "3_parity.go.err"), goErr.Bytes())
		adoWrite(t, filepath.Join(outDir, "3_parity.py.json"), pyJSON)
		adoWrite(t, filepath.Join(outDir, "3_parity.go.json"), goJSON)
	}
}
