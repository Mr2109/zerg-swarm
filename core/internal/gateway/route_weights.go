package gateway

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const routeWeightsPath = "config/route_weights.yaml"

type RouteWeight struct {
	Resident       int `yaml:"resident"`
	Healthy        int `yaml:"healthy"`
	Idle           int `yaml:"idle"`
	LowLoad        int `yaml:"low_load"`
	FullLoad       int `yaml:"full_load"`
	SingleSlotBusy int `yaml:"single_slot_busy"`
	RrBonus        int `yaml:"rr_bonus"`
	Prefix         int `yaml:"prefix"`
	// PrefixAffinity 前缀缓存亲和开关（**默认 false**）。
	// 2026-12-04 拍板：亲和分与 Resident 同量级（+8），多机同模型时会压过负载均衡
	// ⇒ 真机实测「6 次请求全落 X3、pc01 +0」。默认关，需要时按机器实测「主导前缀族」再开。
	PrefixAffinity bool `yaml:"prefix_affinity"`
	// QueueImbalanceThreshold 负载均衡判定的 active 差阈值（Ray 三层第一层）。
	// 单槽机（parallel=1）的 active 只有 0/1 两态 ⇒ 最小有效值 = 1。
	QueueImbalanceThreshold int `yaml:"queue_imbalance_threshold"`
	NoFit                   int `yaml:"no_fit"`
	Loading                 int `yaml:"loading"`
	Cold                    int `yaml:"cold"`
}

func DefaultRouteWeights() *RouteWeight {
	return &RouteWeight{
		Resident: 8, Healthy: 1, Idle: 1, LowLoad: 1,
		FullLoad: -8, SingleSlotBusy: -5, RrBonus: 2, Prefix: 1,
		// PrefixAffinity / QueueImbalanceThreshold 的默认值刻意**保持旧行为**：
		// 亲和=开（金标准锁定的语义）、均衡判定=关（阈值 0 = 不判定）。
		// 本机群在 config/route_weights.yaml 里显式写 prefix_affinity:false +
		// queue_imbalance_threshold:1 才启用新的分层逻辑 ⇒ 代码默认零回归。
		PrefixAffinity:          true,
		QueueImbalanceThreshold: 0,
		NoFit:                   -6, Loading: -3, Cold: -2,
	}
}

type RouteWeightsConfig struct {
	Weights *RouteWeight `yaml:"weights"`
	Ledger  *RouteWeight `yaml:"ledger"`
}

// LoadRouteWeights —— 与 LoadWorkersConfig 同范式（每次现读）
func LoadRouteWeights(workDir string) RouteWeightsConfig {
	def := DefaultRouteWeights()
	cfg := RouteWeightsConfig{Weights: def, Ledger: def}

	cfgPath := filepath.Join(workDir, routeWeightsPath)
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		log.Printf("[route] 未读到 %s ⇒ 回退编译期默认权重", cfgPath)
		return cfg
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		log.Printf("[route] 读 %s 失败（%v）⇒ 回退编译期默认权重", cfgPath, err)
		return cfg
	}
	// ★ 关键：先填默认、再 Unmarshal 进 &cfg ⇒ 缺失字段保留默认（零回归）
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		log.Printf("⚠️ [route] %s YAML 解析失败（%v）⇒ 回退编译期默认权重", cfgPath, err)
		return cfg
	}
	if cfg.Weights == nil {
		cfg.Weights = def
	}
	if cfg.Ledger == nil {
		cfg.Ledger = def
	}
	return cfg
}

// ValidateRouteWeights —— 启动时校验，越界返回问题清单
//
// 规则（2026-12-02 收紧 · 单测抓出的缺陷）：
//
//	· 奖励字段（resident/healthy/idle/low_load/rr_bonus/prefix）∈ [0,50]，resident 至少 1
//	· 惩罚字段（full_load/single_slot_busy/no_fit/loading/cold）∈ [-50,0]
//	· 理由：奖励给负 = 惩罚该鼓励的；惩罚给正 = 奖励该罚的 —— 两种都是「故意做反」，无合理场景
func ValidateRouteWeights(cfg RouteWeightsConfig) []string {
	var issues []string
	check := func(name string, v, lo, hi int) {
		if v < lo || v > hi {
			issues = append(issues, fmt.Sprintf("%s=%d 越界（需 [%d,%d]）", name, v, lo, hi))
		}
	}
	w, l := cfg.Weights, cfg.Ledger
	if w == nil {
		w = DefaultRouteWeights()
	}
	if l == nil {
		l = DefaultRouteWeights()
	}

	check("weights.resident", w.Resident, 1, 50) // 必须为正（核心加分项）
	check("weights.healthy", w.Healthy, 0, 50)   // 奖励字段：给负=惩罚该鼓励的
	check("weights.idle", w.Idle, 0, 50)
	check("weights.low_load", w.LowLoad, 0, 50)
	check("weights.rr_bonus", w.RrBonus, 0, 50)
	check("weights.prefix", w.Prefix, 0, 50)
	check("weights.full_load", w.FullLoad, -50, 0) // 惩罚字段：给正=奖励该罚的
	check("weights.single_slot_busy", w.SingleSlotBusy, -50, 0)
	check("ledger.no_fit", l.NoFit, -50, 0)
	check("ledger.loading", l.Loading, -50, 0)
	check("ledger.cold", l.Cold, -50, 0)
	return issues
}

// routeWeights —— 取当前权重（每次现读 config/route_weights.yaml）
//
// workDir 传 ""：主控 cwd 就是仓根（实测 pid 17956 cwd=/Users/ms01/00Zerg）
// ⇒ filepath.Join("", "config/route_weights.yaml") = 相对路径，读得到。
// 若主控从别处启动 ⇒ LoadRouteWeights 会打「未读到」并回退默认（不会 panic）。
func (g *Gateway) routeWeights() RouteWeightsConfig {
	return LoadRouteWeights("")
}
