// 显存（VRAM）采样——与内存分开，单独一条口径。
//
// 诚实纪律（对齐《设计-资源管理器》§3.1 与 §八 Q4"宁可标估的，不许冒充实测"）：
//   - 能拿到真实显存就报真实值；
//   - 拿不到就返回 ok=false（"未知"），**绝不用进程 RSS 冒充显存**。
//
// 平台口径：
//   - Linux + AMD ROCm：rocm-smi --showmeminfo vram（node-a 的情形）
//   - Linux + NVIDIA：  nvidia-smi --query-gpu=memory.used,memory.total
//   - macOS Apple Silicon：统一内存、无独立显存**额度**，但**占用可读** ⇒
//     ioreg IOAccelerator 的 `In use system memory`（used 真值）+ `hw.memsize`（可寻址上限）
package monitor

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// VramUsedGb 返回真实显存占用（GB）；ok=false 表示该平台/该机器拿不到显存（未知）。
func (s *Sampler) VramUsedGb() (float64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.vramKnown {
		return 0, false
	}
	return roundTo(s.vramUsedGb, 1), true
}

// VramTotalGb 返回真实显存总量（GB）；ok=false 表示未知。
func (s *Sampler) VramTotalGb() (float64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.vramKnown {
		return 0, false
	}
	return roundTo(s.vramTotalGb, 1), true
}

// VramKnown 报告该机器能否拿到显存（统一内存平台返回 false）。
func (s *Sampler) VramKnown() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.vramKnown
}

// sampleVram 采样显存，返回 (usedGb, totalGb, ok)。拿不到一律 ok=false。
func sampleVram() (float64, float64, bool) {
	if used, total, ok := readRocmVram(); ok {
		return used, total, true
	}
	if used, total, ok := readNvidiaVram(); ok {
		return used, total, true
	}
	// ★ 2026-11-29（GAP-20261129-13）：macOS **读得到**，别再直接返回「未知」。
	//
	// 原注释写「统一内存平台、无独立显存额度 → 一律 ok=false（不编造）」。前半句对
	// （Apple Silicon 确实没有独立 VRAM 这一说），但后半句把它推成了「读不到占用」——
	// 实测 `ioreg -r -d 1 -w 0 -c IOAccelerator`（14 ms / 42 行）里就有：
	//   "In use system memory"  = 1,899,630,592  (1.90 GB)  ← 显存占用，真值
	//   "Alloc system memory"   = 31,589,826,560 (29.4 GB)  ← 已分配
	// 因此「没有独立额度」≠「没有占用可读」。这里给 used（真值）与 total（统一内存总量）。
	if runtime.GOOS == "darwin" {
		if usedGb, totalGb, ok := readMacOSVram(); ok {
			return usedGb, totalGb, true
		}
	}
	return 0, 0, false
}

// readMacOSVram —— macOS 统一内存下的显存口径（占用 + 总量），无需 root、约 14 ms。
//
// 判据来源（实测 M4 Max · 2026-11-29）：
//
//	ioreg -r -d 1 -w 0 -c IOAccelerator     ⇒ 42 行（对比 `ioreg -l` = 45,459 行）
//	"In use system memory"=1899630592        ⇒ 1.90 GB（显存占用）
//	"Alloc system memory"=31589826560        ⇒ 29.4 GB（已分配）
//
// total 口径：Apple Silicon 的 GPU 可寻址**全部统一内存** ⇒ 取 `hw.memsize` 作总量。
// 这不是编造「独显额度」，而是统一内存架构下「显存可寻址上限」的真实含义；
// 拿不到 `hw.memsize` 时 total 报 0（心跳侧见 total<=0 就不出 vram_total_gb / vram_free_gb，
// 只报 used —— 见 heartbeat.go 的 `if totalGb, okTotal := ...` 分支）。
func readMacOSVram() (usedGb, totalGb float64, ok bool) {
	out, err := exec.Command("/usr/sbin/ioreg", "-r", "-d", "1", "-w", "0", "-c", "IOAccelerator").Output()
	if err != nil {
		return 0, 0, false
	}
	const gib = float64(1 << 30)
	var usedB uint64
	found := false
	for _, line := range strings.Split(string(out), "\n") {
		k := strings.Index(line, `"In use system memory"=`)
		if k < 0 {
			continue
		}
		rest := line[k+len(`"In use system memory"=`):]
		// 值后面可能跟 `,` 或 `}` 或空格 ⇒ 截到第一个非数字
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end == 0 {
			continue
		}
		if v, perr := strconv.ParseUint(rest[:end], 10, 64); perr == nil {
			usedB = v
			found = true
		}
	}
	if !found {
		return 0, 0, false
	}
	totalGb = 0
	if bs, okm := readSysctlHwMemsize(); okm {
		totalGb = float64(bs) / gib
	}
	return float64(usedB) / gib, totalGb, true
}

