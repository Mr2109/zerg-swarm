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
