// chat_tools.go — v2.5.7 对话轻量工具循环（C4b——决策定稿: 对话可用任何工具/skill/mcp）
// 复用 agent 工具链（DefaultTools + ExecContext.ExecuteTool——不重复造轮子）
// 流程: 调网关(chat 格式+tools) → 响应含 tool_calls → 执行 → tool 结果追加 → 再调 → 循环（最多 3 轮）
// 注意: 会话存储里 tool 消息落库（tool_calls JSON + tool_name）——C5 前端展示工具调用

package chat

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/ffp"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"github.com/Mr2109/zerg-swarm/core/internal/toolobs"
)

// 工具循环上限（防失控——对话是交流——不是任务）
// MaxToolRounds — 工具循环最大轮数（P4-37 3→10——多步任务需多轮工具——Hermes agent loop 无硬上限）
//
// ★ GAP-20261018-23：这个 10 是**默认值**，不是上限。实测节奏是「一轮一条命令」
// （code find / code show / dev proposal new / dev edit 各占一轮），一条标准修复链要 7-8 轮 ⇒
// 10 轮装不下「看清问题 → 立提案 → 落补丁 → 跑验证」。运维可用 `ZERG_MAX_ROUNDS=<正整数>`
// 调整本机预算（解析点：loopcore.ResolveRoundBudget；不设 ⇒ 与改前逐字同）。
//
// ★ 2026-10-19（Mr2109 拍板）：默认 10 → 20。理由是实测数据 —— 本地卵做门73 面④ 时，
// 10 轮里被「区间写法」死循环吃掉 3 轮、提案与落件各占 1 轮，到验证那步正好撞墙，
// 交出「已完成的步 > 0」的降级结果（一个字没改）。上下文那头是 1M、根本没成为瓶颈，
// 轮次才是真瓶颈 ⇒ 抬到 20，让一条标准链能跑完还有余量。
// 2026-11-04（Mr2109 拍「工具轮次无限制 + 增加无进展判据」）：
// 0 = 不设上限 —— 上限交给「无进展判据」（连续 N 轮没有新事实即收尾）与墙钟。
const MaxToolRounds = 0

// ChatToolsWorkDir — 对话工具工作目录（唯一常量——2026-09-05 统一: 非流式 /tmp/zerg-chat/tools
// 与流式项目根曾分叉致路径行为不一致——两条循环路径共用此值）
var ChatToolsWorkDir = statepath.WorkspaceRoot()

// ToolTrace — 工具调用记录（落库展示）
type ToolTrace struct {
	Round    int    `json:"round"`
	CallID   string `json:"call_id"`
	Name     string `json:"name"`
	Args     string `json:"args"`
	Result   string `json:"result"`
	Error    string `json:"error,omitempty"`
	Duration string `json:"duration,omitempty"`
	// ExitCode 工具真退码；无来源时恒 0（ToolCallResult 未捕获进程退出码，chat_handlers.go:1956 据此回读）。
	ExitCode int `json:"exit_code,omitempty"`
}

