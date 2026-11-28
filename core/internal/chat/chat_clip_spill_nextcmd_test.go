package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestZergClipSpillGivesNextCommand —— GAP-20261127-05：截断时必须给**能直接敲的下一行**，不是概念。
//
// 病灶实测（2026-11-28 · 三次）：模型拿到「用 `zerg fs read <路径>` 分段取」这句概念**不会走** ——
// live-A/B/C 三路都在此卡死（清单 500 行被 8000 窗反复截断，预算烧光、0 写盘）。
// 它不缺「知道有个办法」，缺「现在该敲哪一行」。
//
// 本用例钉四件事：
//  1. 提示里必须出现**完整可照抄**的 `zerg fs read … --offset 1 --limit N`
//  2. 必须点名「别一次读全（会再撞同一个窗）」—— 否则它会 `fs read <全路径>` 又撞一次
//  3. 行数与分段数必须**算对**（用行不用字符：`--offset` 单位是行，本层截断单位是字符）
//  4. 单段时不许出现「第 2 段」
func TestZergClipSpillGivesNextCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	// 造 500 行文本（每行 10 字符）⇒ 500 行 / segLines=200 ⇒ 3 段
	var sb strings.Builder
	for i := 0; i < 500; i++ {
		sb.WriteString("0123456789\n")
	}
	long := sb.String()

	got := zergClipAtSpill(long, 100, "execX", "stdout")
	p := filepath.Join(dir, "chat-out", "execX-stdout.txt")

	// ① 完整可照抄命令
	want := "zerg fs read " + p + " --offset 1 --limit 200"
	if !strings.Contains(got, want) {
		t.Fatalf("提示里必须给出可直接敲的完整命令 %q\n实际提示头：%s", want, headOf(got, 400))
	}
	// ② 必须警告「别一次读全」
	if !strings.Contains(got, "一次读全") || !strings.Contains(got, "8000 窗") {
		t.Errorf("提示必须说清「一次读全还会再撞同一个窗」，实际：%s", headOf(got, 400))
	}
	// ③ 行数 / 分段数算对（500 行 + 末尾换行 ⇒ Count("\n")+1 = 501，向上取整 3 段）
	if !strings.Contains(got, "3 段") {
		t.Errorf("500 行按 200 行/段 应算出 3 段，实际：%s", headOf(got, 400))
	}
	if !strings.Contains(got, "--offset 201") {
		t.Errorf("多段时必须给出第 2 段的起点 201，实际：%s", headOf(got, 400))
	}
	// ④ 落盘仍是全文（未被本改动破坏）；★ 实现开头 `TrimRight(s,"\n")` ⇒ 落盘是**去尾换行**版
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("落盘件读不到：%v", err)
	}
	if string(raw) != strings.TrimRight(long, "\n") {
		t.Fatalf("落盘内容必须等于全文（去尾换行版）：期望 %d 字节，实得 %d", len(long)-1, len(raw))
	}
}

// TestZergClipSpillSingleSegmentNoSecondHint —— 单段时不许出现「第 2 段」（否则是假提示）。
func TestZergClipSpillSingleSegmentNoSecondHint(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	// 无换行 ⇒ 1 行 ⇒ 1 段
	long := strings.Repeat("中", 300)
	got := zergClipAtSpill(long, 50, "execY", "stdout")
	if strings.Contains(got, "第 2 段") {
		t.Fatalf("单段不许给第 2 段提示，实际：%s", headOf(got, 400))
	}
	if !strings.Contains(got, "第 1/1 段") {
		t.Errorf("单段仍要给出第一条命令（第 1/1 段），实际：%s", headOf(got, 400))
	}
}

func headOf(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " …"
}
