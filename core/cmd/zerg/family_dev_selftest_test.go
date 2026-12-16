// family_dev_selftest_test.go —— 缺口 GAP-20261101-09 的判据：`zerg dev build` / `zerg dev test`
// 的**自验档**（无候选）真的能编 / 能测，且**不往仓里落任何制品**。
//
// 夹具 = `t.TempDir()` 里的一个最小仓根（`core/go.mod` + 小包）+ `ZERG_REPO` 指过去：
// 跑的是**真 go build / go test**，只是模块根在仓外（不往真仓写一个字节、也不拖全仓的测试进来）。
//
//	① build：编得过 ⇒ 0 · 编不过 ⇒ 1（附最后 20 行原文）· 产物**不在仓内**
//	② build：`--outdir` 落仓内 ⇒ 缺 `--yes` 退 2 **且一个字节不写**；带 `--yes` ⇒ 0 且制品落在那
//	③ build：位置参数 / 绝对包路径 / `..` 包 ⇒ 2（不猜目标）
//	④ test：裸 `dev test` ⇒ 按整模块跑（0）；有红 ⇒ 1 且贴原文；位置参数 ⇒ 2
//	⑤ 命令树 / 帮助面：两条命令的 usage 逐字含自验档形态（`zerg dev build [--pkg` / `zerg dev test [--pkg`）
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// devSelfFixtureRoot —— 合成仓根（含 core/ 模块与给定件）；`ZERG_REPO` 指向它。
func devSelfFixtureRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("建目录失败（%s）：%v", rel, err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("写夹具失败（%s）：%v", rel, err)
		}
	}
	write("core/go.mod", "module selftestfixture\n\ngo 1.21\n")
	for rel, body := range files {
		write(rel, body)
	}
	t.Setenv("ZERG_REPO", root)
	return root
}

func devSelfInv(path []string, kv map[string]string) *invocation {
	got := map[string][]string{}
	for k, v := range kv {
		got[k] = []string{v}
	}
	return &invocation{path: path, kv: got}
}

func devSelfBuildInv(kv map[string]string) *invocation {
	return devSelfInv([]string{"dev", "build"}, kv)
}

func devSelfTestInv(kv map[string]string) *invocation {
	return devSelfInv([]string{"dev", "test"}, kv)
}

func devSelfRun(t *testing.T, inv *invocation) (rc int, out, errb string) {
	t.Helper()
	var o, e bytes.Buffer
	rc = cmdDevBuild(inv, &o, &e)
	if inv.path[len(inv.path)-1] == "test" {
		o.Reset()
		e.Reset()
		rc = cmdDevTest(inv, &o, &e)
	}
	return rc, o.String(), e.String()
}

// devSelfSnapshot —— 仓根下全部件的相对路径（判「一个制品都没进仓」）。
func devSelfSnapshot(t *testing.T, root string) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		got[filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil {
		t.Fatalf("盘点仓根失败：%v", err)
	}
	return got
}

// ① 编得过 ⇒ 0；缺省产物落临时目录，**仓内文件一个不多**。
func TestDevBuildSelf_PassKeepsRepoClean(t *testing.T) {
	root := devSelfFixtureRoot(t, map[string]string{
		"core/cmd/app/main.go": "package main\n\nfunc main() {}\n",
		"core/pkg/foo.go":      "package pkg\n\nfunc Add(a, b int) int { return a + b }\n",
	})
	before := devSelfSnapshot(t, root)

	rc, out, errb := devSelfRun(t, devSelfBuildInv(nil))
	if rc != 0 {
		t.Fatalf("编得过 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	// 制品目录必须在仓外（缺省临时目录），且真编出了东西。
	var dir string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(line, "\t"); len(f) >= 4 && f[1] == "PASS" {
			dir = strings.TrimSpace(f[3])
		}
	}
	if dir == "" {
		t.Fatalf("输出里没有 PASS 行 / 没有制品目录：%q", out)
	}
	defer os.RemoveAll(dir)
	if rel, err := filepath.Rel(root, dir); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("缺省制品目录落在仓内（%s）—— 必须落临时目录、不进仓", dir)
	}
	if st, err := os.Stat(filepath.Join(dir, "app")); err != nil || st.IsDir() {
		t.Errorf("制品目录里没有编出来的 app（%s）：%v", dir, err)
	}

	after := devSelfSnapshot(t, root)
	for rel := range after {
		if !before[rel] {
			t.Errorf("build 往仓里落了新件：%s（自验档必须零写仓）", rel)
		}
	}
}

