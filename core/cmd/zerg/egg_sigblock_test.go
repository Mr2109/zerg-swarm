package main

// egg_sigblock_test.go —— 卵1④ 尾（签名尾块）的机检判据。
//
//	正控：pack → 附 bundle → 读回一致（幂等重写只留一块）
//	覆盖范围①：改**头块留白** ⇒ 覆盖字节不变（头不在被签范围）
//	覆盖范围②：改**段表一个字节** ⇒ 覆盖字节变（索引在被签范围）
//	负控：尾块被篡改 ⇒ 读不出（✗ 不许当"未签名"放行）
//	负控：未签名的卵 ⇒ info 行逐字「未签名」

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// eggSigTestPack —— 造一枚最小 v2 卵（两个文件）。
func eggSigTestPack(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "w.txt"), []byte("weights\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "c.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	egg := filepath.Join(dir, "a.egg")
	if _, _, err := zegPackV2(src, egg, 4096, "2026-10-29T00:00:00Z"); err != nil {
		t.Fatalf("pack: %v", err)
	}
	return egg
}

func TestEggSigBlockRoundTrip(t *testing.T) {
	egg := eggSigTestPack(t)
	if got := eggSigSlotLine(egg); !strings.Contains(got, "未签名") {
		t.Fatalf("未签名卵的槽位行应逐字含「未签名」，实得 %q", got)
	}
	b1 := []byte("BUNDLE-ONE")
	if err := eggSigAppendBlock(egg, b1); err != nil {
		t.Fatalf("append: %v", err)
	}
	got, ok, err := eggSigReadBlock(egg)
	if err != nil || !ok {
		t.Fatalf("read: ok=%v err=%v", ok, err)
	}
	if !bytes.Equal(got, b1) {
		t.Fatalf("读回内容不符：%q", got)
	}
	// 幂等：再附一块不同内容 ⇒ 只留新块（不叠加）
	b2 := []byte("BUNDLE-TWO-LONGER")
	if err := eggSigAppendBlock(egg, b2); err != nil {
		t.Fatalf("append2: %v", err)
	}
	got2, ok2, err2 := eggSigReadBlock(egg)
	if err2 != nil || !ok2 || !bytes.Equal(got2, b2) {
		t.Fatalf("幂等重写失败：ok=%v err=%v got=%q", ok2, err2, got2)
	}
	if line := eggSigSlotLine(egg); !strings.Contains(line, "cosign bundle") {
		t.Fatalf("已签名卵的槽位行应含 cosign bundle，实得 %q", line)
	}
}

func TestEggSigCoverageBoundary(t *testing.T) {
	egg := eggSigTestPack(t)
	cov := func(p string) []byte {
		var buf bytes.Buffer
		if _, err := eggSigWriteCoverage(p, &buf); err != nil {
			t.Fatalf("coverage: %v", err)
		}
		return buf.Bytes()
	}
	base := cov(egg)
	// ① 改头块留白（8 KiB 头里的非语义区）⇒ 覆盖不变
	raw, err := os.ReadFile(egg)
	if err != nil {
		t.Fatal(err)
	}
	patched := append([]byte(nil), raw...)
	patched[6000] ^= 0xFF
	hdrEgg := filepath.Join(t.TempDir(), "h.egg")
	if err := os.WriteFile(hdrEgg, patched, 0o644); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(base, cov(hdrEgg)) {
		t.Fatal("改头块后覆盖字节变了 —— 头不应在被签范围")
	}
	// ② 改段表一个字节 ⇒ 覆盖必变
	tableEgg := filepath.Join(t.TempDir(), "t.egg")
	pt := append([]byte(nil), raw...)
	f, err := os.Open(egg)
	if err != nil {
		t.Fatal(err)
	}
	slot, err := zegV2PickSlot(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	pt[slot.TableOff+40] ^= 0xFF
	if err := os.WriteFile(tableEgg, pt, 0o644); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(base, cov(tableEgg)) {
		t.Fatal("改段表后覆盖字节没变 —— 索引必须被签覆盖（卵1④ 负控②）")
	}
}

func TestEggSigBlockTamper(t *testing.T) {
	egg := eggSigTestPack(t)
	if err := eggSigAppendBlock(egg, []byte("BUNDLE")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(egg)
	if err != nil {
		t.Fatal(err)
	}
	// 篡改 bundle 内容（不动 footer/len）⇒ 摘要不符 ⇒ 必须报错
	raw[len(raw)-eggSigFooterBytes-eggSigSumBytes-3] ^= 0xFF
	if err := os.WriteFile(egg, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := eggSigReadBlock(egg); err == nil {
		t.Fatal("尾块被篡改却读成功了 —— 必须报错（✗ 不许当未签名放行）")
	}
	if line := eggSigSlotLine(egg); !strings.Contains(line, "坏块") {
		t.Fatalf("篡改后槽位行应含「坏块」，实得 %q", line)
	}
}
