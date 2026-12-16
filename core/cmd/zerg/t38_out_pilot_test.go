// t38_out_pilot_test.go —— `--out <件>` 三族试点里 `gap ls` / `task ls` 两族的 3×3 格
// （`chat show` 那三格在 `chat_show_full_bypass_test.go` —— 会话桩是包内件，那边调得动）。
//
// 每一族三格（本件 6 格 + chat 那件 3 格 = 9 格）：
//
//	① 给了 `--out` ⇒ 件 = **stdout 那串字节**（字节数与 sha256 与「不带 --out 的 stdout」逐字节相同），
//	   stdout 只剩一行回执（`已写入 <件> · N 字节 · sha256 <前16>`），回执里的数由回执自己自证；
//	② 不给 `--out` ⇒ **旧行为**（表头 + 数据行 / `--json` 包封 · 零回执行 · 不产生任何件）；
//	③ 落点不在允许根内 ⇒ **rc=2**、stdout 0 字节、件不存在、拒执判词点名（✗ 静默退回 stdout）。
//
// 纪律：本件一律走 `zerg.RunForTest`（当前源码，不是盘上旧制品）；夹具全合成，落点只用 `t.TempDir()`
// （= 状态目录，属允许根）⇒ 不碰真账、不碰真机状态。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// t38Run 跑一次命令行（本件只要 stdout / stderr / rc）。
func t38Run(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := zerg.RunForTest(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

// t38WantReceipt —— 回执的**独立**期望值（不由实现算：本件自己 sha256 + 自己拼一行）。
func t38WantReceipt(path string, raw []byte) string {
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("已写入 %s · %d 字节 · sha256 %s", path, len(raw), hex.EncodeToString(sum[:])[:16])
}

// t38AssertOneReceiptLine —— stdout 必须**只有**一行回执（✗ 再把正文打一遍）。
func t38AssertOneReceiptLine(t *testing.T, stdout string) {
	t.Helper()
	if n := strings.Count(strings.TrimSuffix(stdout, "\n"), "\n"); n != 0 || strings.TrimSpace(stdout) == "" {
		t.Fatalf("stdout 应只有一行回执，实得 %q", stdout)
	}
}

// ── gap ls ────────────────────────────────────────────────────────────────────

// t38GapSeed 起两格合成账（`gap add` 是唯一建账正门 ⇒ 不手搓真源）。
func t38GapSeed(t *testing.T) (state string) {
	t.Helper()
	state, _, _ = gapEnv(t)
	t.Setenv("ZERG_FS_WRITE_EXTRA_ROOTS", "")
	for _, s := range []string{"甲", "乙"} {
		if rc, out, errb := gapRun(t, append(gapAddArgv("zerg gap verify-one --dry-run --"+s, s), "--yes")...); rc != 0 {
			t.Fatalf("夹具 gap add(%s) rc=%d · out=%q · err=%q", s, rc, out, errb)
		}
	}
	return state
}

// TestT38GapLsOutFileMatchesStdout —— ① 件 == 不带 --out 的 stdout（字节数 + sha256 逐字节）。
func TestT38GapLsOutFileMatchesStdout(t *testing.T) {
	state := t38GapSeed(t)
	rc0, plain, err0 := gapRun(t, "gap", "ls", "--all")
	if rc0 != 0 {
		t.Fatalf("基线段 rc=%d（want 0）· err=%q", rc0, err0)
	}
	out := filepath.Join(state, "gap-ls.txt")
	rc, stdout, stderrOut := gapRun(t, "gap", "ls", "--all", "--out", out)
	if rc != 0 {
		t.Fatalf("`--out` rc=%d（want 0）· err=%q", rc, stderrOut)
	}
	t38AssertOneReceiptLine(t, stdout)
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("`--out` 没落盘 %s：%v", out, err)
	}
	if want := t38WantReceipt(out, raw); strings.TrimSpace(stdout) != want {
		t.Fatalf("回执与件不符\n实得 %q\nwant %q", strings.TrimSpace(stdout), want)
	}
	if string(raw) != plain {
		t.Fatalf("件与 stdout 不是同一串字节（件 %d 字节 · stdout %d 字节）", len(raw), len(plain))
	}
}

// TestT38GapLsNoOutKeepsOldFace —— ② 不给 `--out` ⇒ 旧面：汇总行 + 表头 + 零回执 + 不产生件。
func TestT38GapLsNoOutKeepsOldFace(t *testing.T) {
	state := t38GapSeed(t)
	rc, out, errb := gapRun(t, "gap", "ls", "--all")
	if rc != 0 {
		t.Fatalf("不带 `--out` rc=%d（want 0）· err=%q", rc, errb)
	}
	if strings.Contains(out, "已写入") {
		t.Fatalf("不带 `--out` 却出现了落盘回执：%q", out)
	}
	if !strings.Contains(out, "账内 ") || !strings.Contains(out, "impact") {
		t.Fatalf("旧面（汇总行 + 表头）不见了：%q", out)
	}
	if _, err := os.Stat(filepath.Join(state, "gap-ls.txt")); !os.IsNotExist(err) {
		t.Fatalf("不带 `--out` 也产生了件（%v）", err)
	}
	// 同一夹具两次跑必须逐字节相同（旧面无隐藏状态）。
	if _, again, _ := gapRun(t, "gap", "ls", "--all"); again != out {
		t.Fatalf("同一夹具两次 stdout 不同 ⇒ 旧面不确定")
	}
}

// TestT38GapLsOutBadPathRc2 —— ③ 落点不在允许根内 ⇒ rc=2 · stdout 0 字节 · 件不存在 · 判词点名。
func TestT38GapLsOutBadPathRc2(t *testing.T) {
	t38GapSeed(t)
	out := filepath.Join(t.TempDir(), "nope", "x.txt")
	rc, stdout, errb := gapRun(t, "gap", "ls", "--all", "--out", out)
	if rc != 2 {
		t.Fatalf("仓外落点 rc=%d（want 2）· out=%q · err=%q", rc, stdout, errb)
	}
	if stdout != "" {
		t.Fatalf("被拒还往 stdout 打了正文（%d 字节）⇒ 静默退档", len(stdout))
	}
	if !strings.Contains(errb, "不在允许根内") || !strings.Contains(errb, "退码 2") {
		t.Fatalf("判词没点名原因：%q", errb)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("被拒却落了件（%v）", err)
	}
}

// ── task ls ───────────────────────────────────────────────────────────────────

// t38TaskState —— 合成主控已就位后的状态目录（`taskLsPagingServer` 指向 `$HOME/.zerg/state`）。
func t38TaskState(t *testing.T) string {
	t.Helper()
	state := os.Getenv("ZERG_STATE_DIR")
	if state == "" {
		t.Fatalf("夹具没设 ZERG_STATE_DIR")
	}
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatalf("建状态目录失败：%v", err)
	}
	return state
}

