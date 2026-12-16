// cli_exec_test.go —— 命令面契约测试的**第三层**：纯 Go `os/exec` + **自写合成夹具**（不引依赖）。
//
// 为什么还要有这一层（§九 M17「三层测试落点」）：进程内的两层测的是**同一份进程状态** ——
// 而命令面真实的用法里有三件进程内测不到的东西：① 真二进制的退出码（`os.Exit` 之后才是终值）；
// ② **透传型命令**（`zerg gate …`）把口令原样交给被包的脚本、退码原样转出（薄壳不翻译）；
// ③ 「仓根从哪儿解析」这条路径（`ZERG_REPO` → 可执行文件上溯 → cwd 上溯）。
//
// 合成夹具的形状（**不碰真仓**）：一个临时仓根，里面只放两件判据要的东西 ——
//
//	`<夹具>/core/internal/version/version.go`（仓根判据：`repoRoot()` 认的就是它）
//	`<夹具>/scripts/gates/precommit-gates.sh`（被透传的脚本：退码由它自己定）
//
// 然后 `ZERG_REPO=<夹具>` 起真二进制 ⇒ 测「脚本退多少、命令面就退多少」。
//
// 纪律：`bin/zerg` 不在就 **t.Skip**（本层不自己构建 —— 构建一律走 `zerg build all --only cli`）。
package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// syntheticRepo 建一个最小合成仓根：只有仓根判据件与被透传的脚本。
func syntheticRepo(t *testing.T, scriptBody string) string {
	t.Helper()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "core", "internal", "version", "version.go"),
		"package version\n")
	mustWrite(t, filepath.Join(root, "scripts", "gates", "precommit-gates.sh"),
		"#!/usr/bin/env bash\nset -u\n"+scriptBody)
	if err := os.Chmod(filepath.Join(root, "scripts", "gates", "precommit-gates.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// zergBinary 找真制品；找不到 ⇒ 交给调用方 Skip。
//
// ★ 缺口（2026-11-20 实测）：本族用例只认已编译的 bin/zerg ⇒ 改了源码没 make build 时，
// 用例要么假红（新旗标报「未知旗标」）要么假绿（旧行为照样通过），白查一轮。
// 这里加一道新鲜度闸：二进制比源码旧 ⇒ 直接 Fatalf 点名「先 make build」，✗ 不静默用旧件。
func zergBinary(t *testing.T) string {
	t.Helper()
	p := filepath.Join("..", "..", "..", "bin", "zerg")
	if _, err := os.Stat(p); err != nil {
		t.Skipf("bin/zerg 不在（本层不自己构建；构建走 zerg build all --only cli）：%v", err)
	}
	if newer, name := zergSourceNewerThan(p); newer {
		t.Fatalf("bin/zerg 比源码旧（最新改动：%s）⇒ 先跑 `make build` 再跑用例；"+
			"✗ 不拿旧二进制判源码行为（会假红/假绿）", name)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// execCase 起真二进制跑一条命令（stdin 一律空 ⇒ 无 TTY、零提示词）。
func execCase(t *testing.T, bin, repo string, argv ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, argv...)
	cmd.Env = append(os.Environ(), "ZERG_REPO="+repo)
	cmd.Stdin = strings.NewReader("")
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	rc := 0
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else {
			t.Fatalf("起不了 bin/zerg：%v", err)
		}
	}
	return rc, out.String(), errb.String()
}

// TestCLIExecPassthroughCarriesScriptExitCode —— **透传**（§九 M11 `G1-a`）：脚本退 1 / 3 ⇒ 命令面
// 退同一码（不是「非 0 一律 1」）；**脚本退 2 ⇒ 命令面退 8**（缺口 `GAP-20260928-152`：脚本的 2 =
// 不给结论、命令面的 2 = 用法错 ⇒ 这一格归一，否则同数字两义）。
func TestCLIExecPassthroughCarriesScriptExitCode(t *testing.T) {
	bin := zergBinary(t)
	listBody := "case \"${1:-}\" in --list) echo '── 步骤清单（scope 模式 名称）──'; echo 'docs 合成步'; echo '共 1 步'; exit 0 ;; esac\n"
	for _, want := range []int{1, 3} {
		root := syntheticRepo(t, listBody+"exit "+string(rune('0'+want))+"\n")
		rc, _, errb := execCase(t, bin, root, "gate", "run", "--scope", "gates")
		if rc != want {
			t.Errorf("合成脚本退 %d ⇒ 命令面退 %d（薄壳只转发、不翻译：两值必须相等）· stderr=%s", want, rc, errb)
		}
	}
	// 唯一归一的那一格：脚本 2（不给结论）⇒ 命令面 8（blocked）。
	root := syntheticRepo(t, listBody+"exit 2\n")
	rc, _, errb := execCase(t, bin, root, "gate", "run", "--scope", "gates")
	if rc != 8 {
		t.Errorf("合成脚本退 2（不给结论）⇒ 命令面退 8（GAP-20260928-152；命令面的 2 只给用法错），得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "自身不给结论") {
		t.Errorf("归一那一发要在 stderr 说明「脚本自身不给结论 ⇒ 归 8」：%q", errb)
	}
}

// TestCLIExecPassthroughListIsVerbatim —— `--list` 逐字透传：命令面的输出**就是**脚本的输出。
func TestCLIExecPassthroughListIsVerbatim(t *testing.T) {
	bin := zergBinary(t)
	body := "case \"${1:-}\" in --list) echo '── 步骤清单（scope 模式 名称）──'; echo 'docs 合成步'; echo '共 1 步'; exit 0 ;; esac\nexit 0\n"
	root := syntheticRepo(t, body)
	rc, out, errb := execCase(t, bin, root, "gate", "ls")
	if rc != 0 {
		t.Fatalf("gate ls 退码 = %d（要 0）· stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "docs 合成步") {
		t.Errorf("命令面没有把合成脚本的输出原样转出：%q", out)
	}
	scriptOut, err := exec.Command(filepath.Join(root, "scripts", "gates", "precommit-gates.sh"), "--list").Output()
	if err != nil {
		t.Fatal(err)
	}
	if out != string(scriptOut) {
		t.Errorf("`zerg gate ls` 与脚本直跑**逐字节不同**：\n命令面=%q\n脚本  =%q", out, string(scriptOut))
	}
}

// TestCLIExecNoTTYNoPrompt —— 无 TTY 下**零提示词**（§4.1 K6）：stdout/stderr 里不许出现问句。
func TestCLIExecNoTTYNoPrompt(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	for _, argv := range [][]string{{"version"}, {"help"}, {"gate", "ls"}} {
		rc, out, errb := execCase(t, bin, root, argv...)
		if rc != 0 {
			t.Errorf("%v 退码 = %d（要 0）· stderr=%s", argv, rc, errb)
		}
		for _, pat := range []string{"[y/N]", "(y/n)", "按回车", "请输入", "确认吗", "password", "Password"} {
			if strings.Contains(out+errb, pat) {
				t.Errorf("%v 的输出里出现提示词 %q（无 TTY 必须零提示词）", argv, pat)
			}
		}
	}
}

// zergSourceNewerThan —— 有没有比 bin 更新的 Go 源码（只看 core/ 下的 .go，跳过 _test.go）。
// 返回 (是否更新, 最新那件的相对路径)。
func zergSourceNewerThan(binPath string) (bool, string) {
	// ★ GAP-20261128-07（实测 2026-11-28）：**物化索引树里 mtime 判据恒假**。
	//
	// 提交闸把仓物化到同级 `.zerg-gate-idx-*` 后跑本包（日志 `_rootfp.log` 的 `仓根=` 即物化树），
	// 而物化时**不保 mtime** ⇒ 树里每件 `.go` 的 mtime 都是物化时刻 ⇒「源码比 bin 新」必成立。
	// 实测后果：本闸在门里 66 条用例全红（全报「bin/zerg 比源码旧（zerg_egg_version.go）」），
	// 而 bin=11-28 08:52 实际**晚于**源最新件 11-22 17:06（判据取反）；同一包在主树实跑 ok 496.886s 全绿。
	// ⇒ 物化树不是主树，那里比 mtime 无参考意义：直接放行（真新鲜度由主树那条判）。
	// 同款病灶与正解见 `check_artifact_source_parity.go:16-19`（门74 已改看内容指纹、不看 mtime）。
	//
	// ★ 这里用字面量而非 `matRootPrefix`：本文件是 `package zerg_test`（外部测试包），
	//   而那个常量在 `package main` ⇒ 不可见（实测 undefined 编译失败）。
	// ★ 2026-12-12（shard 假红 · 治本）：物化树有**两个**来源 —— 提交钩子 `.zerg-precommit-idx.*`
	//   （`.githooks/pre-commit:96-115`）与稳定索引 `.zerg-gate-idx-stable`（`family_repo_commit.go`）。
	//   两者都**不保 mtime**，而这里只放行了后者 ⇒ 前者里恒判「bin 比源码旧」，
	//   实测 TestRepoStatus/TestPortLs/TestNetProbe 共 8 例假红（真因不是缺 `.git`）。
	//   同口径：两个前缀都放行 ＋ 环境变量逃生（物化器显式置 `ZERG_MATERIALIZED_TREE=1`）。
	if abs, aerr := filepath.Abs(binPath); aerr == nil &&
		(os.Getenv("ZERG_MATERIALIZED_TREE") == "1" ||
			strings.Contains(abs, ".zerg-gate-idx-") ||
			strings.Contains(abs, ".zerg-precommit-idx.")) {
		return false, ""
	}
	bi, err := os.Stat(binPath)
	if err != nil {
		return false, ""
	}
	binTime := bi.ModTime()
	newest := binTime
	name := ""
	// 只看本命令族的源码（core/cmd/zerg 下的 .go）：api/chat 的改动由别的层判，
	// 全 core 扫会把「与 CLI 无关的改动」也判成过期，噪声太大。
	root := "."
	_ = filepath.Walk(root, func(p string, info os.FileInfo, werr error) error {
		if werr != nil || info == nil || info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
			name = p
		}
		return nil
	})
	return name != "", name
}
