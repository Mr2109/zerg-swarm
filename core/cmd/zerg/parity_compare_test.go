// parity_compare_test.go —— `parity-compare.py` ⟷ `parity_compare.go` 的**逐字对拍**
// （M2 · AlltoGo 第一批 · 粒 3）。
//
// 对拍面：stdout / stderr / 退码 ＋（传 `--json` 时的）JSON 档整档字节。
// 两侧夹具 = 普通文件树（非 git 仓 ⇒ 走 `fs_tree_map` 等价读法）＋ 显式 `--contract`，
// 覆盖：一致 / 内容差 / 模式差 / 单边多 / 契约内解释 / 契约非法（通配符） / 目录不存在 / help / 缺参。
package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ppcRepoRootForTest —— 上溯找仓根（含 publish/parity-compare.py）。
func ppcRepoRootForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "publish", "parity-compare.py")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("上溯不到仓根")
		}
		dir = parent
	}
}

// ppcRunPy —— 起一次 py 原件。
func ppcRunPy(t *testing.T, pyPath string, argv []string) (string, string, int) {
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

// ppcWriteTree —— 造一棵普通文件树（名字 → 内容 · 可选可执行）。
func ppcWriteTree(t *testing.T, dir string, files map[string]string, execNames map[string]bool) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("建目录: %v", err)
		}
		mode := os.FileMode(0o644)
		if execNames[name] {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatalf("写 %s: %v", name, err)
		}
	}
}

// ppcCheckParity —— 两态三面逐字比对（argv 两侧完全相同）。
func ppcCheckParity(t *testing.T, root string, argv []string) {
	t.Helper()
	pyPath := filepath.Join(root, "publish", "parity-compare.py")
	pyOut, pyErr, pyRC := ppcRunPy(t, pyPath, argv)
	var goOut, goErr bytes.Buffer
	goRC := parityCompareRun(root, &goOut, &goErr, argv)
	if goRC != pyRC {
		t.Fatalf("退码不同：py=%d Go=%d\n--- py stdout ---\n%s\n--- Go stdout ---\n%s\n--- py stderr ---\n%s\n--- Go stderr ---\n%s",
			pyRC, goRC, pyOut, goOut.String(), pyErr, goErr.String())
	}
	if goOut.String() != pyOut {
		t.Errorf("stdout 不同（py %d 字节 / Go %d 字节）\n--- py ---\n%s\n--- Go ---\n%s",
			len(pyOut), goOut.Len(), pyOut, goOut.String())
	}
	if goErr.String() != pyErr {
		t.Errorf("stderr 不同\n--- py ---\n%s\n--- Go ---\n%s", pyErr, goErr.String())
	}
}

// TestParityCompareIdentical —— 两棵树完全相同：rc=0 ＋ `结果: 一致`。
func TestParityCompareIdentical(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a, b := t.TempDir(), t.TempDir()
	files := map[string]string{"README.md": "hello\n", "scripts/run.sh": "echo hi\n"}
	ppcWriteTree(t, a, files, map[string]bool{"scripts/run.sh": true})
	ppcWriteTree(t, b, files, map[string]bool{"scripts/run.sh": true})
	ppcCheckParity(t, root, []string{"--old", a, "--new", b, "--contract", filepath.Join(t.TempDir(), "empty.tsv")})
}

// TestParityCompareDiffs —— 内容差 / 模式差 / 单边多（三类一次覆盖 · rc=1）。
func TestParityCompareDiffs(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a, b := t.TempDir(), t.TempDir()
	ppcWriteTree(t, a, map[string]string{
		"same.txt":     "same\n",
		"diff.txt":     "old\n",
		"mode.sh":      "#!/bin/sh\n",
		"only-old.txt": "x\n",
	}, map[string]bool{"mode.sh": false})
	ppcWriteTree(t, b, map[string]string{
		"same.txt":     "same\n",
		"diff.txt":     "new\n",
		"mode.sh":      "#!/bin/sh\n",
		"only-new.txt": "y\n",
	}, map[string]bool{"mode.sh": true})
	ppcCheckParity(t, root, []string{"--old", a, "--new", b, "--contract", filepath.Join(t.TempDir(), "empty.tsv")})
}

// TestParityCompareContractExplained —— 契约内差异：rc=0 ＋ 逐条给理由。
func TestParityCompareContractExplained(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a, b := t.TempDir(), t.TempDir()
	ppcWriteTree(t, a, map[string]string{"diff.txt": "old\n"}, nil)
	ppcWriteTree(t, b, map[string]string{"diff.txt": "new\n"}, nil)
	contract := filepath.Join(t.TempDir(), "contract.tsv")
	if err := os.WriteFile(contract, []byte("diff.txt\tcontent\t已知差异（夹具）\n"), 0o644); err != nil {
		t.Fatalf("写契约: %v", err)
	}
	ppcCheckParity(t, root, []string{"--old", a, "--new", b, "--contract", contract})
}

