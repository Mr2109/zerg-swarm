package api

import (
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/modellock"
)

// machinesForModel —— 任务的「可派设备表」= 该模型的注册表 host 行 ∩ 名册 ∩ 锁
// （设计-设备模型锁定-v0.5 §5.3：静态 chatTaskMachines 撞四台锁定会把并行度砍到 1）。
//
// 口径：
//
//	① 只认 cfg.Models[model] 里声明过的 host（不再全局写死 edge-node/Mr2109）；
//	② 去空、去 local、去重、必须在 cfg.Fleet 名册里；
//	③ 锁：该机被锁给**别的**模型 ⇒ 剔除；锁表坏件/过期锁 ⇒ 不剔除（读侧口径与网关一致）。
func machinesForModel(cfg *config.FleetConfig, model string) []string {
	if cfg == nil {
		return nil
	}
	seen := make(map[string]bool)
	hosts := make([]string, 0, 4)
	for _, c := range cfg.Models[model] {
		h := strings.TrimSpace(c.Host)
		if h == "" || h == "local" || seen[h] {
			continue
		}
		if _, ok := cfg.Fleet[h]; !ok {
			continue
		}
		seen[h] = true
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return nil
	}

	tab, err := modellock.Load(modellock.Path())
	if err != nil {
		return hosts // 坏件 ⇒ 不过滤，保派发可用（与 gateway lockAllowsAt 同口径）
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if lm, _, ok := modellock.Lookup(tab, h); ok && !strings.EqualFold(strings.TrimSpace(lm), model) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// modelsOnHost —— 某台机器上名册里登记过的模型（调用方排序 · 可解释偏好面）。
//
// 用途：**按设备派发**（2026-12-12 Mr2109 定）—— 先挑空闲设备，再用它驻留的模型；
// 老路径是「先定模型再找机器」⇒ 模型只在一台时，另一台被派到就 503、设备空转。
func modelsOnHost(cfg *config.FleetConfig, host string) []string {
	if cfg == nil || strings.TrimSpace(host) == "" {
		return nil
	}
	var out []string
	for model, entries := range cfg.Models {
		for _, c := range entries {
			if strings.TrimSpace(c.Host) == host {
				out = append(out, model)
				break
			}
		}
	}
	return out
}
