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
// 同会话后续轮**原样复用**；仅以下情况重建：①压缩后（ClearSessionPrompt）②模型切换（哈希中带模型）
// ③工具调用格式变化（edge-node 换模板）④系统提示正文升版（PromptRev——注入工作流宪法即此类）。
// 渐进增长的代价：新发现的工具**不进本会话的提示清单**，但仍可调用（tool_search 会回传用法）——增长只对新会话生效。

package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Mr2109/zerg-swarm/core/internal/ffp"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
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
		// ★ 2026-11-25（Mr2109 定）：**不设条数，不凑数**。
		//   旧模板单列「# 提建议」一节 ⇒ 默认每轮都要产出建议 ⇒ 模型凑数（"建议1/2/3"碎片，
		//   实测同一条回复被拆成 6 条）。改为：只在**真遇到障碍**时记一条，没遇到就不写。
		//   0 条是常态；宁缺勿滥。与工具面同生同灭；≤200 字节，别压爆工具面。
		vol += "\n\n# 遇到障碍才记（没遇到就别写，0 条是常态）\n" +
			"形式：障碍：<现象>〔证据=<命令或件:行>｜面=<六面之一，不确定就留空>〕\n" +
			"没有证据的不要写；猜的锚不要写。\n"
	}
	// ★ E4（2026-11-04）：进度最小集注入 —— 拼到 **vol**（按会话冻结块），
	//   不拼 stable（stable 跨会话共用，拼进去会污染所有会话的前缀缓存）。
	if inj := buildProgressInjection(sessionID); inj != "" {
		vol += "\n\n" + inj
	}
	return stable + ctx + vol
}

// buildProgressInjection —— 进度注入块（E4）。数据源 <状态目录>/chat-progress.json（顶层数组）。
//
// 三条纪律：只读且失败不影响对话；只注入决策最小集；截断必须可见。
func buildProgressInjection(sessionID string) string {
	data, err := os.ReadFile(statepath.File("chat-progress.json"))
	if err != nil || len(data) == 0 {
		return ""
	}
	var items []struct {
		Category    string `json:"category"`
		Description string `json:"description"`
		Steps       string `json:"steps"`
		Passes      bool   `json:"passes"`
	}
	if err := json.Unmarshal(data, &items); err != nil || len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# 进度（系统注入 · 只读，别改）\n")
	shown := 0
	for _, it := range items {
		if shown >= 8 {
			break
		}
		mark := "未过"
		if it.Passes {
			mark = "已过"
		}
		b.WriteString("- [" + mark + "] " + it.Description + "\n")
		shown++
	}
	out := b.String()
	if n := len([]rune(out)); n > 800 {
		out = string([]rune(out)[:800])
		out += "\n<progress truncated: showed " + strconv.Itoa(shown) + "/" + strconv.Itoa(len(items)) + ">\n"
	}
	return out
}

// toolFormatForMachine — 工具调用格式（事实源 = 引擎 chat template，不是模型名）。
//
// ★ 2026-11-08 纠正：这里曾按机器名硬分档（edge-node ⇒ json_in_tag，其余 xml_function），
// 理由是「只 edge-node 挂了外部模板（教 JSON-in-tag）」。**该理由已不成立**，实测三格全同：
//
//	· 两台引擎 argv 逐字对照：都只有 --jinja，**都没有 --chat-template-file**
//	  （Mr2109: llama.cpp 0.7.0/build 11669 · edge-node: build 10301）
//	· /props 的 chat_template 同长度同 sha16（f55f52930aa8bf44，7828 字符）
//	· 权重头 4MB sha256 逐字相同（d73d49ec…），尺寸 21,725,437,056 字节一致
//
// ⇒ 模型与模板都相同，格式档位就只能相同。按机器名分档会让 edge-node 收到**与训练格式相反**的
// 指令（模板教 XML，提示却教 JSON-in-tag）——实测 edge-node 连续吐空 `<tool_call>` 壳与
// `arguments` 双层嵌套，被「无进展」守卫掐死。
// ⇒ 一律 xml_function。将来真要按模板分档，判据必须**从 /props 读模板**，✗ 不许按机器名猜。
func ToolFormatForMachine(machine string) string {
	_ = machine // 保留形参：调用点不必改，且将来按模板分档仍从这里出
	return "xml_function"
}

// PromptRev — 系统提示正文版本（工作流宪法的版本档）。
//
// ★ 为什么必须有它：冻结复用只比对 `model|format|rev|promptver`（见 promptFreezeKey），正文本身不参与比对。
// 只改 chat_handlers.go 里的提示文本而不升本常量 ⇒ 老会话继续复用已冻结的旧提示 ——「改了等于没改」。
// 改提示正文（尤其 chatWorkflowConstitution）必须同时改这里。
// 2026-11-26：基础正文补「精读纪律」三条（先精取 / 计数只用精取面 / 截断摘要可判规模）。
const PromptRev = "rev-20261215-gap-idea-gate" // 2026-12-10：宪法改「遇到障碍才记、0 条是常态」（原「每轮必给3条」= 套话总开关）