// TestParityCompareContractStarRefused —— 契约用通配符 ⇒ 拒（stderr ＋ rc=1）。
func TestParityCompareContractStarRefused(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a, b := t.TempDir(), t.TempDir()
	ppcWriteTree(t, a, map[string]string{"x.txt": "1\n"}, nil)
	ppcWriteTree(t, b, map[string]string{"x.txt": "2\n"}, nil)
	contract := filepath.Join(t.TempDir(), "bad.tsv")
	if err := os.WriteFile(contract, []byte("*\tany\t放行一切\n"), 0o644); err != nil {
		t.Fatalf("写契约: %v", err)
	}
	ppcCheckParity(t, root, []string{"--old", a, "--new", b, "--contract", contract})
}

// TestParityCompareMissingDir —— 目录不存在：stdout 一句 ＋ rc=2。
func TestParityCompareMissingDir(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a := t.TempDir()
	ppcCheckParity(t, root, []string{"--old", a, "--new", filepath.Join(a, "nope")})
}

// TestParityCompareJSONBytes —— `--json` 产物整档字节相同。
func TestParityCompareJSONBytes(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a, b := t.TempDir(), t.TempDir()
	ppcWriteTree(t, a, map[string]string{"same.txt": "same\n", "diff.txt": "old\n"}, nil)
	ppcWriteTree(t, b, map[string]string{"same.txt": "same\n", "diff.txt": "new\n"}, nil)
	out := filepath.Join(t.TempDir(), "cmp.json")
	argv := []string{"--old", a, "--new", b, "--contract", filepath.Join(t.TempDir(), "empty.tsv"), "--json", out}

	pyOut, pyErr, pyRC := ppcRunPy(t, filepath.Join(root, "publish", "parity-compare.py"), argv)
	pyJSON, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("py 未写 json: %v（stdout=%q stderr=%q）", err, pyOut, pyErr)
	}
	_ = os.Remove(out)

	var goOut, goErr bytes.Buffer
	goRC := parityCompareRun(root, &goOut, &goErr, argv)
	goJSON, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("Go 未写 json: %v", err)
	}
	if goRC != pyRC || goOut.String() != pyOut || goErr.String() != pyErr {
		t.Fatalf("三面不同：py rc=%d Go rc=%d", pyRC, goRC)
	}
	if !bytes.Equal(goJSON, pyJSON) {
		t.Errorf("json 不同\n--- py ---\n%s\n--- Go ---\n%s", pyJSON, goJSON)
	}
}

// TestParityCompareHelpParity —— `--help` 全文逐字同。
func TestParityCompareHelpParity(t *testing.T) {
	root := ppcRepoRootForTest(t)
	ppcCheckParity(t, root, []string{"--help"})
}

// TestParityCompareMissingArgsParity —— 缺必填旗标：usage ＋ error ＋ rc=2。
func TestParityCompareMissingArgsParity(t *testing.T) {
	root := ppcRepoRootForTest(t)
	ppcCheckParity(t, root, nil)
}

// TestParityCompareRepoAccounting —— `--repo` 档（过滤口径对账）：私有仓取**真仓 HEAD**，
// 两侧同源同数据 ⇒ stdout/stderr/rc ＋ `--json`（含 accounting 整块）逐字节同。
func TestParityCompareRepoAccounting(t *testing.T) {
	root := ppcRepoRootForTest(t)
	a, b := t.TempDir(), t.TempDir()
	ppcWriteTree(t, a, map[string]string{"README.md": "r\n", "publish/excludes.txt": "*.bak\n"}, nil)
	ppcWriteTree(t, b, map[string]string{"README.md": "r\n"}, nil)
	out := filepath.Join(t.TempDir(), "repo.json")
	argv := []string{"--old", a, "--new", b,
		"--contract", filepath.Join(t.TempDir(), "empty.tsv"),
		"--repo", root, "--private-ref", "HEAD", "--json", out}

	pyOut, pyErr, pyRC := ppcRunPy(t, filepath.Join(root, "publish", "parity-compare.py"), argv)
	pyJSON, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("py 未写 json: %v（stdout=%q stderr=%q）", err, pyOut, pyErr)
	}
	_ = os.Remove(out)

	var goOut, goErr bytes.Buffer
	goRC := parityCompareRun(root, &goOut, &goErr, argv)
	goJSON, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("Go 未写 json: %v（stderr=%q）", err, goErr.String())
	}
	if goRC != pyRC {
		t.Fatalf("退码不同：py=%d Go=%d\n--- py stdout ---\n%s\n--- Go stdout ---\n%s\n--- py stderr ---\n%s\n--- Go stderr ---\n%s",
			pyRC, goRC, pyOut, goOut.String(), pyErr, goErr.String())
	}
	if goOut.String() != pyOut {
		t.Errorf("stdout 不同（py %d 字节 / Go %d 字节）\n--- py ---\n%s\n--- Go ---\n%s",
			len(pyOut), goOut.Len(), pyOut, goOut.String())
	}
	if goErr.String() != pyErr {
		t.Errorf("stderr 不同\n--- py ---\n%s\n--- Go ---\n%s", pyErr, goErr.String())
	}
	if !bytes.Equal(goJSON, pyJSON) {
		t.Errorf("json（含 accounting）不同\n--- py ---\n%s\n--- Go ---\n%s", pyJSON, goJSON)
	}
}
