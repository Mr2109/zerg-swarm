package api

import (
	"log"
	"strings"
	"sync"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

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

// chatWorktreeBranchFor —— 会话 → 工作树分支名（chat-<会话号>，下划线换连字符）。
func chatWorktreeBranchFor(sid string) string {
	b := strings.ReplaceAll(sid, "_", "-")
	if strings.HasPrefix(b, "chat-") { // 会话号本身已带 chat_ ⇒ ✗ 别再加一层（实测出过 chat-chat-…）
		return b
	}
	return "chat-" + b
}

// isChatWriteTool —— 是否**写盘**工具（fs_read 不算）。
//
// ✗ 别拿 chat.ChatFsWriteToolNames 当判据：那份清单是「结构化文件工具」（注册/派发共用），
//
//	里面含 FsReadToolName —— 拿它判写盘会让只读会话也去建树（判据实测抓到的就是这个）。
func isChatWriteTool(name string) bool {
	switch name {
	case chat.WriteFileToolName, chat.PatchFileToolName, chat.FsWriteToolName, chat.FsPatchToolName:
		return true
	}
	return false
}

// ensureChatWorktree —— 片7：对话路**懒创建**。
//
// 为什么要懒：对话可能只读（调研/问问题），一进会话就建树会白造一堆空树；
// 而**要写盘时没有树**就等于直接改主干——今晚两路并行全靠人工配平改件，根因就在这里。
// 规则：第一次调用写盘工具时建树并登记会话工作目录；之后同一会话复用。
// 建树失败：只记日志、**不删分支、不回落主干**（回落＝回到撞文件老路），让写盘自己失败。
func ensureChatWorktree(sid string) string {
	if strings.TrimSpace(sid) == "" {
		return ""
	}
	if wd := GetChatSessionWorkdir(sid); wd != "" {
		return wd
	}
	repo := worktreeRepoRoot()
	if repo == "" {
		return ""
	}
	branch := chatWorktreeBranchFor(sid)
	wt, err := createWorktree(repo, branch)
	if err != nil {
		log.Printf("❌ 对话 %s 懒建树失败（不删分支/不回落主干）: %v", sid, err)
		return ""
	}
	_ = recordTreeBuild(wt, sid, branch, nil, true)
	SetChatSessionWorkdir(sid, wt)
	log.Printf("🌿 对话 %s 懒建树（首次写盘）：%s", sid, wt)
	return wt
}
