package modeladapter

import (
	"fmt"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// Inkling Inkling-2-Mini 系列适配器（Thinking Machines Lab，inkling2_loop 架构）。
//
// 为什么需要专用适配器：这个模型走 Strata 的 shape 引擎 `strata-inkling`，
// 而它的 HTTP 层是 `serve.server`（配置化驱动引擎），**不吃 llama.cpp 方言**。
// 落 Generic 会被硬拼 `-m/-c/-ngl/-ctk/-ctv/-fa/--cache-prompt/-cb`，
// 引擎立刻 `unrecognized arguments` 退出（exit 2）。
//
// ⇒ BuildArgs 只给端口一个参数；注册表 cmd 指向 wrapper（/home/pc01/.local/bin/inkling-agentd），
//
//	wrapper 自己读数字参数当端口、自己写 serve.server 的 JSON 配置、自己剥掉一切方言参数。
//
// 工具调用：Inkling 用模板 XML 形式（<tool_call><function=NAME>…），由 serve/inkling_dialect.py 处理 ⇒ json 面即可。
// 思考：模板带 thinking 段，引擎有 thinking level 设置 ⇒ none 交给引擎/模板管。
type Inkling struct{}

func (a *Inkling) Name() string { return "inkling" }

func (a *Inkling) BuildArgs(entry *registry.ModelEntry, port int) []string {
	// ★ -m <权重> 必须带：agentd 起后要回读真进程 argv 做「名字⟷真权重」对账
	//   （backend/weight_identity.go：有 -m 就必须逐字等于解析出的权重）。
	//   wrapper 只从这些参数里取「数字」当端口，-m 与路径被忽略 —— 但它们在 argv 里，
	//   对账才看得到 expectedWeight。少了这条会被 fail-closed 拒起。
	return []string{"-m", entry.File, fmt.Sprintf("%d", port)}
}

func (a *Inkling) ToolCallStyle() string { return "json" }

func (a *Inkling) NeedsToolReminder() bool { return false }

func (a *Inkling) ReminderPrompt() string { return "" }

func (a *Inkling) ThinkingFormat() string { return "none" }

func (a *Inkling) ContextWindow() int { return 262144 }