// TestT38TaskLsOutFileMatchesStdout —— ① 件 == 不带 --out 的 stdout（含 `--json` 包封那一档）。
func TestT38TaskLsOutFileMatchesStdout(t *testing.T) {
	_ = taskLsPagingServer(t)
	t.Setenv("ZERG_FS_WRITE_EXTRA_ROOTS", "")
	state := t38TaskState(t)
	for _, fields := range []string{"", "id"} {
		argv := []string{"task", "ls"}
		if fields != "" {
			argv = append(argv, "--json", fields)
		}
		rc0, plain, err0 := t38Run(t, argv...)
		if rc0 != 0 {
			t.Fatalf("基线段 %v rc=%d · err=%q", argv, rc0, err0)
		}
		name := "tasks.txt"
		if fields != "" {
			name = "tasks-json.txt"
		}
		out := filepath.Join(state, name)
		rc, stdout, stderrOut := t38Run(t, append(append([]string{}, argv...), "--out", out)...)
		if rc != 0 {
			t.Fatalf("`--out` %v rc=%d · err=%q", argv, rc, stderrOut)
		}
		t38AssertOneReceiptLine(t, stdout)
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("`--out` 没落盘 %s：%v", out, err)
		}
		if want := t38WantReceipt(out, raw); strings.TrimSpace(stdout) != want {
			t.Fatalf("回执与件不符\n实得 %q\nwant %q", strings.TrimSpace(stdout), want)
		}
		if string(raw) != plain {
			t.Fatalf("%v：件与 stdout 不是同一串字节（件 %d · stdout %d）", argv, len(raw), len(plain))
		}
	}
}

// TestT38TaskLsNoOutKeepsOldFace —— ② 不给 `--out` ⇒ 旧面：表头 + 5 行 / `--json` 包封 + 零回执。
func TestT38TaskLsNoOutKeepsOldFace(t *testing.T) {
	_ = taskLsPagingServer(t)
	state := t38TaskState(t)
	rc, out, errb := t38Run(t, "task", "ls")
	if rc != 0 {
		t.Fatalf("不带 `--out` rc=%d · err=%q", rc, errb)
	}
	if strings.Contains(out, "已写入") {
		t.Fatalf("不带 `--out` 却出现了落盘回执：%q", out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 6 { // 表头 + 5 条
		t.Fatalf("旧面行数=%d（want 6）· %q", len(lines), out)
	}
	if !strings.HasPrefix(lines[0], "id\tstatus\t") {
		t.Fatalf("旧面表头变了：%q", lines[0])
	}
	env, _, _, rcJ := taskLsPagingRun(t)
	if rcJ != 0 || len(env.Items) != 5 {
		t.Fatalf("`--json` 旧面 count=%d rc=%d（want 5 / 0）", len(env.Items), rcJ)
	}
	if _, err := os.Stat(filepath.Join(state, "tasks.txt")); !os.IsNotExist(err) {
		t.Fatalf("不带 `--out` 也产生了件（%v）", err)
	}
}

// TestT38TaskLsOutBadPathRc2 —— ③ 仓外落点 ⇒ rc=2 · stdout 0 字节 · 件不存在 · 判词点名。
func TestT38TaskLsOutBadPathRc2(t *testing.T) {
	_ = taskLsPagingServer(t)
	t.Setenv("ZERG_FS_WRITE_EXTRA_ROOTS", "")
	out := filepath.Join(t.TempDir(), "nope", "x.txt")
	rc, stdout, errb := t38Run(t, "task", "ls", "--out", out)
	if rc != 2 {
		t.Fatalf("仓外落点 rc=%d（want 2）· out=%q · err=%q", rc, stdout, errb)
	}
	if stdout != "" {
		t.Fatalf("被拒还往 stdout 打了正文（%d 字节）", len(stdout))
	}
	if !strings.Contains(errb, "不在允许根内") || !strings.Contains(errb, "退码 2") {
		t.Fatalf("判词没点名原因：%q", errb)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("被拒却落了件（%v）", err)
	}
}
