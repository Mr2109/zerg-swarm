package chat

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// engineThinkCaps —— 模型 → 引擎思考上限（token），**部署事实**。
//
// ★ 为什么要有这张表（2026-11-24 实测定案）：
// core 与 agent 是两个 module、不能互相 import ⇒ core 里曾把引擎的
// `--reasoning-budget` 写死成镜像常量（4096）。而 Mr2109 上 example-35b-v2 的
// 真实 argv 是 `-c 262144 --reasoning-budget 16384`（`zerg agent engines Mr2109` 现读）。
// 账上「正文可得 = max_tokens − 4096」，引擎却能把 16384 花在思考上
// ⇒ 正文被截、`finish=length`、主对话 858 秒 0 落件。同一形状的坑本文件注释里已记过一次
// （曾写 256 / 适配器 4096）。⇒ 常量镜像不可靠，改从**部署注册表**读真值。
//
// 取值优先级（与 ctx 同一套口径）：
//
//	环境 ZERG_ENGINE_THINK_CAP > 部署注册表（agent_models.yaml 的 cmd）> 适配器镜像常量
//
// 未登录的模型仍走镜像常量，但会带上「引擎未标定」的出处，便于发现漂移。
var (
	engineThinkCapMu sync.RWMutex
	engineThinkCaps  = map[string]int{}
	// 已加载标记：lazy 只读一次盘（部署注册表在进程生命周期内视为不变；
	// 换引擎参数本来就要重启子端，重启后 core 也该重启）。
	engineThinkCapLoadOnce sync.Once
	engineThinkCapLoaded   bool
)

// RegisterEngineThinkCap — 注册某模型的引擎思考上限（>0 才生效）。
func RegisterEngineThinkCap(model string, tokens int) {
	model = strings.TrimSpace(model)
	if model == "" || tokens <= 0 {
		return
	}
	engineThinkCapMu.Lock()
	engineThinkCaps[model] = tokens
	engineThinkCapMu.Unlock()
}

// LookupEngineThinkCap — 读注册表（是否存在已登记的引擎上限）。
func LookupEngineThinkCap(model string) (int, bool) {
	engineThinkCapMu.RLock()
	defer engineThinkCapMu.RUnlock()
	if v, ok := engineThinkCaps[model]; ok && v > 0 {
		return v, true
	}
	return 0, false
}

// AgentModelsYAMLPath — 部署注册表件位置（env 可覆盖，便于测试与换机）。
func AgentModelsYAMLPath() string {
	if p := strings.TrimSpace(os.Getenv("ZERG_AGENT_MODELS_YAML")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "agent", "agent_models.yaml")
}

// LoadEngineThinkCapsFromYAML — 从部署注册表（agent_models.yaml）读每个模型的
// `--reasoning-budget`，登记进 engineThinkCaps。返回登记的条数。
//
// 解析口径：每个模型是一条 `cmd: [...]` 数组；flag 既可能写成一枚
// `--reasoning-budget` + 下一枚数字，也可能写成 `--reasoning-budget=16384`。
// 两种都认；没写这个旗标的模型**不登记**（不猜）。
func LoadEngineThinkCapsFromYAML(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	// ★ 用 yaml.Node 而不是类型化结构体：实测 agent_models.yaml 里 `cmd:` 的写法**不统一**
	//   （多数是流式数组 [...], 个别是一条字符串）⇒ 类型化解码会因一件报错把**整份**解崩
	//   （实测 line 57: cannot unmarshal !!str into []string ⇒ 一条都没登记，回落到旧镜像 4096）。
	var doc map[string]struct {
		Cmd yaml.Node `yaml:"cmd"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return 0, err
	}
	n := 0
	for model, spec := range doc {
		if v, ok := reasoningBudgetOfNode(spec.Cmd); ok {
			RegisterEngineThinkCap(model, v)
			n++
		}
	}
	return n, nil
}

// reasoningBudgetOfNode — 从 cmd 节点取 --reasoning-budget（数组与单字符串两种写法都认）。
func reasoningBudgetOfNode(n yaml.Node) (int, bool) {
	switch n.Kind {
	case yaml.SequenceNode:
		argv := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			argv = append(argv, c.Value)
		}
		return reasoningBudgetOf(argv)
	case yaml.ScalarNode:
		// 单字符串写法：按空白切成 argv（引号包裹的参数不退化成两段——本旗标只吃数字，够用）
		return reasoningBudgetOf(strings.Fields(n.Value))
	}
	return 0, false
}

// reasoningBudgetOf — 从引擎 argv 里取 --reasoning-budget 的值。
func reasoningBudgetOf(argv []string) (int, bool) {
	const flag = "--reasoning-budget"
	for i, a := range argv {
		a = strings.TrimSpace(a)
		switch {
		case a == flag && i+1 < len(argv):
			if n, err := strconv.Atoi(strings.TrimSpace(argv[i+1])); err == nil && n > 0 {
				return n, true
			}
		case strings.HasPrefix(a, flag+"="):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(a, flag+"="))); err == nil && n > 0 {
				return n, true
			}
		}
	}
	return 0, false
}

// ensureEngineThinkCapsLoaded — 首次用到时读一次部署注册表（读不到不算错：
// 保持空表，调用方回落镜像常量）。
func ensureEngineThinkCapsLoaded() {
	engineThinkCapLoadOnce.Do(func() {
		p := AgentModelsYAMLPath()
		if p == "" {
			return
		}
		if n, err := LoadEngineThinkCapsFromYAML(p); err == nil && n > 0 {
			engineThinkCapLoaded = true
		}
	})
}

// resetEngineThinkCapsForTest — 判据用：清空注册表与一次性标记。
func resetEngineThinkCapsForTest() {
	engineThinkCapMu.Lock()
	engineThinkCaps = map[string]int{}
	engineThinkCapMu.Unlock()
	engineThinkCapLoadOnce = sync.Once{}
	engineThinkCapLoaded = false
}
