// check_env_knobs_test.go —— `core/cmd/zerg/check_env_knobs.go`（M2 真搬件 · py `check-env-knobs.py`）的成对负控。
//
// 目的：给 `checkEnvKnobsGateMain` 一道**带牙**的回归 —— 哑化任一条判据（A 漏登记 / B 陈旧 / C 三格不齐 /
// 空域守卫 / 退码分档）⇒ 必有一格 FAIL（`t.Fatalf` 带行号）。合成件全在 `t.TempDir()`（仓外 · 不碰真目标）。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cenkTEntry —— 进程内取 (rc, stdout, stderr)。
func cenkTEntry(argv ...string) (int, string, string) {
	var so, se strings.Builder
	rc := checkEnvKnobsGateMain(&so, &se, argv)
	return rc, so.String(), se.String()
}

// cenkTFix —— 造一个「假仓根」夹具，回 (仓根, scripts/gates 目录)。
func cenkTFix(t *testing.T) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "repo")
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, g
}

// cenkTWriteHost —— 把指定旋钮名写成 `${NAME:-/x}` 消费形态（正控用：从现行登记表逐键生成）。
func cenkTWriteHost(t *testing.T, g string, names []string) {
	t.Helper()
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "R=\"${%s:-/x}\"\n", n)
	}
	if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cenkTSetKnobs —— 临时改写包级登记表，测试结束自清还原（✗ 防跨用例传染）。
func cenkTSetKnobs(t *testing.T, m map[string]cenkKnob) {
	t.Helper()
	saved := cenkKnobs
	cenkKnobs = m
	t.Cleanup(func() { cenkKnobs = saved })
}

