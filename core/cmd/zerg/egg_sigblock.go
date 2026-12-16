package main

// egg_sigblock.go —— 卵尾签名块（cosign bundle 的落点）。
//
//	归属：`Zerg-docs/项目文档/v2.5.15/任务单-卵单文件封装-v2-20261015.md` 卵1④ 尾
//	      ＋ 设计 `01-设计/设计-茧壁-统一封闭契约与等级自证.md` §11.1「[ （预留）签名块 ]」。
//
// ★ 覆盖范围 = 「**索引 ＋ 全部段**」的**字节范围**：
//
//	数据区 [8 KiB, file_len) ＋ 段表 [table_off, table_off+table_len)
//
//   ⇒ 签名**只签这一串字节**（写成临时件交给 cosign sign-blob）；
//     头块（8 KiB）与尾块**都不在被签范围**（自指边界：尾块要装签名本身）。
//
// ★ 尾块形态（**footer 在后便于定位**）：
//
//	[ bundle 字节 ][ sha256(bundle) 32B ][ magic "ZEGGSB01" 8B ][ u64 len 8B ]
//
//   ⇒ 读端先读末 16 B 拿 magic ＋ len，再按 len 回退定位 ⇒ 不需要改头块、不改格式主号
//     （bundle 入预留块属「可加面」· §11.2 第 7 项 2）。

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

const (
	// eggSigBlockMagic —— 尾块 footer 的判据串（✗ 改成别的值 ⇒ 旧件全判「未签名」）。
	eggSigBlockMagic = "ZEGGSB01"
	// eggSigFooterBytes —— footer 长度：magic 8 ＋ len 8。
	eggSigFooterBytes = 16
	// eggSigSumBytes —— bundle 摘要长度。
	eggSigSumBytes = 32
)

// eggSigWriteCoverage —— 把「数据区 ＋ 段表」按顺序抄进 out（**流式** · 大权重不进内存）。
// 返回抄进去的字节数（= 被签覆盖长度）。
func eggSigWriteCoverage(eggPath string, out io.Writer) (int64, error) {
	f, err := os.Open(eggPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	slot, err := zegV2PickSlot(f)
	if err != nil {
		return 0, fmt.Errorf("读头槽失败（不是 v2 卵？）：%w", err)
	}
	dataLen := slot.FileLen - zegV2HeaderBytes
	if dataLen < 0 || slot.TableLen <= 0 {
		return 0, fmt.Errorf("头槽区间不合理（file_len=%d table_len=%d）", slot.FileLen, slot.TableLen)
	}
	n1, err := io.Copy(out, io.NewSectionReader(f, zegV2HeaderBytes, dataLen))
	if err != nil {
		return n1, fmt.Errorf("抄数据区失败：%w", err)
	}
	n2, err := io.Copy(out, io.NewSectionReader(f, slot.TableOff, slot.TableLen))
	if err != nil {
		return n1 + n2, fmt.Errorf("抄段表失败：%w", err)
	}
	return n1 + n2, nil
}

// eggSigCoverageFile —— 把覆盖字节写成临时件（供 cosign sign-blob 直接吃）。
// 调用方负责删返回的路径。
func eggSigCoverageFile(eggPath string) (string, int64, error) {
	tmp, err := os.CreateTemp("", "zerg-eggsig-*.cov")
	if err != nil {
		return "", 0, err
	}
	n, werr := eggSigWriteCoverage(eggPath, tmp)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return "", 0, werr
	}
	return tmp.Name(), n, nil
}

// eggSigStripBlock —— 去掉已存在的尾块（幂等重签用）。无尾块 ⇒ 零改动返回。
func eggSigStripBlock(eggPath string) (bool, error) {
	f, err := os.OpenFile(eggPath, os.O_RDWR, 0)
	if err != nil {
		return false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false, err
	}
	size := fi.Size()
	if size < eggSigFooterBytes {
		return false, nil
	}
	ft := make([]byte, eggSigFooterBytes)
	if _, err := f.ReadAt(ft, size-eggSigFooterBytes); err != nil {
		return false, err
	}
	if string(ft[:8]) != eggSigBlockMagic {
		return false, nil // 没有尾块
	}
	blen := int64(binary.LittleEndian.Uint64(ft[8:]))
	total := blen + eggSigSumBytes + eggSigFooterBytes
	if blen < 0 || total > size {
		return false, fmt.Errorf("尾块长度不可信（len=%d file=%d）⇒ 不截断", blen, size)
	}
	if err := f.Truncate(size - total); err != nil {
		return false, err
	}
	return true, f.Sync()
}

// eggSigAppendBlock —— 把 bundle 写进尾块（先抹旧块 ⇒ 幂等）。
func eggSigAppendBlock(eggPath string, bundle []byte) error {
	if len(bundle) == 0 {
		return fmt.Errorf("bundle 为空 ⇒ 不写尾块")
	}
	if _, err := eggSigStripBlock(eggPath); err != nil {
		return err
	}
	sum := sha256.Sum256(bundle)
	f, err := os.OpenFile(eggPath, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(bundle); err != nil {
		return err
	}
	if _, err := f.Write(sum[:]); err != nil {
		return err
	}
	ft := make([]byte, eggSigFooterBytes)
	copy(ft[:8], eggSigBlockMagic)
	binary.LittleEndian.PutUint64(ft[8:], uint64(len(bundle)))
	if _, err := f.Write(ft); err != nil {
		return err
	}
	return f.Sync()
}

// eggSigReadBlock —— 读尾块。返回 (bundle, 是否存在, 错)。
// 摘要不符 / 长度不可信 ⇒ 报错（✗ 不把坏块当"未签名"放行）。
func eggSigReadBlock(eggPath string) ([]byte, bool, error) {
	f, err := os.Open(eggPath)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	size := fi.Size()
	if size < eggSigFooterBytes {
		return nil, false, nil
	}
	ft := make([]byte, eggSigFooterBytes)
	if _, err := f.ReadAt(ft, size-eggSigFooterBytes); err != nil {
		return nil, false, err
	}
	if string(ft[:8]) != eggSigBlockMagic {
		return nil, false, nil
	}
	blen := int64(binary.LittleEndian.Uint64(ft[8:]))
	total := blen + eggSigSumBytes + eggSigFooterBytes
	if blen <= 0 || total > size {
		return nil, false, fmt.Errorf("尾块长度不可信（len=%d file=%d）", blen, size)
	}
	off := size - total
	buf := make([]byte, blen)
	if _, err := f.ReadAt(buf, off); err != nil {
		return nil, false, err
	}
	want := make([]byte, eggSigSumBytes)
	if _, err := f.ReadAt(want, off+blen); err != nil {
		return nil, false, err
	}
	got := sha256.Sum256(buf)
	if string(got[:]) != string(want) {
		return nil, false, fmt.Errorf("尾块 bundle 的 sha256 不符（块坏）")
	}
	return buf, true, nil
}

// eggSigSlotLine —— `egg info` / 判据用的槽位行（逐字稳定 · 两态对拍）。
func eggSigSlotLine(eggPath string) string {
	b, ok, err := eggSigReadBlock(eggPath)
	switch {
	case err != nil:
		return "sig_slot=预留 bundle_slot=坏块（" + err.Error() + "）"
	case !ok:
		return "sig_slot=预留 bundle_slot=(空) 未签名"
	}
	return fmt.Sprintf("sig_slot=预留 bundle_slot=cosign bundle（%d B）", len(b))
}
