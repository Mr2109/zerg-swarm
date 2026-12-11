// cli_gap_two_state_readonly_test.go —— 缺口 `GAP-20261104-01` 的机检：
// `gap set-state` 的 `--before-read`/`--after-read` 再允许「**只读取证命令**」——
// 已提交修复的缺口只能用 `git show <旧提交>:<件>` / `stat` / `shasum` 一类**只读**外部命令取证，
// 但三格形态与「禁写命令 · 禁管道 · 禁写旗标」一字不放宽。
//
// 六格（全合成盘面 · `t.TempDir()` 当状态目录 ⇒ 不碰真 `~/.zerg/state`）：
//
//	① 正控：`git show` 取证 ⇒ 0 且真改态、`solved_evidence` 落**原样**三格
//	② 正控：`stat` 取证 ⇒ 0
//	③ 回归：`zerg` 正门命令 ⇒ 0（放宽不误伤正门面 · 行为一字不动）
//	④ 负控：`rm x` / `echo x > f`（写命令）⇒ 2 · 判词点名「允许两类」· 真源 sha 与审计零动
//	⑤ 负控：`git show … | head`（管道）⇒ 2 · 点名「管道」
//	⑥ 负控：缺 `reading` 那一格 ⇒ 2 · 点名「只认三格」
package main_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestGapTwoStateReadOnly(t *testing.T) {
	_, ledger, audit := gapEnv(t)

	// 四条靶子（走同族写面 `add` 造 · id 由 add 生成 ⇒ **新账** · 销案须带两态）。
	for _, sym := range []string{"只读取证靶子甲", "只读取证靶子乙", "只读取证靶子丙", "只读取证靶子丁"} {
		if rc, _, errb := gapRun(t, append(gapAddArgv("手搓："+sym, sym), "--yes")...); rc != 0 {
			t.Fatalf("造靶子（%s）失败：rc=%d stderr=%q", sym, rc, errb)
		}
	}
	ids := gapAllIDs(t, ledger)
	if len(ids) != 4 {
		t.Fatalf("靶子条数不对（要 4）：%v", ids)
	}
	idA, idB, idC, idD := ids[0], ids[1], ids[2], ids[3]

	// ① 正控：`git show`（只读取证白名单）⇒ 0 且真改态；三格**原样**落 `solved_evidence`。
	brGit := "cmd=git show HEAD:core/go.mod · rc=0 · reading=module github.com/Mr2109/zerg-swarm"
	arGit := "cmd=git show HEAD:core/go.mod · rc=0 · reading=module github.com/Mr2109/zerg-swarm"
	if rc, _, errb := gapRun(t, "gap", "set-state", idA, "--state", "已解", "--solved-kind", "销案",
		"--before-read", brGit, "--after-read", arGit, "--evidence", "git show 取证正控", "--yes"); rc != 0 {
		t.Fatalf("正控①（git show 取证）⇒ 0，得到 %d · %q", rc, errb)
	}
	if r := gapRecOf(t, ledger, idA); r["state"] != "已解" {
		t.Errorf("正控①：真跑后 state 要 已解，得到 %v", r["state"])
	} else if ev := fmt.Sprint(r["solved_evidence"]); !strings.Contains(ev, brGit) {
		t.Errorf("正控①：git show 三格没**原样**落进 solved_evidence：%q", ev)
	}

	// ② 正控：`stat`（只读取证白名单的另一支）⇒ 0。
	brStat := "cmd=stat -f %z core/go.mod · rc=0 · reading=412"
	arStat := "cmd=stat -f %z core/go.mod · rc=0 · reading=498"
	if rc, _, errb := gapRun(t, "gap", "set-state", idB, "--state", "已解", "--solved-kind", "销案",
		"--before-read", brStat, "--after-read", arStat, "--evidence", "stat 取证正控", "--yes"); rc != 0 {
		t.Errorf("正控②（stat 取证）⇒ 0，得到 %d · %q", rc, errb)
	}
	if r := gapRecOf(t, ledger, idB); r["state"] != "已解" {
		t.Errorf("正控②：真跑后 state 要 已解，得到 %v", r["state"])
	}

	// ③ 回归：`zerg` 正门命令仍绿（放宽只加一档 · ✗ 不动原判据）。
	brZ := "cmd=zerg gap ls --state 仍缺 · rc=1 · reading=改前列于仍缺"
	arZ := "cmd=zerg gap ls --state 已解 · rc=0 · reading=改后列于已解"
	if rc, _, errb := gapRun(t, "gap", "set-state", idC, "--state", "已解", "--solved-kind", "销案",
		"--before-read", brZ, "--after-read", arZ, "--evidence", "zerg 回归", "--yes"); rc != 0 {
		t.Errorf("回归③（zerg 正门命令）⇒ 0，得到 %d · %q", rc, errb)
	}
	if r := gapRecOf(t, ledger, idC); r["state"] != "已解" {
		t.Errorf("回归③：真跑后 state 要 已解，得到 %v", r["state"])
	}

	// ④⑤⑥ 负控（共用 idD：拒执 ⇒ 一字不动）。先取零动基线。
	sha0 := gapSHAOf(t, ledger)
	na0 := len(gapAuditLines(t, audit))

	neg := []struct {
		name  string
		br    string
		ar    string
		token string
	}{
		{"写命令 rm", "cmd=rm x · rc=0 · reading=删掉了", "cmd=rm x · rc=0 · reading=删掉了", "允许两类"},
		{"写命令 echo 重定向", "cmd=echo x > f · rc=0 · reading=写进去了", "cmd=echo x > f · rc=1 · reading=还写了", "允许两类"},
		{"管道", "cmd=git show HEAD:core/go.mod | head -1 · rc=0 · reading=module", "cmd=git show HEAD:core/go.mod | head -1 · rc=0 · reading=module", "管道"},
		{"缺 reading", "cmd=stat . · rc=0", "cmd=stat . · rc=0", "只认三格"},
		{"写旗标", "cmd=git diff --output=/tmp/zerg-ro.txt · rc=0 · reading=0", "cmd=git diff --output=/tmp/zerg-ro.txt · rc=0 · reading=0", "写旗标"},
	}
	for _, c := range neg {
		rc, _, errb := gapRun(t, "gap", "set-state", idD, "--state", "已解", "--solved-kind", "销案",
			"--before-read", c.br, "--after-read", c.ar, "--evidence", "负控："+c.name, "--yes")
		if rc != 2 {
			t.Errorf("负控④⑤⑥（%s）⇒ 2，得到 %d · %q", c.name, rc, errb)
			continue
		}
		if !strings.Contains(errb, c.token) {
			t.Errorf("负控（%s）：判词没点名 `%s`：%q", c.name, c.token, errb)
		}
	}
	if gapSHAOf(t, ledger) != sha0 || len(gapAuditLines(t, audit)) != na0 {
		t.Errorf("负控④⑤⑥：拒执却动了盘（真源 sha 或审计行数变了）")
	}
	if r := gapRecOf(t, ledger, idD); r["state"] != "仍缺" {
		t.Errorf("负控④⑤⑥：state 要仍 仍缺，得到 %v", r["state"])
	}
}
