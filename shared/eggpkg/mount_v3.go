package eggpkg

// mount_v3.go —— 蛋格式 v3 的**挂载模式**（设计稿 §11 第 3 步 · T4）。
//
// v2（段表）孵化 = `ExpandEgg` 把每段落盘成一棵树（95GB 蛋 ⇒ 盘上 190GB）。
// v3（EROFS 单文件）= **不展开**，直接挂成目录给引擎用（零拷贝），落点目录就是挂载点。
//
// 本件只做两件事：
//  1. 认蛋（`IsV3Egg`：magic ZEGG / ver=3 / layout=erofs-v3 / fsoffset 合法）；
//  2. 挂/卸（走 setuid 助手 `zerg-egrmount`，本进程**不需要任何能力**）。
//
// 口径：挂载点必须由调用方给绝对路径；已挂着同一枚蛋 ⇒ 幂等返回（`Skipped=true`）。

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// 与 cmd/zerg 侧同名常量保持一致（两处都写死，故意不共享：子端与 CLI 可独立升级）。
const (
	v3FormatVersion = 3
	v3LayoutName    = "erofs-v3"
	v3MinFsOff      = int64(1) << 20
)

// v3Header —— v3 蛋头 + 索引里本件关心的字段。
type v3Header struct {
	FsOff       int64  `json:"fsoffset"`
	PayloadSize int64  `json:"payload_size"`
	Layout      string `json:"layout"`
	Entries     []struct {
		Path string `json:"path"`
		Size int64  `json:"size"`
	} `json:"entries"`
}

// parseLayout3 —— 解「新布局」蛋头（layout=3：v2 双槽头 + 尾段表 + 镜像段）。
//
// 与 core 侧同一判据：槽 CRC（Castagnoli）覆盖 0..112，含 image_off/image_len；
// 取 gen 更大的那个槽（提交点）。ok=false 表示不是新布局（可能是老式 32B 前缀蛋）。
func parseLayout3(f *os.File) (*v3Header, bool, error) {
	const (
		slotBytes = 4096
		offImage  = 96
		offImgLen = 104
		// ★ 2026-11-22：与 core 同源 —— layout=3 的 CRC 在槽末，覆盖整槽（填充区也纳入）。
		offCRC = slotBytes - 4
		span   = slotBytes - 4
	)
	crcTab := crc32.MakeTable(crc32.Castagnoli)
	var best *v3Header
	var bestGen uint64
	for i := 0; i < 2; i++ {
		buf := make([]byte, slotBytes)
		if _, err := f.ReadAt(buf, int64(i*slotBytes)); err != nil {
			return nil, false, nil
		}
		if string(buf[0:4]) != "ZEGG" || binary.LittleEndian.Uint32(buf[4:8]) != 3 {
			return nil, false, nil
		}
		if crc32.Checksum(buf[:span], crcTab) != binary.LittleEndian.Uint32(buf[offCRC:]) {
			continue // 这一代写坏了：试另一槽
		}
		gen := binary.LittleEndian.Uint64(buf[8:16])
		imgOff := int64(binary.LittleEndian.Uint64(buf[offImage:]))
		imgLen := int64(binary.LittleEndian.Uint64(buf[offImgLen:]))
		if imgOff <= 0 || imgLen <= 0 || imgOff%4096 != 0 {
			continue
		}
		if best == nil || gen > bestGen {
			bestGen = gen
			best = &v3Header{FsOff: imgOff, PayloadSize: imgLen, Layout: "erofs-v3"}
		}
	}
	if best == nil {
		return nil, false, fmt.Errorf("layout=3 但两个头槽都不通过 CRC ⇒ 蛋已损坏，拒挂")
	}
	return best, true, nil
}

// IsV3Egg —— 读头判定；非 v3 返回 (false, nil)（不是错误：v2 蛋是合法输入，只是不走挂载路）。
func IsV3Egg(eggPath string) (bool, *v3Header, error) {
	f, err := os.Open(eggPath)
	if err != nil {
		return false, nil, err
	}
	defer f.Close()
	pre := make([]byte, 32)
	if _, err := f.ReadAt(pre, 0); err != nil {
		return false, nil, fmt.Errorf("读蛋头失败: %w", err)
	}
	if string(pre[0:4]) != "ZEGG" {
		return false, nil, fmt.Errorf("不是卵包（magic=%q）", pre[0:4])
	}
	if v := binary.LittleEndian.Uint32(pre[4:8]); v == 3 {
		// 先试新布局（v2 容器 + 镜像段）；不是则继续按老式前缀解析。
		if h, ok, perr := parseLayout3(f); perr != nil {
			return false, nil, perr
		} else if ok {
			return true, h, nil
		}
	} else if v != v3FormatVersion {
		return false, nil, nil // v1/v2：合法但不是 v3
	}
	idxLen := int64(binary.LittleEndian.Uint64(pre[16:24]))
	if idxLen <= 0 || idxLen > 8<<20 {
		return false, nil, fmt.Errorf("索引长度异常: %d", idxLen)
	}
	buf := make([]byte, idxLen)
	if _, err := f.ReadAt(buf, 32); err != nil {
		return false, nil, fmt.Errorf("读索引失败: %w", err)
	}
	var h v3Header
	if err := json.Unmarshal(buf, &h); err != nil {
		return false, nil, fmt.Errorf("索引解析失败: %w", err)
	}
	if h.Layout != v3LayoutName {
		return false, nil, nil
	}
	if h.FsOff < v3MinFsOff || h.FsOff&(h.FsOff-1) != 0 {
		return false, nil, fmt.Errorf("fsoffset=%d 非法（须 ≥1MiB 且 2 的幂）", h.FsOff)
	}
	return true, &h, nil
}

