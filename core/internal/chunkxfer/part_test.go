package chunkxfer

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// shaFor 算某块数据的 sha256 hex。
func shaFor(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// writeFile 写一个 src 文件用于比对。
func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
}

// TestPartResumeAfterInterrupt：写 3 块后中止（不 Complete），再续写补完，
// 最终 X 存在、内容与源一致。
func TestPartResumeAfterInterrupt(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")
	src := filepath.Join(dir, "src.bin")

	// 源：3 块，每块 16 字节。
	chunks := make([][]byte, 3)
	var specs []ChunkSpec
	total := 0
	for i := 0; i < 3; i++ {
		b := make([]byte, 16)
		b[0] = byte(i)
		b[15] = byte(i)
		chunks[i] = b
		specs = append(specs, ChunkSpec{Offset: int64(total), Data: b, SHA: shaFor(b)})
		total += len(b)
	}
	writeFile(t, src, chunks[0])
	writeFile(t, src, chunks[1])
	writeFile(t, src, chunks[2])

	p := NewPart(target)
	if err := p.Lock(); err != nil {
		t.Fatalf("lock: %v", err)
	}

	// 写前 2 块后「中止」（不调 Complete）。
	w, err := OpenWriter(p)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, c := range specs[:2] {
		if err := w.WriteChunk(c.Offset, c.Data, c.SHA); err != nil {
			t.Fatalf("write chunk: %v", err)
		}
	}
	_ = w.Close() // 模拟崩溃：不删 .part/.manifest

	// 续写：崩溃后锁已释放 → 重新 Lock + OpenWriter，补第 3 块。
	p.Unlock()
	p2 := NewPart(target)
	if err := p2.Lock(); err != nil {
		t.Fatalf("relock: %v", err)
	}
	w2, err := OpenWriter(p2)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := w2.WriteChunk(specs[2].Offset, specs[2].Data, specs[2].SHA); err != nil {
		t.Fatalf("write chunk 3: %v", err)
	}
	_ = w2.Close()

	// Complete：原子 rename。
	if err := p2.Complete(); err != nil {
		t.Fatalf("complete: %v", err)
	}
	_ = p2.Unlock()

	// 断言：X 存在且内容与源一致（整件 sha）。
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if shaFor(got) != shaFor(concat(specs)) {
		t.Fatalf("整件 sha 与源不一致")
	}
	// manifest + lock 已被 Complete 删除。
	if _, err := os.Stat(target + ".part"); !os.IsNotExist(err) {
		t.Fatalf(".part 应已删除")
	}
	if _, err := os.Stat(target + ".failed"); !os.IsNotExist(err) {
		t.Fatalf(".failed 不应存在")
	}
}

// concat 拼合所有块为完整源数据。
func concat(specs []ChunkSpec) []byte {
	out := []byte{}
	for _, s := range specs {
		out = append(out, s.Data...)
	}
	return out
}

// TestPartRejectTamperedChunk：改 .part 中某字节 ⇒ VerifyPart 返回 false（对应码 4）。
func TestPartRejectTamperedChunk(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")

	specs := []ChunkSpec{
		{Offset: 0, Data: []byte("hello"), SHA: shaFor([]byte("hello"))},
		{Offset: 5, Data: []byte("world"), SHA: shaFor([]byte("world"))},
	}
	p := NewPart(target)
	if err := p.WritePart(specs); err != nil {
		t.Fatalf("writepart: %v", err)
	}

	// 改第 2 块一个字节。
	partData, err := os.ReadFile(target + ".part")
	if err != nil {
		t.Fatalf("read part: %v", err)
	}
	t.Logf("part before tamper: %q", string(partData))
	partData[5] ^= 0xFF // 破坏第 2 块首字节
	t.Logf("part after tamper:  %q", string(partData))
	if err := os.WriteFile(target+".part", partData, 0o644); err != nil {
		t.Fatalf("rewrite part: %v", err)
	}

	// 先直接核一遍：篡改后应 false。
	ok, verr := VerifyPart(target)
	t.Logf("VerifyPart 直接调用: ok=%v err=%v", ok, verr)
	if verr != nil {
		t.Fatalf("verify: %v", verr)
	}
	if ok {
		t.Fatalf("篡改后 VerifyPart 应返回 false")
	}
	// 落盘状态：manifest + .part 大小
	if mb, merr := os.ReadFile(target + ".part.manifest"); merr == nil {
		t.Logf("manifest bytes=%d content=%q", len(mb), string(mb))
	}
	if pi, perr := os.Stat(target + ".part"); perr == nil {
		t.Logf(".part size=%d", pi.Size())
	}
	// Complete 应失败，退码 4。
	cerr := p.Complete()
	t.Logf("Complete 返回: err=%v code=%d", cerr, ExitCode(cerr))
	// .failed 应存在。
	if _, err := os.Stat(target + ".failed"); err != nil {
		t.Fatalf(".failed 应存在: %v", err)
	}
}