// ① 编不过 ⇒ 1，且贴出编译器原文（判据要原文，不要「失败了」三个字）。
func TestDevBuildSelf_CompileError(t *testing.T) {
	devSelfFixtureRoot(t, map[string]string{
		"core/cmd/app/main.go": "package main\n\nimport \"selftestfixture/pkg\"\n\nfunc main() { _ = pkg.Broken() }\n",
		"core/pkg/bad.go":      "package pkg\n\nfunc Broken() int { return \"not-an-int\" }\n",
	})
	rc, _, errb := devSelfRun(t, devSelfBuildInv(nil))
	if rc != 1 {
		t.Fatalf("编不过 ⇒ 退 1，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "编译不过") {
		t.Errorf("判词里没有「编译不过」：%s", errb)
	}
	if !strings.Contains(errb, "cannot use") && !strings.Contains(errb, "bad.go") {
		t.Errorf("没有贴编译器原文（找不到档案名 / 诊断）：%s", errb)
	}
}

// ② `--outdir` 落仓内：缺 `--yes` ⇒ 2 且**一个字节不写**；带 `--yes` ⇒ 0 且制品就在那。
func TestDevBuildSelf_OutdirInRepoNeedsYes(t *testing.T) {
	root := devSelfFixtureRoot(t, map[string]string{
		"core/cmd/app/main.go": "package main\n\nfunc main() {}\n",
	})
	dist := filepath.Join(root, "dist")

	rc, _, errb := devSelfRun(t, devSelfBuildInv(map[string]string{"--outdir": dist}))
	if rc != 2 {
		t.Fatalf("仓内 --outdir 缺 --yes ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "--yes") {
		t.Errorf("拒执判词里没点名 `--yes`：%s", errb)
	}
	if _, err := os.Stat(dist); !os.IsNotExist(err) {
		t.Errorf("缺 --yes 时不许建目录 / 写制品（%s 已存在）", dist)
	}

	inv := devSelfBuildInv(map[string]string{"--outdir": dist})
	inv.yes = true
	rc, _, errb = devSelfRun(t, inv)
	if rc != 0 {
		t.Fatalf("带 --yes 的仓内 --outdir ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if st, err := os.Stat(filepath.Join(dist, "app")); err != nil || st.IsDir() {
		t.Errorf("--outdir 里没有制品（%s）：%v", dist, err)
	}
}

// ③ 目标不猜：位置参数 / 绝对包路径 / `..` ⇒ 2。
func TestDevBuildSelf_UsageErrors(t *testing.T) {
	devSelfFixtureRoot(t, map[string]string{"core/pkg/foo.go": "package pkg\n"})
	cases := []struct {
		name string
		inv  *invocation
	}{
		{"位置参数", &invocation{path: []string{"dev", "build"}, kv: map[string][]string{}, args: []string{"x"}}},
		{"绝对包路径", devSelfBuildInv(map[string]string{"--pkg": "/tmp/whatever"})},
		{"出模块根", devSelfBuildInv(map[string]string{"--pkg": "core/../outside"})},
	}
	for _, c := range cases {
		if rc, _, _ := devSelfRun(t, c.inv); rc != 2 {
			t.Errorf("%s ⇒ 退 2，得到 %d", c.name, rc)
		}
	}
}

// ④ 裸 `dev test` ⇒ 按整模块跑（0）；有红 ⇒ 1 且贴原文；位置参数 ⇒ 2。
func TestDevTestSelf_DefaultWholeModule(t *testing.T) {
	devSelfFixtureRoot(t, map[string]string{
		"core/pkg/pass_test.go": "package pkg\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n",
	})
	rc, _, errb := devSelfRun(t, devSelfTestInv(nil))
	if rc != 0 {
		t.Fatalf("整模块全绿 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "按整模块跑") {
		t.Errorf("缺省口径要在 stderr 出声（「按整模块跑」）：%s", errb)
	}

	devSelfFixtureRoot(t, map[string]string{
		"core/pkg/red_test.go": "package pkg\n\nimport \"testing\"\n\nfunc TestRed(t *testing.T) { t.Fatal(\"selftest-red-marker\") }\n",
	})
	rc, _, errb = devSelfRun(t, devSelfTestInv(nil))
	if rc != 1 {
		t.Errorf("有红 ⇒ 退 1，得到 %d", rc)
	}
	if !strings.Contains(errb, "selftest-red-marker") {
		t.Errorf("红的时候没有贴测试原文：%s", errb)
	}

	bad := &invocation{path: []string{"dev", "test"}, kv: map[string][]string{}, args: []string{"x"}}
	if rc, _, _ := devSelfRun(t, bad); rc != 2 {
		t.Errorf("`dev test x` ⇒ 退 2，得到 %d", rc)
	}
}

// ⑤ 命令树 / 帮助面：两条命令的 usage 逐字写着自验档的形态（缺口判据 = `zerg dev edit --help` 那一面）。
func TestDevSelf_HelpSurface(t *testing.T) {
	want := map[string]string{
		"dev build": "zerg dev build [--pkg",
		"dev test":  "zerg dev test [--pkg",
	}
	for _, c := range commands {
		key := strings.Join(c.path, " ")
		prefix, ok := want[key]
		if !ok {
			continue
		}
		if !strings.HasPrefix(c.usage, prefix) {
			t.Errorf("%s 的 usage 不给自验档形态（要以 %q 起头）：%q", key, prefix, c.usage)
		}
		if len(c.fields) == 0 {
			t.Errorf("%s 没有 --json 字段表（help 与 emitSelected 都要它）", key)
		}
	}
	for k := range want {
		found := false
		for _, c := range commands {
			if strings.Join(c.path, " ") == k {
				found = true
			}
		}
		if !found {
			t.Errorf("命令树里没有 %s", k)
		}
	}
}

// 附：`--json` 包封里真有 artifact_dir（机器面可复跑）。
func TestDevBuildSelf_JSONArtifactDir(t *testing.T) {
	devSelfFixtureRoot(t, map[string]string{"core/cmd/app/main.go": "package main\n\nfunc main() {}\n"})
	inv := devSelfBuildInv(nil)
	inv.jsonGiven = true
	inv.fields = []string{"step", "verdict", "rc", "artifact_dir"}
	rc, out, errb := devSelfRun(t, inv)
	if rc != 0 {
		t.Fatalf("退 0，得到 %d · stderr=%s", rc, errb)
	}
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, out)
	}
	if len(env.Items) != 1 {
		t.Fatalf("要一条正文，得到 %d", len(env.Items))
	}
	dir := env.Items[0]["artifact_dir"]
	if dir == "" || env.Items[0]["verdict"] != "PASS" {
		t.Fatalf("机器面缺 artifact_dir / verdict：%+v", env.Items[0])
	}
	os.RemoveAll(dir)
}

// 附：目标全是库包 ⇒ 没有制品，但「过编译」就该是 0（✗ 拿 `no main packages to build` 冒充编不过）。
func TestDevBuildSelf_LibraryOnlyPackage(t *testing.T) {
	devSelfFixtureRoot(t, map[string]string{
		"core/pkg/foo.go": "package pkg\n\nfunc Add(a, b int) int { return a + b }\n",
	})
	rc, _, errb := devSelfRun(t, devSelfBuildInv(map[string]string{"--pkg": "core/pkg"}))
	if rc != 0 {
		t.Fatalf("库包过编译 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "库包只过编译") {
		t.Errorf("口径没出声（库包无制品）：%s", errb)
	}
}

// 附：`--dry-run` 零执行、零写盘（连临时目录都不建）。
func TestDevSelf_DryRunNoSideEffect(t *testing.T) {
	root := devSelfFixtureRoot(t, map[string]string{
		"core/pkg/bad.go": "package pkg\n\nfunc Broken() int { return \"not-an-int\" }\n",
	})
	before := devSelfSnapshot(t, root)
	for _, mk := range []func(map[string]string) *invocation{devSelfBuildInv, devSelfTestInv} {
		inv := mk(nil)
		inv.dryRun = true
		rc, _, errb := devSelfRun(t, inv)
		if rc != 0 {
			t.Errorf("dry-run ⇒ 退 0（不给判决），得到 %d · %s", rc, errb)
		}
		if !strings.Contains(errb, "[dry-run]") {
			t.Errorf("dry-run 没出计划件：%s", errb)
		}
	}
	after := devSelfSnapshot(t, root)
	if len(after) != len(before) {
		t.Errorf("dry-run 往仓里写了件：前 %d 件 / 后 %d 件", len(before), len(after))
	}
}
