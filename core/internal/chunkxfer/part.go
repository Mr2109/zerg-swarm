// Package chunkxfer 提供流式、按块可续传的文件拷贝：单块缓冲、逐块 sha256（回调）＋ 整件 sha256。
package chunkxfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// 退码（与 cmd/zerg/family_fs.go 的 fs push/pull 退码表对齐；调用方映射到 exitXxx）。
const (
	exitVerifyFailed = 4 // 校验失败：块/整件 sha256 不符
	exitDiskFull     = 5 // 磁盘满：ENOSPC（写入阶段）
	exitOccupied     = 7 // 目标被占：flock 未取到（已有另一路在传）
	exitOther        = 1 // 其他错误
)

// PartState 描述续写生命周期。
type PartState string

const (
	StateInit      PartState = "init"
	StateWriting   PartState = "writing"
	StateVerifying PartState = "verifying"
	StateDone      PartState = "done"
	StateFailed    PartState = "failed"
)

// ExitError 携带退码的错误：调用方据此映射到 CLI 退档。
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return fmt.Sprintf("exit %d: %s", e.Code, e.Msg) }

// ExitCode 从任意错误提取退码；非 ExitError 返回 0。
func ExitCode(err error) int {
	var e *ExitError
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

// mapErr 把 ENOSPC 规整为退码 5，其余原样返回（nil 保持 nil）。
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.ENOSPC) {
		return &ExitError{Code: exitDiskFull, Msg: err.Error()}
	}
	return err
}

// Part 围绕目标路径 X 的续写文件约定：
//
//	X.part          进行中的目标副本
//	X.part.manifest 逐块记录：<offset> <len> <sha256hex> <unix>\n，末尾一行 `total <块数>`
//	X.part.lock     flock 互斥锁
//	X.failed        失败标记（内容：err_code + 原因 + RFC3339 时间）
type Part struct {
	Target   string
	lockFile *os.File
}

// NewPart 基于目标路径 X 构造 Part。
func NewPart(target string) *Part { return &Part{Target: target} }

func (p *Part) partPath() string     { return p.Target + ".part" }
func (p *Part) manifestPath() string { return p.Target + ".part.manifest" }
func (p *Part) lockPath() string     { return p.Target + ".part.lock" }
func (p *Part) failedPath() string   { return p.Target + ".failed" }

// Lock 对 X.part.lock 取 LOCK_EX|LOCK_NB 独占锁；取不到 ⇒ 退码 7。
func (p *Part) Lock() error {
	f, err := os.OpenFile(p.lockPath(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return &ExitError{Code: exitOccupied, Msg: "目标被占：flock 未取到"}
		}
		return err
	}
	p.lockFile = f
	return nil
}

// Unlock 释放锁（释放 flock + 关闭 fd）；幂等。注意：不删除 .part.lock——
// 成功完成由 Complete 统一删除，GC 靠「锁文件仍在但可再取」判定孤儿。
func (p *Part) Unlock() error {
	if p.lockFile == nil {
		return nil
	}
	_ = syscall.Flock(int(p.lockFile.Fd()), syscall.LOCK_UN)
	_ = p.lockFile.Close()
	p.lockFile = nil
	return nil
}

// chunkRec 是一行 manifest 记录。
type chunkRec struct {
	Offset int64  `json:"offset"`
	Len    int    `json:"len"`
	SHA    string `json:"sha256"`
	Unix   int64  `json:"unix"`
}

// parseManifest 解析 manifest 文本：数据行 `<offset> <len> <sha> <unix>`，
// 忽略空行与末尾 `total <n>` 行。
func parseManifest(data []byte) ([]chunkRec, error) {
	var recs []chunkRec
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if fields[0] == "total" {
			continue
		}
		if len(fields) != 4 {
			return nil, fmt.Errorf("chunkxfer: manifest 行格式错误: %q", line)
		}
		off, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("chunkxfer: manifest offset 解析失败: %w", err)
		}
		l, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("chunkxfer: manifest len 解析失败: %w", err)
		}
		unix, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("chunkxfer: manifest unix 解析失败: %w", err)
		}
		recs = append(recs, chunkRec{Offset: off, Len: l, SHA: fields[2], Unix: unix})
	}
	return recs, nil
}

// readManifestIfExists 读 manifest；不存在或解析失败 ⇒ 空（调用方按「从头写」处理）。
func readManifestIfExists(path string) []chunkRec {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	recs, err := parseManifest(data)
	if err != nil {
		return nil
	}
	return recs
}

// appendManifestLine 追加一行 manifest 并 fsync（调用方须在块写入 fsync 之后调用）。
func appendManifestLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(line); err != nil {
		return err
	}
	return f.Sync()
}

// ChunkWriter 续写器：把块顺序追加到 X.part、逐块 fsync 并追加 manifest（写序铁则）。
type ChunkWriter struct {
	part     *Part
	f        *os.File
	manifest []chunkRec
	offset   int64
}