// TestCheckEnvKnobsGatePort —— 正控 + 成对负控（带牙：哑化任一判据 ⇒ 必 FAIL 带行号）。
func TestCheckEnvKnobsGatePort(t *testing.T) {
	t.Run("正控 全登记齐 ⇒ rc=0", func(t *testing.T) {
		root, g := cenkTFix(t)
		names := make([]string, 0, len(cenkKnobs))
		for k := range cenkKnobs {
			names = append(names, k)
		}
		cenkTWriteHost(t, g, names)
		rc, out, _ := cenkTEntry("--root", root)
		if rc != 0 || !strings.Contains(out, "⇒ 全绿（rc=0）") ||
			!strings.Contains(out, fmt.Sprintf("登记表 = %d 行", len(cenkKnobs))) {
			t.Fatalf("正控失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("负控 A 漏登记 ⇒ rc=1 逐条点名", func(t *testing.T) {
		root, g := cenkTFix(t)
		names := make([]string, 0, len(cenkKnobs)+1)
		for k := range cenkKnobs {
			names = append(names, k)
		}
		names = append(names, "ZERG_BRAND_NEW")
		cenkTWriteHost(t, g, names)
		rc, out, _ := cenkTEntry("--root", root)
		if rc != 1 || !strings.Contains(out, "A 漏登记（消费面检出、登记表里没有）：1 个") ||
			!strings.Contains(out, "✗ ZERG_BRAND_NEW（读者：scripts/gates/precommit-gates.sh）") ||
			!strings.Contains(out, "⇒ 违规 1 处（rc=1）") {
			t.Fatalf("A 面失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("负控 B 登记陈旧 ⇒ rc=1", func(t *testing.T) {
		root, g := cenkTFix(t)
		cenkTWriteHost(t, g, []string{"ZERG_GATE_REPO_ROOT"})
		rc, out, _ := cenkTEntry("--root", root)
		if rc != 1 || !strings.Contains(out, "B 登记陈旧（表里点名、消费面查无）：") ||
			!strings.Contains(out, "✗ ZERG_REAL_GATES_JOBS") {
			t.Fatalf("B 面失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("负控 C 三格不齐 ⇒ rc=2(BLOCKED·stderr)", func(t *testing.T) {
		root, g := cenkTFix(t)
		cenkTWriteHost(t, g, []string{"ZERG_GATE_REPO_ROOT"})
		cenkTSetKnobs(t, map[string]cenkKnob{"ZERG_GATE_REPO_ROOT": {Readers: "", Swap: "y", Poison: "z"}})
		rc, out, errs := cenkTEntry("--root", root)
		if rc != 2 || out != "" ||
			!strings.Contains(errs, "BLOCKED —— 登记项三格不齐：ZERG_GATE_REPO_ROOT ⇒ rc=2") {
			t.Fatalf("C 面失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("负控 空域(宿主面 0 消费) ⇒ rc=2 fail-closed", func(t *testing.T) {
		root, g := cenkTFix(t)
		if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte("# 无旋钮\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, out, errs := cenkTEntry("--root", root)
		if rc != 2 || out != "" ||
			!strings.Contains(errs, "BLOCKED —— 旋钮宿主面 0 消费（取不到 ≠ 无旋钮）⇒ rc=2") ||
			!strings.Contains(errs, "盘上缺：") {
			t.Fatalf("空域失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("负控 根不存在(全 miss) ⇒ rc=2", func(t *testing.T) {
		root, _ := cenkTFix(t)
		rc, out, errs := cenkTEntry("--root", filepath.Join(root, "no-such"))
		if rc != 2 || out != "" || !strings.Contains(errs, "BLOCKED") ||
			!strings.Contains(errs, "scripts/gates/precommit-gates.sh") {
			t.Fatalf("缺件失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("--json 机器面 A 面 ⇒ rc=1", func(t *testing.T) {
		root, g := cenkTFix(t)
		cenkTWriteHost(t, g, []string{"ZERG_BRAND_NEW"})
		rc, out, _ := cenkTEntry("--root", root, "--json")
		if rc != 1 || !strings.Contains(out, `"rc": 1`) ||
			!strings.Contains(out, `"unregistered": ["ZERG_BRAND_NEW"]`) {
			t.Fatalf("--json 失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("--json 空域 ⇒ rc=2(单行 JSON)", func(t *testing.T) {
		root, g := cenkTFix(t)
		if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte("# 无旋钮\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, out, _ := cenkTEntry("--root", root, "--json")
		if rc != 2 || !strings.Contains(out, `"rc": 2`) || !strings.Contains(out, `"miss": [`) {
			t.Fatalf("--json 空域失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("--self-test 5 格", func(t *testing.T) {
		rc, out, errs := cenkTEntry("--self-test")
		if rc != 0 || !strings.Contains(out, "自检 PASS（5 格）") ||
			!strings.Contains(errs, "登记项三格不齐") || !strings.Contains(errs, "旋钮宿主面 0 消费") {
			t.Fatalf("--self-test 失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("负控 未知旗标 ⇒ rc=2", func(t *testing.T) {
		rc, _, errs := cenkTEntry("--nope")
		if rc != 2 || !strings.Contains(errs, "用法错") {
			t.Fatalf("未知旗标失败：rc=%d stderr=%q", rc, errs)
		}
	})
}

// ── 判据：`_test.go` 里禁裸 `os.Setenv`（假红温床 · task-1793011182751072000）────────────────
// 病：包内用例直接改进程 env ⇒ 同包后跑的用例读到别人留下的值（或「已被设成空串」的态）——
// 症状正是「单跑绿、整包跑红、12 路分片并发下更毒」。`t.Setenv` 把「原值 / 原本不存在」记进
// `t.Cleanup` 随用例精确还原；裸 `os.Setenv` 不还原。
// 口径（基线只许下调）：`cenkTestenvBaseline` 冻结现状 —— 基线外的件出现裸 `os.Setenv(`
// ⇒ 红；基线内的件**多于**基线数 ⇒ 红（新加的点必须走 `t.Setenv`）；少于基线 ⇒ 只提示可下调。
// 不计：注释行；`testdata/`（不是被编译的用例件）。
func TestTestFilesNoRawOsSetenv(t *testing.T) {
	needle := "os." + "Setenv(" // 拼接：本件自己不能命中
	coreDir := filepath.Join("..", "..")
	got := map[string]int{}
	scanned := 0
	err := filepath.Walk(coreDir, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return werr
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "vendor", "testdata", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}
		scanned++
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		rel, rerr := filepath.Rel(coreDir, p)
		if rerr != nil {
			return rerr
		}
		n := 0
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, needle) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				n++
			}
		}
		if n > 0 {
			got[filepath.ToSlash(rel)] = n
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫 core/ 失败：%v", err)
	}
	if scanned < 50 {
		t.Fatalf("只扫到 %d 个 _test.go（< 50）—— 分母不对说明本判据没在判（✗ 当绿）", scanned)
	}
	for f, n := range got {
		want, ok := cenkTestenvBaseline[f]
		if !ok {
			t.Errorf("%s 有 %d 处裸 os.Setenv（基线外）—— 新写法一律用 t.Setenv（t.Cleanup 自动还原）", f, n)
			continue
		}
		if n > want {
			t.Errorf("%s 裸 os.Setenv %d 处 > 基线 %d —— 新加的点必须走 t.Setenv", f, n, want)
		}
	}
	for f, want := range cenkTestenvBaseline {
		if got[f] < want {
			t.Logf("%s 已降到 %d 处（基线 %d）⇒ 可把基线那一格下调", f, got[f], want)
		}
	}
	t.Logf("扫过 %d 个 _test.go · 裸 os.Setenv 剩 %d 件 / %d 处（基线冻结 · 只许下调）",
		scanned, len(got), func() int {
			s := 0
			for _, n := range got {
				s += n
			}
			return s
		}())
}

// cenkTestenvBaseline —— 裸 `os.Setenv` 存量冻结表（件 → 处数）。只许下调，不许新增件。
// 存量件的共同点：要么在 **没有 `*testing.T` 的 TestMain/init/包级辅助**里（t.Setenv 用不了），
// 要么要「删掉某个 env」的语义（t.Setenv 只能设不能撤）；改法见各自件里的注释。
var cenkTestenvBaseline = map[string]int{
	"cmd/zerg/cli_gate_check_test.go":                 4,
	"cmd/zerg/cli_gate_run_step_test.go":              1,
	"cmd/zerg/cli_matrix_test.go":                     1,
	"cmd/zerg/check_public_tree_selfcheck_test.go":    2,
	"cmd/zerg/check_wallclock_ratchet_test.go":        1,
	"cmd/zerg/two_states_gate_mutate_test.go":         1,
	"cmd/zerg/writeout_probe_test.go":                 4,
	"internal/api/master_scheduler_test.go":           1,
	"internal/loopcore/slice_state_isolation_test.go": 1,
	"internal/policy/slice_state_isolation_test.go":   1,
	"internal/store/zdb/migrate_test.go":              1,
	"internal/subtask/plan_cache_statepath_test.go":   1,
}
