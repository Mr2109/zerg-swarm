// Package quota 提供模型调用配额配置的解析与查询（P1-a：仅配置解析）。
package quota

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// TierConfig —— 一个 tier 的各窗口上限；0 = 不限。
type TierConfig struct {
	Daily, Weekly, Monthly int64
}

// Config 配额配置。
type Config struct {
	Timezone string                // IANA 名，缺省 "Asia/Shanghai"
	Tiers    map[string]TierConfig // 键：tier 名
	Models   map[string]string     // 键："model" 或 "model@machine" → tier 名
	Wildcard map[string]string     // 键：前缀通配（如 "qwen38-*"）→ tier 名（评审 C9：通配只映射到档，不单独设上限）
}

const defaultTimezone = "Asia/Shanghai"

// rawConfig 用于 yaml 解码；KnownFields(true) 挡未知顶层键。
type rawConfig struct {
	Timezone string                `yaml:"timezone"`
	Tiers    map[string]TierConfig `yaml:"tiers"`
	Models   map[string]string     `yaml:"models"`
	Wildcard map[string]string     `yaml:"wildcard"`
}

// LoadConfig 从 path 读取配额配置。
// 文件不存在 ⇒ 返回 (nil, nil)：无配额 = fail-open，调用方据此放行。
// 其余失败（YAML 语法错 / 未知顶层键 / limit<0 / 非法通配 / tier 名不在 tiers）
// ⇒ 返回 error（fail-closed）。
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("quota: 读配置 %s: %w", path, err)
	}

	var raw rawConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		if !errors.Is(err, io.EOF) { // 空文件 = 空配置，不算错
			return nil, fmt.Errorf("quota: 解析配置 %s: %w", path, err)
		}
	}

	cfg := &Config{
		Timezone: raw.Timezone,
		Tiers:    raw.Tiers,
		Models:   raw.Models,
		Wildcard: raw.Wildcard,
	}
	if cfg.Timezone == "" {
		cfg.Timezone = defaultTimezone
	}

	// tiers 各窗口上限不得为负。
	for name, tc := range cfg.Tiers {
		if err := checkLimits(name, tc); err != nil {
			return nil, err
		}
	}
	// wildcard：键必须以 * 结尾；值必须是已声明的 tier 名。
	for key, tierName := range cfg.Wildcard {
		if !strings.HasSuffix(key, "*") {
			return nil, fmt.Errorf("quota: 通配键 %q 非法：必须以 * 结尾", key)
		}
		if _, ok := cfg.Tiers[tierName]; !ok {
			return nil, fmt.Errorf("quota: 通配 %q 指向未声明的 tier %q", key, tierName)
		}
		// 通配只映射 tier，不单独设上限 ⇒ 无需 checkLimits
	}
	// models 的值必须是 tiers 里存在的 tier 名。
	for key, tier := range cfg.Models {
		if _, ok := cfg.Tiers[tier]; !ok {
			return nil, fmt.Errorf("quota: models[%q] 指向的 tier %q 不在 tiers 里", key, tier)
		}
	}
	return cfg, nil
}

func checkLimits(name string, tc TierConfig) error {
	for _, w := range []struct {
		window Window
		limit  int64
	}{
		{WindowDaily, tc.Daily},
		{WindowWeekly, tc.Weekly},
		{WindowMonthly, tc.Monthly},
	} {
		if w.limit < 0 {
			return fmt.Errorf("quota: %q 的 %s 上限为 %d（<0 非法）", name, w.window, w.limit)
		}
	}
	return nil
}

// TierFor 按优先级解析模型所属 tier：
// ① model@machine 精确 → ② model 精确 → ③ 通配最长前缀命中（多条同长取字典序第一）
// → ④ 都没有：返回 tier="standard", hitRule="default", err=nil（不报错，调用方打 WARN）。
func (c *Config) TierFor(model, machine string) (tier string, hitRule string, err error) {
	// ① model@machine 精确。
	if key := model + "@" + machine; key != model+"@" {
		if t, ok := c.Models[key]; ok {
			return t, "model@machine", nil
		}
	}
	// ② model 精确。
	if t, ok := c.Models[model]; ok {
		return t, "model", nil
	}
	// ③ 通配最长前缀命中；多条同长取字典序第一。
	bestKey, bestPrefix := "", ""
	for key := range c.Wildcard {
		prefix := strings.TrimSuffix(key, "*")
		if !strings.HasPrefix(model, prefix) {
			continue
		}
		if len(prefix) > len(bestPrefix) ||
			(len(prefix) == len(bestPrefix) && key < bestKey) {
			bestKey, bestPrefix = key, prefix
		}
	}
	if bestKey != "" {
		return c.Wildcard[bestKey], "wildcard:" + bestKey, nil
	}
	// ④ 兜底：不报错，调用方打 WARN。
	return "standard", "default", nil
}
