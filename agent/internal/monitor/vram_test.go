package monitor

import (
	"runtime"
	"testing"
)

// TestParseRocmVram —— rocm-smi --showmeminfo vram 输出解析（node-a/AMD 路径）。
func TestParseRocmVram(t *testing.T) {
	out := "" +
		"======================= ROCm System Management Interface =======================\n" +
		"GPU[0]\t\t: VRAM Total Memory (B): 25753026560\n" +
		"GPU[0]\t\t: VRAM Total Used Memory (B): 8589934592\n" +
		"===============================================================================\n"

	used, total := parseRocmVram(out)
	if used != 8589934592 {
		t.Fatalf("used 应为 8589934592，实得 %d", used)
	}
	if total != 25753026560 {
		t.Fatalf("total 应为 25753026560，实得 %d（注意 'Used Memory' 是 'Memory' 的子串，不得串位）", total)
	}
}

// TestParseRocmVram_UsedBeforeTotal —— 行序颠倒也必须解析正确。
func TestParseRocmVram_UsedBeforeTotal(t *testing.T) {
	out := "GPU[0] : VRAM Total Used Memory (B): 1073741824\nGPU[0] : VRAM Total Memory (B): 8589934592\n"
	used, total := parseRocmVram(out)
	if used != 1073741824 || total != 8589934592 {
		t.Fatalf("行序颠倒时解析错: used=%d total=%d", used, total)
	}
}

// TestParseRocmVram_Garbage —— 反例：无显存信息时解析出 0（宁可未知，不编造）。
func TestParseRocmVram_Garbage(t *testing.T) {
	used, total := parseRocmVram("No GPU found\nsome noise 12345\n")
	if used != 0 || total != 0 {
		t.Fatalf("无有效行应解析出 0/0，实得 %d/%d", used, total)
	}
}

// TestSampler_VramUnknownHonest —— vramKnown=false 时两个 getter 都必须 ok=false（不得返回假 0 当真值）。
func TestSampler_VramUnknownHonest(t *testing.T) {
	s := &Sampler{}
	if _, ok := s.VramUsedGb(); ok {
		t.Fatal("显存未知时 VramUsedGb 必须 ok=false")
	}
	if _, ok := s.VramTotalGb(); ok {
		t.Fatal("显存未知时 VramTotalGb 必须 ok=false")
	}
	if s.VramKnown() {
		t.Fatal("显存未知时 VramKnown 应为 false")
	}
}

// TestSampler_VramKnownPassthrough —— vramKnown=true 时按采样值返回。
func TestSampler_VramKnownPassthrough(t *testing.T) {
	s := &Sampler{vramKnown: true, vramUsedGb: 7.5, vramTotalGb: 24}
	if used, ok := s.VramUsedGb(); !ok || used != 7.5 {
		t.Fatalf("应返回 7.5/true，实得 %v/%v", used, ok)
	}
	if total, ok := s.VramTotalGb(); !ok || total != 24 {
		t.Fatalf("应返回 24/true，实得 %v/%v", total, ok)
	}
}

// TestSampleVram_DarwinReadsRealInUse —— 2026-11-29（GAP-20261129-13）重定的口径。
//
// 旧契约（本用例原名 NoFabricationOnDarwin）：macOS 一律 ok=false。
// 它的意图是对的（**不得拿系统内存冒充显存**），但代价是把「没有独立 VRAM 额度」
// 误推成了「读不到占用」——实测 ioreg 里 `In use system memory` 就是真显存占用。
//
// 新契约（两条，都不许退化）：
//
//	① 能读到 ⇒ ok=true，读数来自 ioreg 的 In use（不是 RSS、不是系统可用内存）
//	② 防冒充的牙仍在：used 不得接近 total（真显存占用正常 0.5~40 GB 量级；
//	   若 used ≈ hw.memsize 就说明有人拿「系统总内存」当显存报了）
func TestSampleVram_DarwinReadsRealInUse(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("仅在 macOS 上验证统一内存下的显存口径")
	}
	used, total, ok := sampleVram()
	if !ok {
		t.Fatal("macOS 应能读到显存占用（ioreg In use system memory）；" +
			"ok=false 说明读数链断了（GAP-20261129-13 已修，不要再回到一律未知）")
	}
	if total > 0 && used > total*0.95 {
		t.Fatalf("used(%.1fGB) 接近 total(%.1fGB) ⇒ 疑似拿系统内存冒充显存（这条牙不许丢）", used, total)
	}
	if used < 0 {
		t.Fatalf("显存占用不该为负：%.2f", used)
	}
}
