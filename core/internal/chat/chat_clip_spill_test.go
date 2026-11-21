package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestZergClipAtSpill —— 残片落盘的三种形态（2026-11-21）。
//
// ① 不超窗 ⇒ 原样返回、**不落盘**（不多写盘）；
// ② 超窗 ⇒ 提示里给「全文已落 <路径>」且该路径内容逐字等于全文；
// ③ 落盘失败 ⇒ 仍然回残片（工具不因此报错），提示里写明失败原因。
func TestZergClipAtSpill(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir) // statepath 的唯一开关；不许写真实 ~/.zerg/state

	// ① 不超窗
	short := strings.Repeat("a", 10)
	if got := zergClipAtSpill(short, 100, "exec1", "stdout"); got != short {
		t.Fatalf("不超窗应原样返回，实得 %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "chat-out")); err == nil {
		t.Fatal("不超窗不许落盘")
	}

	// ② 超窗
	long := strings.Repeat("中", 200)
	got := zergClipAtSpill(long, 50, "exec2", "stdout")
	if !strings.Contains(got, "全文已落") {
		t.Fatalf("提示里应给落盘路径，实得：%s", got[:80])
	}
	p := filepath.Join(dir, "chat-out", "exec2-stdout.txt")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("落盘件读不到：%v", err)
	}
	if string(raw) != long {
		t.Fatalf("落盘内容应逐字等于全文（期望 %d 字符，实得 %d）", len([]rune(long)), len([]rune(string(raw))))
	}
	if !strings.Contains(got, "zerg fs read") {
		t.Fatalf("提示里要给出读全文的正门（zerg fs read）")
	}

	// ③ 落盘失败：state 目录指向一个文件 ⇒ MkdirAll 必失败
	bad := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(bad, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_STATE_DIR", bad)
	got = zergClipAtSpill(long, 50, "exec3", "stdout")
	if !strings.Contains(got, "落盘失败") {
		t.Fatalf("落盘失败时提示里要写明，实得：%s", got[:80])
	}
	if !strings.Contains(got, "中中中") {
		t.Fatal("落盘失败仍必须回残片（不许回空）")
	}
}
