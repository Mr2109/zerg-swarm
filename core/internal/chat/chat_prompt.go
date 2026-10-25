// chat_prompt.go — 丙批 §4.1：系统提示三档 + 会话内字节稳定（2026-09-10 Mr2109拍板）
//
// 背景：此前 sysPrompt 每轮重新拼装（`chatSystemPrompt + 身份 + 工具清单 + 记忆块`），
// 而渐进模式的常驻工具列表会**会话中途增长** → 系统提示字节变化 → 前缀缓存从变化点起全部失效。
//
// 三档（顺序固定，便于"稳定前缀尽量长"）：
//   stable    —— 基础指令常量 + 身份（除模型切换外永不变）
//   context   —— 会话元信息（模型名等；模型切换必须重建——缓存键含模型）
//   volatile  —— 记忆块 + 工具清单（会话内冻结：本会话首次构建后原样复用）
//
// 冻结：完整 sysPrompt 落 `sessions.system_prompt`(+`prompt_hash`+`prompt_model`)，
// 同会话后续轮**原样复用**；仅以下情况重建：①压缩后（ClearSessionPrompt）②模型切换（哈希中带模型，自动失配重建）。
// 渐进增长的代价：新发现的工具**不进本会话的提示清单**，但仍可调用（tool_search 会回传用法）——增长只对新会话生效。

package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/Mr2109/zerg-swarm/core/internal/ffp"
	"log"
	"strings"
)

// PromptHash — 提示哈希（验收①"10 轮不变"与命中率版本基线的共同口径）
func PromptHash(p string) string {
	sum := sha256.Sum256([]byte(p))
	return hex.EncodeToString(sum[:8])
}

// BuildTieredSystemPrompt — 组装三档（纯函数——便于单测）
func BuildTieredSystemPrompt(base, model, sessionID string, rt *ToolRuntime) string {
	return buildTiered(base, model, sessionID, rt, true)
}

// BuildTieredSystemPromptNoTools — B0：同三档，但**不写工具清单**（一次性机器调用用）。
// ★ 为什么不是「当次请求剥掉」：提示是**按会话冻结**的，剥一次会让前缀缓存失效一次；
//
//	反过来，按无工具构建并冻结 ⇒ 该会话从头到尾都无工具面，语义单一、可缓存。
func BuildTieredSystemPromptNoTools(base, model, sessionID string) string {
	return buildTiered(base, model, sessionID, nil, false)
}

func buildTiered(base, model, sessionID string, rt *ToolRuntime, withTools bool) string {
	// stable：基础指令常量（调用方传入）+ 身份
	// 多语言 D2：执行接口约定进系统提示（常量 → 字节稳定，仅新会话生效）
	stable := base + "\n\n# 你的身份\n- 你当前运行在虫族本地模型集群——Mr2109的对话助手——不要调查或质疑自己的身份。" + "\n\n" + ffp.Conventions
	// context：会话元信息（模型切换 → 提示重建——缓存键含模型）
	ctx := "\n\n# 会话环境\n- 模型: " + model
	// volatile：记忆块 + 工具清单（会话内冻结）
	vol := ""
	if mem := MemoryBlock(sessionID); mem != "" {
		vol += "\n\n" + mem
	}
	if withTools {
		vol += BuildHermesToolPrompt(rt)
	}
	return stable + ctx + vol
}

// SessionSystemPrompt — 取会话系统提示：首次构建即落库，同会话后续轮原样复用（字节稳定）
// model 变化 → 自动重建（并把新提示写回）。
func (s *ChatStore) SessionSystemPrompt(sessionID, base, model string, rt *ToolRuntime) string {
	if sessionID != "" {
		if p, _, m := s.frozenPrompt(sessionID); p != "" && m == model {
			return p
		}
	}
	p := BuildTieredSystemPrompt(base, model, sessionID, rt)
	if sessionID != "" {
		if err := s.saveFrozenPrompt(sessionID, p, model); err != nil {
			log.Printf("⚠️ failed to persist frozen system prompt (session %s): %v", sessionID, err)
		}
	}
	return p
}

// SessionSystemPromptNoTools — 无工具面的会话系统提示（B0）：首次构建即落库，后续原样复用。
func (s *ChatStore) SessionSystemPromptNoTools(sessionID, base, model string) string {
	// ★ 复用条件：已冻结且**本来就没有工具面**（同一枚无工具面会话的后续轮次）。
	//   若冻结的是带工具面的提示（建会话时冻的），必须**重建覆盖** —— 直接复用等于什么都没改
	//   （实测：无工具会话的提示里 <tools> 仍在，长度与带工具会话逐字节相同）。
	if sessionID != "" {
		if p, _, m := s.frozenPrompt(sessionID); p != "" && m == model && !strings.Contains(p, "<tools>") {
			return p
		}
	}
	p := BuildTieredSystemPromptNoTools(base, model, sessionID)
	if sessionID != "" {
		if err := s.saveFrozenPrompt(sessionID, p, model); err != nil {
			log.Printf("⚠️ failed to persist frozen system prompt (session %s): %v", sessionID, err)
		}
	}
	return p
}

// ClearSessionPrompt — 重建触发点：压缩后（以及未来的 /reset）调用；下一轮会重新构建并重新冻结
func (s *ChatStore) ClearSessionPrompt(sessionID string) {
	if sessionID == "" {
		return
	}
	if err := s.clearFrozenPrompt(sessionID); err != nil {
		log.Printf("⚠️ failed to clear frozen system prompt (session %s): %v", sessionID, err)
	}
}

// FrozenPromptInfo — 当前冻结状态（验收/诊断用：hash 与是否已冻结）
func (s *ChatStore) FrozenPromptInfo(sessionID string) (hash, model string, frozen bool) {
	p, h, m := s.frozenPrompt(sessionID)
	return h, m, p != ""
}
