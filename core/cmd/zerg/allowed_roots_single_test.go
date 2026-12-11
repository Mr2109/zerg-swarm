// allowed_roots_single_test.go —— 允许根**单点**判据（2026-11-08）
//
// 病灶（实测）：同一件允许根判据被实现三遍、各说一套 ——
//
//	· `zerg fs read  <件> --allow-sibling-repo Zerg-docs` ⇒ 能读
//	· `zerg fs write <件> --allow-sibling-repo Zerg-docs` ⇒ 能写
//	· `zerg code show <同一件>` ⇒ rc=2「目标不在允许根内」（该族根本没有这枚旗标）
//
// 一轮对话 115 次调用、21 次失败后放弃（chat_20261108_002538_cf8794）。
//
// 本件钉三件事：
//
//	① `code show` 接 `--allow-sibling-repo`（与 `fs read` 同名同义同解析）⇒ 能读兄弟仓件；
//	② 同一输入下 `fs read` 与 `code show` 的**允许根判定逐字一致**（单点的可观测证据）；
//	③ 三类判词都带**可照抄的下一步**（不在允许根 / 多余位置参数 / 行引用解析不到）。
package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// execAtRepo —— 起真二进制、**显式钉死同一仓根**（`ZERG_REPO`）并指定 cwd。
//
// ★ 为什么不用 `execCaseAt`：各命令族的**根解析**各有回落（`fs` 面与 `code` 面在临时夹具上
// 可能落到不同的根）。本件要证的是「同一输入 ⇒ 同一允许根判定」，根必须先钉成同一枚
// （这也正是实测现场：同一个 `$PWD`、同一个仓）。`ZERG_REPO_ROOT` 一并剔掉，免两个旋钮打架。
func execAtRepo(t *testing.T, bin, root string, argv ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, argv...)
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ZERG_REPO=") || strings.HasPrefix(kv, "ZERG_REPO_ROOT=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "ZERG_REPO="+root)
	cmd.Env = env
	cmd.Dir = root
	cmd.Stdin = strings.NewReader("")
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	rc := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("起不了 bin/zerg：%v", err)
		}
		rc = ee.ExitCode()
	}
	return rc, out.String(), errb.String()
}

// allowedRootVerdictLine —— 取 stderr 里「允许根」那一行（判词首行），用于两个面对拍。
func allowedRootVerdictLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		if strings.Contains(ln, "目标不在允许根内") {
			return strings.TrimSpace(ln)
		}
	}
	return ""
}

// TestAllowedRoots_CodeShowSiblingFlagSameResolver —— ① ＋ ②。
func TestAllowedRoots_CodeShowSiblingFlagSameResolver(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "")
	// 根解析认 cwd 的并排仓：`.git` 在 ⇒ 根 = 本临时仓（✗ 不许回落到真仓）。
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sib := filepath.Join(filepath.Dir(root), "Zerg-docs")
	mustWrite(t, filepath.Join(sib, "README.md"), "SIB_LINE_ONE\nSIB_LINE_TWO\n")

	// ① 不带旗标 ⇒ 仍 rc≠0，且判词**点名旗标**并给一行可照抄示例（B①）。
	rcShow, _, errShow := execAtRepo(t, bin, root, "code", "show", "../Zerg-docs/README.md:1")
	if rcShow == 0 {
		t.Fatalf("★ `code show ../Zerg-docs/…` 不带旗标必须非 0，实际 rc=0")
	}
	if !strings.Contains(errShow, "不在允许根内") {
		t.Fatalf("★ 判词应是「目标不在允许根内」，实际：%s", errShow)
	}
	if !strings.Contains(errShow, "--allow-sibling-repo") || !strings.Contains(errShow, "Zerg-docs") {
		t.Fatalf("★ B①：判词必须点名 `--allow-sibling-repo Zerg-docs`（可照抄），实际：%s", errShow)
	}
	if !strings.Contains(errShow, "code show README.md:<行> --allow-sibling-repo Zerg-docs") {
		t.Fatalf("★ B①：判词必须给一行**真命令**（示例逐字），实际：%s", errShow)
	}

	// ② 同一输入两个面 ⇒ 允许根判定**逐字一致**（单点：不是两套碰巧一样）。
	rcRead, _, errRead := execAtRepo(t, bin, root, "fs", "read", "../Zerg-docs/README.md")
	if rcRead != rcShow {
		t.Fatalf("★ 同一输入 fs read rc=%d、code show rc=%d —— 允许根判据仍是两套", rcRead, rcShow)
	}
	if a, b := allowedRootVerdictLine(errShow), allowedRootVerdictLine(errRead); a == "" || a != b {
		t.Fatalf("★ 同一输入两个面的允许根判词不一致：\n  code show: %s\n  fs read:   %s", a, b)
	}

	// ①′ 带旗标 ⇒ 兄弟仓件读得到（路径相对兄弟仓根，与 fs read 同口径）。
	rcOK, outOK, errOK := execAtRepo(t, bin, root, "code", "show", "README.md:1", "--allow-sibling-repo", "Zerg-docs")
	if rcOK != 0 {
		t.Fatalf("★ `code show README.md:1 --allow-sibling-repo Zerg-docs` 应 rc=0，实际 %d · %s", rcOK, errOK)
	}
	if !strings.Contains(outOK, "SIB_LINE_ONE") {
		t.Fatalf("★ 输出里没有兄弟仓件的内容：%q", outOK)
	}
	if rcR, outR, errR := execAtRepo(t, bin, root, "fs", "read", "README.md", "--allow-sibling-repo", "Zerg-docs"); rcR != 0 || !strings.Contains(outR, "SIB_LINE_ONE") {
		t.Fatalf("★ 同口径的 `fs read` 应 rc=0 且读到同一件，实际 %d · out=%q · err=%s", rcR, outR, errR)
	}
}

