// hostreq.go —— 宿主预检（设计稿 §28.11 / §36.2）：把「装之前就该知道」的硬约束前移。
//
// 依据（B2 调研，均有来源）：
//   - fsoffset 需要内核 ≥ 6.16（file 直挂 6.12，superblock_share 7.4 才有）；
//   - GTT 唯一有效限制是 /sys/module/ttm/parameters/pages_limit（单位 pages），
//     `amdgpu.gttsize` 已弃用；且 **GTT 不计入 memcg** ⇒ memory.max 管不住显存；
//   - ROCm 枚举需要 /sys/class/kfd/kfd/topology/nodes/<n>/properties，缺则枚举不到卡；
//   - 缓存目录：MIOPEN_CUSTOM_CACHE_DIR / MIOPEN_USER_DB_PATH / AMD_COMGR_CACHE_DIR
//     （comgr 30GiB 上限，NFS 上自动关闭，失败仅降级不报错）。
//
// 口径：本文件只**读**与**判**，不改任何宿主设置；判据失败给出可读原因，由上层决定拒孵。
package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// HostReqIssue —— 一条不满足的宿主要求。
type HostReqIssue struct {
	Code   string // kernel / gtt / kfd / topology / cache
	Detail string // 可读原因（含实测值）
	Fix    string // 建议动作
}

func (i HostReqIssue) String() string {
	s := fmt.Sprintf("[%s] %s", i.Code, i.Detail)
	if i.Fix != "" {
		s += "；建议：" + i.Fix
	}
	return s
}

// HostReqMinKernel —— fsoffset 挂载所需最低内核（6.16）。
type kernelVer struct{ Major, Minor int }

func (k kernelVer) atLeast(maj, min int) bool {
	if k.Major != maj {
		return k.Major > maj
	}
	return k.Minor >= min
}

func (k kernelVer) String() string { return fmt.Sprintf("%d.%d", k.Major, k.Minor) }

// readKernelVersion 解析 /proc/sys/kernel/osrelease（如 7.0.0-42-generic → 7.0）。
func readKernelVersion() (kernelVer, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return kernelVer{}, err
	}
	s := strings.TrimSpace(string(raw))
	// 去掉后缀：7.0.0-42-generic / 6.16.1
	base := s
	if i := strings.IndexAny(base, "-+ "); i > 0 {
		base = base[:i]
	}
	parts := strings.Split(base, ".")
	if len(parts) < 2 {
		return kernelVer{}, fmt.Errorf("看不懂内核版本号 %q", s)
	}
	maj, e1 := strconv.Atoi(parts[0])
	min, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil {
		return kernelVer{}, fmt.Errorf("看不懂内核版本号 %q", s)
	}
	return kernelVer{Major: maj, Minor: min}, nil
}

// checkHostReqs 跑一遍宿主预检，返回不满足项（空 = 通过）。
//
// needGPU=false 时只查与 GPU 无关的项（纯 CPU 蛋）。
func checkHostReqs(needGPU bool) []HostReqIssue {
	if runtime.GOOS != "linux" {
		// 开发机（darwin）不跑 Linux 专属检查；不把「查不到」当「不满足」。
		return nil
	}
	var out []HostReqIssue

	// ① 内核版本（fsoffset）
	if kv, err := readKernelVersion(); err != nil {
		out = append(out, HostReqIssue{Code: CodeHostKernelTooOld, Detail: "读不到内核版本：" + err.Error()})
	} else if !kv.atLeast(6, 16) {
		out = append(out, HostReqIssue{
			Code:   "kernel",
			Detail: fmt.Sprintf("内核 %s < 6.16，EROFS fsoffset 直挂不可用", kv),
			Fix:    "升级内核到 ≥6.16（或改用段表蛋）",
		})
	}

	if !needGPU {
		return out
	}

	// ② KFD 设备
	if _, err := os.Stat("/dev/kfd"); err != nil {
		out = append(out, HostReqIssue{Code: CodeHostKFDMissing, Detail: "/dev/kfd 不存在（ROCm 不可用）", Fix: "确认 amdgpu 驱动已加载"})
	}
	// ③ 拓扑（缺则枚举不到卡）
	nodes, _ := filepath.Glob("/sys/class/kfd/kfd/topology/nodes/*/properties")
	if len(nodes) == 0 {
		out = append(out, HostReqIssue{
			Code:   "topology",
			Detail: "/sys/class/kfd/kfd/topology/nodes/*/properties 无命中 ⇒ ROCm 枚举不到卡",
			Fix:    "检查内核 kfd 模块与 /sys 挂载（沙箱内需只读绑定 /sys）",
		})
	}
	// ④ GTT 上限（唯一有效旋钮）
	if raw, err := os.ReadFile("/sys/module/ttm/parameters/pages_limit"); err != nil {
		out = append(out, HostReqIssue{
			Code:   "gtt",
			Detail: "读不到 /sys/module/ttm/parameters/pages_limit（GTT 上限不可控）",
			Fix:    "确认 ttm 模块已加载；不要用已弃用的 amdgpu.gttsize",
		})
	} else if v := strings.TrimSpace(string(raw)); v == "" || v == "0" {
		out = append(out, HostReqIssue{
			Code:   "gtt",
			Detail: fmt.Sprintf("ttm pages_limit=%q ⇒ GTT 未设上限（GTT 不计 memcg，OOM 会杀错进程）", v),
			Fix:    "按显存/内存比例设置 ttm.pages_limit（单位 pages）",
		})
	}
	return out
}

// HostReqSummary —— 一行摘要（进日志/观测面）。
func HostReqSummary(issues []HostReqIssue) string {
	if len(issues) == 0 {
		return "宿主预检通过"
	}
	parts := make([]string, 0, len(issues))
	for _, i := range issues {
		parts = append(parts, i.String())
	}
	return fmt.Sprintf("宿主预检 %d 项不满足：%s", len(issues), strings.Join(parts, "；"))
}