// EgrmountPath —— setuid 助手路径（`ZERG_EGRMOUNT` 可覆盖，测试与自定义安装位置用）。
func EgrmountPath() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_EGRMOUNT")); v != "" {
		return v
	}
	return "/usr/local/sbin/zerg-egrmount"
}

// MountEggV3 —— 把 v3 蛋挂到 mntDir，返回与 ExpandEgg 同形的结果（下游无需分支）。
//
// 幂等：mntDir 已经挂着同一枚蛋 ⇒ 直接返回 Skipped=true。
func MountEggV3(eggPath, mntDir string, onProgress func(ExpandProgress)) (*ExpandResult, error) {
	isV3, hdr, err := IsV3Egg(eggPath)
	if err != nil {
		return nil, fmt.Errorf("认蛋失败: %w", err)
	}
	if !isV3 {
		return nil, fmt.Errorf("这枚蛋不是 v3（EROFS 镜像）⇒ 不能挂载孵化；`egg_mode: mount` 只对 v3 蛋有效")
	}
	if onProgress != nil {
		onProgress(ExpandProgress{State: "mount", Egg: eggPath, Dst: mntDir})
	}
	if err := os.MkdirAll(mntDir, 0o755); err != nil {
		return nil, fmt.Errorf("建挂载点失败: %w", err)
	}
	// 已挂着**别的**蛋（同名的旧蛋/上一版）⇒ 先卸再挂：这个挂载点是我们自管的
	// （`~/.zerg/mnt/<卵名>`），不卸会撞「挂载点非空 ⇒ 拒」（实测：换蛋后第一次必撞）。
	if src, serr := statfsSource(mntDir); serr == nil && src != eggPath {
		if uerr := UnmountEggV3(mntDir); uerr != nil {
			return nil, fmt.Errorf("挂载点被旧蛋占用且卸不掉（源 %s）：%w", src, uerr)
		}
	}
	// 已挂着同一枚 ⇒ 幂等返回
	if src, serr := statfsSource(mntDir); serr == nil && eggSourceMatches(src, eggPath) {
		if onProgress != nil {
			onProgress(ExpandProgress{State: "mount-skip", Egg: eggPath, Dst: mntDir})
		}
		return v3ExpandResult(eggPath, mntDir, hdr, true), nil
	}
	helper := EgrmountPath()
	if _, serr := os.Stat(helper); serr != nil {
		return nil, fmt.Errorf("找不到挂载助手 %s（需 setuid 安装：install -m 4755 zerg-egrmount %s；或设 ZERG_EGRMOUNT）", helper, helper)
	}
	// ★ 2026-11-22 换蛋提速：**默认不带 `directio`**。directio 绕过 page cache ⇒ 每次冷启都要把
	// 整枚蛋从盘上重读（90G ≈ 30s）；留着 page cache 后同一枚蛋第二次装载基本只剩 HIP 上传。
	// 助手仍支持第三位 `directio` 作为显式选项（冷档案蛋、内存吃紧时用）。
	out, merr := exec.Command(helper, "mount", eggPath, mntDir).CombinedOutput()
	if merr != nil {
		return nil, fmt.Errorf("挂载失败: %v · %s", merr, strings.TrimSpace(string(out)))
	}
	if src, serr := statfsSource(mntDir); serr != nil || !eggSourceMatches(src, eggPath) {
		_, _ = exec.Command(helper, "unmount", mntDir).CombinedOutput()
		return nil, fmt.Errorf("挂后校验失败：SOURCE=%q（应为蛋件路径）", src)
	}
	if onProgress != nil {
		onProgress(ExpandProgress{State: "mount-done", Egg: eggPath, Dst: mntDir, Gen: 1, SegmentsTotal: len(hdr.Entries)})
	}
	return v3ExpandResult(eggPath, mntDir, hdr, false), nil
}

// eggSourceMatches —— 挂载源是否就是这枚蛋件。
// 直挂时 SOURCE 是蛋件路径本身；老内核走 loop 兜底时 SOURCE 是 /dev/loopN，
// 此时用内核记录的 backing_file 还原成蛋件路径再比（实测 Ubuntu 6.8 不支持 fsoffset）。
func eggSourceMatches(src, eggPath string) bool {
	src = strings.TrimSpace(src)
	if src == eggPath {
		return true
	}
	if !strings.HasPrefix(src, "/dev/loop") {
		return false
	}
	b, err := os.ReadFile("/sys/block/" + strings.TrimPrefix(src, "/dev/") + "/loop/backing_file")
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(b)) == eggPath
}

// UnmountEggV3 —— 卸下（收卵时用；`cgroup.kill` 之后再调，见设计稿 §15.3）。
func UnmountEggV3(mntDir string) error {
	helper := EgrmountPath()
	out, err := exec.Command(helper, "unmount", mntDir).CombinedOutput()
	if err != nil {
		return fmt.Errorf("卸载失败: %v · %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// v3ExpandResult —— 用索引条目拼出与 ExpandEgg 同形的结果（**不做 hash**：那是零拷贝的意义）。
func v3ExpandResult(eggPath, mntDir string, hdr *v3Header, skipped bool) *ExpandResult {
	var bytes int64
	for _, e := range hdr.Entries {
		bytes += e.Size
	}
	return &ExpandResult{
		Egg:      eggPath,
		Dst:      mntDir,
		Skipped:  skipped,
		Gen:      1,
		Segments: len(hdr.Entries),
		Files:    len(hdr.Entries),
		Bytes:    bytes,
	}
}

// statfsSource —— 取挂载点当前 SOURCE（`findmnt -no SOURCE`）；没挂 ⇒ 错误。
func statfsSource(mnt string) (string, error) {
	out, err := exec.Command("/usr/bin/findmnt", "-no", "SOURCE", filepath.Clean(mnt)).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
