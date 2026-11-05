// chat_tool_zergcmd_verbatim_test.go —— D01 在**工具面**的回归牙（2026-11-06）。
//
// 病灶（edge-node 实测 · 会话 chat_…）：CLI 的 `chat show --full` 只放开了「人面 1200 字符」那一层，
// 回包穿过本包的 `zergClip` 时照样撞 8000 字符窗 ⇒ 模型看到的是
//
//	【⚠ 输出不完整：只有前 8000 字符 / 共 10465 字符】
//
// 也就是「默认档那句『看全：加 --full』」在对话面根本不成立（`--full` 是空话）。
//
// 本件三面：
//
//	① 判定口 `zergCmdVerbatimRead` 只认 `chat show` ＋ `--full` / `--json`（负控：别的命令、
//	   `chat send --full`、裸 `chat show` 都不算）；
//	② `zergClipAt(s, 0)` 恒不裁（显式要全文的那一档），`zergClipAt(s, 8000)` 照旧裁并前置报「不完整」；
//	③ **真跑**：用假 `zerg`（`ZERG_BIN`）吐 12000 字符，`--full` 那一路回包逐字全给、无截断标记；
//	   同一件不给 `--full` 时**照旧**被 8000 窗裁（证明窗没被整体拆掉）。
package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestZergCmdVerbatimReadTruthTable —— ① 判定口逐条（✗ 不做前缀/子串宽松匹配）。
func TestZergCmdVerbatimReadTruthTable(t *testing.T) {
	cases := []struct {
		argv []string
		want bool
	}{
		{[]string{"zerg", "chat", "show", "s-1", "--full"}, true},
		{[]string{"zerg", "chat", "show", "--full", "s-1"}, true},
		{[]string{"zerg", "chat", "show", "s-1", "--limit", "50", "--json", "content"}, true},
		{[]string{"zerg", "chat", "show", "s-1", "--json=content"}, true},
		{[]string{"zerg", "chat", "show", "s-1"}, false},
		{[]string{"zerg", "chat", "show"}, false},
		{[]string{"zerg", "chat", "send", "--full"}, false},         // 别的子命令不开口子
		{[]string{"zerg", "gap", "ls", "--full"}, false},            // 别的族不开口子
		{[]string{"zerg", "chat", "showx", "s-1", "--full"}, false}, // ✗ 不做前缀匹配
	}
	for _, c := range cases {
		if got := zergCmdVerbatimRead(c.argv); got != c.want {
			t.Errorf("zergCmdVerbatimRead(%v)=%v（want %v）", c.argv, got, c.want)
		}
	}
}

// TestZergClipAtZeroLimitNeverClips —— ② `limit<=0` 恒不裁；正上限照旧裁且前置报「不完整」。
func TestZergClipAtZeroLimitNeverClips(t *testing.T) {
	big := strings.Repeat("甲", zergCmdOutLimit+3000)
	if got := zergClipAt(big, 0); got != big {
		t.Fatalf("limit=0 仍被改了：got %d 字符 / want %d", len([]rune(got)), len([]rune(big)))
	}
	if got := zergClipAt(big, 0); strings.Contains(got, "只有前") || strings.Contains(got, "输出已截断") {
		t.Fatalf("limit=0 的返回里出现了截断标记：%.80q", got)
	}
	// 负控：窗没被整体拆掉 —— 正上限照旧裁。
	clipped := zergClipAt(big, zergCmdOutLimit)
	if !strings.HasPrefix(clipped, "【⚠ 输出**不完整**") {
		t.Fatalf("正上限没裁/没前置提示：%.80q", clipped)
	}
	if n := len([]rune(clipped)); n <= zergCmdOutLimit && !strings.Contains(clipped, "输出已截断") {
		t.Fatalf("正上限档既没截也没提示（%d 字符）", n)
	}
}

// TestZergCmdFullBypassesWindowRealRun —— ③ 真跑：假 `zerg` 吐 12000 字符。
func TestZergCmdFullBypassesWindowRealRun(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "zerg")
	// 12000 字节可打印字符（✗ 用中文：本用例只验长度与提示，用 ASCII 让字符数=字节数可算）。
	script := "#!/bin/sh\nhead -c 12000 /dev/zero | tr '\\0' 'a'\nprintf '\\n'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("造夹具 zerg 失败：%v", err)
	}
	t.Setenv("ZERG_BIN", bin)

	full, err := ChatZergCommand(map[string]any{"command": "zerg chat show s-1 --full"}, dir)
	if err != nil {
		t.Fatalf("`chat show --full` 执行失败：%v", err)
	}
	if strings.Contains(full, "只有前") || strings.Contains(full, "输出已截断") {
		t.Fatalf("`--full` 仍被 8000 窗截断（D01 未修）：%.120q", full)
	}
	if !strings.Contains(full, strings.Repeat("a", 12000)) {
		t.Fatalf("`--full` 回包里没有完整的 12000 连字符（被裁了）：%d 字节", len(full))
	}

	// 负控：同一件不给 `--full` ⇒ 8000 窗照旧生效（修法没有把窗整体拆掉）。
	plain, err := ChatZergCommand(map[string]any{"command": "zerg chat show s-1"}, dir)
	if err != nil {
		t.Fatalf("裸 `chat show` 执行失败：%v", err)
	}
	if !strings.Contains(plain, "只有前") {
		t.Fatalf("裸 `chat show`（12000 字符）没被 8000 窗裁 —— 窗被整体拆掉了：%.120q", plain)
	}
}
