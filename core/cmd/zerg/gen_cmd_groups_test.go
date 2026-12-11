// gen_cmd_groups_test.go —— 组映射生成件的三格判据（2026-11-10 物化）。
//
// 三格成对（缺一则这闸是装饰）：
//
//	① 正控：--emit 落件 ⇒ 立刻 --check 必须 rc=0（自己与自己一致）
//	② 负控：改一个字节 ⇒ --check 必须 rc=1，且判词点出「长度不同 / 首处差异」
//	③ 副作用：--print-only 一字节都不写（盘上文件 mtime 与内容都不许变）
//
// ★ 为什么干跑旗标不叫 --dry-run：父命令 `zerg gate check` 自己就吃 --dry-run，
//
//	子件收不到（实测：--emit --dry-run 仍照写）。⇒ 本件用 --print-only，那条坑写在此处防复发。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gcgTestRun —— 跑一次闸，返回 rc 与合并输出。
func gcgTestRun(t *testing.T, argv ...string) (int, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := genCmdGroupsGateMain(&out, &errb, argv)
	return rc, out.String() + errb.String()
}

// ① emit → check 一致。
func TestGenCmdGroups_EmitThenCheckGreen(t *testing.T) {
	target := filepath.Join(t.TempDir(), "cmd-groups.json")
	if rc, out := gcgTestRun(t, "--emit", "--target", target); rc != exitOK {
		t.Fatalf("--emit 应 rc=0，得 %d：%s", rc, out)
	}
	rc, out := gcgTestRun(t, "--check", "--target", target)
	if rc != exitOK {
		t.Fatalf("刚生成的件 --check 应 rc=0，得 %d：%s", rc, out)
	}
	if !strings.Contains(out, "生成件一致") {
		t.Fatalf("应打印「生成件一致」：%s", out)
	}
}

// ② 改一个字节 ⇒ rc=1，且判词**点名长度/首处差异**（✗ 只说「不一致」）。
func TestGenCmdGroups_TamperedRed(t *testing.T) {
	target := filepath.Join(t.TempDir(), "cmd-groups.json")
	if rc, out := gcgTestRun(t, "--emit", "--target", target); rc != exitOK {
		t.Fatalf("--emit 应 rc=0，得 %d：%s", rc, out)
	}
	f, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("打开生成件失败：%v", err)
	}
	if _, err := f.WriteString("x"); err != nil {
		t.Fatalf("追加失败：%v", err)
	}
	f.Close()

	rc, out := gcgTestRun(t, "--check", "--target", target)
	if rc != exitFail {
		t.Fatalf("被改过应 rc=1，得 %d：%s", rc, out)
	}
	if !strings.Contains(out, "长度不同") && !strings.Contains(out, "首处差异") {
		t.Fatalf("判词必须点名差异位置：%s", out)
	}
}

// ③ --print-only 零副作用：内容与 mtime 都不变。
func TestGenCmdGroups_PrintOnlyDoesNotWrite(t *testing.T) {
	target := filepath.Join(t.TempDir(), "cmd-groups.json")
	if rc, out := gcgTestRun(t, "--emit", "--target", target); rc != exitOK {
		t.Fatalf("--emit 应 rc=0，得 %d：%s", rc, out)
	}
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读生成件失败：%v", err)
	}
	st1, _ := os.Stat(target)

	if rc, out := gcgTestRun(t, "--emit", "--print-only", "--target", target); rc != exitOK {
		t.Fatalf("--print-only 应 rc=0，得 %d：%s", rc, out)
	}
	after, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("复读生成件失败：%v", err)
	}
	st2, _ := os.Stat(target)
	if string(before) != string(after) {
		t.Fatalf("--print-only 却改了内容")
	}
	if st1 != nil && st2 != nil && !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatalf("--print-only 却写了盘（mtime 变了）")
	}
}
