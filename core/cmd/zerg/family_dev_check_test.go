// family_dev_check_test.go —— `zerg dev check --test` 的五组判据（D2 快验口）。
//
//	① 单包全过 ⇒ rc=0（且输出是 go test **原文**：`--- PASS:` / `ok  <模块>/<包>` 都在）
//	② 失败用例 ⇒ rc=1 且输出里有 `--- FAIL:` 行 + 失败原文（不摘要、不截尾）
//	③ `--run` 生效（只跑匹配的那几个 · 不匹配的那个一次都不出现）
//	④ 越界包（`./...` / 模块根 / 仓外前缀 / 绝对路径 / `..`）⇒ rc=2，且**一个字节都没跑**（stdout 空）
//	⑤ 超时 ⇒ rc=1 并**点名**包（`--timeout 1` 对 10s 的测）
//
// 夹具 = `t.TempDir()` 里的一个假仓根（`core/go.mod` + 几个小包）+ `ZERG_REPO` 指过去 ——
// 跑的是**真 go test**，只是模块根在仓外（不往仓里写任何东西 · 也不拖全仓的测试进来）。
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// devCheckTestFixture 建一个最小假仓根：`core/go.mod` + 给定的包文件（rel 相对仓根）。
func devCheckTestFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("建目录失败（%s）：%v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("写夹具失败（%s）：%v", rel, err)
		}
	}
	write("core/go.mod", "module devcheckfixture\n\ngo 1.21\n")
	for rel, content := range files {
		write(rel, content)
	}
	return root
}

// devCheckTestInv 组一发 `dev check` 的 invocation（没有位置参数 · 不给 --json）。
func devCheckTestInv(kv map[string][]string) *invocation {
	return &invocation{path: []string{"dev", "check"}, kv: kv}
}

func devCheckTestRun(t *testing.T, kv map[string][]string) (rc int, out, errb string) {
	t.Helper()
	var o, e bytes.Buffer
	rc = cmdDevCheck(devCheckTestInv(kv), &o, &e)
	return rc, o.String(), e.String()
}

// ① 单包全过 ⇒ 0；输出是原文；`-count=1` 让第二趟不读缓存。
func TestDevCheckTest_PassPackage(t *testing.T) {
	root := devCheckTestFixture(t, map[string]string{
		"core/pkgpass/pass_test.go": `package pkgpass

import "testing"

func TestPass(t *testing.T) { t.Log("devcheck-passthrough-marker") }
`,
	})
	t.Setenv("ZERG_REPO", root)

	rc, out, errb := devCheckTestRun(t, map[string][]string{
		"--test": {"true"},
		"--pkg":  {"core/pkgpass"},
	})
	if rc != exitOK {
		t.Fatalf("全过的包应 rc=0，实得 %d（stderr：%s）", rc, errb)
	}
	// 非 `-v` 档 go test 对通过的包只印一行 `ok  <模块>/<包>  <耗时>` —— 这行必须是**原文**
	// （我们一个字节都不加、不减；失败时的 `--- FAIL:` 原文由下一组判据盯）。
	if !strings.Contains(out, "ok  	devcheckfixture/pkgpass") {
		t.Errorf("透传面缺 go test 的 `ok` 行：%q", out)
	}
	if strings.Contains(out, "…") || strings.Contains(out, "摘要") {
		t.Errorf("stdout 里出现了本命令自己的措辞（说明不是原样透传）：%q", out)
	}

	// -count=1：同一发再跑一次，第二趟**不许**是 `(cached)`。
	rc2, out2, errb2 := devCheckTestRun(t, map[string][]string{
		"--test": {"true"},
		"--pkg":  {"core/pkgpass"},
	})
	if rc2 != exitOK {
		t.Fatalf("第二趟应 rc=0，实得 %d（stderr：%s）", rc2, errb2)
	}
	if strings.Contains(out2, "(cached)") {
		t.Errorf("第二趟走了测试缓存 ⇒ 没带 `-count=1`：%q", out2)
	}
}

