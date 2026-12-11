package chat

// chat_tool_register.go — v2.5.7 P4-49 统一工具库（对话工具注册到 agent——CA/对话通用）
// 设计: 对话 126 个 deferred 工具执行器注册进 agent 扩展注册表——agent.ExecuteTool 路由执行
// 原则: 一套注册中心——CA/对话都能调——只是入口不同（Mr2109定 2026-09-02）

import (
	"fmt"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// RegisterChatExtraTools — 注册对话 deferred 工具到 agent 统一工具库（core 启动时调用一次）
// 每个工具: name/desc（ChatExtraToolDefs 提取）+ 执行器（ExecuteChatTool 包装）
func RegisterChatExtraTools() {
	defs := ChatExtraToolDefs()
	for name, def := range defs {
		desc := ""
		if fn, ok := def["function"].(map[string]any); ok {
			if d, ok2 := fn["description"].(string); ok2 {
				desc = d
			}
		}
		nm := name // 闭包捕获
		agent.RegisterExtraTool(agent.ExtraTool{
			Name: nm,
			Desc: desc,
			Fn: func(args map[string]any, workDir string) (string, error) {
				res := ExecuteChatTool(nm, args, workDir)
				if res.Error != "" {
					return "", fmt.Errorf("%s", res.Error)
				}
				return annotateToolResult(res.Content), nil
			},
		})
	}
	// ★ 2026-11-08：结构化写工具（write_file / patch_file）—— 受控例外，不经虫族命令串。
	//   执行面直连 internal/write（BuildPlan → Gate → Apply），闸与 `zerg fs write` 同一套；
	//   这里只做「名字 → 执行器」的路由，✗ 别在这一层再加路径判据（两套判据必然分家）。
	for _, def := range ChatFsWriteToolDefs() {
		nm := def.Name
		agent.RegisterExtraTool(agent.ExtraTool{
			Name: nm,
			Desc: def.Desc,
			Fn: func(args map[string]any, workDir string) (string, error) {
				res := ExecuteChatTool(nm, args, workDir)
				if res.Error != "" {
					return "", fmt.Errorf("%s", res.Error)
				}
				return annotateToolResult(res.Content), nil
			},
		})
	}
	// ★ 2026-11-24：脑派发子对话（chat_dispatch）—— 子对话只能由脑派出（I2）。
	//   它不写文件，只建 kind=sub 会话；落库实现由 api 层用 SetDispatchHook 注入。
	for _, def := range ChatDispatchToolDefs() {
		agent.RegisterExtraTool(agent.ExtraTool{
			Name: def.Name,
			Desc: def.Desc,
			Fn: func(args map[string]any, workDir string) (string, error) {
				return ExecuteChatDispatch(args)
			},
		})
	}
	// ★ GAP-20261017-09（2026-10-17）：对话工具面收窄成「只能用虫族命令」——`zerg` 是本对话唯一 CLI 工具。
	// 为什么必须在这里注册：对话主路径走 agent 的 ec.ExecuteTool ⇒ 名字不在 AllTools 里会被
	// resolveToolNameCoded 判「未知工具」（schema 由 BuildToolsParam / HermesToolDefs 出，这里只管执行路由）。
	agent.RegisterExtraTool(agent.ExtraTool{
		Name: ZergCmdToolName,
		Desc: zergCmdToolDesc,
		Fn: func(args map[string]any, workDir string) (string, error) {
			res := ExecuteChatTool(ZergCmdToolName, args, workDir)
			if res.Error != "" {
				return "", fmt.Errorf("%s", res.Error)
			}
			return annotateToolResult(res.Content), nil
		},
	})
}