// readSysctlHwMemsize —— 系统总内存字节数（`sysctl -n hw.memsize`）。
func readSysctlHwMemsize() (uint64, bool) {
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0, false
	}
	v, perr := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if perr != nil || v == 0 {
		return 0, false
	}
	return v, true
}

// readRocmVram 通过 rocm-smi 读 AMD 显存（node-a 的 ROCm 情形）。
// 输出形如：
//
//	GPU[0] : VRAM Total Memory (B): 25753026560
//	GPU[0] : VRAM Total Used Memory (B): 1234567890
func readRocmVram() (float64, float64, bool) {
	var out []byte
	var err error
	for _, cmd := range []string{"/opt/rocm/bin/rocm-smi", "rocm-smi"} {
		out, err = exec.Command(cmd, "--showmeminfo", "vram").Output()
		if err == nil {
			break
		}
	}
	if err != nil {
		return 0, 0, false
	}
	return rocmVramFrom(string(out), "/sys/class/drm")
}

// VramSnapshot 真实显存口径的**只读快照**（不启 goroutine、不落盘）。
//
// ok=false = 该机器读不到显存（未知）⇒ 调用方必须回落到 GTT 账，✗ 拿 0 冒充。
// ★ ROCm/NVIDIA 下 used **已含 GTT 折叠**（rocmVramFrom 的单源口径），
// 因此独显机器上它才是「GPU 真占用」，而全局 GTT 恒 ~0（2026-12-07 pc02 实测：
// 权重 27.05 GiB 全在 VRAM，GTT 只有 0.05 GiB）。
//
// ★★★ 2026-12-07 真机回归（pc01）：本函数在**闸门持锁路径**上被调用，原先直接走
// `sampleVram()` 的首选分支 ⇒ 每次都要 exec `rocm-smi --showmeminfo vram`。
// rocm-smi 在多卡机上常要 1–3 s、偶发挂住 ⇒ 子端 m.mu 被占住，**心跳整段停摆**
// （实测：孵化单元一建，心跳日志从此不再出现，同机日志上报照常 ⇒ 不是网络问题）。
// ⇒ 闸门这条路径**只许读 sysfs**（纯文件读，微秒级、不可能挂），exec 一律不许进。
// sysfs 读不到才回落到既有 sampleVram（macOS/NVIDIA 等平台口径）。
func VramSnapshot() (usedGb, totalGb float64, ok bool) {
	if u, t, okSys := vramFromSysfs(); okSys {
		return u, t, true
	}
	return sampleVram()
}

// vramFromSysfs 直接读 /sys/class/drm/card*/device/mem_info_{vram_used,vram_total}。
// 纯文件读、无子进程 —— 闸门路径专用（见 VramSnapshot 的回归说明）。
func vramFromSysfs() (usedGb, totalGb float64, ok bool) {
	glob := func(pat string) []string {
		paths, _ := filepath.Glob(pat)
		return paths
	}
	usedPaths := glob("/sys/class/drm/card*/device/mem_info_vram_used")
	totalPaths := glob("/sys/class/drm/card*/device/mem_info_vram_total")
	if len(totalPaths) == 0 {
		return 0, 0, false
	}
	var usedB, totalB uint64
	for _, p := range usedPaths {
		usedB += readUintFile(p)
	}
	for _, p := range totalPaths {
		totalB += readUintFile(p)
	}
	if totalB == 0 {
		return 0, 0, false
	}
	const gib = float64(1 << 30)
	return float64(usedB) / gib, float64(totalB) / gib, true
}

// rocmVramFrom —— `rocm-smi` 输出 ＋ GTT 根目录 → (usedGb, totalGb, ok)。
//
// ★ 单源口径（`Q-214` · 2026-09-26）：**used / total 必须由同一次折叠算出**（`used = VRAM used
// + GTT used`、`total = VRAM total + GTT total`，同一个 `readGttVram` 结果）。心跳里
// `vram_free_gb = total − used`（`heartbeat.go`）⇒ 三者恒同源，`used + free == total` 恒成立。
// 拆开取样就必然出现「free 按含 GTT 的 total 算、used 只报 VRAM」这类自相矛盾的读数
// （`Q-214` 报的那一读 0.2 / 124.8 就是这一形状）⇒ 抽出本函数只为**可测**：判据钉在
// `vram_samesource_test.go`（正控：GTT 计入 used；负控：无 GTT 时行为一字不变）。
// 生产调用方只有 `readRocmVram` 一处，root 参数在生产固定传 `/sys/class/drm`。
func rocmVramFrom(rocmOut string, gttRoot string) (float64, float64, bool) {
	usedB, totalB := parseRocmVram(rocmOut)
	if totalB <= 0 {
		return 0, 0, false
	}
	// 统一内存（核显/APU）补正：BIOS 给「专用显存」的切块可能很小（实测 node-a/Strix Halo
	// 只有 1 GiB），模型其实驻留在 GTT（统一内存可寻址池）里跑。只看 VRAM 会把「装得下」
	// 误判成 no_fit ⇒ 这里把 GTT 一并计入，口径 = **该 GPU 可寻址的内存**（VRAM + GTT）。
	// 拿不到 GTT（独显机器）时行为与原来完全一致。
	if gttUsed, gttTotal, ok := readGttVram(gttRoot); ok {
		usedB += gttUsed
		totalB += gttTotal
	}
	const gib = 1 << 30
	return float64(usedB) / gib, float64(totalB) / gib, true
}