// ② 失败用例 ⇒ 1；`FAIL` 行与失败原文都在（原样透传 · 不摘要）。
func TestDevCheckTest_FailingPackage(t *testing.T) {
	root := devCheckTestFixture(t, map[string]string{
		"core/pkgfail/fail_test.go": `package pkgfail

import "testing"

func TestFail(t *testing.T) { t.Fatal("devcheck-boom") }
`,
	})
	t.Setenv("ZERG_REPO", root)

	rc, out, errb := devCheckTestRun(t, map[string][]string{
		"--test": {"true"},
		"--pkg":  {"core/pkgfail"},
	})
	if rc != exitFail {
		t.Fatalf("有失败用例应 rc=1，实得 %d（stdout：%s · stderr：%s）", rc, out, errb)
	}
	all := out + errb
	if !strings.Contains(all, "--- FAIL: TestFail") {
		t.Errorf("输出缺 `--- FAIL:` 行：stdout=%q stderr=%q", out, errb)
	}
	if !strings.Contains(all, "devcheck-boom") {
		t.Errorf("失败原文被摘要掉了（缺 `devcheck-boom`）：stdout=%q stderr=%q", out, errb)
	}
	if !strings.Contains(errb, "退码 1") {
		t.Errorf("本命令自己的收尾行没点名退码 1：%q", errb)
	}
}

// ③ `--run` 生效：只跑匹配的，不匹配的那条一次都不许出现。
func TestDevCheckTest_RunRegexScopes(t *testing.T) {
	root := devCheckTestFixture(t, map[string]string{
		"core/pkgmix/mix_test.go": `package pkgmix

import "testing"

func TestAlphaPass(t *testing.T) {}

func TestBetaFail(t *testing.T) { t.Fatal("devcheck-beta-should-not-run") }
`,
	})
	t.Setenv("ZERG_REPO", root)

	rc, out, errb := devCheckTestRun(t, map[string][]string{
		"--test": {"true"},
		"--pkg":  {"core/pkgmix"},
		"--run":  {"^TestAlphaPass$"},
	})
	if rc != exitOK {
		t.Fatalf("只跑通过的那条应 rc=0，实得 %d（stdout：%s · stderr：%s）", rc, out, errb)
	}
	all := out + errb
	if strings.Contains(all, "TestBetaFail") || strings.Contains(all, "devcheck-beta-should-not-run") {
		t.Errorf("`--run ^TestAlphaPass$` 没生效 —— 不匹配的用例也跑了：stdout=%q stderr=%q", out, errb)
	}

	// 坏正则 ⇒ 用法错 2（不交给 go 去报一句听不懂的）。
	rcBad, outBad, _ := devCheckTestRun(t, map[string][]string{
		"--test": {"true"},
		"--pkg":  {"core/pkgmix"},
		"--run":  {"("},
	})
	if rcBad != exitUsage {
		t.Errorf("坏 `--run` 正则应 rc=2，实得 %d（stdout：%s）", rcBad, outBad)
	}
}

// ④ 越界包 ⇒ 2，且**零执行**（stdout 一个字节都没有）。
func TestDevCheckTest_RejectsOutOfBoundsPackages(t *testing.T) {
	root := devCheckTestFixture(t, nil)
	t.Setenv("ZERG_REPO", root)

	for _, pkg := range []string{
		"./...",
		"core/...",
		"core/cmd/...",
		"shared/pkg",
		"scripts/exportnames",
		"/abs/core/pkg",
		"core/../shared",
		"../core/pkg",
		"cmd/zerg",
		"core", // 模块根 = 整个模块，快验口不收
		"*",
	} {
		t.Run(strings.NewReplacer("/", "_", ".", "dot", "*", "star").Replace(pkg), func(t *testing.T) {
			rc, out, errb := devCheckTestRun(t, map[string][]string{
				"--test": {"true"},
				"--pkg":  {pkg},
			})
			if rc != exitUsage {
				t.Fatalf("越界包 %q 应 rc=2，实得 %d（stdout=%q stderr=%q）", pkg, rc, out, errb)
			}
			if out != "" {
				t.Errorf("越界包 %q 不该跑任何东西（stdout 应为空）：%q", pkg, out)
			}
			if !strings.Contains(errb, "白名单") && !strings.Contains(errb, "通配") && !strings.Contains(errb, "绝对路径") {
				t.Errorf("拒执文案没点名越界理由（%q）：%q", pkg, errb)
			}
		})
	}

	// 缺 --pkg ⇒ 2（空转不许放绿）。
	rc, out, _ := devCheckTestRun(t, map[string][]string{"--test": {"true"}})
	if rc != exitUsage || out != "" {
		t.Errorf("缺 --pkg 应 rc=2 且零输出，实得 rc=%d stdout=%q", rc, out)
	}
}

