package main

// 留档防呆闸的三态判据（2026-11-05 误伤定案）：
//   ① 盘上旧件稳定 ⇒ 留档成功，基准 = 快照 sha；
//   ② 留档窗口里另一进程改写旧件 ⇒ errPrevConcurrent（点「稍后重试」，⛔ 不叫写坏）；
//   ③ 留档件落盘后回读 ≠ 快照 ⇒ errPrevCorrupt（真写坏，**必须**拒换）。

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, body string) (root, target string) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	target = filepath.Join(root, "bin", "zerg")
	if err := os.WriteFile(target, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, target
}

func archiveCount(t *testing.T, root string) int {
	t.Helper()
	hits, _ := filepath.Glob(filepath.Join(root, "bin", "_history", "zerg.bak-*"))
	n := 0
	for _, h := range hits {
		if !strings.Contains(h, ".tmp-") {
			n++
		}
	}
	return n
}

// ① 合法重编：留档成功、基准 = 快照；再跑一次同 sha ⇒ 去重跳过，不重复留。
func TestArchivePrevPieceStableSnapshot(t *testing.T) {
	root, target := fixture(t, "old-binary")
	var out, errb bytes.Buffer
	if err := archivePrevPiece(root, target, &out, &errb); err != nil {
		t.Fatalf("稳定旧件应留档成功，得 %v（stderr=%s）", err, errb.String())
	}
	if n := archiveCount(t, root); n != 1 {
		t.Fatalf("应恰 1 枚留档，得 %d", n)
	}
	want := shaHex([]byte("old-binary"))
	if !strings.Contains(out.String(), want) {
		t.Fatalf("回执应点名快照 sha %s：%s", want, out.String())
	}
	out.Reset()
	if err := archivePrevPiece(root, target, &out, &errb); err != nil {
		t.Fatalf("同 sha 再留应跳过，得 %v", err)
	}
	if !strings.Contains(out.String(), "留档跳过") || archiveCount(t, root) != 1 {
		t.Fatalf("应去重跳过且仍 1 枚：out=%s n=%d", out.String(), archiveCount(t, root))
	}
}

// ② 并发写：窗口里旧件被换 ⇒ 判「另一进程正在写」，不是写坏；文案点明稍后重试。
func TestArchivePrevPieceConcurrentWriteIsNotCorruption(t *testing.T) {
	root, target := fixture(t, "old-binary")
	prevSnapAfterFirstRead = func(p string) {
		prevSnapAfterFirstRead = nil
		if err := os.WriteFile(p, []byte("another-build"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { prevSnapAfterFirstRead = nil }()

	var out, errb bytes.Buffer
	err := archivePrevPiece(root, target, &out, &errb)
	if !errors.Is(err, errPrevConcurrent) {
		t.Fatalf("并发改写应判 errPrevConcurrent，得 %v（stderr=%s）", err, errb.String())
	}
	if errors.Is(err, errPrevCorrupt) {
		t.Fatalf("并发改写被判成写坏：%v", err)
	}
	var rep bytes.Buffer
	reportArchiveFailure(root, target, err, &rep)
	if !strings.Contains(rep.String(), "另一进程正在写") || !strings.Contains(rep.String(), "稍后重试") {
		t.Fatalf("并发文案不对：%s", rep.String())
	}
	if strings.Contains(rep.String(), "留档失败 ⇒ 拒换件") {
		t.Fatalf("并发不该说成笼统留档失败：%s", rep.String())
	}
	if n := archiveCount(t, root); n != 0 {
		t.Fatalf("并发时不该留半截留档，得 %d 枚", n)
	}
}

// ③ 真写坏：留档件字节 ≠ 快照 ⇒ 必须拒换（闸门不放宽），且与并发文案分得开。
func TestArchivePrevPieceRealCorruptionStillRefused(t *testing.T) {
	root, target := fixture(t, "old-binary")
	archiveBeforeReadbackFn = func(p string) {
		archiveBeforeReadbackFn = nil
		if err := os.WriteFile(p, []byte("truncated!"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { archiveBeforeReadbackFn = nil }()

	var out, errb bytes.Buffer
	err := archivePrevPiece(root, target, &out, &errb)
	if err == nil {
		t.Fatal("留档件被写坏却放行了（闸门放宽）")
	}
	if !errors.Is(err, errPrevCorrupt) || errors.Is(err, errPrevConcurrent) {
		t.Fatalf("应判 errPrevCorrupt（真写坏），得 %v", err)
	}
	if !strings.Contains(errb.String(), "真写坏") {
		t.Fatalf("应逐字点名真写坏：%s", errb.String())
	}
	var rep bytes.Buffer
	reportArchiveFailure(root, target, err, &rep)
	if !strings.Contains(rep.String(), "留档失败 ⇒ 拒换件") || strings.Contains(rep.String(), "稍后重试") {
		t.Fatalf("写坏文案应落「拒换件」而不是「稍后重试」：%s", rep.String())
	}
}

// ⑤ 去重不许按「尺寸相同」误判：同尺寸不同字节的旧留档 ⇒ 必须新留一枚（sha 才是判据）。
func TestArchivePrevPieceSameSizeDifferentBytes(t *testing.T) {
	root, target := fixture(t, "old-binary")
	hist := filepath.Join(root, "bin", "_history")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, "zerg.bak-20200101-000000"), []byte("NOT-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := archivePrevPiece(root, target, &out, &errb); err != nil {
		t.Fatalf("应留档成功，得 %v（stderr=%s）", err, errb.String())
	}
	if strings.Contains(out.String(), "留档跳过") {
		t.Fatalf("同尺寸不同字节被误判成重复留档：%s", out.String())
	}
	if n := archiveCount(t, root); n != 2 {
		t.Fatalf("应新留一枚（共 2 枚），得 %d", n)
	}
}

// ④ 首建（目标无件）⇒ 无可留档，不报错、不建留档。
func TestArchivePrevPieceFirstBuild(t *testing.T) {
	root, _ := fixture(t, "")
	missing := filepath.Join(root, "bin", "zerg")
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := archivePrevPiece(root, missing, &out, &errb); err != nil {
		t.Fatalf("首建应放行，得 %v", err)
	}
	if archiveCount(t, root) != 0 {
		t.Fatal("首建不该建留档")
	}
}
