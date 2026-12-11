// Package chunkxfer 提供流式、按块可续传的文件拷贝：单块缓冲、逐块 sha256（回调）＋ 整件 sha256。
package chunkxfer

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// defaultChunkSize 是 ChunkSize<=0 时的默认值：32 MiB。
const defaultChunkSize int64 = 32 << 20

// Options 控制 Copy 行为。Resume / StartOffset 留给 T4，OnProgress 留给 T8。
type Options struct {
	ChunkSize   int64                                     // 0 ⇒ 默认 32<<20
	Resume      bool                                      // T4 用
	StartOffset int64                                     // T4 用
	OnChunk     func(idx int64, offset int64, sha string) // 每块完成回调
	OnProgress  func(done, total int64)                   // 进度心跳（T8 用）
}

// Stats 记录拷贝统计：块数、字节数与整件 sha256（hex）。
type Stats struct {
	Chunks  int64 // 总块数
	Written int64 // 实际写入块数（续传命中则跳过）
	Bytes   int64
	SHA256  string // 整件
}

// Copy 以流式、单块缓冲把 src 拷到 dst：不整体读入内存。
// 逐块比较 dst 已存在的块：一致则跳过（可续传/坏块修复），不一致或缺失则重写并计入 Chunks。
// 空文件：Chunks=0、SHA256=空串的 sha256。
func Copy(src, dst string, opt Options) (Stats, error) {
	size := opt.ChunkSize
	if size <= 0 {
		size = defaultChunkSize
	}

	fi, err := os.Stat(src)
	if err != nil {
		return Stats{}, err
	}
	total := fi.Size()
	chunks := (total + size - 1) / size // total==0 ⇒ chunks==0

	// 确保 dst 存在（与 zegXfer 一致）
	if _, err := os.Stat(dst); err != nil {
		if f, cerr := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o644); cerr == nil {
			f.Close()
		}
	}

	srcF, err := os.Open(src)
	if err != nil {
		return Stats{}, err
	}
	defer srcF.Close()

	dstF, err := os.OpenFile(dst, os.O_RDWR, 0o644)
	if err != nil {
		return Stats{}, err
	}
	defer dstF.Close()

	h := sha256.New()
	var wrote int64
	buf := make([]byte, size)
	for i := int64(0); i < chunks; i++ {
		off := i * size
		want := size
		if total-off < want {
			want = total - off
		}
		if _, err := srcF.Seek(off, io.SeekStart); err != nil {
			return Stats{}, err
		}
		n, err := io.ReadFull(srcF, buf[:want])
		if err != nil && err != io.ErrUnexpectedEOF {
			return Stats{}, err
		}
		data := buf[:n]

		needWrite := true
		// ★ 只有 `Resume`（续传）才允许「块已一致 ⇒ 跳过」；全新拷贝必须逐块写，
		//   否则零填充/内容相同的块会被误判成「已就绪」，写块数变成 0（T1 回归 · 2026-11-24）。
		if opt.Resume {
			if dfi, derr := dstF.Stat(); derr == nil && dfi.Size() >= off+int64(n) {
				if _, serr := dstF.Seek(off, io.SeekStart); serr == nil {
					cmp := make([]byte, n)
					if _, rerr := io.ReadFull(dstF, cmp); rerr == nil {
						if sha256Hex(cmp) == sha256Hex(data) {
							needWrite = false // 块已一致：续传命中
						}
					}
				}
			}
		}
		if needWrite {
			if _, werr := dstF.WriteAt(data, off); werr != nil {
				return Stats{}, werr
			}
			wrote++
		}

		h.Write(data)
		if opt.OnChunk != nil {
			opt.OnChunk(i, off, sha256Hex(data))
		}
	}

	if err := dstF.Truncate(total); err != nil {
		return Stats{}, err
	}

	if opt.OnProgress != nil {
		opt.OnProgress(chunks, chunks)
	}

	return Stats{
		Chunks:  chunks,
		Bytes:   total,
		Written: wrote, // ★ 必须回填：zegXfer 用「写入块数 == 总块数」判全新拷贝是否完整（2026-11-24 修）
		SHA256:  hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
