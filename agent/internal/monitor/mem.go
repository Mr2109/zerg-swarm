// Package monitor 提供系统资源采样（内存、负载等）。
//
// 职责：
//   - 采样系统可用内存（GB）、总内存（GB）
//   - Linux 通过 /proc/meminfo，macOS 通过 sysctl
//   - 单例模式，所有请求共享同一份采样数据
package monitor

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sampler 系统资源采样器，线程安全。
type Sampler struct {
	mu             sync.RWMutex
	memAvailableGb float64 // 可用内存（GB）
	memTotalGb     float64 // 总内存（GB）
	gpuTempC       float64 // GPU 温度（°C），0 表示无数据
	cpuPct         float64 // CPU 使用率 %（load/核数近似）
	gpuPct         float64 // GPU 使用率 %（显存占用近似）
	vramUsedGb     float64 // 真实显存占用（GB）；vramKnown=false 时无意义
	vramTotalGb    float64 // 真实显存总量（GB）；vramKnown=false 时无意义
	vramKnown      bool    // 该平台/该机器能否拿到显存（拿不到就不得冒充——见 vram.go）
	// testInjected 单测注入过可用内存 ⇒ SampleNow() 不重采（保住内存闸的测试缝）。
	testInjected bool
	lastUpdate   time.Time
}

// DefaultSampler 全局采样器单例
var DefaultSampler = &Sampler{}

// StartLoop 启动后台采样循环，每 5 秒更新一次。
func (s *Sampler) StartLoop() {
	go func() {
		for {
			s.update()
			time.Sleep(5 * time.Second)
		}
	}()
}

// update 重新采样系统内存信息。
func (s *Sampler) update() {
	memAvail, memTotal := sampleMem()
	gpuTemp := sampleGpuTemp()
	// B4 v2：CPU/GPU 使用率（load 近似 / 显存近似）
	cpuPct := 0.0
	cores := runtime.NumCPU()
	if cores == 0 {
		cores = 1
	}
	if v, ok := readLinuxLoad(); ok {
		cpuPct = v / float64(cores) * 100 // load 相对核数归一
		if cpuPct > 100 {
			cpuPct = 100
		}
	} else if v := readMacOSLoad(); v > 0 {
		cpuPct = v / float64(cores) * 100
		if cpuPct > 100 {
			cpuPct = 100
		}
	}
	gpuPct := sampleGpuPct()
	// 真实显存采样（拿不到 → vramOK=false，不得冒充）
	vramUsed, vramTotal, vramOK := sampleVram()
	s.mu.Lock()
	s.memAvailableGb = memAvail
	s.memTotalGb = memTotal
	s.gpuTempC = gpuTemp
	s.cpuPct = cpuPct
	s.gpuPct = gpuPct
	s.vramUsedGb = vramUsed
	s.vramTotalGb = vramTotal
	s.vramKnown = vramOK
	s.lastUpdate = time.Now()
	s.mu.Unlock()
}

// SampleNow 立即重采一次（✗ 等后台 5 秒 loop）。
//
// ★ 2026-11-09（GAP-20261109-09）：内存闸在「刚停过大引擎」时读到的可能是**停之前的旧值**
// （StartLoop 每 5 秒才更新一次）⇒ 明明已经腾出来了，却被判 507。
// 拒装前用它强制刷新，是这条缺口最直接的修法。
func (s *Sampler) SampleNow() {
	s.mu.RLock()
	skip := s.testInjected
	s.mu.RUnlock()
	if skip {
		return // 测试注入值优先（✗ 用真机读数覆盖测试缝）
	}
	s.update()
}

// MemAvailableGb 返回当前可用内存（GB），保留 1 位小数。
func (s *Sampler) MemAvailableGb() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return roundTo(s.memAvailableGb, 1)
}

