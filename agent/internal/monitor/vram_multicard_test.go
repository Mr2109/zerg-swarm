package monitor

import "testing"

// TestParseRocmVram_MultiCardAccumulates 钉死双卡口径（2026-12-03 实测暴露）。
//
// 原实现 `used = val` / `total = val` 是**覆盖**：双卡机上循环到最后一位就覆盖前面，
// pc02（2×Radeon VII 各 ~11.5 GB 已用）只报 10.8 GB、pc01（2×RTX2060S 各 7.2 GB）
// 只报 7.2 GB ⇒ 用户判「还能不能再装一个模型」会得出相反结论。
//
// 真值来自 pc02 实跑 `rocm-smi --showmeminfo vram`（2026-12-03）：
//
//	GPU[0] : VRAM Total Memory (B): 17163091968
//	GPU[0] : VRAM Total Used Memory (B): 12268838912
//	GPU[1] : VRAM Total Memory (B): 17163091968
//	GPU[1] : VRAM Total Used Memory (B): 11527376896
func TestParseRocmVram_MultiCardAccumulates(t *testing.T) {
	out := `================================== Memory Usage (Bytes) ==================================
GPU[0]		: VRAM Total Memory (B): 17163091968
GPU[0]		: VRAM Total Used Memory (B): 12268838912
GPU[1]		: VRAM Total Memory (B): 17163091968
GPU[1]		: VRAM Total Used Memory (B): 11527376896
`
	used, total := parseRocmVram(out)
	const wantUsed = uint64(12268838912 + 11527376896)
	const wantTotal = uint64(17163091968 + 17163091968)
	if used != wantUsed {
		t.Fatalf("used = %d，要的是两张卡之和 %d（覆盖式取值会得到 11527376896）", used, wantUsed)
	}
	if total != wantTotal {
		t.Fatalf("total = %d，要的是两张卡之和 %d", total, wantTotal)
	}
	// 负控：累加后 used 必须严格大于任一单卡读数 —— 这条专门防「又改回覆盖」
	if used <= 12268838912 {
		t.Fatalf("used=%d 不大于单卡最大值，说明累加退回了覆盖", used)
	}
}

// TestParseRocmVram_SingleCardUnchanged 负控：单卡输出必须与改动前逐字一致。
func TestParseRocmVram_SingleCardUnchanged(t *testing.T) {
	out := `GPU[0]		: VRAM Total Memory (B): 25753026560
GPU[0]		: VRAM Total Used Memory (B): 1234567890
`
	used, total := parseRocmVram(out)
	if used != 1234567890 || total != 25753026560 {
		t.Fatalf("单卡读数变了：used=%d total=%d（应为 1234567890 / 25753026560）", used, total)
	}
}

// TestNvidiaVramFrom_MultiCardAccumulates 钉死 NVIDIA 多卡累加（2026-12-03 · pc01 双 RTX2060S）。
//
// 真值来自 pc01 实跑 `nvidia-smi --query-gpu=memory.used,memory.total`：
//
//	7342, 8192
//	7341, 8192
//
// 原来只取 `SplitN(...,2)[0]` 第一行 ⇒ 面板 7.2 GB（真值 14.4 GB）。
func TestNvidiaVramFrom_MultiCardAccumulates(t *testing.T) {
	used, total, ok := nvidiaVramFrom("7342, 8192\n7341, 8192\n")
	if !ok {
		t.Fatal("ok=false，双卡输出应能解析")
	}
	wantUsed := (7342.0 + 7341.0) / 1024.0
	wantTotal := (8192.0 + 8192.0) / 1024.0
	if used < wantUsed-0.01 || used > wantUsed+0.01 {
		t.Fatalf("used = %.3f GB，要的是 %.3f（第一行口径会给 7.170）", used, wantUsed)
	}
	if total < wantTotal-0.01 || total > wantTotal+0.01 {
		t.Fatalf("total = %.3f GB，要的是 %.3f", total, wantTotal)
	}
	// 负控：累加后必须严格大于任一单卡
	if used <= 7342.0/1024.0 {
		t.Fatalf("used=%.3f 不大于单卡，说明累加退回了取第一行", used)
	}
}

// TestNvidiaVramFrom_SingleCardUnchanged 负控：单卡输出行为逐字不变。
func TestNvidiaVramFrom_SingleCardUnchanged(t *testing.T) {
	used, total, ok := nvidiaVramFrom("1234, 24576")
	if !ok {
		t.Fatal("单卡应能解析")
	}
	if d := used - 1234.0/1024.0; d > 0.001 || d < -0.001 {
		t.Fatalf("used = %.4f，要的是 %.4f", used, 1234.0/1024.0)
	}
	if d := total - 24576.0/1024.0; d > 0.001 || d < -0.001 {
		t.Fatalf("total = %.4f，要的是 %.4f", total, 24576.0/1024.0)
	}
}

// TestNvidiaVramFrom_Garbage 畸形输入 ⇒ ok=false（不出假值）。
func TestNvidiaVramFrom_Garbage(t *testing.T) {
	for _, in := range []string{"", "abc", "1", "[N/A], [N/A]"} {
		if _, _, ok := nvidiaVramFrom(in); ok {
			t.Fatalf("输入 %q 不该解析出数（ok=true 会出假值）", in)
		}
	}
}