// ⑤ 超时 ⇒ 1 并点名包（`--timeout 1` vs 睡 10s 的测）。
func TestDevCheckTest_TimeoutNamesPackage(t *testing.T) {
	root := devCheckTestFixture(t, map[string]string{
		"core/pkgslow/slow_test.go": `package pkgslow

import (
	"testing"
	"time"
)

func TestSlow(t *testing.T) { time.Sleep(10 * time.Second) }
`,
	})
	t.Setenv("ZERG_REPO", root)

	rc, _, errb := devCheckTestRun(t, map[string][]string{
		"--test":    {"true"},
		"--pkg":     {"core/pkgslow"},
		"--timeout": {"1"},
	})
	if rc != exitFail {
		t.Fatalf("超时应 rc=1，实得 %d（stderr：%s）", rc, errb)
	}
	if !strings.Contains(errb, "超时") {
		t.Errorf("超时文案缺「超时」：%q", errb)
	}
	if !strings.Contains(errb, "core/pkgslow") {
		t.Errorf("超时**没点名包**：%q", errb)
	}
}

// ---- `--syntax` 档的目标归一（GAP-20261029-14）------------------------------------------
//
// 判据：仓根相对 / 模块相对两种写法都得编得成；`agent/` 的件不许被「只认 core」拒掉；
// 真类型错必须红；越界目标必须**零执行**（stdout 一个字节都没有 —— 拒执不该有副作用）。

// devCheckSyntaxFixture 在基础夹具上加 `agent/go.mod`（双模块仓根）。
func devCheckSyntaxFixture(t *testing.T) string {
	t.Helper()
	root := devCheckTestFixture(t, nil)
	p := filepath.Join(root, "agent", "go.mod")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("建 agent 模块目录失败：%v", err)
	}
	if err := os.WriteFile(p, []byte("module devcheckagent\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("写 agent/go.mod 失败：%v", err)
	}
	return root
}