// SetMemAvailableForTest 仅测试注入可用内存（GB）——生产路径不调用。
// 单测不跑 Sample() ⇒ memAvailableGb 恒 0，而内存闸 fail-closed 会把「0 可用」
// 判成 507，使与内存无关的用例被误红。
//
// ★ 一旦注入，SampleNow() 就**不再重采**（否则注入值会被真机读数覆盖，闸的测试缝失效）。
func (s *Sampler) SetMemAvailableForTest(gb float64) {
	s.mu.Lock()
	s.memAvailableGb = gb
	s.testInjected = true
	s.mu.Unlock()
}

// MemTotalGb 返回当前总内存（GB）。
func (s *Sampler) MemTotalGb() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return roundTo(s.memTotalGb, 1)
}

// GpuTempC 返回当前 GPU 温度（°C），0 表示无数据。
func (s *Sampler) GpuTempC() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return roundTo(s.gpuTempC, 0)
}

// CpuPct 返回 CPU 使用率 %（B4 v2）。
func (s *Sampler) CpuPct() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return roundTo(s.cpuPct, 1)
}

// GpuPct 返回 GPU 使用率 %（B4 v2），0 表示无数据。
func (s *Sampler) GpuPct() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return roundTo(s.gpuPct, 1)
}

// LoadAvg 返回当前系统 1 分钟负载（0-1 相对 CPU 数，尽力而为）。
func (s *Sampler) LoadAvg() float64 {
	if v, ok := readLinuxLoad(); ok {
		return v
	}
	return readMacOSLoad()
}

// readLinuxLoad 读 /proc/loadavg，返回 1 分钟负载（相对 CPU 核数归一）。
func readLinuxLoad() (float64, bool) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 1 {
		return 0, false
	}
	val, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return val, true
}

// readMacOSLoad 通过 sysctl 读 1 分钟负载。
func readMacOSLoad() float64 {
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return 0
	}
	// 输出形如: { 1.23 0.45 0.12 }
	fields := strings.Fields(string(out))
	if len(fields) >= 2 {
		if val, err := strconv.ParseFloat(fields[1], 64); err == nil {
			return val
		}
	}
	return 0
}

// sampleGpuTemp 采样 GPU 温度（°C）。
//   - Linux（AMD ROCm）: rocm-smi --showtemp，解析 GPU temperature
//   - macOS（Apple Silicon）: GPU 温度不公开，尝试 powermetrics（root）失败返回 0
//
// 尽力而为：采集失败返回 0，不影响心跳。
func sampleGpuTemp() float64 {
	if temp, ok := readLinuxGpuTemp(); ok {
		return temp
	}
	return readMacOSGpuTemp()
}

// sampleGpuPct 采样 GPU 使用率 %（B4 v2）。
//   - Linux（AMD ROCm）: rocm-smi --showuse，解析 GPU use（%）
//   - macOS: ioreg PerformanceStatistics["Device Utilization %"]（真实占用，无需 root）
//
// ★ 多卡口径（2026-12-03 · 双卡机实测暴露）：
//
//	双卡机（pc02 2×Radeon VII / pc01 2×RTX2060S）原来**只取第一张卡**——
//	rocm 分支遇到第一个含 "%" 的行就 return、nvidia 分支 Sscanf 只解第一段。
//	后果：一张在算一张闲时，面板报的是「闲的那张」或恒为卡 0，与显存字段
//	（vram.go 取最后一张）口径不一致，同一台机会出现「利用率 95% 但显存 2 GB」。
//	⇒ 现口径：**取所有卡里的最大值**（语义 = 这台机有没有在算）。
//
// ★ 路径（2026-12-03）：`rocm-smi` 装在 /opt/rocm/bin 且不在 systemd 用户的 PATH 里
// （24.04 + ROCm 6.2 实测）⇒ 裸名 exec 必失败、gpu_pct 恒 n/a。改为
// **绝对路径优先、裸名兜底**，与 vram.go 的 readRocmVram 同口径。
func sampleGpuPct() float64 {
	var out []byte
	var err error
	for _, cmd := range []string{"/opt/rocm/bin/rocm-smi", "rocm-smi"} {
		out, err = exec.Command(cmd, "--showuse").Output()
		if err == nil {
			break
		}
	}
	if err != nil {
		// 尝试 nvidia-smi（NVIDIA GPU）—— 多卡取最大
		out, err = exec.Command("nvidia-smi", "--query-gpu=utilization.gpu", "--format=csv,noheader,nounits").Output()
		if err != nil {
			// macOS Apple Silicon：ioreg gpu-perf-tgt-utilization
			return sampleMacOSGpuPct()
		}
		best := -1.0
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var pct float64
			if _, err := fmt.Sscanf(line, "%f", &pct); err == nil && pct > best {
				best = pct
			}
		}
		return best
	}
	// rocm-smi 输出形如: "GPU[0]  : GPU use (%): 35.0"（多卡多行）⇒ 取最大
	best := -1.0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		// 匹配 "35.0%"
		if strings.Contains(line, "%") {
			var pct float64
			if _, err := fmt.Sscanf(line[strings.LastIndex(line, ":")+1:], "%f", &pct); err == nil && pct > best {
				best = pct
			}
		}
	}
	return best
}

