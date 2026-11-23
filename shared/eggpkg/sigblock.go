package eggpkg

// sigblock.go —— 卵尾签名块（**读端**）· 与写端 `core/cmd/zerg/egg_sigblock.go` **同源同批**。
//
//	归属：`Zerg-内部文档/项目文档/v2.5.15/任务单-卵单文件封装-v2-20261015.md` 卵1④（读写同源是硬约束）。
//	尾块形态：[ bundle ][ sha256(bundle) 32B ][ magic "ZEGGSB01" 8B ][ u64 len 8B ]
//
// ★ 覆盖范围口径（写端签的就是它）：数据区 [8 KiB, file_len) ＋ 段表 [table_off, table_off+table_len)。
//   本件只做**读**：取 bundle；覆盖字节的重算由调用方按头槽字段自行切片（孵化器侧）。
// ★ 坏块 ≠ 未签名：读得出但摘要不符 ⇒ 报错（✗ 不许降级成「未签名」放行）。

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

const (
	// SigBlockMagic —— 尾块 footer 的判据串（与写端同值 · 改一处两处一起改）。
	SigBlockMagic = "ZEGGSB01"
	// sigFooterBytes —— footer 长度：magic 8 ＋ len 8。
	sigFooterBytes = 16
	// sigSumBytes —— bundle 摘要长度。
	sigSumBytes = 32
)

// ErrNoSigBlock —— 卵未签名（尾块不存在）。**不是错误**，调用方应照「未签名」处理。
var ErrNoSigBlock = errors.New("卵未签名（无签名尾块）")

// ReadSignatureBundle —— 读尾块里的 cosign bundle。
//
//	(bundle, nil)      ⇒ 已签名
//	(nil, ErrNoSigBlock) ⇒ 未签名（正常态之一）
//	(nil, err)         ⇒ 尾块坏 / 长度不可信 / 摘要不符 ⇒ **fail-closed**（调用方不得放行）
func ReadSignatureBundle(egg string) ([]byte, error) {
	f, err := os.Open(egg)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	if size < sigFooterBytes {
		return nil, ErrNoSigBlock
	}
	ft := make([]byte, sigFooterBytes)
	if _, err := f.ReadAt(ft, size-sigFooterBytes); err != nil {
		return nil, err
	}
	if string(ft[:8]) != SigBlockMagic {
		return nil, ErrNoSigBlock
	}
	blen := int64(binary.LittleEndian.Uint64(ft[8:]))
	total := blen + sigSumBytes + sigFooterBytes
	if blen <= 0 || total > size {
		return nil, fmt.Errorf("签名尾块长度不可信（len=%d file=%d）", blen, size)
	}
	off := size - total
	buf := make([]byte, blen)
	if _, err := f.ReadAt(buf, off); err != nil {
		return nil, err
	}
	want := make([]byte, sigSumBytes)
	if _, err := f.ReadAt(want, off+blen); err != nil {
		return nil, err
	}
	got := sha256.Sum256(buf)
	if string(got[:]) != string(want) {
		return nil, fmt.Errorf("签名尾块的 sha256 不符（块坏）")
	}
	return buf, nil
}

// SigBlockPresent —— 只看有没有尾块（不校验内容；判据若要「未签名 ⇒ 放行」用这个会漏坏块，
// 正经调用请用 ReadSignatureBundle 并区分 ErrNoSigBlock）。
func SigBlockPresent(egg string) bool {
	b, err := ReadSignatureBundle(egg)
	return err == nil && len(b) > 0
}
