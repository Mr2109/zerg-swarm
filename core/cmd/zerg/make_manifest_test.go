// make_manifest_test.go —— `make-manifest.py` ⟷ `make_manifest.go` 的**逐字对拍**
// （M2 · AlltoGo 第一批 · 粒 2）。
//
// 对拍面：stdout / stderr / 退码 ＋ 落盘 `manifest.json` 的整档字节。
// `generated_at` 是墙钟秒（py `datetime.now(UTC)` / 本件 `time.Now()`）⇒ 同一秒内起跑两态即逐字同；
// 跨秒时仅该字段不同 —— 对拍断言「掩掉该字段后整档逐字节相同」，并另外**优先**断言整档相同
// （同秒时该断言成立，跨秒则跳过并记一条说明，✗ 不静默放过）。
package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// mmRepoRootForTest —— 上溯找仓根（含 scripts/evals/make-manifest.py）。
func mmRepoRootForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "scripts", "evals", "make-manifest.py")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("上溯不到仓根")
		}
		dir = parent
	}
}

// mmLocalNames —— 本机档合法矩阵（EXPECTED − CI_ONLY = 8 件）。
var mmLocalNames = []string{
	"zerg-core-darwin-arm64",
	"zerg-agent-darwin-arm64",
	"zerg-ui-darwin-arm64",
	"zerg-core-linux-amd64",
	"zerg-agent-linux-amd64",
	"zerg-wall-darwin-arm64",
	"zerg-cli-darwin-arm64",
	"zerg-cli-linux-amd64",
}

// mmStrictNames —— 严格档合法矩阵（9 件）。
var mmStrictNames = append(append([]string{}, mmLocalNames...), "zerg-wall-linux-amd64")

// mmMakeFixture —— 造制品目录（内容带名字 ⇒ 逐件 sha 不同）。
func mmMakeFixture(t *testing.T, names []string) string {
	t.Helper()
	d := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(d, n), []byte("payload:"+n+"\n"), 0o755); err != nil {
			t.Fatalf("写 %s: %v", n, err)
		}
	}
	return d
}