// sampleMacOSGpuPct macOS（Apple Silicon / Intel）GPU **真实**利用率 %（无需 root）。
//
// 缺口 GAP-20260925-34（真修点 · 本函数）：原实现读 ioreg 的 `gpu-perf-tgt-utilization`，
// 那是 GPU 性能**目标档位**（机台固有的寄存器值，不随负载变）⇒ `zerg agent ls/show`
// 的 `gpu_pct` 每台机恒为一个常数（node-local 实测恒 70=0x46、mini 恒 85），拿它判
// 「此刻有没有在算」必得假绿（永远像在忙）。正解 = 读 IOAccelerator 的
// PerformanceStatistics["Device Utilization %"]（真实 GPU 占用；同一份 ioreg 里就有）。
// 取不到该键 ⇒ 返回 -1（"无数据"，不冒充常数）。
func sampleMacOSGpuPct() float64 {
	// ★★ 2026-11-29（实测抓到的真 bug）：**参数必须是 `-c IOAccelerator`，不能用 `-k PerformanceStatistics`**。
	//
	// 现场（Mr2109 · example-35b-v2 长生成中，同一时刻两组参数并采）：
	//	-k PerformanceStatistics   89 → 0  → 0  → 0     ← 负载中突然归零（返回的是**缓存快照**）
	//	-c IOAccelerator           86 → 79 → 85 → 93    ← 实时节点，稳定给真值
	// 原始输出也印证：`-k` 那份里 `"Device Utilization %"=0`，而同一份里
	// `"In use system memory"=27.4 GB` 却有值 ⇒ 不是读不到，是读到**旧值**。
	//
	// 后果：`zerg agent ls` 的 gpu_pct 在真跑推理时也常显示 0%（用户实看），
	// 与「GPU 没在算」无法区分 —— 正是本函数注释里 GAP-20260925-34 要治的假绿，
	// 只是换了个形态（不是「恒为常数」而是「间歇归零」）。
	//
	// `-c <class>` 按类限定（递归取该类实例）⇒ 读的是当时真值；同族 `readMacOSVram`
	// 也用这个参数，两处口径从此一致。
	out, err := exec.Command("/usr/sbin/ioreg", "-r", "-d", "1", "-w", "0", "-c", "IOAccelerator").Output()
	if err != nil {
		return -1
	}
	best := -1.0
	for _, line := range strings.Split(string(out), "\n") {
		v, ok := parseDeviceUtilization(line)
		if !ok {
			continue
		}
		if v > best {
			best = v // 多张 GPU 时取最忙的那张（单卡机无差别）
		}
	}
	return best
}

