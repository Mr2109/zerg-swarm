package api

import "sync"

// chatWorkdirs —— 会话 ID → 该会话的工具工作目录（任务走工作树时非空）。
//
// 为什么要有它：对话工具的工作目录原先只有一个包级常量（chat.ChatToolsWorkDir），
// 所有会话共用仓根 ⇒「一任务一树」在默认路径（任务体=对话）上无路可走。
// 用 sync.Map 而不是改全局变量：并发 2 路时按任务切换全局变量会互相踩。
var chatWorkdirs sync.Map

// SetChatSessionWorkdir —— 登记某会话的工作目录（空串 = 注销，回落全局默认）。
func SetChatSessionWorkdir(sessionID, dir string) {
	if sessionID == "" {
		return
	}
	if dir == "" {
		chatWorkdirs.Delete(sessionID)
		return
	}
	chatWorkdirs.Store(sessionID, dir)
}

// GetChatSessionWorkdir —— 取该会话的工作目录；未登记返回空串（调用方回落默认）。
func GetChatSessionWorkdir(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	if v, ok := chatWorkdirs.Load(sessionID); ok {
		if s, ok2 := v.(string); ok2 {
			return s
		}
	}
	return ""
}