// chatToolCall — chat 格式工具调用（llama-server 响应）
type chatToolCall struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Index —— 流式分片的分组键（llama-server 会给；老服务端不给 ⇒ nil，按到达顺序各成一条）。
	Index    *int `json:"index"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// toolNameListOf — tools 参数 → 工具名列表（LoopGuard 引导用——chat 包内版——api 包 toolNameList 同构）
func toolNameListOf(tools []map[string]any) []string {
	var names []string
	for _, t := range tools {
		if fn, ok := t["function"].(map[string]any); ok {
			if nm, ok := fn["name"].(string); ok {
				names = append(names, nm)
			}
		}
	}
	return names
}

// truncateArgs — 截断工具结果（对话展示——防巨型输出）
func truncateArgs(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + fmt.Sprintf("…（共 %d 字符——已截断）", len(s))
}

// ChatToolDef — 对话工具面的一项定义（名称/描述/参数 schema）
type ChatToolDef struct {
	Name     string
	Desc     string
	Props    map[string]any
	Required []string
}

// ChatFaceToolDefs — 对话工具面（发给模型的 tools）的**唯一真源**。
//
// ★ 2026-11-04 拍板：对话工具面 = [zerg, doc_search]（doc_search 既有实现也有执行器，
// 锁成单工具反而不符现状）。★ 2026-11-08 增 [write_file, patch_file] —— 结构化写，参数即结构
// （写意图不再被迫序列化进命令串；闸仍是 internal/write 那一套）。口径 = HermesToolDefs 定义表
// ∩ 未撤下（chatPromptHidden）。
// BuildToolsParam（chat 格式 tools 参数）· BuildHermesToolPrompt（<tools> 段）·
// hermesToolNames（权威段文案）**全部从这里取** —— ✗ 别在任何一处再手抄清单
// （两份清单必然分家：GAP-20261101-01 实测 <tools> 列着 doc_search、权威段却写「只有 zerg」）。
func ChatFaceToolDefs() []ChatToolDef {
	all := HermesToolDefs()
	out := make([]ChatToolDef, 0, len(all))
	for _, d := range all {
		if chatPromptHidden(d.Name) {
			continue
		}
		out = append(out, d)
	}
	// ★ 2026-11-24 Mr2109 拍板：工具面 **7 → 8 件**，加 `chat_dispatch`（脑派发子对话）。
	//
	// 为什么值得破"恰 7 件"这条契约：派发是**脑的本职**（子对话只能由它派，I2），
	// 不是"绕过虫族命令去干杂活"。它不写文件，只建 kind=sub 会话；能不能派由执行侧
	// （api.SetDispatchHook）判：只认 kind=main、每 main ≤3 路、parent 必须指向该 main。
	//
	// 工具面对所有对话可见、执行侧按会话种类拦 —— 与 read_only 的分层同款（可见 ≠ 可执行）。
	out = append(out, ChatDispatchToolDefs()...)
	return out
}

// BuildToolsParam — 组装 chat 格式 tools 参数（P4-42: 只出 L0 常驻 + deferred 由 tool_search 发现注入）
//
// ★ GAP-20261017-09（2026-10-17 用户口径「虫族对话 基于虫族 CLI 干活，只能使用虫族命令」）：
// bash/read/write/edit/glob/grep/ls、引导器 tool_search/kb_search，以及二次收窄的
// web_search/web_fetch/skill_load/zerg_overview **一律不再出**（见 chatForbiddenTools /
// chatForbiddenTools / chatPromptExcluded）。★ 2026-11-04 起本函数不再现读 agent.AllTools()：真源与 <tools> 段
// 是同一份 ChatFaceToolDefs()（＝ [zerg, doc_search, write_file, patch_file]），✗ 别再各算一套。
func BuildToolsParam() []map[string]any {
	defs := ChatFaceToolDefs()
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        d.Name,
				"description": d.Desc,
				"parameters": map[string]any{
					"type":       "object",
					"properties": d.Props,
					"required":   d.Required,
				},
			},
		})
	}
	return out
}

// BuildToolSearchParam — tool_search 工具定义（P4-42 deferred 入口）
func BuildToolSearchParam() map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "tool_search",
			"description": "搜索发现更多工具（按需加载）。当前工具列表没有合适工具时用——如 查系统状态搜\"系统\"/system、查影音搜\"剪辑\"/video、查音乐搜\"音乐\"/music、查效率搜\"计算\"/calc。发现后直接用工具名调用。",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "搜索词（中文或英文——如 系统/system、剪辑/video、音乐/music、知识库/knowledge）"},
				},
				"required": []string{"query"},
			},
		},
	}
}

// BuildHermesToolPrompt — P4-46/47 Hermes 工具指令（治本: 不带 tools 字段——模板 XML 分支不渲染）
// Hermes Function Calling 官方标准（NousResearch）: 工具定义 <tools> + OpenAI JSON schema——模型输出 <tool_call> JSON
// Qwen 官方: Hermes-style tool use 最大化函数调用性能（模型训练过该变体）
// 工具调用轮温度 0.0（P4-47——采样方差破坏 tool_call 内 JSON）
//
// ★ GAP-20261017-09（2026-10-17 用户口径「虫族对话 基于虫族 CLI 干活，只能使用虫族命令」）：
//
//	<P4-50 渐进式常驻>**停用** —— 渐进模式靠 tool_search 发现工具，而 tool_search 已从对话工具面撤下
//	⇒ rt 保留在签名里只为不改两处调用点，本轮起**不参与渲染**；<tools> 一律出「撤下面过滤后」的全量清单。
func BuildHermesToolPrompt(rt *ToolRuntime) string {
	// ★ 单一真源：与 BuildToolsParam 同一份 ChatFaceToolDefs()（撤下面过滤已在真源里做过）。
	//   ✗ 别在这里另抄一份「可用工具」清单（两份清单必然分家）。
	tools := ChatFaceToolDefs()
	// 转 OpenAI JSON schema（Hermes 标准——<tools> 包 JSON）
	schemas := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		schemas = append(schemas, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Desc,
				"parameters": map[string]any{
					"type":       "object",
					"properties": t.Props,
					"required":   t.Required,
				},
			},
		})
	}
	schemaJSON, _ := json.Marshal(schemas)
	callSchema := `{"properties": {"arguments": {"title": "Arguments", "type": "object"}, "name": {"title": "Name", "type": "string"}}, "required": ["arguments", "name"], "title": "FunctionCall", "type": "object"}`

	var b strings.Builder
	b.WriteString("\n\n# 工具调用（Hermes Function Calling 标准）\n")
	b.WriteString("你是函数调用 AI。以下是可用工具（<tools> 内 JSON schema 定义）:\n")
	b.WriteString("<tools>\n" + string(schemaJSON) + "\n</tools>\n\n")
	// ★ 2026-11-04（Mr2109 拍）：本模型的训练格式是 **XML**（<function=…><parameter=…>），
	// 旧提示词却要它在 <tool_call> 里写 JSON —— 两种格式互相拉扯，实测吐出 <tool_call>{"<thinking>"}。
	// 改法：首选教 XML（与训练一致；解析器 chat_infer.go「格式3 纯 XML」已能接），JSON 保留作兼容。
	// ★ 2026-11-04：格式按会话的 runtime 走（空 = xml_function，与改前逐字节一致）。
	// 事实源是引擎的 chat template，不是模型名 —— edge-node 挂外部模板教 JSON，Mr2109 用 GGUF 自带模板。
	jsonTag := rt != nil && rt.ToolFormat == "json_in_tag"
	if jsonTag {
		b.WriteString("每次函数调用输出一个 JSON 对象（函数名+参数）——包在 <tool_call></tool_call> 标签内；多条独立调用 = 写多个 <tool_call> 标签（每个标签内恰好一个 JSON 对象）:\n")
		b.WriteString(callSchema + "\n")
	} else {
		b.WriteString("每次函数调用写成 **XML**（本模型的训练格式）；多条独立调用 = 写多个 <tool_call> 标签（✗ 不要把多条塞进同一个标签）:\n")
		b.WriteString("格式（<function=工具名> ＋ 每个参数一格 <parameter=参数名>值</parameter>）:\n")
	}
	// ★ GAP-20261017-09：示例改成 zerg（旧示例用 read 工具——那个工具已从对话工具面撤下，照抄必被 rc=2 拒执）。
	if jsonTag {
		b.WriteString("\n" + "<tool_call>\n{\"name\": \"zerg\", \"arguments\": {\"command\": \"zerg version\"}}\n</tool_call>\n\n")
	} else {
		b.WriteString("\n" + "<tool_call>\n<function=zerg>\n<parameter=command>zerg version</parameter>\n</function>\n</tool_call>\n\n")
	}
	// 示例必须**真可执行**（Poka-yoke）：旧示例用「工具名/参数名/参数值」占位词，实测被模型照抄成工具名
	// ⇒ 调用必然失败 ⇒ 反复重试空转（2026-09-17 观测三条 err 行的 name 就是字面量「工具名」）。
	if jsonTag {
		b.WriteString("（兼容 XML 形态 <tool_call><function=zerg><parameter=command>zerg version</parameter></function></tool_call>，" +
			"但**本机模板教 JSON ⇒ 首选上面的 JSON 形态**。）\n")
	} else {
		b.WriteString("（兼容 JSON 形态 " + callSchema + "，但**首选 XML**。）\n")
	}
	b.WriteString("【注意】上面是**示例**：把工具名与参数换成你真正要调用的内容，不要照抄示例里的值。\n")
	b.WriteString("工具结果会以 <tool_response> 标签回传。\n")
	b.WriteString(ffp.Conventions + "\n")
	// ★ GAP-20261017-09：权威面（这一段是「以 BuildToolsParam 为准」的口径——
	//   基础系统提示里若有旧工具清单，一律由这段覆盖，✗ 不另抄一份清单）。
	b.WriteString(zergOnlyPromptSection())
	b.WriteString("调用工具时不要解释——直接输出 <tool_call>。\n")
	return b.String()
}

// hermesToolNames — <tools> 段真正渲染出来的工具名（与 BuildHermesToolPrompt / BuildToolsParam 同一真源）。
//
// ★ 为什么要同一真源：两个面各算一套时，权威段会与 <tools> 分家
// （实测：<tools> 里列着 doc_search，权威段却写「只有 zerg」——同一份提示自打脸）。
// 现在统一读 ChatFaceToolDefs() ⇒ 三处（tools 参数 / <tools> 段 / 权威段）不可能漂。
func hermesToolNames() []string {
	defs := ChatFaceToolDefs()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, d.Name)
	}
	return names
}

// zergOnlyPromptSection — 对话工具面权威段（GAP-20261017-09）。
//
// ★ 工具名清单**现读 hermesToolNames()**（✗ 手写字面量）：与 <tools> 段同一过滤口径 ⇒
// 「提示词里说的工具」与「上面列出的工具」不可能分家。
func zergOnlyPromptSection() string {
	names := hermesToolNames()
	var b strings.Builder
	b.WriteString("\n【对话工具面（权威 · 以此为准）】本对话可用的工具只有上面 <tools> 里这几个：" + strings.Join(names, "、") + "。\n")
	b.WriteString("- ✗ 宿主工具 bash / read / write / edit / glob / grep / ls 不在本对话（调了会被拒执）；" +
		"✗ 旧引导器 web_search / web_fetch / skill_load / zerg_overview / tool_search / kb_search 也不在工具面——别调。" +
		"要做什么一律走上面的 zerg 命令。\n")
	b.WriteString("- **改文件 / 新建文件**：用 write_file（整件写：path + content 原文直传）或 patch_file（改一处：path + old + new，" +
		"多处逐字相同时加 at=<行号>）——参数即结构，✗ 别把内容塞进 `zerg fs write --content` 的命令串里（引号/分号/反引号/换行全靠转义，必翻车）；" +
		"改了代码要验：`zerg code show <件>` 复核落盘字节；要跑闸先 `zerg gate ls`，再 `zerg gate run <闸名>`。\n")
	b.WriteString("- 要看文件 / 查系统 / 跑脚本 / 查账本：一律用 zerg 工具发虫族命令 —— " +
		"**找命令用 zerg help --find <词>**（按说法检索整棵命令树，如 \"zerg help --find 看缺口\"；" +
		"✗ 别整页读 zerg help —— 全树 126 KB，回给你的只有前 8000 字符的残片）、" +
		"zerg help <族名>（已知族看全集）、zerg code show <件>:<行>、zerg code find '<正则>'、" +
		"zerg gap ls、zerg version。\n")
	b.WriteString("- 查项目文档：用 doc_search 工具（query=关键词，scope 可选如 v2.5.9/常青）——" +
		"先看命中的文件+片段，✗ 不许拿记忆冒充文档内容。\n")
	b.WriteString("- 要看技能（skill）：先 zerg skill ls（清单：名字 · 触发描述），再 zerg skill show <名>（正文）——" +
		"skill_load 已撤，这两条是唯一正门。\n")
	b.WriteString("- 搜网：**能联网，但只走虫族命令** —— `zerg web search <查询>`（SearXNG 聚合；退 8 = 搜不了）、" +
		"`zerg web fetch <url>`（抓正文）。✗ 不许拿记忆冒充搜索结果、✗ 不许编链接。\n")
	b.WriteString("- 基础系统提示里若有「主提示只带基础工具（bash/read/…）」「需要其他能力时用 tool_search」" +
		"「遇到不清楚先 kb_search」这类旧描述 —— **一律作废**，以上面这一条为准。\n")
	return b.String()
}

// residentToolDesc — resident 工具描述（chat deferred → agent 工具 → 兜底名）
func residentToolDesc(name string) string {
	if def, ok := ChatExtraToolDefs()[name]; ok {
		if fn, ok2 := def["function"].(map[string]any); ok2 {
			if d, ok3 := fn["description"].(string); ok3 {
				return d
			}
		}
	}
	for _, d := range agent.AllTools() {
		if d.Function.Name == name && d.Function.Description != "" {
			return d.Function.Description
		}
	}
	return name
}

// HermesToolDefs — 工具定义表（名称/描述/参数 schema——Hermes 标准 <tools> 用）
func HermesToolDefs() []ChatToolDef {
	return []ChatToolDef{
		// ★ GAP-20261017-09（2026-10-17 用户口径「虫族对话 基于虫族 CLI 干活，只能使用虫族命令」）：
		//   bash / read / write / edit / glob / grep / ls（＋引导器 tool_search / kb_search）已从**对话工具面撤下**；
		//   web_search / web_fetch / skill_load / zerg_overview 于同日二次收窄一并撤下（chatForbiddenTools）。
		//   这四行仍留在下表，只因注册表（L0ToolNames 真源）本单不动 ⇒ 两张表必须同步（判据 chat_tool_registry_l0_test.go）；
		//   **真发出去的那一面由 chatPromptHidden 过滤** ⇒ 下面四行对模型不可见、调用被执行面拒执。✗ 别以为还能调。
		//   工具名/描述/schema 的**唯一真源**在 chat_tool_zergcmd.go（✗ 别在这里再写一份字面量）。
		// ★ GAP-20261101-08：command ｜ argv 二选一（必填项留给执行面判死，理由见 ChatZergToolParam）。
		{ZergCmdToolName, zergCmdToolDesc, zergCmdToolProps(), []string{}},
		{"web_search", "网络搜索（searxng——query 必填——可选 lang/time_range/domains/fetch_top——不确定先 help）", map[string]any{"query": map[string]any{"type": "string"}, "lang": map[string]any{"type": "string"}, "time_range": map[string]any{"type": "string"}, "domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "fetch_top": map[string]any{"type": "integer"}}, []string{"query"}},
		{"web_fetch", "抓网页内容", map[string]any{"url": map[string]any{"type": "string"}}, []string{"url"}},
		{"skill_load", "加载技能", map[string]any{"name": map[string]any{"type": "string"}}, []string{"name"}},
		// P4-50 虫族系统总览（L0 常驻——模型盲时也要看见——系统任务先调用）
		{"zerg_overview", "虫族系统总览——最新架构/使用/状态/文档（系统任务/改代码/排障先调——无参全景——section=模块 下钻）", map[string]any{"section": map[string]any{"type": "string"}}, []string{}},
		// P5-01 项目文档检索（v2.5.8——查文档先 doc_search——命中片段不全文读）
		{"doc_search", "项目文档检索——关键词→docs 命中文件+片段（当前版优先——query 必填——scope 可选限定如 v2.5.9/常青——查文档先调本工具不 open 全文）", map[string]any{"query": map[string]any{"type": "string", "description": "关键词（空格分词——AND）"}, "scope": map[string]any{"type": "string", "description": "限定范围——如 v2.5.9/常青（默认全部）"}}, []string{"query"}},
		// ★ 2026-11-08 结构化写工具（参数即结构 · 后端直连 internal/write）。
		//   为什么破「只能跑虫族命令」这条口径：写意图此前只能塞进命令串/argv（--content "<JSON>"），
		//   六条转义缺陷全出在这儿。⇒ 这两门是**受控例外**：不经 shell、不经命令串，
		//   允许根/系统目录/身份判据与 `zerg fs write` 共用同一套内核闸（见 chat_tool_fswrite.go）。
		//   L0 常驻：写文件是核心能力——要用时才发现，模型就会回到拼命令串那条老路。
		ChatFsWriteToolDefs()[0], ChatFsWriteToolDefs()[1],
		ChatFsWriteToolDefs()[2], ChatFsWriteToolDefs()[3], ChatFsWriteToolDefs()[4],
		// ★ S8: recall — 注册表已标 L0（chat_tool_registry.go:55），提示词定义表此前缺它。
		recallToolDef(),
	}
}

// ───────────── 2026-11-04 · 行为①：工具调用格式的事实源（se.Machine，✗ 不经 rt 中转） ─────────────

// PromptFormatRuntime — 为提示渲染准备一只**只承载工具调用格式**的运行态。
//
// 为什么需要它（行为① · 实测 chat_20261104_230106_d2bd33）：
//
//	格式的唯一事实源是会话钉的机器（se.Machine ⇒ ToolFormatForMachine：
//	edge-node 挂外部模板教 JSON，Mr2109 用 GGUF 自带模板 ⇒ XML）。
//	但提示构建函数（SessionSystemPrompt → BuildTieredSystemPrompt → BuildHermesToolPrompt）
//	只从 *ToolRuntime 上读格式。而 progRT **只在渐进模式开着时非 nil** ⇒ 渐进关掉时
//	rt 为 nil ⇒ BuildHermesToolPrompt 走 XML 分支 ⇒ 该会话 prompt_model 明明标着
//	`…|json_in_tag`，冻结提示里却是「每次函数调用写成 **XML**」（错配的完整机制）。
//
// 本函数把「机器推出的格式」装进一只一次性载体交给提示构建：
//
//	· 取值**只**来自 machine —— rt 不是格式真源，它只在非 nil 时提供**对照**；
//	· rt 里已有不同格式 ⇒ 以 machine 为准并告警（照旧写日志面，便于盘出历史错配）；
//	· 不改写调用方的 rt（渐进状态/常驻/隐藏一字不动）· 不进 store · 不挂 hooks。
func PromptFormatRuntime(rt *ToolRuntime, machine, sessionID string) *ToolRuntime {
	format := ToolFormatForMachine(machine)
	if rt != nil && rt.ToolFormat != "" && rt.ToolFormat != format {
		log.Printf("⚠️ 会话 %s 的工具调用格式与机器不一致：runtime=%q · machine=%q 推出 %q ⇒ 以机器为准",
			sessionID, rt.ToolFormat, machine, format)
	}
	return &ToolRuntime{ToolFormat: format}
}

// ───────────── 2026-11-04 · 行为③：撤面必撤执（执行面 fail-closed 补集） ─────────────

// chatExecWithdrawnTools — 「提示面已撤下、执行器仍在」的工具（行为③）。
//
// 为什么不并入 chatForbiddenTools：那是 chat_tool_zergcmd.go 的禁制列表（本单硬约束禁动）。
// 语义与它**完全相同** —— 执行入口先拒执（rc=2），执行器一律不进入；
// 执行器代码**保留**（暂不删，留给以后开放：tool_search 是 deferred 工具总入口、
// kb_search 是知识库直查，两扇面都还没定去留）。
//
// 与 chatPromptExcluded 的关系：后者管「提示面不出现」，本集合管「执行面不执行」——
// 撤面（提示/工具清单）与撤执（执行）是两件事，只有两边都在才叫 fail-closed。
var chatExecWithdrawnTools = map[string]bool{
	"tool_search": true,
	"kb_search":   true,
}

// ChatToolExecForbidden — 执行面撤下判据：硬禁集 ∪「撤面未撤执」补集。
func ChatToolExecForbidden(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return ChatToolForbidden(n) || chatExecWithdrawnTools[n]
}

// ChatExecGuardFace — 执行入口闸（含「撤面未撤执」补集）。
//
// 调用次序与 ChatExecGuard 一致：拒执**先于**任何分发/执行器；文案复用同一句
// （chatZergOnlyRefusal —— ✗ 不另写一份，否则提示面与执行面又会两套说法）。
// 返回值：nil = 放行；非 nil = 已拒执（模型侧看到的就是 rc=2 那条回执）。
func ChatExecGuardFace(session, name string, args map[string]any) error {
	if err := ChatExecGuard(session, name, args); err != nil {
		return err
	}
	if !chatExecWithdrawnTools[strings.ToLower(strings.TrimSpace(name))] {
		return nil
	}
	agent.ObserveToolDeny(session, name, toolobs.ReasonToolHidden, args)
	return fmt.Errorf("%s", chatZergOnlyRefusal(name))
}