// mmRunPy —— 起一次 py 原件（env 可控）。
func mmRunPy(t *testing.T, pyPath string, argv []string, local bool) (string, string, int) {
	t.Helper()
	cmd := exec.Command("python3", append([]string{pyPath}, argv...)...)
	env := []string{}
	for _, kv := range os.Environ() {
		if len(kv) >= len("ZERG_MANIFEST_LOCAL=") && kv[:len("ZERG_MANIFEST_LOCAL=")] == "ZERG_MANIFEST_LOCAL=" {
			continue
		}
		env = append(env, kv)
	}
	if local {
		env = append(env, "ZERG_MANIFEST_LOCAL=1")
	}
	cmd.Env = env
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

var mmGeneratedAtRE = regexp.MustCompile(`"generated_at": "[^"]*"`)

// mmCheckParity —— 两态三面 + manifest 整档（掩 generated_at 后）对拍。
func mmCheckParity(t *testing.T, root, dir string, argv []string, local bool) {
	t.Helper()
	pyPath := filepath.Join(root, "scripts", "evals", "make-manifest.py")
	pyOut, pyErr, pyRC := mmRunPy(t, pyPath, argv, local)
	manPath := filepath.Join(dir, "manifest.json")
	pyMan, err := os.ReadFile(manPath)
	if err != nil {
		t.Fatalf("py 未产出 manifest: %v（stdout=%q stderr=%q）", err, pyOut, pyErr)
	}
	if err := os.Remove(manPath); err != nil {
		t.Fatalf("删 py 产物: %v", err)
	}

	var goOut, goErr bytes.Buffer
	goRC := makeManifestRun(root, &goOut, &goErr, argv, local)
	goMan, err := os.ReadFile(manPath)
	if err != nil {
		t.Fatalf("Go 未产出 manifest: %v（stdout=%q stderr=%q）", err, goOut.String(), goErr.String())
	}

	if goRC != pyRC {
		t.Fatalf("退码不同：py=%d Go=%d（py stdout=%q / Go stdout=%q）", pyRC, goRC, pyOut, goOut.String())
	}
	if goOut.String() != pyOut {
		t.Errorf("stdout 不同\n--- py ---\n%s\n--- Go ---\n%s", pyOut, goOut.String())
	}
	if goErr.String() != pyErr {
		t.Errorf("stderr 不同\n--- py ---\n%s\n--- Go ---\n%s", pyErr, goErr.String())
	}
	if !bytes.Equal(goMan, pyMan) {
		// 跨秒 ⇒ 仅 generated_at 不同：掩掉该字段再比。
		pyMasked := mmGeneratedAtRE.ReplaceAll(pyMan, []byte(`"generated_at": "<MASK>"`))
		goMasked := mmGeneratedAtRE.ReplaceAll(goMan, []byte(`"generated_at": "<MASK>"`))
		if !bytes.Equal(goMasked, pyMasked) {
			t.Errorf("manifest 不同（掩 generated_at 后仍不同 · py %d 字节 / Go %d 字节）\n--- py ---\n%s\n--- Go ---\n%s",
				len(pyMan), len(goMan), pyMasked, goMasked)
		} else {
			t.Logf("manifest 仅 generated_at 跨秒不同（py=%q Go=%q）—— 其余逐字节相同",
				mmGeneratedAtRE.FindString(string(pyMan)), mmGeneratedAtRE.FindString(string(goMan)))
		}
	}
}

// TestMakeManifestLocalParity —— 本机档 8 件：三面 + manifest 整档。
func TestMakeManifestLocalParity(t *testing.T) {
	root := mmRepoRootForTest(t)
	dir := mmMakeFixture(t, mmLocalNames)
	mmCheckParity(t, root, dir, []string{dir, "2.5.14", "abc1234", "2026-11-05T00:00:00Z"}, true)
}

// TestMakeManifestStrictParity —— 严格档 9 件：三面 + manifest 整档。
func TestMakeManifestStrictParity(t *testing.T) {
	root := mmRepoRootForTest(t)
	dir := mmMakeFixture(t, mmStrictNames)
	mmCheckParity(t, root, dir, []string{dir, "2.5.14", "abc1234", "2026-11-05T00:00:00Z"}, false)
}

// TestMakeManifestMissingArtifactParity —— 少一件：报缺 + rc=1 逐字同。
func TestMakeManifestMissingArtifactParity(t *testing.T) {
	root := mmRepoRootForTest(t)
	dir := mmMakeFixture(t, mmLocalNames[:7])
	mmCheckParityErr(t, root, dir, []string{dir, "2.5.14", "abc1234", "t"}, true)
}

// TestMakeManifestExtraArtifactParity —— 多一件：报多余 + rc=1 逐字同。
func TestMakeManifestExtraArtifactParity(t *testing.T) {
	root := mmRepoRootForTest(t)
	dir := mmMakeFixture(t, append(append([]string{}, mmLocalNames...), "zerg-bogus-darwin-arm64"))
	mmCheckParityErr(t, root, dir, []string{dir, "2.5.14", "abc1234", "t"}, true)
}

// TestMakeManifestNotDirParity —— 不是目录：`❌ 不是目录: …` + rc=1。
func TestMakeManifestNotDirParity(t *testing.T) {
	root := mmRepoRootForTest(t)
	mmCheckParityErr(t, root, "", []string{filepath.Join(t.TempDir(), "nope"), "1", "c", "t"}, true)
}

// TestMakeManifestArgcParity —— 参数个数不对：`print(__doc__)` 的 stdout/stderr 逐字同；
// 退码是**已签口径差 ④**：py = `64`（`EX_USAGE` 惯例 · 不在命令面退码表里 · 越出自留区 3–63），
// Go = `exitUsage`（主表「用法错」`2`）。两半都钉：py 漂走 ⇒ 红（口径差的前提变了），Go 漂回
// 裸数字 ⇒ 红（命令面契约门 T3 当场会红，这里先钉一次）。
func TestMakeManifestArgcParity(t *testing.T) {
	root := mmRepoRootForTest(t)
	pyPath := filepath.Join(root, "scripts", "evals", "make-manifest.py")
	argv := []string{"only-one"}
	pyOut, pyErr, pyRC := mmRunPy(t, pyPath, argv, true)
	var goOut, goErr bytes.Buffer
	goRC := makeManifestRun(root, &goOut, &goErr, argv, true)
	if pyRC != 64 {
		t.Fatalf("py 退码变了：%d（口径差 ④ 以 py=64 为前提）", pyRC)
	}
	if goRC != exitUsage {
		t.Fatalf("Go 退码 %d ≠ exitUsage(%d) —— 64 不在命令面退码表里（口径差 ④）", goRC, exitUsage)
	}
	if goOut.String() != pyOut {
		t.Errorf("stdout 不同（py %d 字节 / Go %d 字节）\n--- py ---\n%s\n--- Go ---\n%s",
			len(pyOut), goOut.Len(), pyOut, goOut.String())
	}
	if goErr.String() != pyErr {
		t.Errorf("stderr 不同\n--- py ---\n%s\n--- Go ---\n%s", pyErr, goErr.String())
	}
}

// mmCheckParityErr —— 只对拍「不落 manifest」的那几档（三面逐字）。
func mmCheckParityErr(t *testing.T, root, _ string, argv []string, local bool) {
	t.Helper()
	pyPath := filepath.Join(root, "scripts", "evals", "make-manifest.py")
	pyOut, pyErr, pyRC := mmRunPy(t, pyPath, argv, local)
	var goOut, goErr bytes.Buffer
	goRC := makeManifestRun(root, &goOut, &goErr, argv, local)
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