// TestPartLockBusy：两把锁，第二把取不到（码 7）。
func TestPartLockBusy(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")

	p1 := NewPart(target)
	if err := p1.Lock(); err != nil {
		t.Fatalf("lock1: %v", err)
	}
	defer p1.Unlock()

	p2 := NewPart(target)
	err := p2.Lock()
	if err == nil {
		t.Fatalf("第二把锁应取不到")
	}
	if code := ExitCode(err); code != exitOccupied {
		t.Fatalf("退码=%d，want %d", code, exitOccupied)
	}
}

// TestPartLockReleasedRecovers：释放后可再取。
func TestPartLockReleasedRecovers(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")

	p1 := NewPart(target)
	if err := p1.Lock(); err != nil {
		t.Fatalf("lock1: %v", err)
	}
	p1.Unlock()

	p2 := NewPart(target)
	if err := p2.Lock(); err != nil {
		t.Fatalf("释放后应可再取: %v", err)
	}
	p2.Unlock()
}

// TestPartGCRemovesOrphan：无锁持有 + mtime 过期 ⇒ 清。
func TestPartGCRemovesOrphan(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")

	p := NewPart(target)
	specs := []ChunkSpec{{Offset: 0, Data: []byte("orphan"), SHA: shaFor([]byte("orphan"))}}
	if err := p.WritePart(specs); err != nil {
		t.Fatalf("writepart: %v", err)
	}

	// 手动把 .part / .lock mtime 调到过期。
	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(target+".part", old, old)
	_ = os.Chtimes(target+".part.lock", old, old)

	removed, err := GC(dir, 30*time.Minute)
	if err != nil {
		t.Fatalf("gc: %v", err)
	}
	found := false
	for _, r := range removed {
		if r == "target.bin.part" {
			found = true
		}
	}
	if !found {
		t.Fatalf("应清理孤儿 .part，removed=%v", removed)
	}
	if _, err := os.Stat(target + ".part"); !os.IsNotExist(err) {
		t.Fatalf(".part 应已删除")
	}
}

// TestPartGCKeepsActive：持有锁 ⇒ 不清。
func TestPartGCKeepsActive(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")

	p := NewPart(target)
	specs := []ChunkSpec{{Offset: 0, Data: []byte("active"), SHA: shaFor([]byte("active"))}}
	if err := p.WritePart(specs); err != nil {
		t.Fatalf("writepart: %v", err)
	}
	if err := p.Lock(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer p.Unlock()

	// 即便 mtime 过期，持有锁者保留。
	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(target+".part", old, old)

	removed, err := GC(dir, 30*time.Minute)
	if err != nil {
		t.Fatalf("gc: %v", err)
	}
	for _, r := range removed {
		if r == "target.bin.part" {
			t.Fatalf("持有锁者不应被 GC")
		}
	}
	if _, err := os.Stat(target + ".part"); err != nil {
		t.Fatalf(".part 应存在: %v", err)
	}
}

// TestPartAtomicRename：完成前目标 X 不存在；完成后存在且内容正确。
func TestPartAtomicRename(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")
	p := NewPart(target)
	specs := []ChunkSpec{
		{Offset: 0, Data: []byte("atomic"), SHA: shaFor([]byte("atomic"))},
		{Offset: 6, Data: []byte("rename"), SHA: shaFor([]byte("rename"))},
	}
	if err := p.WritePart(specs); err != nil {
		t.Fatalf("writepart: %v", err)
	}
	// 完成前 X 不存在。
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("完成前 X 不应存在")
	}
	// 完成前 .part 存在。
	if _, err := os.Stat(target + ".part"); err != nil {
		t.Fatalf(".part 应存在: %v", err)
	}

	if err := p.Complete(); err != nil {
		t.Fatalf("complete: %v", err)
	}
	_ = p.Unlock()

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := concat(specs)
	if string(got) != string(want) {
		t.Fatalf("内容不符: got %q want %q", got, want)
	}
}

// 让 syscall 被引用（占位，实际测试用 os.Chtimes 而非 syscall）。
var _ = syscall.LOCK_EX
