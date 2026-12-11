// cli_work_run_test.go —— `zerg work run` 三档（test / vet / build）的**判决**行为面。
//
// 钉住 2026-11-04 实测的三条（GAP-20261101-09：对话里的模型只能靠 work run 自验编译）：
//
//	① `go vet -json` 有诊断也退 0 ⇒ 旧实现把 vet 的发现报成「通过」（假绿）⇒ 负控：printf 误用必须红；
//	② 单包 `--build` 会把 main 包制品写进 core/（实测 `core/m` 落盘）⇒ 正控：跑完 core/m 不在；
//	③ TMPDIR 指到不存在目录 ⇒ go 在 `creating work dir` 即死（环境坏）⇒ 必须回落系统临时根、不许冒充「编不过」。
//
// ★ 用 zergBinaryFromSource（**现编源码**）而不是 bin/zerg：否则测的是旧制品，改了实现也是绿的。
package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestWorkRunVetRedOnVetFinding —— vet 档：有诊断必须真红；干净包仍是绿。
func TestWorkRunVetRedOnVetFinding(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	synthGoModule(t, root)
	mustWrite(t, filepath.Join(root, "core", "vetpkg", "v.go"),
		"package vetpkg\n\nimport \"fmt\"\n\nfunc VetBad() { fmt.Printf(\"%d\", \"str\") }\n")

	rc, out, errb := execCase(t, bin, root, "work", "run", "--vet", "--pkg", "./vetpkg")
	if rc != 1 {
		t.Fatalf("vet 有诊断 ⇒ 退 1，得到 %d · stdout=%s · stderr=%s", rc, out, errb)
	}
	if strings.Contains(out, "通过") {
		t.Fatalf("vet 有诊断却报「通过」（假绿）· stdout=%s", out)
	}
	if !strings.Contains(errb, "检查不过") || !strings.Contains(errb, "Printf") {
		t.Fatalf("vet 失败既没说「检查不过」也没带诊断原文 · stderr=%s", errb)
	}

	// 正控：干净包不许被连坐。
	rc, out, errb = execCase(t, bin, root, "work", "run", "--vet", "--pkg", "./pkg")
	if rc != 0 || !strings.Contains(out, "检查通过") {
		t.Fatalf("干净包 vet 应绿，得到 rc=%d · stdout=%s · stderr=%s", rc, out, errb)
	}
}

// TestWorkRunBuildLeavesNoArtifact —— build 档：判决对、制品零落盘（main 包最容易把可执行文件写进 cwd）。
func TestWorkRunBuildLeavesNoArtifact(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	synthGoModule(t, root)
	mustWrite(t, filepath.Join(root, "core", "cmd", "m", "main.go"), "package main\n\nfunc main() {}\n")

	rc, out, errb := execCase(t, bin, root, "work", "run", "--build", "--pkg", "./cmd/m")
	if rc != 0 {
		t.Fatalf("能编的 main 包 ⇒ 退 0，得到 %d · stdout=%s · stderr=%s", rc, out, errb)
	}
	if !strings.Contains(out, "构建通过") {
		t.Fatalf("build 成功没报「构建通过」· stdout=%s", out)
	}
	if _, err := os.Stat(filepath.Join(root, "core", "m")); err == nil {
		t.Fatalf("--build 把制品写进了 core/m ⇒ 污染工作树（脏件会进提交/进门）")
	}

	// 失败面：编不过必须 rc=1，且只回尾行（不是整屏）。
	mustWrite(t, filepath.Join(root, "core", "broken", "b.go"), "package broken\n\nfunc F() { undefinedSymbol() }\n")
	rc, _, errb = execCase(t, bin, root, "work", "run", "--build", "--pkg", "./broken")
	if rc != 1 || !strings.Contains(errb, "构建不过") {
		t.Fatalf("编不过应 rc=1 且报「构建不过」，得到 rc=%d · stderr=%s", rc, errb)
	}
	if strings.Count(errb, "\n") > 40 {
		t.Fatalf("失败输出没有收口（>40 行）· stderr=%s", errb)
	}
}

// TestWorkRunTestCountsAndZeroCaseGate —— test 档：真读数（跑了几个用例）、假绿闸、失败用例点名。
func TestWorkRunTestCountsAndZeroCaseGate(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	synthGoModule(t, root)

	rc, out, errb := execCase(t, bin, root, "work", "run", "--test", "--pkg", "./pkg", "--run", "TestOK")
	if rc != 0 {
		t.Fatalf("绿用例 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "跑了 1 个用例") {
		t.Fatalf("test2json 读数没对上（应「跑了 1 个用例」）· stdout=%s", out)
	}

	// `-run` 没匹配 ⇒ go test 退 0（假绿）⇒ 本命令必须非绿。
	rc, out, errb = execCase(t, bin, root, "work", "run", "--test", "--pkg", "./pkg", "--run", "TestNope")
	if rc == 0 {
		t.Fatalf("0 个用例却退 0（假绿）· stdout=%s", out)
	}
	if !strings.Contains(errb, "假绿") {
		t.Fatalf("0 用例没点明假绿 · stderr=%s", errb)
	}

	// 真红：点名失败用例。
	rc, _, errb = execCase(t, bin, root, "work", "run", "--test", "--pkg", "./pkg", "--run", "TestBad")
	if rc != 1 || !strings.Contains(errb, "用例失败") || !strings.Contains(errb, "TestBad") {
		t.Fatalf("失败用例应 rc=1、报「用例失败」并点名，得到 rc=%d · stderr=%s", rc, errb)
	}
}

// TestWorkRunTestBuildFailureNotZeroCases —— 测试包编不过时不许说「-run 没匹配」（两种病同治会误导改法）。
func TestWorkRunTestBuildFailureNotZeroCases(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	synthGoModule(t, root)
	mustWrite(t, filepath.Join(root, "core", "badpkg", "x_test.go"),
		"package badpkg\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { undefinedSymbol() }\n")

	rc, _, errb := execCase(t, bin, root, "work", "run", "--test", "--pkg", "./badpkg")
	if rc != 1 {
		t.Fatalf("测试包编不过 ⇒ 退 1，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "构建失败") {
		t.Fatalf("没说「构建失败」· stderr=%s", errb)
	}
	if strings.Contains(errb, "跑了 0 个用例") {
		t.Fatalf("把「编不过」误报成「0 个用例 / -run 没匹配」⇒ 改法会被带偏 · stderr=%s", errb)
	}
}

// TestWorkRunTMPDIRFallback —— TMPDIR 坏 = 环境坏，不许冒充「代码编不过」。
func TestWorkRunTMPDIRFallback(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("回落源是 getconf DARWIN_USER_TEMP_DIR（macOS）")
	}
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	synthGoModule(t, root)

	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ZERG_REPO=") || strings.HasPrefix(kv, "TMPDIR=") ||
			strings.HasPrefix(kv, "ZERG_STATE_DIR=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "ZERG_REPO="+root, "ZERG_STATE_DIR="+filepath.Join(root, "state"),
		"TMPDIR="+filepath.Join(root, "nope", "nothere"))

	cmd := exec.Command(bin, "work", "run", "--build", "--pkg", "./pkg")
	cmd.Env = env
	cmd.Dir = root
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("TMPDIR 坏但应回落系统临时根后编过，得到 %v · stdout=%s · stderr=%s", err, out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "回落") {
		t.Fatalf("回落了却没出声（模型会以为环境正常）· stderr=%s", errb.String())
	}
	if !strings.Contains(out.String(), "构建通过") {
		t.Fatalf("没报「构建通过」· stdout=%s", out.String())
	}
}