// TestAllowedRoots_CodeFindSiblingFlag —— `code find` 的 `--path` 也走同一解析（✗ 第二套判据）。
func TestAllowedRoots_CodeFindSiblingFlag(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sib := filepath.Join(filepath.Dir(root), "Zerg-docs")
	mustWrite(t, filepath.Join(sib, "README.md"), "FIND_ME_SIBLING\n")

	// 不带旗标 ⇒ 拒，且判词点名旗标（同一条判词模板）。
	rcBad, _, errBad := execAtRepo(t, bin, root, "code", "find", "FIND_ME_SIBLING", "--path", "../Zerg-docs")
	if rcBad == 0 {
		t.Fatalf("★ `code find` 扫到兄弟仓应拒（未给旗标），实际 rc=0")
	}
	if !strings.Contains(errBad, "--allow-sibling-repo") {
		t.Fatalf("★ B①：`code find` 的拒执判词也要点名旗标，实际：%s", errBad)
	}
	// 带旗标 ⇒ 扫兄弟仓根。
	rcOK, out, errOK := execAtRepo(t, bin, root, "code", "find", "FIND_ME_SIBLING", "--path", ".", "--allow-sibling-repo", "Zerg-docs")
	if rcOK != 0 {
		t.Fatalf("★ `code find … --path . --allow-sibling-repo Zerg-docs` 应 rc=0，实际 %d · %s", rcOK, errOK)
	}
	if !strings.Contains(out, "FIND_ME_SIBLING") {
		t.Fatalf("★ 没扫到兄弟仓里的那一条：%q", out)
	}
}

// TestArityHint_ArgvArrayForSpacedPaths —— B②：多余位置参数要给「路径含空格 ⇒ argv 数组」。
//
// 实测：`/Volumes/AHZ/00 项目/…` 被外壳切成两枚，同一轮连撞 4 次；旧判词只说「只收 1 个」。
func TestArityHint_ArgvArrayForSpacedPaths(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "")

	rc, _, errb := execAtRepo(t, bin, root, "code", "show", "a", "b")
	if rc == 0 {
		t.Fatalf("★ 多余位置参数必须非 0")
	}
	if !strings.Contains(errb, "多余位置参数") {
		t.Fatalf("★ 应是「多余位置参数」判词，实际：%s", errb)
	}
	for _, want := range []string{"空格", "argv 数组", "[\"zerg\", \"code\", \"show\""} {
		if !strings.Contains(errb, want) {
			t.Fatalf("★ B②：判词缺 %q（要能照抄 argv 数组），实际：%s", want, errb)
		}
	}
}
