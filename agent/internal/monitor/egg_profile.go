// egg_profile.go —— 实测档案（EggProfile）+ 读取/校验。
//
// 设计真源：§8.4「标定铁律 + 实测档案」制度框（2026-09-15 第五轮拍定）：
//   - 「凡容量/预算/阈值类数字，必须由必做的测试机制实测得出——禁止估值、禁止照抄声明值」。
//   - 「实测档案 = 每枚卵一份实测事实卡」，字段写死六项：
//     权重体积 / 峰值显存（GTT）/ 峰值内存 / 装载耗时 / 吞吐 / 建议空闲阈值。
//   - 「闸门与预算一律读实测档案的数字」——卵声明里的估值（entry.MemGB）只作
//     「填不出档案时的提醒」，**不作为放行依据**（C6：声明 18 GB 实测 32.70 GiB）。
//   - 标定流程（§11 P3）：空载读全局 GTT → 装已知模型 → 读峰值 → 反复三次取上界。
//
// 与 P1 协同：schema_version（registry.EggSchemaVersionCurrent=1）与 EnvReq 已是
// 卵声明字段；本批只定义**档案结构与读取/校验**，闸门接线归 P4 后统一。
//
// v2（茧壁批 1，2026-09-16 夜）：新增 `enclosure` 块 —— 封闭等级声明（expected/observed/
// allowlist/checked_at 分开呈现，§4.4）。**v1 仍可读**（老档案不许因升版变砖），其等级按
// `unverified` 处理；v2 缺块即拒（fail-closed）。
package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Mr2109/zerg-swarm/agent/internal/enclosure"
)

// EggProfile 实测档案：每枚卵一份实测事实卡（六字段写死，§8.4 制度框）。
//
// 数字单位与既有口径对齐：体积用 GB（GiB，与 baseline_mem / MemAvailableGb 一致），
// 时长用秒，吞吐用 tokens/s。
// 「GPU 账」种类（丙4，Mr2109 2026-09-16 拍）：同一个 peak_gtt_gb 字段名装两种账 ⇒ 种类必须能申报。
const (
	GpuMemKindGTT   = "gtt"   // Linux/Radeon：GTT（graphics translation table）
	GpuMemKindWired = "wired" // macOS/Apple Silicon：GPU wired memory（钉住、不可压缩不可换出）
	// GpuMemKindVram 独显（Radeon VII / RTX 系）权重直接落 **VRAM** 的形态。
	// ★ 2026-12-07 pc02 实测：-ncmoe 8 起引擎后 VRAM 峰值 27.05 GiB、全局 GTT 只有 0.05 GiB
	//   ⇒ 这一档的 peak_gtt_gb 记的是 VRAM 峰值；闸门取「真显存（含 GTT）与全局 GTT 取较大者」，
	//   两种账都不会漏（见 backend.gpuUsedGbForGate）。
	GpuMemKindVram = "vram"
	// GpuMemKindMmap 权重**按需分页**（mmap），不钉进任何一笔账（rec / MLX 运行时就是这样）。
	// ★ 2026-10-31（T-11）：这一档的 peak_mem_gb 只记进程 RSS（实测 0.7 GB），
	//   而二十多 GB 权重躺在**页缓存**里 ⇒ 按 RSS 判预算会严重低估它对磁盘的压力。
	//   调度面见到 mmap 档，应当用「磁盘可用 + 页缓存命中」判，而不是拿 peak_mem_gb 当需求。
	GpuMemKindMmap = "mmap"
)

