// cli_code_show_tilde_test.go —— `zerg code show "~…"` 的 `~` 展开判据（2026-11-07）
//
// 病灶：CLI 不经 shell ⇒ `~` 不会被展开，`code show "~/x"` 把 `~` 当字面目录名，
// 报「件不在」（同一件用绝对路径能读）。
//
// 判据：
//
//	① `code show ~/<件>` 能读到该件（内容逐字在输出里）；
//	② 报错面给的是**展开后的绝对路径**（不含 `~/`，也不落到字面 `./~`）。
//
// 用假 HOME（t.TempDir）隔离，✗ 不写真实家目录。
package main_test

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeShowTildeExpands(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "")
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, "tilde-probe.txt"), "TILDE_OK_LINE\n")
	t.Setenv("HOME", home)

	// ① 正控：~/<件> 读得到
	rc, out, errb := execCaseAt(t, bin, root, "code", "show", "~/tilde-probe.txt")
	if rc != 0 {
		t.Fatalf("`code show ~/件` 应 rc=0，实际 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "TILDE_OK_LINE") {
		t.Fatalf("输出里没有该件内容：%q", out)
	}

	// ② 负控：件不存在时报的是**展开后的绝对路径**，✗ 不许留 `~`
	rc2, _, errb2 := execCaseAt(t, bin, root, "code", "show", "~/no-such-probe-xyz.txt")
	if rc2 == 0 {
		t.Fatal("不存在的件应非 0")
	}
	if strings.Contains(errb2, "~/") || strings.Contains(errb2, "./~") {
		t.Fatalf("判词里还留着未展开的 ~（落回字面目录名）：%s", errb2)
	}
	if !strings.Contains(errb2, home) {
		t.Fatalf("判词里应给出展开后的家目录 %s，实际：%s", home, errb2)
	}
}