// OpenWriter 打开（或续写）目标 X 的续写文件：
// 若 X.part.manifest 已存在则按其记录续写（定位到已写尽头），否则新建空 X.part。
func OpenWriter(p *Part) (*ChunkWriter, error) {
	w := &ChunkWriter{part: p}
	recs := readManifestIfExists(p.manifestPath())
	for _, r := range recs {
		w.manifest = append(w.manifest, r)
		w.offset += int64(r.Len)
	}
	f, err := os.OpenFile(p.partPath(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if w.offset > 0 {
		if _, err := f.Seek(w.offset, io.SeekStart); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	w.f = f
	return w, nil
}

// WriteChunk 把一块写到 X.part、fsync，随后追加 manifest 行（顺序绝不能反）。
// ENOSPC ⇒ 退码 5。
func (w *ChunkWriter) WriteChunk(offset int64, data []byte, sha string) error {
	if _, err := w.f.Write(data); err != nil {
		return mapErr(err)
	}
	if err := w.f.Sync(); err != nil {
		return mapErr(err)
	}
	ts := time.Now().Unix()
	line := fmt.Sprintf("%d %d %s %d\n", offset, len(data), sha, ts)
	if err := appendManifestLine(w.part.manifestPath(), line); err != nil {
		return mapErr(err)
	}
	w.manifest = append(w.manifest, chunkRec{Offset: offset, Len: len(data), SHA: sha, Unix: ts})
	w.offset += int64(len(data))
	return nil
}

// Close 释放底层的 X.part 句柄（不重命名、不删 manifest）。
func (w *ChunkWriter) Close() error {
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// WritePart 一条捷径：打开 writer、顺序写完所有块、关闭。块数据以「off, data, sha」三元组给出。
func (p *Part) WritePart(chunks []ChunkSpec) error {
	w, err := OpenWriter(p)
	if err != nil {
		return err
	}
	for _, c := range chunks {
		if err := w.WriteChunk(c.Offset, c.Data, c.SHA); err != nil {
			_ = w.Close()
			return err
		}
	}
	return w.Close()
}

// ChunkSpec 是单块规格。
type ChunkSpec struct {
	Offset int64
	Data   []byte
	SHA    string
}

// VerifyPart 按 manifest 逐块核 sha：任一不符 ⇒ 返回 false（无错）；manifest 缺失/损坏 ⇒ 报错。
func VerifyPart(target string) (bool, error) {
	p := &Part{Target: target}
	data, err := os.ReadFile(p.manifestPath())
	if err != nil {
		return false, err
	}
	recs, err := parseManifest(data)
	if err != nil {
		return false, err
	}
	f, err := os.Open(p.partPath())
	if err != nil {
		return false, err
	}
	defer f.Close()
	for _, r := range recs {
		buf := make([]byte, r.Len)
		if _, err := io.ReadFull(f, buf); err != nil {
			return false, err
		}
		sum := sha256.Sum256(buf)
		if got := hex.EncodeToString(sum[:]); got != r.SHA {
			return false, nil
		}
	}
	return true, nil
}

// Complete 整件校验通过后原子落盘：
// ① VerifyPart 核对全通过（否则 Fail 退码 4）；
// ② 补写 manifest 末尾 `total <块数>`；
// ③ os.Rename(X.part, X)（同目录原子）；④ 删 manifest + lock。
func (p *Part) Complete() error {
	ok, err := VerifyPart(p.Target)
	if err != nil {
		return mapErr(err)
	}
	if !ok {
		return p.Fail(exitVerifyFailed, "整件校验失败")
	}
	if data, err := os.ReadFile(p.manifestPath()); err == nil {
		if recs, err := parseManifest(data); err == nil && len(recs) > 0 {
			_ = appendManifestLine(p.manifestPath(), fmt.Sprintf("total %d\n", len(recs)))
		}
	}
	if err := os.Rename(p.partPath(), p.Target); err != nil {
		return &ExitError{Code: exitOther, Msg: fmt.Sprintf("rename 失败: %s", err)}
	}
	_ = os.Remove(p.manifestPath())
	_ = os.Remove(p.lockPath())
	return nil
}

// Fail 落盘失败标记 X.failed（内容：err_code + 原因 + RFC3339 时间）并删 .part/.manifest，
// 返回对应退码（由 code 参数指定）。
func (p *Part) Fail(code int, reason string) error {
	_ = os.Remove(p.partPath())
	_ = os.Remove(p.manifestPath())
	msg := fmt.Sprintf("code=%d reason=%s time=%s\n", code, reason, time.Now().Format(time.RFC3339))
	if err := os.WriteFile(p.failedPath(), []byte(msg), 0o644); err != nil {
		return mapErr(err)
	}
	return &ExitError{Code: code, Msg: reason}
}

// State 推断目标续写状态：已失败 / 已完成 / 进行中 / 未开始。
func State(target string) PartState {
	p := &Part{Target: target}
	if _, err := os.Stat(p.failedPath()); err == nil {
		return StateFailed
	}
	if _, err := os.Stat(p.Target); err == nil {
		return StateDone
	}
	if _, err := os.Stat(p.manifestPath()); err == nil {
		return StateWriting
	}
	return StateInit
}

// GC 清理 dir 下过期的续写孤儿：
// 孤儿条件 = X.part 存在 且 X.part.lock 用 LOCK_EX|LOCK_NB 能取到（无人持有）且 mtime 超过 ttl。
// 返回被删的 .part 基名。持有锁者（取不到锁）一律保留。
func GC(dir string, ttl time.Duration) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		partPath := filepath.Join(dir, e.Name())
		lockPath := partPath + ".lock"

		// 尝试取锁：取得 ⇒ 无人持有（孤儿候选）；取不得 ⇒ 被持有 ⇒ 保留。
		lf, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			continue
		}
		if flockErr := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); flockErr != nil {
			_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
			_ = lf.Close()
			continue
		}
		// 取得锁 ⇒ 释放并关闭。
		_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
		_ = lf.Close()

		fi, err := os.Stat(partPath)
		if err != nil {
			continue
		}
		if time.Since(fi.ModTime()) <= ttl {
			continue // 未过期 ⇒ 保留
		}
		// 孤儿：删 .part / .part.manifest / .lock。
		_ = os.Remove(partPath)
		_ = os.Remove(partPath + ".manifest")
		_ = os.Remove(lockPath)
		removed = append(removed, e.Name())
	}
	return removed, nil
}