type EggProfile struct {
	// WeightSizeGb 权重体积（GB）：权重文件实测字节数换算。装载下限与两笔账的输入端（§9.6）。
	WeightSizeGb float64 `yaml:"weight_size_gb"`
	// PeakGttGb 峰值「GPU 账」（GB）：装载+推理期间该账增量的实测上界（反复三次取上界）。
	// ⚠ 这笔账**是哪种账**由 GpuMemKind 说明（丙4，Mr2109 2026-09-16 拍）：同一个字段名在
	// macOS 上装的是 GPU wired、在 Linux/Radeon 上装的是 GTT ⇒ 读档案的人必须看 kind，
	// 否则会以为 macOS 也出了 GTT。
	PeakGttGb float64 `yaml:"peak_gtt_gb"`

	// GpuMemKind 「GPU 账」的种类：`gtt`（Linux/Radeon 的 GTT）或 `wired`（macOS 的
	// GPU wired memory，统一内存里被 GPU 钉住、不可压缩不可换出的部分）。
	// 空 = 未申报（v1 旧档案）⇒ 按平台惯例读即可，**不据此判拒**（兼容读，不制造新门槛）。
	GpuMemKind string `yaml:"gpu_mem_kind,omitempty"`
	// PeakMemGb 峰值内存（GB）：MemAvailable 谷值对应峰值占用的实测上界。
	PeakMemGb float64 `yaml:"peak_mem_gb"`
	// LoadSeconds 装载耗时（秒）：冷装载实测。
	LoadSeconds float64 `yaml:"load_seconds"`
	// ThroughputTokS 吞吐（tokens/s）：实测生成速度。
	ThroughputTokS float64 `yaml:"throughput_tok_s"`
	// SuggestedIdleUnloadS 建议空闲阈值（秒）：喂给卵声明的 idle_unload_s 口径（Q21）。
	SuggestedIdleUnloadS int `yaml:"suggested_idle_unload_s"`

	// Ctx 标定时的上下文长度（tokens）——缺口 GAP-20260925-41：65536 与 131072 两次标定的档案
	// 除数值外无法区分 ⇒ 闸门按档案判内存预算时不知该模型在何 ctx 下可跑
	//（node-c 在 128K 必 `00 Compute error`，在 64K 正常）。
	// 0 = 未申报（兼容老档案，不据此判拒 —— 与 gpu_mem_kind / cache_gb 同一条兼容纪律）。
	Ctx int `yaml:"ctx,omitempty"`

	// CacheGb 缓存配额（GB）——卵声明的专家/提示缓存容量（如 `--ssd-streaming-cache-experts 80GB`）。
	//
	// 缺口 GAP-20260926-19：注册表里的现读值与档案 recipe 里写的值会**各自漂**（实例：recipe 写
	// 80GB、注册表现值 32GB）而无人察 —— 缓存配额此前只活在注册表 cmd 里、不进实测档案 ⇒ 标定漂移
	// 不可机读。把缓存配额也纳入档案 ⇒ 两处口径可对拍，漂移不再只活在注释里。
	// 0 = 未申报（**兼容老档案**，不据此判拒 —— 与 gpu_mem_kind 同一条兼容纪律）。
	CacheGb float64 `yaml:"cache_gb,omitempty"`

	// ═══ 溯源元数据（实测档案必须可追溯，否则退化成"又一份声明"） ═══

	// SchemaVersion 档案格式版本（与 registry.EggSchemaVersionCurrent 协同；当前 1）。
	SchemaVersion int `yaml:"schema_version"`
	// MeasuredAt 实测时间（RFC3339）。
	MeasuredAt time.Time `yaml:"measured_at"`
	// Machine 实测机型标识（如 "node-a"）——档案绑定机型，跨机不得互抄（§1.5 多设备）。
	Machine string `yaml:"machine"`
	// CalibRuns 标定轮数（§11 P3：反复三次取上界 ⇒ 有效值 ≥3）。
	CalibRuns int `yaml:"calib_runs"`

	// ═══ 封闭等级（v2 起必填；§4.4 消费侧：expected 与 observed **分开呈现**） ═══

	// Enclosure 茧壁的外部核验等级声明（§4.2 四级 + §六 判据 8）。
	//
	// 为什么两个字段都必须出现、且不许合并成一个布尔：配方"期望"什么等级（expected）与
	// 外部实读"看到"什么等级（observed）是两件事，不相等本身就是要留档的事实
	//（照 GKE/Chromium 的"期望档 vs 实测档"做法）。放行清单（allowlist）与核验时间
	//（checked_at）同在 Verdict 里 —— 核验有有效期（§4.3 第 3 条）。
	//
	// v1 旧档案没有这一块 ⇒ 仍然可读，等级一律按 `unverified` 处理
	//（**不许**当 `enclosed.*`，**也不许**直接拒：老机器上的既有档案不许因升版变砖）。
	Enclosure *enclosure.Verdict `yaml:"enclosure,omitempty" json:"enclosure,omitempty"`
}

