package main

import (
	"strings"
	"testing"
)

// ⑨ 收版账：全部缺口已闭时 export 必须照出件（缺口 `GAP-20261023-01`）。
//
// 病：旧判据把「未闭 0」一律判红 ⇒ 收口把缺口清空后，缺口总账这一件再也重生不了。
func TestGapExportAllClosedAllowed(t *testing.T) {
	if !gapExportAllClosedAllowed(1521, 0) {
		t.Fatal("真源非空且全部已闭 ⇒ 必须允许出收版账")
	}
	if gapExportAllClosedAllowed(0, 0) {
		t.Fatal("真源空 ⇒ 必须仍拒（那才是真的没得导）")
	}
	if gapExportAllClosedAllowed(1521, 3) {
		t.Fatal("真源非空但仍有未闭 ⇒ 不走「收版账」这一支（原有路径处理）")
	}
}

// ⑩ T81（`CAND-20261106-07` · 名字误导）：`gap export-open` 听着是纯读导出，实为**原子写盘**
// （临时件 → rename 整份替换投影件）⇒ summary **首句**必须自带写面标记，且参数段必须指路只读替代。
//
// 判据只读命令表（零盘面、零子进程、零状态目录）：标记丢了 / 沉到尾巴里 / 指路被删 ⇒ 三种都红。
func TestGapExportOpenSummaryMarksWriteFace(t *testing.T) {
	var spec *command
	for _, c := range cmdtable_gap() {
		if len(c.path) == 2 && c.path[0] == "gap" && c.path[1] == "export-open" {
			spec = c
			break
		}
	}
	if spec == nil {
		t.Fatal("命令表里找不到 `gap export-open`（被删或被改名？本判据只认这条路径）")
	}

	const mark = "写面 · 原子写盘"
	firstClause := spec.summary
	if i := strings.Index(firstClause, "，"); i >= 0 {
		firstClause = firstClause[:i]
	}
	if !strings.Contains(firstClause, mark) {
		t.Fatalf("`gap export-open` 的 summary **首句**必须标明它是写面（要求含 %q）——\n  它是原子写盘、不是纯读；现首句 = %q", mark, firstClause)
	}

	args := strings.Join(spec.args, " ")
	if !strings.Contains(args, "zerg gap export --dry-run") {
		t.Fatalf("参数段必须给可照抄的只读替代（`zerg gap export --dry-run`）：%q", args)
	}
}