// parseDeviceUtilization 从一行 ioreg 的 PerformanceStatistics 里取 "Device Utilization %"。
// 形如: "PerformanceStatistics" = {…,"Device Utilization %"=37,…}（值是不带符号的整数）。
// 命中返回 (值, true)；无该键/值非数字返回 (0, false)。
func parseDeviceUtilization(line string) (float64, bool) {
	const key = `"Device Utilization %"=`
	i := strings.Index(line, key)
	if i < 0 {
		return 0, false
	}
	rest := line[i+len(key):]
	j := 0
	for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	if j == 0 {
		return 0, false
	}
	v, err := strconv.Atoi(rest[:j])
	if err != nil {
		return 0, false
	}
	return float64(v), true
}

// readLinuxGpuTemp 通过 rocm-smi 读取 AMD GPU 温度（°C）。
func readLinuxGpuTemp() (float64, bool) {
	// rocm-smi 常见路径
	candidates := []string{"/opt/rocm/bin/rocm-smi", "rocm-smi"}
	var out []byte
	var err error
	for _, cmd := range candidates {
		out, err = exec.Command(cmd, "--showtemp").Output()
		if err == nil {
			break
		}
	}
	if err != nil {
		return 0, false
	}
	// 输出形如: "GPU Temperature: 52.0°C" 或 "GPU Temperature (edge): 52.0°C"
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "emperature") {
			// 提取数字（可能带 °C 后缀）
			fields := strings.Fields(line)
			for _, f := range fields {
				// 去掉 °C / C 后缀
				numStr := strings.TrimSuffix(f, "°C")
				numStr = strings.TrimSuffix(numStr, "C")
				numStr = strings.TrimSuffix(numStr, "°")
				val, err := strconv.ParseFloat(numStr, 64)
				if err == nil && val > 0 && val < 200 {
					return val, true
				}
			}
		}
	}
	return 0, false
}

// readMacOSGpuTemp 读取 macOS GPU 温度。
// Apple Silicon 不公开 GPU 温度传感器；powermetrics 需 root。
// 尽力而为：读不到返回 0。
//
// ★★ 2026-11-28 删掉了一次**纯浪费**的 ioreg 调用（实测：本机心跳约 6s 一次，
// 每次烧掉 0.82s / 45,469 行，user+sys 各占一半，`ps` 里 /usr/sbin/ioreg 常驻
// 80–90% CPU）。原实现：
//
//	out, err := exec.Command("/usr/sbin/ioreg", "-l").Output()
//	if err != nil { return 0 }
//	_ = out          // 读进内存就扔
//	return 0         // 无论读没读到，都是 0
//
// ⇒ 结果从未被使用 ⇒ 这次子进程调用对返回值毫无影响，删了行为一字节不变。
// ★ 同仓 mem.go:243 采「使用率」用的是正确形态
// （`ioreg -r -d 1 -k PerformanceStatistics`，42 行 / 0.01s，82 倍差距）；
// 要在这里恢复温度采集，也请用那个带过滤的形态，✗ 再回到 `-l` 全量。
func readMacOSGpuTemp() float64 {
	// Apple Silicon 无公开 GPU 温度 key（实测 `ioreg -l` 全量里也找不到可用的）。
	// 保留函数是为了调用点不用改；真要采温度须先解决「无传感器」这个前提。
	return 0
}

// sampleMem 采样系统内存信息，返回 (availableGB, totalGB)。
func sampleMem() (float64, float64) {
	// Linux: 读 /proc/meminfo
	if available, total, ok := readLinuxMeminfo(); ok {
		return available, total
	}
	// macOS: 读 sysctl 输出
	return readMacOSMeminfo()
}