// ⑥ 仓根相对 `--pkg core/…`、旧形态 `--pkg ./…`、`--file agent/…` 三条都编得成；
// 同一包给两次只编一次（去重键是「模块 + 包实参」）。
func TestDevCheckSyntax_RepoSelfPaths(t *testing.T) {
	root := devCheckSyntaxFixture(t)
	if err := os.MkdirAll(filepath.Join(root, "core", "pkgok"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "pkgok", "ok.go"),
		[]byte("package pkgok\n\nfunc Add(a, b int) int { return a + b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "agent", "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "agent", "backend", "ok.go"),
		[]byte("package backend\n\nfunc Name() string { return \"agent-ok\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_REPO", root)

	// ① 仓根相对形态（旧实现会拼成 core/core/pkgok ⇒ stat 不到 ⇒ 假红）。
	rc, out, errb := devCheckTestRun(t, map[string][]string{
		"--syntax": {"true"},
		"--pkg":    {"core/pkgok"},
	})
	if rc != exitOK {
		t.Fatalf("`--pkg core/pkgok` 应 rc=0，实得 %d（stdout=%q stderr=%q）", rc, out, errb)
	}
	if !strings.Contains(out, "core/pkgok") {
		t.Errorf("人面标签应为仓根相对 core/pkgok：%q", out)
	}

	// ② `agent/` 的件（旧实现一律「件不在 core 模块下」⇒ 2）。
	rc, out, errb = devCheckTestRun(t, map[string][]string{
		"--syntax": {"true"},
		"--file":   {"agent/backend/ok.go"},
	})
	if rc != exitOK {
		t.Fatalf("`--file agent/backend/ok.go` 应 rc=0，实得 %d（stdout=%q stderr=%q）", rc, out, errb)
	}
	if !strings.Contains(out, "agent/backend") {
		t.Errorf("agent 件应归到 agent 模块（标签缺 agent/backend）：%q", out)
	}

	// ③ 旧形态逐字不变：`--pkg ./pkgok` 仍是 core 模块相对。
	rc, out, errb = devCheckTestRun(t, map[string][]string{
		"--syntax": {"true"},
		"--pkg":    {"./pkgok"},
	})
	if rc != exitOK || !strings.Contains(out, "core/pkgok") {
		t.Fatalf("旧形态 `--pkg ./pkgok` 应 rc=0 且标签 core/pkgok，实得 %d（stdout=%q stderr=%q）", rc, out, errb)
	}

	// ④ 包 + 同包的件 ⇒ 去重成一次编译。
	rc, out, _ = devCheckTestRun(t, map[string][]string{
		"--syntax": {"true"},
		"--pkg":    {"core/pkgok"},
		"--file":   {"core/pkgok/ok.go"},
	})
	if rc != exitOK {
		t.Fatalf("包 + 同包的件应 rc=0（去重），实得 %d（stdout=%q）", rc, out)
	}
	if n := strings.Count(out, "core/pkgok"); n != 1 {
		t.Errorf("同一包给两次应只编一次，现读 %d 行：%q", n, out)
	}
}

// ⑦ 真类型错 ⇒ rc=2（不许假绿），且 go 的判决原样留在输出里。
func TestDevCheckSyntax_TypeErrorFails(t *testing.T) {
	root := devCheckSyntaxFixture(t)
	if err := os.MkdirAll(filepath.Join(root, "core", "pkgbad"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "pkgbad", "bad.go"),
		[]byte("package pkgbad\n\nfunc Broken() int { return \"not-an-int\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_REPO", root)
	rc, out, errb := devCheckTestRun(t, map[string][]string{
		"--syntax": {"true"},
		"--pkg":    {"core/pkgbad"},
	})
	if rc != exitUsage {
		t.Fatalf("类型错应 rc=2，实得 %d（stdout=%q stderr=%q）", rc, out, errb)
	}
	if !strings.Contains(out, "不过") {
		t.Errorf("人面没标「不过」：%q", out)
	}
	if !strings.Contains(errb, "类型面**不过**") {
		t.Errorf("收尾没给结论：%q", errb)
	}
}

// ⑧ 越界目标（模块根 / 通配 / `..` / 绝对路径 / 仓外模块 / 非 .go 件）⇒ rc=2 且**零执行**：
// stdout 一个字节都没有（连 go 子进程的痕迹都不该有）。
func TestDevCheckSyntax_RejectsOutOfBounds(t *testing.T) {
	root := devCheckSyntaxFixture(t)
	t.Setenv("ZERG_REPO", root)
	for _, kv := range []map[string][]string{
		{"--syntax": {"true"}, "--pkg": {"core"}},
		{"--syntax": {"true"}, "--pkg": {"agent"}},
		{"--syntax": {"true"}, "--pkg": {"core/..."}},
		{"--syntax": {"true"}, "--pkg": {"./..."}},
		{"--syntax": {"true"}, "--pkg": {"core/../shared"}},
		{"--syntax": {"true"}, "--pkg": {"/abs/core/x"}},
		{"--syntax": {"true"}, "--pkg": {"core/cmd/*"}},
		{"--syntax": {"true"}, "--file": {"shared/x.go"}},
		{"--syntax": {"true"}, "--file": {"core/x.txt"}},
	} {
		rc, out, errb := devCheckTestRun(t, kv)
		if rc != exitUsage {
			t.Errorf("%v 应 rc=2，实得 %d（stderr=%q）", kv, rc, errb)
		}
		if out != "" {
			t.Errorf("%v 应零执行（stdout 空），实得 %q", kv, out)
		}
	}
}