const (
	// EggProfileSchemaVersionV1 v1：六字段 + 溯源（**无封闭字段**）。
	// 仍必须可读（兼容老档案），但等级一律按 unverified 处理（见 EnclosureLevel）。
	EggProfileSchemaVersionV1 = 1
	// EggProfileSchemaVersion 当前实测档案格式版本 = v1 + `enclosure` 块（封闭等级声明）。
	EggProfileSchemaVersion = 2
)

// Validate 校验实测档案：闸门只信"测够轮数、非零、溯源完整"的档案。
// 返回第一个发现的问题（fail-closed：宁可拒孵，不许拿残档案凑数）。
func (p EggProfile) Validate() error {
	if p.SchemaVersion != EggProfileSchemaVersionV1 && p.SchemaVersion != EggProfileSchemaVersion {
		return fmt.Errorf("实测档案 schema_version=%d，当前子端只认 %d（v1 兼容读）与 %d",
			p.SchemaVersion, EggProfileSchemaVersionV1, EggProfileSchemaVersion)
	}
	// v2 起封闭等级必填（判据 8：expected 与 observed **两个字段都出现**、可不等，但都必须合法）；
	// v1 没有这一块 ⇒ 按"未申报"读，等级走 unverified（不是拒、也不是 enclosed.*）。
	if p.SchemaVersion >= EggProfileSchemaVersion {
		if p.Enclosure == nil {
			return fmt.Errorf("实测档案 schema_version=%d 缺 enclosure 块（v2 起必填：expected/observed 分开呈现，不许合并成一个布尔）", p.SchemaVersion)
		}
		if !p.Enclosure.Expected.Valid() {
			return fmt.Errorf("实测档案 enclosure.expected=%q 不是合法等级（合法值：%s）",
				p.Enclosure.Expected, enclosure.LevelsString())
		}
		if !p.Enclosure.Observed.Valid() {
			return fmt.Errorf("实测档案 enclosure.observed=%q 不是合法等级（合法值：%s）",
				p.Enclosure.Observed, enclosure.LevelsString())
		}
		if p.Enclosure.CheckedAt.IsZero() {
			return fmt.Errorf("实测档案 enclosure 缺 checked_at（核验有有效期：证据必须带时间，§4.3 第 3 条）")
		}
	}
	// 「GPU 账」种类：空 = 未申报（v1 旧档案）⇒ 按平台惯例读、不判拒（兼容读，不制造新门槛）；
	// 申报了就必须合法 —— 同一字段名装两种账，含糊了读档案的人就会误读（丙4）。
	if p.GpuMemKind != "" && p.GpuMemKind != GpuMemKindGTT && p.GpuMemKind != GpuMemKindWired &&
		p.GpuMemKind != GpuMemKindMmap && p.GpuMemKind != GpuMemKindVram {
		return fmt.Errorf("实测档案 gpu_mem_kind=%q 不是合法值（合法：%q / %q / %q / %q）",
			p.GpuMemKind, GpuMemKindGTT, GpuMemKindWired, GpuMemKindMmap, GpuMemKindVram)
	}
	// 缓存配额（缺口 GAP-20260926-19）：0 = 未申报（兼容老档案，不判拒）；申报了就必须非负。
	if p.CacheGb < 0 {
		return fmt.Errorf("实测档案 cache_gb=%v 非法（须 ≥0；0 = 未申报）", p.CacheGb)
	}
	// ctx（缺口 GAP-20260925-41）：0 = 未申报（兼容老档案，不判拒）；申报了必须非负。
	if p.Ctx < 0 {
		return fmt.Errorf("实测档案 ctx=%d 非法（须 ≥0；0 = 未申报）", p.Ctx)
	}
	if p.Machine == "" {
		return fmt.Errorf("实测档案缺 machine（档案绑定机型，跨机不得互抄）")
	}
	if p.MeasuredAt.IsZero() {
		return fmt.Errorf("实测档案缺 measured_at")
	}
	if p.CalibRuns < 3 {
		return fmt.Errorf("实测档案 calib_runs=%d < 3（标定流程：反复三次取上界，§11 P3）", p.CalibRuns)
	}
	if p.WeightSizeGb <= 0 {
		return fmt.Errorf("实测档案 weight_size_gb=%v 非（>0）", p.WeightSizeGb)
	}
	if p.PeakGttGb <= 0 {
		return fmt.Errorf("实测档案 peak_gtt_gb=%v 非（>0）——标定铁律：GTT 账必须有实测值", p.PeakGttGb)
	}
	if p.PeakMemGb <= 0 {
		return fmt.Errorf("实测档案 peak_mem_gb=%v 非（>0）", p.PeakMemGb)
	}
	if p.LoadSeconds <= 0 {
		return fmt.Errorf("实测档案 load_seconds=%v 非（>0）", p.LoadSeconds)
	}
	if p.ThroughputTokS <= 0 {
		return fmt.Errorf("实测档案 throughput_tok_s=%v 非（>0）", p.ThroughputTokS)
	}
	if p.SuggestedIdleUnloadS <= 0 {
		return fmt.Errorf("实测档案 suggested_idle_unload_s=%v 非（>0）", p.SuggestedIdleUnloadS)
	}
	return nil
}

