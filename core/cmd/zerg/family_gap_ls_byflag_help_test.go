// family_gap_ls_byflag_help_test.go —— `gap ls --by` 的**口径**两格（T34 · P93 同族）。
//
// 口径选定 = ②「不支持 ⇒ rc=2 拒执」：按状态的真分组**已经有 `--summary` 这张脸**（`仍缺/已解/不做`
// 三格恒出），再造一个 `--by state` = 一条语义两张脸；而 `--by` 的自然外延（unit/kind/prio…）
// 无一处有声明 ⇒ 语义只能靠猜，猜出来的分组面就是下一个「静默吞」。
//
// 两格（成对控）：
//
//	负控：`gap ls --by state` ⇒ rc=2 · 逐字点名 `--by` + 可用旗标表 · stdout 不许出现「命中」
//	      （「命中 0 条」正是旧病灶：解析层收下、实现没人读 ⇒ 表格档零命中）· 空状态目录也给 2
//	      （用法错先于读盘：不是 8）。
//	正控：`gap ls --summary` ⇒ rc=0 且三格数在（与 `--summary` 分状态行同口径），并且
//	      `gap ls --help` 里**逐字写着** `--by` 的处置（帮助面不许沉默）。
package main

import (
	"strings"
	"testing"
)

// TestGapLsByFlagNegativeControl —— 负控：不认这枚旗标，且**不许**吐计数/表格面。
func TestGapLsByFlagNegativeControl(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir()) // 空账：若先读盘就退 8 ⇒ 本条同时钉住「用法错先于盘面」

	want := `zerg: 未知旗标 "--by"（本命令可用：--summary/--all/--state/--unit/--kind/--prio/--impact/--module/--grep/--limit/--out/--json …）`
	for _, argv := range [][]string{
		{"gap", "ls", "--by", "state"},
		{"gap", "ls", "--by=kind"},
	} {
		rc, out, errb := gapLsMetaRun(t, argv...)
		if rc != exitUsage {
			t.Fatalf("%v：要 rc=2（未知旗标），得到 rc=%d · out=%q · stderr=%q", argv, rc, out, errb)
		}
		if first := strings.SplitN(errb, "\n", 2)[0]; first != want {
			t.Fatalf("%v：首行要逐字 %q，得到 %q", argv, want, first)
		}
		if strings.Contains(out, "命中") || strings.Contains(out, "按状态") {
			t.Fatalf("%v：拒执档不许吐计数/分布面（旧病灶 = 「命中 0 条」），实得 stdout=%q", argv, out)
		}
	}
}

// TestGapLsByFlagPositiveControl —— 正控：`--summary`（`--by` 的唯一正路）rc=0 且三格数在；
// 帮助面逐字写着 `--by` 的处置（选了「拒执」就必须在帮助里说清，不能只靠运行时才知道）。
func TestGapLsByFlagPositiveControl(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	gapLsMetaWriteLedger(t, dir, []map[string]any{
		gapLsMetaFixtureRec("GAP-T34-1", "core/cmd/zerg/family_gap.go"),
		func() map[string]any {
			r := gapLsMetaFixtureRec("GAP-T34-2", "core/cmd/zerg/family_gap.go")
			r["state"] = "已解"
			return r
		}(),
		func() map[string]any {
			r := gapLsMetaFixtureRec("GAP-T34-3", "core/cmd/zerg/family_gap_ls.go")
			r["state"] = "不做"
			return r
		}(),
	})

	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--summary")
	if rc != exitOK {
		t.Fatalf("--summary：要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[0], "账内 3 条 · 命中 3 条") {
		t.Fatalf("--summary 首行要汇总（账内 3 条 · 命中 3 条…），得到 %q", lines[0])
	}
	if len(lines) < 2 || strings.TrimSpace(lines[1]) != "按状态：仍缺 1 · 已解 1 · 不做 1" {
		t.Fatalf("--summary 第 2 行要三格真分布（仍缺 1 · 已解 1 · 不做 1），得到 %q", lines[1])
	}

	hrc, hout, herr := gapLsMetaRun(t, "gap", "ls", "--help")
	if hrc != exitOK {
		t.Fatalf("--help：要 rc=0，得到 %d · stderr=%q", hrc, herr)
	}
	if !strings.Contains(hout, "`--by` 不属本命令") || !strings.Contains(hout, "rc=2") {
		t.Fatalf("帮助面要点名 `--by` 的处置（拒执 rc=2），实得：\n%s", hout)
	}
}
