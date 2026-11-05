// bfcl_scorer_test.go —— `bfcl_scorer.py` ⟷ `bfcl_scorer.go` 的**逐字对拍**（M2 · AlltoGo 第一批 · 粒 1）。
//
// 对拍三面：stdout / stderr / 退码；外加产物 `<task_id>_score.json` 的**整档字节**。
// 两态用**同一个夹具目录、同一条路径串**跑（先后各一次 · 后跑覆盖产物）⇒ stdout 里的
// `计分文件: <路径>` 也逐字同，不需要归一化。
package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// bfclRepoRootForTest —— 从测试工作目录上溯找仓根（含 `zerg-evals/backends/bfcl_scorer.py`）。
func bfclRepoRootForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "zerg-evals", "backends", "bfcl_scorer.py")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("上溯不到仓根（缺 zerg-evals/backends/bfcl_scorer.py）")
		}
		dir = parent
	}
}

// bfclRunPy —— 起一次 py 原件（stdout / stderr / rc 三面）。
func bfclRunPy(t *testing.T, pyPath string, argv []string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("python3", append([]string{pyPath}, argv...)...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	rc := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else {
			t.Fatalf("起 python3 失败: %v", err)
		}
	}
	return out.String(), errb.String(), rc
}

// bfclWriteFixture —— 四档夹具：PASS / FAIL / RUNTIME_ERROR / MISSING。
func bfclWriteFixture(t *testing.T, dir string) (casesPath, resultDir string) {
	t.Helper()
	casesPath = filepath.Join(dir, "cases.jsonl")
	lines := []string{
		`{"test_id":"c_pass","test_input":"[2, 3]","expected_output_str":"5"}`,
		`{"test_id":"c_fail","test_input":"[2, 3]","expected_output_str":"6"}`,
		`{"test_id":"c_runtime","test_input":"[1, 1]","expected_output_str":"2"}`,
		`{"test_id":"c_missing","test_input":"[1, 1]","expected_output_str":"2"}`,
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(casesPath, []byte(body), 0o644); err != nil {
		t.Fatalf("写 cases: %v", err)
	}
	resultDir = filepath.Join(dir, "results")
	taskDir := filepath.Join(resultDir, "task1")
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		t.Fatalf("建 results: %v", err)
	}
	files := map[string]string{
		"c_pass.json":    "{\"generated_code\":\"```python\\ndef call_add_multiply(a, b):\\n    return a + b\\n```\"}",
		"c_fail.json":    "{\"generated_code\":\"def call_add_multiply(a, b):\\n    return a - b\"}",
		"c_runtime.json": "{\"generated_code\":\"def call_add_multiply(a, b):\\n    raise ValueError(\\\"boom\\\")\"}",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(taskDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("写 %s: %v", name, err)
		}
	}
	return casesPath, resultDir
}

// TestBFCLScorerParityBytes —— 真跑夹具：py ⟷ Go 的 stdout/stderr/rc ＋ 计分档整档字节。
func TestBFCLScorerParityBytes(t *testing.T) {
	root := bfclRepoRootForTest(t)
	pyPath := filepath.Join(root, "zerg-evals", "backends", "bfcl_scorer.py")

	dir := t.TempDir()
	casesPath, resultDir := bfclWriteFixture(t, dir)
	argv := []string{"--category", "core", "--cases", casesPath, "--result-dir", resultDir, "--task-id", "task1"}

	pyOut, pyErr, pyRC := bfclRunPy(t, pyPath, argv)
	scorePath := filepath.Join(resultDir, "task1_score.json")
	pyScore, err := os.ReadFile(scorePath)
	if err != nil {
		t.Fatalf("py 未产出计分档: %v（stdout=%q stderr=%q）", err, pyOut, pyErr)
	}
	if err := os.Remove(scorePath); err != nil {
		t.Fatalf("删中间产物: %v", err)
	}

	var goOut, goErr bytes.Buffer
	goRC := bfclScorerRun(bfclScorerProg, &goOut, &goErr, argv)
	goScore, err := os.ReadFile(scorePath)
	if err != nil {
		t.Fatalf("Go 未产出计分档: %v（stdout=%q stderr=%q）", err, goOut.String(), goErr.String())
	}

	if goRC != pyRC {
		t.Fatalf("退码不同：py=%d Go=%d", pyRC, goRC)
	}
	if goOut.String() != pyOut {
		t.Errorf("stdout 不同（py %d 字节 / Go %d 字节）\n--- py ---\n%s\n--- Go ---\n%s",
			len(pyOut), goOut.Len(), pyOut, goOut.String())
	}
	if goErr.String() != pyErr {
		t.Errorf("stderr 不同\n--- py ---\n%s\n--- Go ---\n%s", pyErr, goErr.String())
	}
	if !bytes.Equal(goScore, pyScore) {
		t.Errorf("计分档不同（py %d 字节 / Go %d 字节）\n--- py ---\n%s\n--- Go ---\n%s",
			len(pyScore), len(goScore), pyScore, goScore)
	}
	if t.Failed() {
		t.Logf("py rc=%d", pyRC)
	}
}

// TestBFCLScorerHelpParity —— `--help` 全文逐字同（argparse 版式面）。
func TestBFCLScorerHelpParity(t *testing.T) {
	root := bfclRepoRootForTest(t)
	pyPath := filepath.Join(root, "zerg-evals", "backends", "bfcl_scorer.py")
	pyOut, pyErr, pyRC := bfclRunPy(t, pyPath, []string{"--help"})

	var out, errb bytes.Buffer
	rc := bfclScorerRun(bfclScorerProg, &out, &errb, []string{"--help"})
	if rc != pyRC || out.String() != pyOut || errb.String() != pyErr {
		t.Fatalf("help 面不同：py rc=%d Go rc=%d\n--- py ---\n%s\n--- Go ---\n%s", pyRC, rc, pyOut, out.String())
	}
}

// TestBFCLScorerMissingArgsParity —— 缺必填旗标：usage ＋ error 行 ＋ rc=2 逐字同。
func TestBFCLScorerMissingArgsParity(t *testing.T) {
	root := bfclRepoRootForTest(t)
	pyPath := filepath.Join(root, "zerg-evals", "backends", "bfcl_scorer.py")
	pyOut, pyErr, pyRC := bfclRunPy(t, pyPath, nil)

	var out, errb bytes.Buffer
	rc := bfclScorerRun(bfclScorerProg, &out, &errb, nil)
	if rc != pyRC || out.String() != pyOut || errb.String() != pyErr {
		t.Fatalf("缺参面不同：py rc=%d Go rc=%d\n--- py stderr ---\n%s\n--- Go stderr ---\n%s",
			pyRC, rc, pyErr, errb.String())
	}
}