// EggProfileDir 实测档案目录（环境变量 ZERG_EGG_PROFILE_DIR 可覆盖；缺省 ~/.zerg/egg-profiles）。
func EggProfileDir() string {
	if d := os.Getenv("ZERG_EGG_PROFILE_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".zerg", "egg-profiles")
}

// EggProfilePath 一枚卵的实测档案文件路径（<dir>/<egg_id>.yaml）。
func EggProfilePath(eggID string) string {
	dir := EggProfileDir()
	if dir == "" || eggID == "" {
		return ""
	}
	return filepath.Join(dir, filepath.Base(eggID)+".yaml")
}

// LoadEggProfile 从 YAML 文件读一份实测档案并校验。
// 文件不存在/解析失败/校验不过都如实报错——调用方（闸门）拿不到档案就必须拒孵。
func LoadEggProfile(path string) (EggProfile, error) {
	var p EggProfile
	b, err := os.ReadFile(path)
	if err != nil {
		return p, fmt.Errorf("读实测档案 %s: %w", path, err)
	}
	if err := yaml.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("解析实测档案 %s: %w", path, err)
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	return p, nil
}

// GttNeed 按闸门口径取 need_gtt：峰值 × 安全系数 1.1（§8.4 第 2 步，沿用
// ensureMemoryForLocked 的口径）。
func (p EggProfile) GttNeed() float64 { return p.PeakGttGb * 1.1 }

// MemNeed 同上，取 need_mem。
func (p EggProfile) MemNeed() float64 { return p.PeakMemGb * 1.1 }

// EnclosureLevel 该档案的**实测**封闭等级（消费侧读这一格：主控据此做派单策略，§4.4）。
//
// 三条不许含糊的口径：
//   - v1 旧档案（无 enclosure 块）⇒ `unverified`：**既不当拒绝，也不当 `enclosed.*`**
//     （AR4SI：证据不足不得被当作肯定断言）；
//   - 等级串非法/缺失 ⇒ 同样落 `unverified`（**永不在无证据时给 `enclosed.*`**）——
//     这里再兜一道，即使调用方拿的档案没过 Validate 也不会把"不知道"说成"封闭了"；
//   - 判据 8：本函式只回**实测**那一格；`expected` 永远留在 p.Enclosure.Expected 里，
//     不参与判定、也不覆盖 observed（两个字段各自呈现，不许合并成一个布尔）。
func (p EggProfile) EnclosureLevel() enclosure.Level {
	if p.Enclosure == nil {
		return enclosure.LevelUnverified
	}
	if !p.Enclosure.Observed.Valid() {
		return enclosure.LevelUnverified
	}
	return p.Enclosure.Observed
}

// EnclosureExpected 档案里声明的**期望**等级（空 = 未申报；与实测分开取，不许回落到实测值）。
func (p EggProfile) EnclosureExpected() enclosure.Level {
	if p.Enclosure == nil || !p.Enclosure.Expected.Valid() {
		return ""
	}
	return p.Enclosure.Expected
}