// readLinuxMeminfo 从 /proc/meminfo 解析 MemTotal 和 MemAvailable。
func readLinuxMeminfo() (float64, float64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	var total, available uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			total = parseMeminfoValue(line)
		} else if strings.HasPrefix(line, "MemAvailable:") {
			available = parseMeminfoValue(line)
		}
	}
	if total == 0 {
		return 0, 0, false
	}
	return float64(available) / 1024 / 1024, float64(total) / 1024 / 1024, true
}

// parseMeminfoValue 解析 /proc/meminfo 中 "数值 kB" 的格式，返回 kB 值。
func parseMeminfoValue(line string) uint64 {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0
	}
	val, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return 0
	}
	return val
}

// readMacOSMeminfo 从 sysctl 获取内存信息（通过 /proc/sys 或 sysctl 命令）。
// macOS 没有 /proc/meminfo，这里尝试通过读取系统信息获取。
func readMacOSMeminfo() (float64, float64) {
	// macOS 内存读取：总内存用 sysctl hw.memsize；可用内存用 host_statistics64（vm_stat 等价）
	total := readMacOSTotalMem()
	avail := readMacOSAvailMem()
	return avail, total
}

// readMacOSTotalMem 通过 sysctl hw.memsize 获取总内存（字节）
func readMacOSTotalMem() float64 {
	// 用绝对路径（agent 可能由 launchd/systemd 启动，PATH 不含 /usr/bin）
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0
	}
	val, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0
	}
	return float64(val) / (1024 * 1024 * 1024)
}

// readMacOSAvailMem 通过 vm_stat 计算可用内存（free + inactive + speculative + purgeable 页）。
//
// ★ 2026-11-09（GAP-20261109-09）：原来只算前三种，漏掉 **purgeable**——而 purgeable 恰恰是
// macOS 上**明确可回收**的那一类（内核随时能拿回去）。实测后果：刚停掉一枚大模型引擎后
// 页缓存还没释放，内存闸把它算成「不可用」⇒ 立刻 `egg run` 回 507
// （available 22.9G < required 27.6G），等十几秒原样重试才受理。
// 另外页大小原先**写死 16384**（只对 Apple Silicon 成立）——改为从 vm_stat 表头解析。
func readMacOSAvailMem() float64 {
	out, err := exec.Command("/usr/bin/vm_stat").Output()
	if err != nil {
		return 0
	}
	free, inactive, speculative, purgeable := uint64(0), uint64(0), uint64(0), uint64(0)
	pageSize := 16384.0 // 缺省按 Apple Silicon；表头能读出来就覆盖
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Pages free:"):
			free = parseVMPages(trimmed)
		case strings.HasPrefix(trimmed, "Pages inactive:"):
			inactive = parseVMPages(trimmed)
		case strings.HasPrefix(trimmed, "Pages speculative:"):
			speculative = parseVMPages(trimmed)
		case strings.HasPrefix(trimmed, "Pages purgeable:"):
			purgeable = parseVMPages(trimmed)
		}
		if idx := strings.Index(trimmed, "page size of "); idx >= 0 {
			rest := trimmed[idx+len("page size of "):]
			if sp := strings.Index(rest, " bytes"); sp > 0 {
				if v, perr := strconv.ParseFloat(strings.TrimSpace(rest[:sp]), 64); perr == nil && v > 0 {
					pageSize = v
				}
			}
		}
	}
	return float64(free+inactive+speculative+purgeable) * pageSize / (1024 * 1024 * 1024)
}

// parseVMPages 从 "Pages free: 12345." 提取数字
func parseVMPages(line string) uint64 {
	parts := strings.Split(line, ":")
	if len(parts) < 2 {
		return 0
	}
	val := strings.Trim(strings.TrimSpace(parts[1]), ".")
	n, err := strconv.ParseUint(val, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// roundTo 将浮点数四舍五入到指定小数位。
func roundTo(val float64, decimals int) float64 {
	pow := 1.0
	for i := 0; i < decimals; i++ {
		pow *= 10
	}
	return float64(int(val*pow+0.5)) / pow
}