// readGttVram 汇总 AMD 统一内存（GTT）池：遍历 root 下的 card*/device/mem_info_gtt_{total,used}。
// 返回 (usedBytes, totalBytes, ok)；一个都读不到 ⇒ ok=false（独显/非 AMD ⇒ 调用方按原样处理）。
// root 做成参数只为可测（生产传 "/sys/class/drm"）。
func readGttVram(root string) (uint64, uint64, bool) {
	cards, err := filepath.Glob(filepath.Join(root, "card*", "device"))
	if err != nil {
		return 0, 0, false
	}
	var used, total uint64
	for _, dev := range cards {
		total += readUintFile(filepath.Join(dev, "mem_info_gtt_total"))
		used += readUintFile(filepath.Join(dev, "mem_info_gtt_used"))
	}
	if total == 0 {
		return 0, 0, false
	}
	return used, total, true
}

// readUintFile 读一个十进制无符号整数字段（读不到/不是数字 ⇒ 0）。
func readUintFile(path string) uint64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// parseRocmVram 解析 rocm-smi 显存输出，返回 (usedBytes, totalBytes)。
// 先匹配 "VRAM Total Used Memory (B)"，再匹配 "VRAM Total Memory (B)"
// （后者是前者子串，故必须先长后短匹配，避免把 used 当 total）。
//
// ★ 多卡累加（2026-12-03 · 双卡机实测暴露）：原来 `used = val` 是**覆盖**，
// 多卡机上循环到最后一位就覆盖前面的 ⇒ pc02（2×Radeon VII 各 ~11.5 GB 已用）
// 只报 10.8 GB，pc01（2×RTX2060S 各 7.2 GB）只报 7.2 GB。用户拿这个数判
// 「还能不能再装一个模型」会得出相反结论（真实已用 23 GB / 14.4 GB，不是 11/7）。
// ⇒ 现口径：**同类键累加**（这台机的总已用 / 总容量），与 mem.go 的 pct 取最大互补。
func parseRocmVram(out string) (uint64, uint64) {
	var used, total uint64
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		// rocm-smi 行形如 "GPU[0]  : VRAM Total Memory (B): 25753026560"——
		// key 里本身带冒号，故按**最后一个**冒号切分取数值。
		idx := strings.LastIndex(line, ":")
		if idx < 0 {
			continue
		}
		key := line[:idx]
		valStr := strings.TrimSpace(line[idx+1:])
		val, err := strconv.ParseUint(valStr, 10, 64)
		if err != nil {
			continue
		}
		switch {
		case strings.Contains(key, "VRAM Total Used Memory"):
			used += val
		case strings.Contains(key, "VRAM Total Memory"):
			total += val
		}
	}
	return used, total
}

// readNvidiaVram 通过 nvidia-smi 读 NVIDIA 显存（MiB → GB）。
// 输出形如（单卡一行，多卡多行）：
//
//	7342, 8192
//	7341, 8192
//
// ★ 多卡累加（2026-12-03 · pc01 双 RTX2060S 实测暴露）：原来只取 `SplitN(..., 2)[0]` 第一行，
// 双卡机只报单卡 ⇒ pc01 面板 7.2 GB（真值 14.4 GB），与 ROCm 分支同病。
// ⇒ 现口径：**所有行累加**（这台机的总已用 / 总容量），与 parseRocmVram 一致。
func readNvidiaVram() (float64, float64, bool) {
	out, err := exec.Command("nvidia-smi",
		"--query-gpu=memory.used,memory.total",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0, 0, false
	}
	return nvidiaVramFrom(string(out))
}

// nvidiaVramFrom 解析 nvidia-smi csv 输出 → (usedGb, totalGb, ok)。
// 抽出来只为可测：多卡累加的判据钉在 vram_multicard_test.go。
func nvidiaVramFrom(out string) (float64, float64, bool) {
	var usedMiB, totalMiB float64
	rows := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		u, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		t, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 != nil || err2 != nil {
			continue
		}
		usedMiB += u
		totalMiB += t
		rows++
	}
	if rows == 0 || totalMiB <= 0 {
		return 0, 0, false
	}
	const mib = 1024.0
	return usedMiB / mib, totalMiB / mib, true
}