// chatPromptVersion — 系统提示**装配**版本（不是正文）：
// 记忆块围栏/系统注、分段拼装顺序这类改动不落在正文常量上，却同样改变模型看到的东西。
//
// ★ 与 PromptRev 分开的理由：两者管的面不同（正文 vs 装配形态），
// 但任一变化都必须让冻结提示作废重建 —— 键里两段都带，改哪边都重建。
// ★ 向后兼容（不需要迁移/清库）：版本一变 ⇒ 键变 ⇒ 老会话已冻结的键（段数更少/值更旧）
// 匹配不上 ⇒ 下一轮自动重建并写回新键；老行只是「不再被认」，不会被读取成新键。
const chatPromptVersion = "20261107a"

// promptFreezeKeyWith — 冻结键的纯函数形态（版本作入参 ⇒ 可单测「版本变则键变」）。
// ★ 2026-11-23/24：工具面指纹也在这里拼 —— 两个入口必须同源，
// 否则「按版本算的键」与「实际冻结键」会漂开（判据当场红，改一次就漏一次）。
func promptFreezeKeyWith(model, fmtTag, ver string) string {
	return model + "|" + fmtTag + "|" + PromptRev + "|" + ver + "|tf:" + toolFaceTag()
}

// promptFreezeKey — 冻结键：模型 + 工具调用格式 + 提示正文版本 + 提示装配版本 + **工具面指纹**。
// 任一变化都必须重建（模型切换 / edge-node 换模板 / 本版注入工作流宪法 / 本版记忆块围栏 / 工具面增减）。
//
// ★ GAP-20261124-03（2026-11-24 实测）：<tools> 段是**冻结在提示里**的。工具面一增长
// （如新增 chat_dispatch），老会话仍复用旧提示 ⇒ 模型按旧 <tools> 判断"没有这个工具"，
// 转去瞎猜 CLI 命令，烧满单轮 240s 墙钟后超时（现场：3 轮 0 工具调用 1805 字全是猜；
// 同一提示下新建会话一次就派成功）。⇒ 工具面指纹必须进冻结键，否则**每加一个工具，
// 所有老对话静默降级成"瞎猜"**（不报错、不提示，只是变慢变笨）。
func promptFreezeKey(model, fmtTag string) string {
	return promptFreezeKeyWith(model, fmtTag, chatPromptVersion)
}

// toolFaceTag — 当前工具面（名 + 描述 + 参数 schema）的 sha256 前 12 位。
//
// 为什么用"名+描述"而不是只算名字：描述改了同样会改变模型行为（它按描述决定用不用），
// 而描述改动同样需要重建提示。
//
// 进程内算一次后缓存：工具面在启动注册完后就不再变（RegisterChatExtraTools 只在启动跑）。
var toolFaceTagOnce sync.Once
var toolFaceTagVal string

func toolFaceTag() string {
	toolFaceTagOnce.Do(func() {
		b, err := json.Marshal(BuildToolsParam())
		if err != nil {
			// 序列化失败 ⇒ 用固定串（绝不复用旧提示：宁可每轮重建，也不让模型看不见工具）
			toolFaceTagVal = "unmarshalable"
			return
		}
		sum := sha256.Sum256(b)
		toolFaceTagVal = hex.EncodeToString(sum[:])[:12]
	})
	return toolFaceTagVal
}

// SessionSystemPrompt — 取会话系统提示：首次构建即落库，同会话后续轮原样复用（字节稳定）
// model 变化 → 自动重建（并把新提示写回）。
func (s *ChatStore) SessionSystemPrompt(sessionID, base, model string, rt *ToolRuntime) string {
	// ★ 格式档案（2026-11-04）：工具调用格式的事实源是引擎的 chat template，
	// 而模板可以按机器不同（edge-node 挂外部模板教 JSON，Mr2109 用 GGUF 自带模板）
	// ⇒ 每个会话按它钉的机器定 format，且**格式变了必须重建冻结提示词**，
	// 否则老会话会一直用旧格式的提示词（表现就是「改了没生效」）。
	fmtTag := ""
	if sessionID != "" {
		if se, err := s.GetSession(sessionID); err == nil {
			fmtTag = ToolFormatForMachine(se.Machine)
			if rt != nil {
				rt.ToolFormat = fmtTag
			}
		}
	}
	if sessionID != "" {
		if p, _, m := s.frozenPrompt(sessionID); p != "" && m == promptFreezeKey(model, fmtTag) {
			return p
		}
	}
	p := BuildTieredSystemPrompt(base, model, sessionID, rt)
	if sessionID != "" {
		if err := s.saveFrozenPrompt(sessionID, p, promptFreezeKey(model, fmtTag)); err != nil {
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
		if p, _, m := s.frozenPrompt(sessionID); p != "" && m == promptFreezeKey(model, "") && !strings.Contains(p, "<tools>") {
			return p
		}
	}
	p := BuildTieredSystemPromptNoTools(base, model, sessionID)
	if sessionID != "" {
		if err := s.saveFrozenPrompt(sessionID, p, promptFreezeKey(model, "")); err != nil {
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
