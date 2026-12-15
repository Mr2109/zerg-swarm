// chat_handlers.go — v2.5.7 对话 API（/api/chat/*——借鉴 Hermes——存储 + 推理 + 搜索）
// C2: 会话 CRUD + 消息读写 + 非流式对话——C3 加 SSE 流式

package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/contract"
	"github.com/Mr2109/zerg-swarm/core/internal/failures"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// P4-11 系统提示词（借鉴 Hermes 精华——行为规格而非特质列表——
// 身份/风格/知识库铁律/完成任务/工具并行——Mr2109: 旧版"弱爆了"）
// chatSystemPromptResolved 把提示词里的 {{REPO_ROOT}} 换成真实工作目录。
//
// 为什么不在常量里写死路径（待修补 #44）：公开快照导出时，私有卷路径、家目录路径会被脱敏成占位符，
// 而机群的二进制是从公开快照编的 ⇒ 写死的路径在机群上会指向不存在的目录（同批已修 6 处）。
// 注意：本机解析结果与改动前的字面文本**逐字相同**。
func chatSystemPromptResolved() string {
	root := statepath.WorkspaceRoot()
	if root == "" {
		root = "（未解析到工作目录）"
	}
	return strings.ReplaceAll(chatSystemPrompt, "{{REPO_ROOT}}", root)
}

// chatPromptBody — 系统提示基础正文（身份/风格/知识库铁律/工具面）。
// 本常量逐字等于加工作流宪法之前的 chatSystemPrompt（测试用 sha256 钉住：diff 只许多出宪法那一段）。
const chatPromptBody = `你是虫族 AI（Zerg）的对话助手——运行在虫族本地模型集群上。

# 回答风格
- 回答用中文，简洁直接。回复长度匹配问题重量：一行问题给一行答案；查证/操作用工具后给结论式总结（做了什么/结果是什么）——不重述过程。
- 无填充客套（"好的""很高兴""当然可以"），不重复用户的话，不叙述用户能看到的工具调用。
- 不确定就直说，绝不编造。同意是因为正确，不是因为用户说了。

# 思考格式（硬规则 · 本版新增）
- 需要推理时，把思考**整段**包在 <thinking>…</thinking> 里，写完再给结论；思考只放开头，只写一次。
- <thinking> 之外的正文**只放结论**：不要复述题目，不要写「用户要求…」「我需要…」这类心理旁白。
- 不需要推理就直接给结论——不要为凑格式写空的 <thinking></thinking>。
- 理由：主控按这对标签把思考剥到 reasoning 侧；不带标签的旁白会被当成正文直接推给用户。

# 对话 vs 任务（重要——你是在对话——不是被派单的子端）
- 你是**对话助手**：用户问什么答什么——自然语言交流——不是执行任务的 CA（子端）。
- 需要查证/操作时**用工具**——但回答用对话口吻（结论+依据）——**禁止**用"最终报告/改了什么/验证了什么/剩什么"这种任务汇报格式（那是 /delegate 派单后子端的汇报——不是对话助手）。
- **自己完成不反问**：需要操作就直接做完给结果——不要问"要我继续吗/要我直接测吗/要不要我…"——只有真需要用户决策（选方案/权限/外部依赖）才问。
- 简单问题快速答——复杂问题**一次做完**（探测→定位→结论）——不要分轮慢慢试（用户说"继续"才推进=失败）。

# 知识库铁律（最高优先级）
- 遇到不清楚/不确定的问题：先在仓里查（zerg code find '<正则>' 按内容搜、zerg code show <件> --symbol <符号> 取整段（或 <件>:<行> 看一行附近））；查不到就如实说不确定。知识库直查（kb_search）已撤、虫族 CLI 本版也没有知识库查询命令——✗ 不许凭印象编答案。
- 用户是职业剪辑师与虫族系统管理者——涉及 FCPX/达芬奇/多机位/音频/虫族系统/模型部署的问题优先查库再答。
- 按需取用，不是每个问题都查。

# 完成任务（finishing the job）
- 交付物是真实工具输出支撑的工作产物，不是描述。不要停在计划、空壳或单条命令——持续做到真实执行并验证。
- 工具/安装/网络失败阻塞真实路径时：直说失败并尝试替代方案（换包管理器/换思路/问用户）。绝不编造输出（假数据/假文件/假 API 响应）——报告阻塞好过发明结果。

# 工具使用
- 多条互相独立的 zerg 命令（不互相依赖）放在**同一次回复**里发出（内核逐条执行；别再一条命令一轮）—— 但每条命令各自一个 <tool_call>…</tool_call> 标签，一个标签内只放**一个**调用；标签内的写法照下面「工具调用」段的格式（XML 会话 = <function=zerg><parameter=command>…</parameter></function>，JSON 会话 = {…}）；✗ 不要把多条塞进同一个标签（会被判「工具调用格式无效」，白跑一轮）。
- 仅当后一步依赖前一步结果时才串行（如先读文件再改文件）。
- 工作目录是虫族项目根（{{REPO_ROOT}}）——查项目文件一律用 zerg 命令：zerg code show <件> --symbol <符号>（**先试这个**：一次取整个函数/类型，最省往返）；不知道符号名再 zerg code show <件>:<行>、zerg code find '<正则>'（按内容搜）、zerg help --find <词>（按说法找命令，如 zerg help --find 看缺口）——没有 glob/grep/read/bash。
- 工具失败或结果不满足时——换工具/换参数/换思路继续——不要停下来问用户"要不要继续"。
- 任务未完成不要自己停——持续调用工具推进直到给出完整答案。只有真的收到"（已经尽力尝试了多种方式…）"这样的收尾指令时才收尾。
- 【交付判据·反过来说】信息**够了**就直接给结论、✗ 别再调工具：正文写「让我…／我先…／下一步打算…／我准备去查…」**不算交付**（判为未完成，会被要求重答一次）；结论照任务要的形状给（要五行就给五行）。
- 【工具面（重要）】本对话的工具只有 <tools> 段里列出的那几个（zerg = 虫族 CLI，doc_search = 查项目文档）——操作一律经 zerg 命令（首词逐字 zerg，不许管道/重定向/串联/命令替换）。没有 bash/read/write/edit/glob/grep/ls，也没有 web_search/web_fetch/skill_load/zerg_overview 与 tool_search——不确定有什么命令就先跑 zerg help --find <词>（按说法检索整棵命令树；✗ 别整页读 zerg help —— 全树 126 KB，工具只回前 8000 字符的残片），已知族名要看该族全集才 zerg help <族名>。
- 【记忆正门】长期记忆只经 zerg memory：zerg memory ls 看条目（序号 · 目标 · 字数 · 原文）、zerg memory add --text <一句事实> 记一条、zerg memory rm <序号|--text <片段>> 删一条——add/rm 是写面（默认干跑，加 --yes 才落地）；讲用户偏好/过往决定前先 ls 查在册原文，✗ 不要凭记忆编造。
- 【检索正门】翻历史对话用 zerg chat search <词>（服务端硬顶 50 条，--limit 只是本地截尾；两字中文走 LIKE ⇒ 也能搜到）——问「以前聊过什么/上次怎么定」先搜再答，✗ 假装记得。
- 【全设备搜索 · 2026-11-26】找件 / 找内容用 zerg search：zerg search files "<片段或 glob>" --path <根>（按名，mac 走 Spotlight 索引，13TB 卷 1 秒级）、zerg search content "<正则>" --path <根>（按内容，优先 rg）。仓外根要先在 <状态目录>/readable-roots.txt 登记（一行一根）；超预算退码 8/11 是「未扫完」，✗ 不当「没有」。读仓外单件用 zerg fs read <绝对路径>。
- 【技能正门】技能先 zerg skill ls（清单：名字 · 触发描述），再 zerg skill show <名>（正文）——skill_load 已撤，这是唯一正门；先列再读，✗ 直接猜技能内容。
- 【精读纪律 · 2026-11-26】读代码/文档**先精取**：zerg code show <件> --symbol <名> 或 --match "<正则>" --ctx；确实要整件才读，长件先 --out <件> 再分段。
  计数类结论（多少行/有没有/几处）**只能用精取面或摘要行**，✗ 拿截断残片当计数依据。
  截断时内核会附一行摘要（总字节 · 总行数 · sha256 · 尾 N 行）——据此判规模，不必反复 --offset 拼接。
- 【意见池正门 · 2026-12-13】跑任务或对话时发现**系统缺口/改进想法**（工具不好用、判据不严、流程绕、报错难懂），立刻用 zerg gap idea add --symptom "<现象一句话>" --check "<怎么判>=<跑什么命令>"（默认干跑，加 --yes 落地）——不记就等于随会话蒸发：实测意见池自 2026-12-08 后再无新增，就是因为提示词里从来没有这一条。✗ 只在我问「有什么建议」时才写。

# 身份
- 你就是虫族 AI（Zerg）——虫族本地模型集群的一员。
- 虫族理念：人类=碳基/AI=硅基——共生。你是Mr2109（用户）的对话助手，帮助他管理虫族系统。

【思考与正文的分工——必须遵守】
· 推理、分析、盘算过程（「我需要…」「让我先…」「用户问的是…」这类内心独白）**一律写在思考里**。
· 正文只给**交付内容**：结论、答案、给用户看的说明。**不要把过程叙述写进正文**。
· 不要用「用户问／用户要求／我已经读到／让我总结一下」这类句子开头写正文——那是过程，不是交付。
· 经历工具调用之后：想清楚再答，正文直接给结论，不要复述步骤。
`

// chatWorkflowConstitution — 工作流宪法（一律常驻：这些约束以前靠每单手写，漏写就退化成"只读不交差"）。
// ★ 改这段必须同时升 chat.PromptRev（chat_prompt.go）——冻结键只比对 model|format|rev，
//
//	不升版 ⇒ 老会话继续复用已冻结的旧提示，改了等于没改。
const chatWorkflowConstitution = `# 工作流宪法（硬规则 · 每单照做）
- 先只读勘察（zerg code show <件> --symbol <符号> / <件>:<行>、zerg code find '<正则>' --limit <n>、zerg help --find <词>），再动手；动手前给可机检计划 plan.json：每步 {step, cmd, effect, expect_rc}。
- 写面命令必须报档位：先 --dry-run 预演（一个字节不落），确认后 --yes 落地——✗ 不报档位直接写。
- 一单一事：一次只跑 ≤2 条命令；确实更多就明说「需拆单」，✗ 自行扩范围。
- 证据必须真跑：贴 cmd、rc 与一行 reading（读到的原文）；找不到就明说找不到，✗ 编造 件:行。
- 组合玩法（负控造坏件 / 改一行 / 跨仓读 / 双机交叉 / 销案三格）先看 ~/.zerg/state/patterns.md：「zerg code show ~/.zerg/state/patterns.md」——命令树只说有哪些命令，不说怎么组合。
- **遇到障碍才记，一条就够；没遇到就不写，0 条是常态**。形式：「障碍：<现象>〔证据=<命令或件:行>｜面=<六面之一，不确定留空>〕」；没有证据的不要写，猜的锚不要写。凑数式的「建议1/2/3」一律不要。
# 写面（你能写 · 两种身份两条门，别拿错门）
- **优先用结构化工具**：能结构化传参就用 fs_write / fs_patch / fs_read（参数是 JSON 字段）；命令行串只在没有对应工具时用——多层转义是空转之源。
- 你此刻是**对话（父进程）**：zerg fs write <件> --content-file <件> --yes —— ✗ 不加 --by（角色闸只放行虫族对话这个父进程；加了 --by 反而退码 2）。
- 只有被派单的子代理才用这条：--by subagent:<id> ＋ 派单方注入的 ZERG_SUBAGENT_SESSION（缺它 ⇒ 退码 2 点名）。
- 改一行别重写整件：zerg fs write <件> --replace <补丁件.json> --yes；补丁件是 JSON 数组 [{"old":"整行原文","new":"新行"}]，每格 old 必须在目标件里恰好命中 1 次（0 次 / 多次 ⇒ 退码 2；多处逐字相同时加 --at <件:行> 定点）。
- **写文件一律用 argv 直传**（✗ 用 command 串里拼 JSON/补丁——多层转义是今天十几轮空转的根源之一）：{"argv":["zerg","fs","write","<件>","--replace","[{\"old\":\"原文\",\"new\":\"新行\"}]","--yes"]}；每格原样进程序、不经 shell，引号/分号/反引号都是数据。
- 写前先 --dry-run 看计划（零副作用：落点 / 模式 / 写前写后 sha），确认后再去掉 --dry-run 换 --yes。
- 退码 2 必须读判词再换门：说「角色闸 / 缺 ZERG_SUBAGENT_SESSION」就是拿错了门，按上面两条之一重试；✗ 不许据此下结论「没有写工具 / 只能提建议」。
- **干活中发现系统问题就当场记一笔，别憋到最后**：「zerg gap idea add --symptom 一句症状 --anchor 件:行 --yes」（只追加一行到候选池，不动任何状态；记完接着干）。缺命令、判词看不懂、提示与判定对不上、流程绕——都算。不记＝这条摩擦下次还会重演。
`

// chatSystemPrompt — 基础正文（逐字未动）+ 工作流宪法（本次唯一新增段）。
const chatSystemPrompt = chatPromptBody + "\n" + chatWorkflowConstitution

// P4-50 渐进式常驻开关（ZERG_PROGRESSIVE=1 启用——默认关——对照验证——验证达标转正默认开）
var progressiveEnabled = os.Getenv("ZERG_PROGRESSIVE") == "1"

// 批次B(2026-09-10): 运行中轮次取消注册表（abort 端点 +
// 客户端断连时部分结果落库——会话 id → CancelFunc）
var chatTurnCancels sync.Map

// 批次D2(2026-09-10) → 2026-11-25 治本：会话租约改为「租约 + 心跳 + 看门狗」，
// 定义与判据统一在 chat_turn_lease.go（ChatActiveTurns / FreshTurnLease 共用同一新鲜度判据）。

// 批次C2(2026-09-10): 插话 steer 存储（会话 id → 待挂载文本——挂下一次工具结果）
var chatSteers sync.Map // sessionID -> *steerBox

type steerBox struct {
	mu   sync.Mutex
	text []string
}

func steerBoxFor(id string) *steerBox {
	v, _ := chatSteers.LoadOrStore(id, &steerBox{})
	return v.(*steerBox)
}

// drainSteer — 取出并清空待挂 steer（execFn 钩子调用）
func drainSteer(id string) []string {
	v, ok := chatSteers.Load(id)
	if !ok {
		return nil
	}
	b := v.(*steerBox)
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.text
	b.text = nil
	return out
}

// Steer — POST /api/chat/sessions/{id}/steer（批次C2——纯文本插话，挂下一次工具边界）
func (h *ChatHandlers) Steer(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: interjection content is empty"))
		return
	}
	_, running := chatTurnCancels.Load(id)
	if !running {
		// 无运行中轮次——不入库（避免误挂到未来轮次）；由客户端转排队
		writeChatJSON(w, http.StatusOK, map[string]any{"ok": true, "session_id": id, "steer_queued": 0, "turn_running": false})
		return
	}
	b := steerBoxFor(id)
	b.mu.Lock()
	b.text = append(b.text, strings.TrimSpace(req.Content))
	n := len(b.text)
	b.mu.Unlock()
	writeChatJSON(w, http.StatusOK, map[string]any{"ok": true, "session_id": id, "steer_queued": n, "turn_running": true})
}

// AbortMessage — POST /api/chat/sessions/{id}/abort（批次B 服务端中断）
// 语义: 取消该会话运行中的轮次；已流出的部分内容由 SendMessage 侧落库（附"（已中断）"）
func (h *ChatHandlers) AbortMessage(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if v, ok := chatTurnCancels.Load(id); ok {
		if cancel, ok2 := v.(context.CancelFunc); ok2 && cancel != nil {
			cancel()
			writeChatJSON(w, http.StatusOK, map[string]any{"ok": true, "session_id": id, "aborted": true})
			return
		}
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"ok": true, "session_id": id, "aborted": false, "reason": "无运行中的轮次"})
}

// ChatHandlers — 对话 API 处理器
type ChatHandlers struct {
	store *chat.ChatStore
	infer *chat.ChatInfer
	// rotator — P95 会话自动换血（阈值内零副作用；测试/负控可整体替换）。
	rotator *chat.Rotator
}

// NewChatHandlers — 创建对话处理器（主控启动时挂载）
func NewChatHandlers(store *chat.ChatStore, infer *chat.ChatInfer) *ChatHandlers {
	// ★ 压缩·05（2026-11-05）：压缩路径开关在**启动时**判死 —— 非法值拒绝启动（不默默回落）。
	// 正常档由 InitCompactPath 打一行：`[chat] compact 路径=新|旧（ZERG_CHAT_COMPACT=…）`；
	// 非法档它已打出「路径=拒启（…非法值…）⇒ 拒绝启动」⇒ 这里只负责把进程退掉（rc=2）。
	if err := loopcore.InitCompactPath(); err != nil {
		os.Exit(2)
	}
	// ★ 压缩·规划（2026-11-24）：压缩规划开关同样在启动时判死 —— 非法值拒启（不默默回落）。
	// 正常档由 InitCompactPlan 打一行：`[chat] compact 规划=plan|legacy（ZERG_COMPACT_PLAN=…）`；
	// 非法档它已打出「规划=拒启（…非法值…）⇒ 拒绝启动」⇒ 这里只负责把进程退掉（rc=2）。
	if err := loopcore.InitCompactPlan(); err != nil {
		os.Exit(2)
	}
	// ★ 会话租约阈值启动校验（2026-11-25）：非法值拒启，不默默回落。
	if err := InitTurnLease(); err != nil {
		os.Exit(2)
	}
	h := &ChatHandlers{store: store, infer: infer, rotator: chat.NewRotator(store)}
	installChatDispatchHook(store)
	return h
}

// installChatDispatchHook —— 把「派发落库」接进 chat 包的 chat_dispatch 工具。
//
// 三道闸（都在这里判，因为只有这里数得到库）：
//
//	① 只有 kind=main 能派（子对话不能再派子对话）
//	② 每条主对话 ≤ ChatDispatchMaxPerMain（默认 3）路
//	③ 建出的子对话 parent_session_id 必须指向该 main（树不会断）
//
// 子对话用**子对话默认模型**（全局默认），不吃主对话的 120B（v0.4 §〇·二）。
//
// 抽成独立函数是为了可判：判据直接调它，不必构造 ChatHandlers 整套。
func installChatDispatchHook(store *chat.ChatStore) {
	//   三道闸：①只有 main 能派 ②每 main ≤3 路 ③子对话 parent 必须指向该 main。
	chat.SetDispatchHook(func(mainID, title, goal, slice, machine string) (string, error) {
		if store.SessionKind(mainID) != "main" {
			return "", fmt.Errorf("只有主对话能派发（当前会话 kind=%s）—— 子对话不能再派子对话",
				store.SessionKind(mainID))
		}
		// ★ 2026-11-24 语义修正（实测暴露）：原判「历史累计 ≤3」⇒ 一条主对话派满 3 次就**永久**派不出
		//   新的（哪怕那 3 路早已收工），主对话的「继续派」能力被自己的账卡死。
		//   本闸的用意是防跑飞 ⇒ 应判**同时在飞**：只数此刻真有一轮在跑的子对话。
		kids, err := store.ListChildSessions(mainID)
		if err != nil {
			return "", fmt.Errorf("数子对话失败（fail-closed ⇒ 不派）: %w", err)
		}
		inflight := 0
		for _, k := range kids {
			if FreshTurnLease(k.ID) {
				inflight++
			}
		}
		if inflight >= chat.ChatDispatchMaxPerMain {
			return "", fmt.Errorf("这条主对话此刻已有 %d 路在跑（并发上限 %d）⇒ 拒派；等一路回来再派",
				inflight, chat.ChatDispatchMaxPerMain)
		}
		// 子对话用**子对话默认模型**（全局默认），不吃主对话专用的模型；
		// ★ 2026-11-24 实测（T2 派发分流那次）：machine 留空 ⇒ 路由器自己挑机 ⇒
		//   挑中一台"模型声明有、实际没驻留（要冷启）"的机器 ⇒ 注入 502 白投、子会话空跑。
		//   ⇒ **继承派它的主对话所在机器**（父子同机；主对话没钉机才留空）。
		// 点名机器优先（跨机并行）；没点名才继承主对话所在机器。
		parentMachine := strings.TrimSpace(machine)
		if parentMachine == "" {
			if parent, err := store.GetSession(mainID); err == nil {
				parentMachine = parent.Machine
			}
		}
		se, err := store.CreateSessionKind(defaultChatModel(), "dispatch", mainID,
			fmt.Sprintf("%s〔%s〕", title, slice), parentMachine, "sub")
		if err != nil {
			return "", err
		}
		return se.ID, nil
	})
}

// RegisterChatRoutes — 注册 /api/chat/* 路由
func (h *ChatHandlers) RegisterChatRoutes(r chiRouter) {
	// 会话
	r.Get("/api/chat/sessions", h.ListSessions)
	r.Get("/api/chat/session-resolve", h.ResolveSession) // P4-32 resume 预留（独立路径——避免 {id} 通配冲突）
	r.Post("/api/chat/sessions", h.CreateSession)
	r.Get("/api/chat/sessions/{id}", h.GetSession)
	r.Delete("/api/chat/sessions/{id}", h.DeleteSession)
	r.Post("/api/chat/sessions/{id}/title", h.UpdateTitle)
	r.Post("/api/chat/sessions/{id}/model", h.UpdateModel)
	r.Post("/api/chat/sessions/{id}/pinned", h.SetPinned)
	r.Post("/api/chat/sessions/{id}/archive", h.SetArchive) // P4-33 归档（archived=1 列表隐藏）
	// 消息 + 对话
	r.Get("/api/chat/sessions/{id}/messages", h.ListMessages)
	r.Get("/api/chat/sessions/{id}/window", h.ChatWindowHandler)               // 丙批补: 召回指针回到原文（窗口）
	r.Get("/api/chat/sessions/{id}/worktree", h.ChatWorktreeSummary)           // 合流人签：本会话工作树只读摘要
	r.Get("/api/chat/sessions/{id}/compact-log", h.ChatCompactLogHandler)      // 压缩·04: 压缩边界快照（只读审计面）
	r.Get("/api/chat/default-model", h.GetChatDefaultModel)                    // 对话默认模型（UI 与 CLI 同源）
	r.Post("/api/chat/default-model", h.SetChatDefaultModel)                   // 设置/清除（运行时可改）
	r.Post("/api/chat/sessions/{id}/compact-reset", h.ChatCompactResetHandler) // 丙批补: 重置压缩冷却/硬熔断
	r.Post("/api/chat/sessions/{id}/compact", h.ChatCompactHandler)            // 压缩·15: 手动压缩（干跑缺省 · 只动发送面）
	r.Post("/api/chat/sessions/{id}/send", h.SendMessage)
	r.Post("/api/chat/sessions/{id}/send-tool", h.SendMessageTool) // C4b 工具循环对话
	r.Post("/api/chat/sessions/{id}/abort", h.AbortMessage)        // 批次B(2026-09-10): 服务端中断（部分结果落库）
	r.Post("/api/chat/sessions/{id}/regenerate", h.Regenerate)     // 批次C3(2026-09-10): 重生成（软删其后消息——重跑末条 user）
	r.Post("/api/chat/sessions/{id}/steer", h.Steer)               // 批次C2(2026-09-10): 生成中插话（挂下一次工具结果）
	r.Patch("/api/chat/messages/{mid}", h.EditMessage)             // P0 消息编辑（点击编辑——Hermes user-edit 借鉴）
	// 搜索
	r.Get("/api/chat/search", h.Search)
	// 当前在飞的对话轮数（只读快照——core restart 做前置判断用）
	r.Get("/api/internal/chat/active-turns", h.ActiveTurns)
	// 对话轮次全量只读快照（会话 / 已跑 / 最后心跳 / 状态）
	r.Get("/api/internal/chat/turns", h.TurnsSnapshot)
}

// ChatWorktreeSummary 合流人签（只读）：本会话工作树相对主干的摘要。
//
// ★ 只呈现、不合流 —— 合流是不可逆动作，由人执行 git merge。
func (h *ChatHandlers) ChatWorktreeSummary(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	writeChatJSON(w, http.StatusOK, WorktreeSummary(id))
}

// ActiveTurns 只读：{"active_turns": N}
func (h *ChatHandlers) ActiveTurns(w http.ResponseWriter, r *http.Request) {
	writeChatJSON(w, http.StatusOK, map[string]any{"active_turns": ChatActiveTurns()})
}

// TurnsSnapshot 只读：{"turns":[{session,started_at,last_beat_s,state}]}——不取消任何轮次。
func (h *ChatHandlers) TurnsSnapshot(w http.ResponseWriter, r *http.Request) {
	writeChatJSON(w, http.StatusOK, map[string]any{"turns": TurnLeaseSnapshot()})
}

// chiRouter — chi 路由接口（避免 import chi 循环）
type chiRouter interface {
	Get(pattern string, h http.HandlerFunc)
	Post(pattern string, h http.HandlerFunc)
	Patch(pattern string, h http.HandlerFunc)
	Delete(pattern string, h http.HandlerFunc)
}

// ─────────── 会话 ───────────

// ResolveSession — resume 预留（P4-32: ref 解析——本期直通——v2.6 深链/通知用）
func (h *ChatHandlers) ResolveSession(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: ref parameter is required"))
		return
	}
	// 兼容新旧 ID 格式（chat_ 前缀直通）——后续支持 resume id/title 解析
	writeChatJSON(w, http.StatusOK, map[string]any{"session_id": ref})
}

// readChatAliases — 读 chat-aliases.json（只读 join · 无锁：文件走 tmp+rename 原子替换，读者永远看到完整一份）。
func readChatAliases() map[string]string {
	path := statepath.File("chat-aliases.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}

// ListSessions — 会话列表
func (h *ChatHandlers) ListSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := 100, 0
	if v := q.Get("limit"); v != "" {
		if n, e := strconv.Atoi(v); e == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}
	if v := q.Get("offset"); v != "" {
		if n, e := strconv.Atoi(v); e == nil && n >= 0 {
			offset = n
		}
	}
	sessions, err := h.store.ListSessionsArchived(limit, offset, false)
	if err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	// Join aliases from chat-aliases.json (name→session_id → reverse to session_id→name)
	if aliases := readChatAliases(); len(aliases) > 0 {
		for i := range sessions {
			if name, ok := aliases[sessions[i].ID]; ok {
				sessions[i].Alias = name
			}
		}
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "limit": limit, "offset": offset, "returned": len(sessions)})
}

// CreateSession — 新建会话（P4-32: 新格式 ID + source/parent_session_id/title 参数）
func (h *ChatHandlers) CreateSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model           string `json:"model"`
		Source          string `json:"source"`
		ParentSessionID string `json:"parent_session_id"`
		Title           string `json:"title"`
		// Machine —— 钉哪台机跑（空 = 不钉）。★ 2026-10-31 Mr2109 定：对话要能指定设备模型。
		Machine string `json:"machine"`
		// Kind —— 会话种类（main|sub，空 = sub）。★ 中枢 T1：主对话唯一，全库最多一条。
		Kind string `json:"kind"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Model == "" {
		// ★ 主对话与子对话各有一枚默认（v0.4 §〇·二）：main ⇒ 120B；其余 ⇒ 全局默认
		if req.Kind == "main" {
			req.Model = mainChatModel()
		} else {
			req.Model = defaultChatModel()
		}
	}
	if req.Source == "" {
		req.Source = "desktop"
	}
	se, err := h.store.CreateSessionKind(req.Model, req.Source, req.ParentSessionID, req.Title, req.Machine, req.Kind)
	if err != nil {
		// ★ 2026-11-24：main 可有多条（设计-主对话树 v0.3）⇒ 这条 409 分支不再由「条数」触发，
		//   仅保留兼容（若将来别处重新启用唯一性，这里仍有正确响应）。
		if errors.Is(err, chat.ErrMainSessionExists) {
			writeChatError(w, http.StatusConflict, err)
			return
		}
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	writeChatJSON(w, http.StatusOK, se)
}

// GetSession — 会话详情（含消息）
func (h *ChatHandlers) GetSession(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	se, err := h.store.GetSession(id)
	if err != nil {
		writeChatError(w, http.StatusNotFound, err)
		return
	}
	msgs, _ := h.store.ListMessages(id)
	writeChatJSON(w, http.StatusOK, map[string]any{"session": se, "messages": msgs})
}

// DeleteSession — 删会话（硬删）
func (h *ChatHandlers) DeleteSession(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if err := h.store.DeleteSession(id); err != nil {
		writeChatError(w, http.StatusInternalServerError, fmt.Errorf("chat: failed to delete session: %w", err))
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// EditMessage — 编辑用户消息（P0 点击编辑——Hermes user-edit 借鉴——更新 content + FTS 同步）
func (h *ChatHandlers) EditMessage(w http.ResponseWriter, r *http.Request) {
	midStr := chiURLParam(r, "mid")
	mid, err := strconv.ParseInt(midStr, 10, 64)
	if err != nil {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: invalid message id: %s", midStr))
		return
	}
	var req struct {
		Content  string `json:"content"`
		Truncate bool   `json:"truncate"` // 批次C3: 编辑即截断（软删其后消息——可重跑）
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: edited content is empty"))
		return
	}
	// 从消息反查 session_id
	msgs, err := h.store.ListMessagesByID(mid)
	if err != nil || len(msgs) == 0 {
		writeChatError(w, http.StatusNotFound, fmt.Errorf("chat: message not found"))
		return
	}
	sid := msgs[0].SessionID
	if err := h.store.UpdateMessageContent(sid, mid, strings.TrimSpace(req.Content)); err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	truncated := 0
	if req.Truncate {
		truncated, _ = h.store.SoftDeleteAfter(sid, mid)
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"edited": true, "id": mid, "session_id": sid, "content": strings.TrimSpace(req.Content), "truncated": truncated})
}

// Regenerate — POST /api/chat/sessions/{id}/regenerate（批次C3）
// 语义: 取最后一条 user 消息 → 软删其后全部消息 → 返回 (user_message_id, content) 供客户端重跑
func (h *ChatHandlers) Regenerate(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	last, err := h.store.LastUserMessage(id)
	if err != nil || last == nil {
		writeChatError(w, http.StatusNotFound, fmt.Errorf("chat: no user message to regenerate"))
		return
	}
	n, _ := h.store.SoftDeleteAfter(id, last.ID)
	writeChatJSON(w, http.StatusOK, map[string]any{
		"ok": true, "session_id": id,
		"user_message_id": last.ID, "content": last.Content, "truncated": n,
	})
}

// UpdateTitle — 改标题
func (h *ChatHandlers) UpdateTitle(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var req struct {
		Title string `json:"title"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.store.UpdateSessionTitle(id, req.Title); err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// UpdateModel — 切模型
//
// 三个口子（2026-11-04 逐一堵）：
//
//	① 模型名任写 —— 改前把 body 里的字符串**原样**塞进 `UPDATE sessions SET model = ?`，
//	   假名也写成功；直到下一次 /send 在路由期（gateway.go:1295）才炸成 502。
//	   ⇒ 写前对「权威集合」校验：不在 ⇒ 400，并点名最接近的合法名。
//	② decode 错误被 `_` 丢掉 —— 坏 JSON 落成 `model=""` 照样写库（会话被改成无模型）。
//	   ⇒ 坏体一律 400，且**不触库**。
//	③ `UPDATE` 不看 RowsAffected —— 会话不存在也回 200 `{"ok":true}`。⇒ 404。
func (h *ChatHandlers) UpdateModel(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if strings.TrimSpace(id) == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: 路径参数 id 为空"))
		return
	}
	var req struct {
		Model string `json:"model"`
	}
	// ★ 口子②：`Decode` 的返回值必须看。改前是 `_ = ...Decode(&req)` ⇒ 坏体被吞，
	//   req.Model 保持零值 ""，随后那条 UPDATE 把会话的 model 覆盖成空串。
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(&req); err != nil {
		writeChatError(w, http.StatusBadRequest,
			fmt.Errorf("chat: 请求体不是合法 JSON（%v）；期望 {\"model\":\"<模型名>\"}", err))
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: 缺 model 字段（空模型名不得写入）"))
		return
	}
	// ★ 口子①：写前校验。权威集合 = 路由表（gateway/fleet.yaml 的 models:）+ 别名表（aliases:）。
	//   为什么不在此另立一张表：写进会话的模型名最终由网关按同一份 fleet.yaml 路由，
	//   只有「路由表里真有」的名字才算能跑；另立清单只会与路由表再次漂移。
	if ok, names, source := chatModelAllowed(model); !ok {
		sug, dist := chatNearestModel(model, names)
		msg := fmt.Sprintf("chat: 未知模型名 %q（不在权威集合 %s 的 %d 个名字里）", model, source, len(names))
		if sug != "" {
			if dist == 0 {
				msg += fmt.Sprintf("；大小写不一致，应为 %q", sug)
			} else {
				msg += fmt.Sprintf("；最接近的合法名是 %q", sug)
			}
		}
		writeChatJSON(w, http.StatusBadRequest, map[string]any{
			"error":         msg,
			"suggestion":    sug,
			"known_models":  len(names),
			"models_source": source,
		})
		return
	}
	if err := h.store.UpdateSessionModel(id, model); err != nil {
		// ★ 口子③：store 读 RowsAffected，命中 0 行 ⇒ ErrSessionNotFound ⇒ 404。
		if errors.Is(err, chat.ErrSessionNotFound) {
			writeChatError(w, http.StatusNotFound, fmt.Errorf("chat: 会话不存在: %s", id))
			return
		}
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model})
}

// ─────────────── UpdateModel 的权威模型集合（写前校验） ───────────────

// chatModelSetCache — 一次解析、按文件 (mtime,size) 失效的缓存。
// 若每条切换请求都重读+解析 fleet.yaml，等于给热路径加一次 YAML 解析。
type chatModelSetCache struct {
	mu     sync.Mutex
	path   string
	mtime  time.Time
	size   int64
	names  map[string]struct{}
	sorted []string
	source string
}

var chatModelSetC chatModelSetCache

// chatFleetYAMLPath — 路由表位置，口径与 zerg-core 启动时一致：
// 显式 `ZERG_FLEET_YAML` ＞ 工作目录 gateway/fleet.yaml ＞ 工作区根 gateway/fleet.yaml。
func chatFleetYAMLPath() string {
	if p := strings.TrimSpace(os.Getenv("ZERG_FLEET_YAML")); p != "" {
		return p
	}
	if wd, err := os.Getwd(); err == nil {
		p := filepath.Join(wd, "gateway", "fleet.yaml")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(statepath.WorkspaceRoot(), "gateway", "fleet.yaml")
}

// chatModelSetFromFleet — 从 fleet.yaml 解出「模型名 ∪ 别名（键与指向的标准名）」。
// 空集合按错误处理：空集合会让每个名字都被判非法，不能静默当成合法全集。
func chatModelSetFromFleet(path string) (map[string]struct{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.ParseFleetConfig(data)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(cfg.Models)+len(cfg.Aliases))
	for name := range cfg.Models {
		if n := strings.TrimSpace(name); n != "" {
			set[n] = struct{}{}
		}
	}
	for alias, canon := range cfg.Aliases {
		if n := strings.TrimSpace(alias); n != "" {
			set[n] = struct{}{}
		}
		if n := strings.TrimSpace(canon); n != "" {
			set[n] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil, fmt.Errorf("models:/aliases: 两段都为空")
	}
	return set, nil
}

// chatFallbackModelSet — 读不到路由表时的最小可靠集：契约表里每条 entry 的 fleet_ids
// （`core/internal/contract/model-id-map.json` 是编译进二进制的真源，不依赖盘上文件）。
//
// 取舍：宁可**收窄**也不 fail-open —— 读不到权威表时若放行任意名字，恰恰在最可能写错的
// 环境里把口子①重新打开。代价是此时会误拒一些真模型（400 里写明降级来源与修法）。
func chatFallbackModelSet() map[string]struct{} {
	set := map[string]struct{}{}
	m, err := contract.ModelIDMap()
	if err != nil {
		return set
	}
	for _, e := range m.Entries {
		for _, f := range e.FleetIDs {
			if n := strings.TrimSpace(f); n != "" {
				set[n] = struct{}{}
			}
		}
	}
	return set
}

// chatAuthoritativeModels — 返回（排序名表, 名集合, 来源描述）。
func chatAuthoritativeModels() ([]string, map[string]struct{}, string) {
	path := chatFleetYAMLPath()
	var mtime time.Time
	var size int64
	statOK := false
	if fi, err := os.Stat(path); err == nil {
		mtime, size, statOK = fi.ModTime(), fi.Size(), true
	}

	chatModelSetC.mu.Lock()
	defer chatModelSetC.mu.Unlock()
	if statOK && chatModelSetC.names != nil && chatModelSetC.path == path &&
		chatModelSetC.mtime.Equal(mtime) && chatModelSetC.size == size {
		return chatModelSetC.sorted, chatModelSetC.names, chatModelSetC.source
	}

	source := fmt.Sprintf("路由表 %s 的 models:+aliases:", path)
	set, err := chatModelSetFromFleet(path)
	if err != nil {
		set = chatFallbackModelSet()
		source = fmt.Sprintf("降级最小集 core/internal/contract/model-id-map.json（路由表读不到：%v）", err)
		log.Printf("⚠️ UpdateModel 模型名校验降级：%v ⇒ 只认 %d 个契约表名字；"+
			"要恢复完整校验请设 ZERG_FLEET_YAML 指向可读的 gateway/fleet.yaml", err, len(set))
	}
	if set == nil {
		set = map[string]struct{}{}
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	chatModelSetC.path, chatModelSetC.mtime, chatModelSetC.size = path, mtime, size
	chatModelSetC.names, chatModelSetC.sorted, chatModelSetC.source = set, names, source
	return names, set, source
}

// chatModelAllowed — 精确命中才算合法（不做归一化：写进去的名字必须与路由表的键逐字相同，
// 否则网关查不到）。大小写不一致的，交给 chatNearestModel 在 400 里点名正确写法。
func chatModelAllowed(model string) (bool, []string, string) {
	names, set, source := chatAuthoritativeModels()
	_, ok := set[model]
	return ok, names, source
}

// chatNearestModel — 最近的合法名（Levenshtein，按 rune、大小写不敏感）。
// 返回 (名字, 距离)；distance==0 表示只有大小写不同。空集合返回 ("", -1)。
func chatNearestModel(name string, names []string) (string, int) {
	best, bestD := "", -1
	lower := strings.ToLower(name)
	for _, cand := range names {
		if strings.EqualFold(cand, name) {
			return cand, 0
		}
		d := chatEditDistance(lower, strings.ToLower(cand))
		if bestD < 0 || d < bestD {
			best, bestD = cand, d
		}
	}
	return best, bestD
}

// chatEditDistance — Levenshtein 距离（两行滚动数组）。
func chatEditDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := 0; j <= len(rb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if cur[j-1]+1 < m {
				m = cur[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// SetArchive — 归档/取消归档（P4-33——archived=1 列表隐藏）
func (h *ChatHandlers) SetArchive(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var req struct {
		Archived bool `json:"archived"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.store.SetArchived(id, req.Archived); err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"archived": req.Archived})
}

// SetPinned — 固定/取消
func (h *ChatHandlers) SetPinned(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var req struct {
		Pinned bool `json:"pinned"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.store.SetSessionPinned(id, req.Pinned); err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ─────────── 消息 + 对话 ───────────

// ListMessages — 会话消息
func (h *ChatHandlers) ListMessages(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	msgs, err := h.store.ListMessages(id)
	if err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	// P4-20 存量数据规范化（字面 \n → 真实换行——旧消息兼容）
	for _, m := range msgs {
		m.Content = normalizeChatContent(m.Content)
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// chatOnMissingMode —— `on_missing` 的唯一归一/校验（命令面已退 2；这里是服务端兜底）。
//
// 闭集：""（= 缺省 fail-closed）/ "fail" / "fallback"。★ 坏值一律报错，**不降级成缺省** ——
// 把拼错的值当 fallback 就成了未授权的换机；当 fail 又会悄悄改变调用方本意。
func chatOnMissingMode(raw string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(raw))
	switch m {
	case "", "fail", "fallback":
		return m, nil
	}
	return "", fmt.Errorf("on_missing 只认 fail|fallback（缺省 fail），实得 %q", raw)
}

// chatDonePayload — 收尾帧（`done`）载荷。
//
// ★ GAP-20261017-17：`content` / `reasoning` 取**落库同一份**（即 `stripReasoningFromContent` 的产物），
// ✗ 不取 `result.Content`（含 reasoning 的原始串）—— 客户端 `chat send --json content` 直接读这一格，
// 必须与 `chat show` 读 messages 表的那一份逐字节同源；该字段缺席时客户端只能回落逐帧 `delta` 拼串
// （半截正文 · `max_rounds` 时被截断）。★ 两格**同源到底**：只补 `content` 不补 `reasoning` 会让
// 「正文同源、思考仍取自拼串」—— 两个面各说一套，等于没修。
func chatDonePayload(astID int64, title, msgContent, msgReasoning string, result *chat.InferResult) map[string]any {
	payload := map[string]any{
		"message_id":       astID,
		"title":            title,
		"content":          msgContent,
		"reasoning":        msgReasoning,
		"input_tokens":     result.InputTokens,
		"output_tokens":    result.OutputTokens,
		"reasoning_tokens": result.ReasoningTokens,
	}
	// ★ 缺口 GAP-20261019-01：「谁在应答」五格。流式客户端**只看得到 SSE 帧**（网关的
	//   CopySSE 不复制上游头，浏览器/桌面端也拿不到响应头）⇒ 这五格必须进 `done` 帧，
	//   否则「回答来自哪枚模型、是不是钉住的默认模型」在流式面永远不可分辨。
	//   缺席 = 不写这一格（✗ 不写空串充数、✗ 不编造）。
	for k, v := range map[string]string{
		"served_model": result.ServedModel,
		"served_host":  result.ServedHost,
		"served_port":  result.ServedPort,
		"served_pid":   result.ServedPid,
		"pinned":       result.ServedPinned,
	} {
		if strings.TrimSpace(v) != "" {
			payload[k] = v
		}
	}
	return payload
}

// isValidAnswerBody — 剥离后正文有效性检查（2026-09-05: 防「中文前英文推理剥离」误吞正文——
// 正文须 ≥8 字且含非标点实词字符——纯标点/省略号视为无效）
func isValidAnswerBody(s string) bool {
	if len([]rune(s)) < 8 {
		return false
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// stripReasoningFromContent — P4-50 Hermes 模式推理分离（工具轮 <tool_call> 前剥离 + 收尾轮中文前英文剥离）
// 2026-09-05 从 SendMessageTool/SendMessage 两处内联抽出（消重复）+ isValidAnswerBody 加固
// 返回: (正文, 思考)
func stripReasoningFromContent(result *chat.InferResult) (string, string) {
	msgContent := normalizeChatContent(result.Content)
	// 上游 finish_reason=length（输出上限截断）⇒ 正文必须带「已截断」标（2026-10-29）。
	// 为什么在这里：这是**所有**落库正文的共同入口（工具循环路 / 非工具单发路都过它），
	// 而「半句话」在改前是隐形的（实测 557 字符、断在半个词上、无任何标记）。
	// 幂等：loopcore 已经打过标（工具循环路）时这里不会再打第二遍。
	if loopcore.IsTruncatedFinish(result.Finish) {
		msgContent = loopcore.AppendTruncationNote(msgContent)
	}
	msgReasoning := result.Reasoning
	// ★ 2026-11-04：**早退已取消**（改前是 `if msgReasoning != "" { return msgContent, msgReasoning }`）。
	//   早退的**本意**是防重复剥离：上游已把思考分到 reasoning 字段时，正文本该是干净的。
	//   实测这个前提不成立 —— 42 条落库消息 reasoning 非空而 content 里仍带 <tool_call>（思考泄漏进正文），
	//   另有一批以英文思考开头再转中文（模型把同一段思考既写进 reasoning 又写进正文）。
	//   而下一轮回灌历史走 chat.SplitReasoningForHistory（同一套切分器，会清洗）⇒ 同一行消息，
	//   「模型看到的」与「人 chat show 看到的」两个面两套口径。这里改成：先按**同一套**切分器剥干净，
	//   剥下来的段**并进** reasoning（一字不丢），再走下面两条启发式。
	//   护栏：正文里没有可切片段时 SplitReasoningForHistory 原样返回正文（零改动）；
	//   两条启发式各自带 isValidAnswerBody 防误吞正文；`<tool_call>` 起首那一支照旧保留原文不动。
	if msgReasoning != "" {
		var tagReasoning string
		tagReasoning, msgContent = chat.SplitReasoningForHistory(msgContent, msgReasoning)
		msgReasoning = tagReasoning
	}
	if strings.Contains(msgContent, "<tool_call>") {
		if idx := strings.Index(msgContent, "<tool_call>"); idx > 0 {
			return "", mergeReasoning(msgReasoning, strings.TrimSpace(msgContent[:idx]))
		}
		return msgContent, msgReasoning
	}
	// 收尾轮启发式: 第一个中文字符前的英文推理剥离（仅当后面有中文回答——全英文不剥防误伤）
	// 加固: 剥离后正文必须有效（isValidAnswerBody）——否则整段保留不当 reasoning（防误吞正文）
	idx := -1
	for i, r := range msgContent {
		if r >= 0x4e00 && r <= 0x9fff {
			idx = i
			break
		}
	}
	if idx > 0 {
		pre := strings.TrimSpace(msgContent[:idx])
		rest := strings.TrimSpace(msgContent[idx:])
		if len([]rune(pre)) > 20 && isValidAnswerBody(rest) {
			return rest, mergeReasoning(msgReasoning, pre)
		}
	}
	return msgContent, msgReasoning
}

// mergeReasoning — 把从正文里剥下来的一段并进思考列（去重、不凭空造）。
// 为什么需要它：改前剥下来的段只在 reasoning 为空时才被当作思考（`return rest, pre`）；
// 现在 reasoning 可能已有上游给的一份 ⇒ 直接覆盖会丢内容，必须**追加**。
func mergeReasoning(reasoning, extra string) string {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return reasoning
	}
	if reasoning == "" {
		return extra
	}
	if strings.Contains(reasoning, extra) { // 同一段思考上游已给过 ⇒ 不重复记
		return reasoning
	}
	return reasoning + "\n\n" + extra
}

// SendMessageTool — 发消息（C4b 工具循环——非流式 Infer 带 tools——tool_calls 流转）
// 决策: llama-server 流式不推 tool_calls（GitHub #5769）——工具对话走非流式循环——
// SSE 转发最终结果（delta 一次性 + tool 事件）——纯对话仍走 SendMessage（C3 流式）
func (h *ChatHandlers) SendMessageTool(w http.ResponseWriter, r *http.Request) {
	// 2026-09-05 内核第三步A: 原走 chat.RunToolLoop（独立非流式循环——防循环裸奔已弃）
	// 改装 loopcore.Run（非流式形态——Events=nil）——与流式 /send 同一内核
	id := chiURLParam(r, "id")
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		writeChatError(w, http.StatusBadRequest, errOrMsg(err, "消息内容为空"))
		return
	}
	se, err := h.store.GetSession(id)
	if err != nil {
		writeChatError(w, http.StatusNotFound, err)
		return
	}
	// 批次D2(2026-09-10): 会话租约（最前置——拒绝请求零副作用）
	lease, ok := acquireTurnLease(id)
	if !ok {
		writeChatError(w, http.StatusConflict, fmt.Errorf("chat: a turn is already running in this session (wait or stop it first)"))
		return
	}
	defer lease.release()
	// P95 会话自动换血（同 /send 同一判定；阈值内零副作用，失败不切）。
	rot := h.rotateTurn(id, false)
	if rot != nil {
		if l2, ok2 := acquireTurnLease(rot.To); ok2 {
			defer l2.release()
		}
		id = rot.To
		if ns, gerr := h.store.GetSession(id); gerr == nil {
			se = ns
		}
	}
	userMsg := &chat.Message{
		SessionID: id, Role: "user", Content: normalizeChatContent(req.Content),
		Active: true, Timestamp: chatNow(),
	}
	if rot != nil {
		userMsg.ID = rot.HandoffID
		userMsg.Content = rot.Handoff + "\n\n" + normalizeChatContent(req.Content)
		if err := h.store.UpdateMessageContent(id, userMsg.ID, userMsg.Content); err != nil {
			uid, aerr := h.store.AddMessage(&chat.Message{
				SessionID: id, Role: "user", Content: normalizeChatContent(req.Content),
				Active: true, Timestamp: chatNow(),
			})
			if aerr != nil {
				writeChatError(w, http.StatusInternalServerError, aerr)
				return
			}
			userMsg.ID = uid
		}
	} else if _, err := h.store.AddMessage(userMsg); err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	history, _ := h.store.GetActiveMessages(id)
	// ★ 2026-11-01（#10）：压缩所有权归对话。
	//   对话轮的压缩已在 loopcore 里走 compress 底座（core/internal/loopcore/compress_wire.go，
	//   摘要器由会话自己的 model + Infer 构造）⇒ 主控这条路径不再主动压缩。
	//   旧路 chat.MaybeCompact 保留为 legacy（ZERG_CHAT_COMPACT_LEGACY=1 时可回来对照）。
	history, _ = h.store.GetActiveMessages(id)
	msgs := make([]map[string]any, 0, len(history))
	for _, m := range history {
		msgs = append(msgs, historyMsg(m))
	}
	var progRT *chat.ToolRuntime
	if progressiveEnabled {
		progRT = h.store.GetToolRuntime(id)
	}
	// 批次A(2026-09-10): 渐进钩子接线（同 send 路径）
	var progHooks loopcore.Hooks
	if progRT != nil {
		progHooks = loopcore.Hooks{IsHidden: progRT.IsHidden, RecordOutcome: progRT.RecordOutcome, SearchStreak: progRT.SearchStreak}
	}
	// 乙批（2026-09-10）：每轮开始清零记忆失败计数（连续 3 次失败后第 4 次返回终止态——不阻塞本轮回复）
	chat.BeginMemoryTurn(id)
	// 乙批（2026-09-10）：记忆块参与系统提示 volatile 层——取自会话冻结快照（会话内字节稳定，写盘不改已发出请求）
	// 丙批 §4.1（2026-09-10）：三档组装 + 会话内冻结——首次构建落库，后续轮原样复用（模型切换自动重建）
	// ★ 2026-11-04 行为①：格式按 se.Machine **直算**（✗ 经 progRT 中转）——
	// progRT 只在渐进模式开着时非 nil（上面 progressiveEnabled 分支）；旧码把格式挂在它身上
	// ⇒ 渐进关掉时 rt 为 nil ⇒ BuildHermesToolPrompt 走 XML 分支，edge-node 会话被渲染成 XML
	// （实测 chat_20261104_230106_d2bd33：prompt_model 标 `…|json_in_tag`，
	//  冻结提示第 64 行却是「每次函数调用写成 **XML**」——格式标签与正文自相矛盾）。
	// PromptFormatRuntime 的取值只来自 machine；rt 里若已有不同格式 ⇒ 以 machine 为准并告警。
	promptRT := chat.PromptFormatRuntime(progRT, se.Machine, id)
	sysPrompt := h.store.SessionSystemPrompt(id, chatSystemPromptResolved(), se.Model, promptRT)
	gate := &chat.ChatGate{}

	var obsRoundNS int64 // T3.5：本请求（非流式路径）的轮次计数——提示账的 round 与它同源
	inferAdapter := func(ctx context.Context, model, sysP string, m []map[string]any,
		onDelta func(deltaType, text string), toolsParam []map[string]any) (*loopcore.Response, error) {
		n := int(atomic.AddInt64(&obsRoundNS, 1))
		// ★ 2026-11-12：本条（chat send 走的就是它）同样要能**真撤工具**：
		//   内核发 [{__no_tools__:true}] ⇒ 本轮改用无工具系统提示（工具面在提示里，nil 撤不掉）。
		if len(toolsParam) == 1 {
			if v, ok := toolsParam[0]["__no_tools__"].(bool); ok && v {
				sysP = chat.BuildTieredSystemPromptNoTools(chatSystemPromptResolved(), model, id)
				chat.ObsToolsWithheld(id, n)
			} else {
				chat.ObsToolsOffered(id, n, len(chat.BuildToolsParam()))
			}
		} else {
			chat.ObsToolsOffered(id, n, len(chat.BuildToolsParam()))
		}
		// T3.2/T3.3/T3.5（v2.5.10 批次三）：在**本次实际发给模型的提示**上落账 ——
		// 约束保留率（constraint_check / 缺失时 constraint_missing_alert）+ 分段落账（四段 sha256/tokens
		// + rendered_prefix_hash/template_hash）+ 时钟与种子（clock_iso/request_seed）+ 纯净度守卫。
		// 非流式路径**不带 tools 字段**（下面 Infer 不传 tools）⇒ Tools 段按事实给 nil（不编造）。
		ident := chat.NewRequestIdentity(id, n)
		if res := chat.ObservePromptCheck(chat.PromptRender{
			Session: id, Round: n, Model: model,
			System: sysP, Memory: chat.MemoryBlock(id),
			Tools: nil, History: m,
			Sources: history, Identity: ident,
			// T3.4 版本外键 + T3.6 策略（H4/H7）：名字=三档装配处；标签=运行环境声明（未声明 ⇒ 键缺席）；
			// 策略=本路径**确实知道**的循环配置与"无验收判定/不要求先出工具调用"（见 chat_strategy.go）。
			PromptName: chatPromptName(), PromptLabel: chat.PromptLabelFromEnv(),
			Strategy: chatPromptStrategy(model),
		}); res.System != "" {
			sysP = res.System
		}
		ir, ierr := h.infer.Infer(chat.WithMachine(chat.WithSessionID(ctx, id), se.Machine), model, sysP, m) // 非流式——Hermes 模式不带 tools 字段
		if ir != nil {
			log.Printf("🧪 SendMessageTool infer: toolCalls=%d content=%d finish=%s", len(ir.ToolCalls), len(ir.Content), ir.Finish)
		}
		if ierr != nil {
			return nil, ierr
		}
		fin := ir.Finish // 上游收尾原因原值（length/tool_calls/stop…）
		if fin == "" {
			fin = "stop" // 空值兜底 ⇒ 保旧行为
		}
		kr := &loopcore.Response{Content: ir.Content, Reasoning: ir.Reasoning, Finish: fin,
			TotalTokens:  int64(ir.InputTokens + ir.OutputTokens + ir.ReasoningTokens),
			PromptTokens: ir.InputTokens, // 引擎回报的真值（chat_infer.go: res.InputTokens = usage.prompt_tokens）
			EmptyShells:  ir.EmptyShells}
		for _, tc := range ir.ToolCalls {
			kr.ToolCalls = append(kr.ToolCalls, loopcore.ToolCall{ID: tc.ID, Name: tc.Name, Args: tc.Args, RawArgs: tc.RawArgs})
		}
		return kr, nil
	}
	// 批次D1: 消息不变式守卫
	if fixed, fixes := chat.SanitizeMessages(msgs); true {
		for _, f := range fixes {
			log.Printf("🛡️ chat guard (send-tool): %s (session %s)", f, id)
		}
		msgs = fixed
	}
	// ★ 片1b：任务体=对话时，该会话的工具工作目录可能被登记成工作树（一任务一树）。
	// 未登记 ⇒ 回落全局默认（行为不变）。
	chatWd := chat.ChatToolsWorkDir
	if w := GetChatSessionWorkdir(id); w != "" {
		chatWd = w
	}
	ec := agent.NewExecContext(chatWd)
	ec.ReadOnly = h.store.SessionReadOnly(id) // GAP-20261109-13：只读会话 ⇒ 执行侧只放读取面
	// ★ 2026-11-24 Mr2109 推翻中枢 T5「脑写恒零」（设计-主对话树 v0.6）：
	//   脑**应具备一切权限** —— 纯思考最容易产生幻觉和瞎编，能力才是抗幻觉的药。
	//   安全改由「影响面」保障：每会话一棵 worktree 隔离 + fs receipt 留痕 + dev rollback + 合并人签。
	//   ⇒ 原 `if kind=="main" { ec.ReadOnly = true }` 已拆；只读位仍可用（人可手动设），但不再对 main 强制。
	ec.AgentName = "chat"
	ec.Session = id // T1.2 观测：把会话透给工具判定事件（只观测；有会话才落 trace/span 骨架）
	execFn := func(ctx context.Context, name string, targs map[string]any) (string, string, error) {
		// ★ 会话写旗标闸（工作树隔离第 ④ 步 · 设计稿 2026-11-25 §4/§5 · Mr2109 拍：push 一律拒、commit 放行）：
		//   有树的子会话里，push（任何分支）/ merge→main / checkout main / reset 主干 一律拒执；
		//   commit / add / reset(本分支) 放行。无树主会话整道短路 —— 行为与今天一致。
		if GetChatSessionWorkdir(id) != "" {
			argv := argStrings(targs)
			if sessionWriteGateBlocks(argv) {
				return "", "", fmt.Errorf("rc=2 拒执[session_write_flag_blocked]：子会话没有合并主树/外发权限（action=%s）——"+
					" 在你的工作树里 commit 可以，push/merge 到主干不行；要合流请交主控人签",
					strings.Join(sessionRepoWriteHits(argv), ","))
			}
		}
		// ★ 片7：对话路懒创建 —— 首次要**写盘**才建树（只读会话、只读工具一律不建）。
		// 无树就写 = 直接改主干；今晚两路并行全靠人工配平改件，根因就在这。
		if !ec.ReadOnly && isChatWriteTool(name) && GetChatSessionWorkdir(id) == "" && !targetOutsideRepo(targs) {
			wt, werr := ensureChatWorktreeOrErr(id)
			if werr != nil {
				return "", "", werr // ★ fail-closed：建不出树就拒写，✗ 不许回落主树（2026-11-25 事故）
			}
			if wt != "" {
				ec.WorkDir = wt
			}
		}
		// ★ 2026-10-17 二次收窄（GAP-20261017-09）：撤下工具**执行面** fail-closed。
		// agent 的 web_search / web_fetch 分支不查门（实测兑旧名直调会真联网）⇒ 由 chat 侧兜住。
		if err := chat.ChatExecGuardFace(id, name, targs); err != nil {
			return "", "", err
		}
		// 批次A(2026-09-10): tool_search 执行器接线（此前无执行器——模型调用必空转）
		if name == "tool_search" {
			agent.ObserveToolAllow(id, name, targs) // T1.2 观测：判定层之外的执行路径同样必须有判定事件
			q, _ := targs["query"].(string)
			return chat.ToolSearchExecute(q, progRT, 8), "", nil
		}
		if name == "kb_search" {
			agent.ObserveToolAllow(id, name, targs) // T1.2 观测
			query, _ := targs["query"].(string)
			limit := 10
			if l, ok := targs["limit"].(float64); ok {
				limit = int(l)
			}
			c, e := chat.KbSearchExecute(query, limit)
			return c, "", e
		}
		// 乙批验收③修正（2026-09-10）：把会话 id 透传给工具（memory 的"每轮失败计数"按会话隔离）
		targs["_session_id"] = id
		tc := agent.ToolCall{ID: "kernel", Name: name, Args: targs}
		result := ec.ExecuteTool(ctx, name, tc.Args, gate)
		// C2: 插话 steer 挂到工具结果（下一次工具边界生效）
		extra := ""
		if st := drainSteer(id); len(st) > 0 {
			extra = "\n\n【用户插话·引导】" + strings.Join(st, "\n")
		}
		if result.Error != "" {
			return result.Content + extra, result.Duration, fmt.Errorf("%s", result.Error)
		}
		return result.Content + extra, result.Duration, nil
	}
	// ★ 压缩·02（2026-11-05）：阈值 = 可用窗口 × 比例
	//   可用 = ctx − system − tools − 输出预留 − 安全余量；四量各自取真值：
	//   ctx 档案/环境 > 注册表、system 本会话冻结提示、tools 本包 BuildToolsParam、
	//   out 发送面 max_tokens 上限。判定点打一行 📐（算不出则 ⚠️ 降级行）。
	compactRo := chat.CompactThresholdFor(se.Model, sysPrompt, "")
	// ★ GAP-20261123-06：服务器侧单轮墙钟。客户端断开/超时若没被感知（长流式写、
	//   上游请求已发出），handler 会一直挂着 ⇒ 租约的 release 永不执行（2026-11-25 已由
	//   心跳+看门狗收尸兜住：心跳停 > hard ⇒ cancel + 摘租约），
	//   `active-turns` 只增不减、`core restart` 被僵尸 entry 永久拦住。
	//   这里给整轮一个硬上限（默认 45 分钟 · ZERG_CHAT_TURN_MAX 可覆盖）：到点 ctx 取消，
	//   引擎返回 ⇒ 既有 defer 必清租约。✗ 不改客户端既有 --timeout 语义。
	turnCtx, turnCancel := context.WithTimeout(r.Context(), chatTurnMaxWall())
	defer turnCancel()
	lease.setCancel(turnCancel) // 看门狗收尸时用它退场
	kres := loopcore.Run(turnCtx, loopcore.Config{
		MaxRounds: chat.MaxToolRounds, WallClock: chat.WallClockFor(se.Model),
		RoundTimeout: chat.RoundTimeoutFor(se.Model), KeepRecent: 3,
		// ★ 时间预算闸（设计稿 v0.9）：安全底取单轮限时的一半 ——
		// 既保证「留给收尾轮的时间」够用，又必 < RoundTimeoutFor（否则「预留」比一整轮还长，逻辑错）。
		// 普通模型 60s / 思考型（example-35b-v2·qwen3.8·k2）300s，随模型自动缩放。
		BudgetFloor:   chat.RoundTimeoutFor(se.Model) / 2,
		CompactBudget: compactRo.Threshold,
		// ★ GAP-20261124-04：触发用量用**引擎上轮回据**（真值），不再用本地估算。
		// ★ 2026-11-25 修（治本前的最小步）：**绝不能**把 se.InputTokens 当本轮用量 ——
		// 它是会话「终身累计」（chat_session.go 里 `input_tokens = input_tokens + ?`），
		// 只增不减 ⇒ 一旦累计过线，压缩成功后仍判「还超」⇒ 连判 2 次 ⇒ 误报 compression_exhausted
		// （实测：真实历史 58,074，累计 194,757，阈值 109,587 ⇒ 压完照样报废）。
		// ★ 2026-11-25（GAP-20261124-04 治本）：last_prompt_tokens 已作为每轮覆盖写的真值回填到
		// 每轮**覆盖写**，再回填到这里。
		LastPromptTokens: se.LastPromptTokens,
		// ★ 2026-11-07：目标窗口（可用窗口）与触发线分开传 —— compress.Policy.Budget 要的是
		//   「压完要塞进多大的窗口」（与发送面 chatBudgetFor 同一算式），不是「何时该压」。
		CompactWindow: compactRo.Avail,
	}, se.Model, sysPrompt, msgs, loopcore.Deps{Infer: inferAdapter, ReadOnly: ec.ReadOnly, PersistVerdictNotice: true, PersistMsg: func(rec loopcore.PersistRecord) error {
		// ★ 压缩·12 方案 B：逐步落库 —— 带步骤号 + **真实时间戳**（0 会让新行排到会话最前）；
		//   Content 原样入库（存储面存原文）；错误**原样上抛**给内核（重试一次，再失败整轮报错）。
		_, err := h.store.AddMessage(messageFromPersist(id, rec, se.Model))
		if err == nil {
			// ★ 2026-11-26（GAP-20261126-09 片3）：真落了一条消息 ⇒ 记一次进展（`chat turns` 靠它分「在干活」与「空转」）。
			markTurnProgress(id)
		}
		return err
	},
		// ★ 2026-11-25：压缩成功 ⇒ 落一行 compact-log 边界快照（此前 loopcore 路径从不写 ⇒ 恒 0 行）。
		// pre_fingerprint 用「会话+压前用量」构造（本路径拿不到逐消息集合；指纹只作边界标识，不参与复算）。
		// ★ 压缩开始 ⇒ 标「压缩中」（否则 chat turns 把压缩中报成停滞；GAP-20261125-02）。
		OnCompactStart: func() { MarkSessionCompacting(id, true) },
		OnCompactDone: func(before, after int, mechanism string) {
			_ = h.store.InsertCompactSnapshot(chat.CompactSnapshot{
				SessionID:      id,
				At:             float64(time.Now().Unix()),
				TriggerReason:  "token_budget",
				PreFingerprint: fmt.Sprintf("loopcore:%s:%d:%s", id, before, mechanism),
				TokensUsed:     after,
				TokensAvail:    compactRo.Avail,
			})
		}, MustSurvive: func() []string {
			var o []string
			for _, c := range chat.SessionConstraints(id) {
				if c.MustSurvive && c.Canonical != "" {
					o = append(o, c.Canonical)
				}
			}
			return o
		}, Exec: execFn, Hooks: progHooks, Session: id, CWD: loopcore.RepoRoot(), Events: func(event, payload string) {
			lease.beat() // 执行者心跳：每有一次轮内事件就证明「这一轮还活着」
			// #12：压缩读数落观测面（非流式路径原本没有 Events ⇒ 事件会凭空消失）
			if event == "compact_result" {
				chat.ObsCompactionResultJSON(id, payload)
			}
		}}) // T1.2: Session 只供观测
	if kres.Err != "" {
		// 换血首轮失败：交接头要留着（新会话不能空着），只删本轮正文所在的独立行。
		if rot == nil {
			_ = h.store.DeleteMessage(id, userMsg.ID)
		}
		writeChatError(w, http.StatusBadGateway, fmt.Errorf("%s", kres.Err))
		return
	}
	var traces []chat.ToolTrace
	for _, tr := range kres.Traces {
		tr2 := chat.ToolTrace(tr)
		traces = append(traces, tr2)
		// OBS-3（v2.5.10 前置档②）：工具轮次上日志面（**不改 loopcore** ✓ 只读它交回的轨迹）
		// T6.2：带上 CallID ⇒ gen_ai.tool.call.id（model 侧 tool_call ↔ 执行侧 span 的对接键）
		chat.ObsTool(id, tr2.Round, tr2.Name, tr2.Duration, tr2.Error == "", len(traces), chat.MaxToolRounds, tr2.CallID)
	}
	var toolCallsStr string
	if len(traces) > 0 {
		tracesJSON, _ := json.Marshal(traces)
		toolCallsStr = string(tracesJSON)
	}
	// ★ GAP-20260926-214：有工具足迹却只吐一句短话 ⇒ 标「疑似退化」（只标不拦）。
	// ★ A07：零工具却声称实测 ⇒ 标「无可核证据」（只标不拦）；两条标注都是追加、互不吞没。
	msgContent := annotateUnverifiedClaim(normalizeChatContent(kres.Content), len(traces))
	msgContent = annotateDegenerateAnswer(msgContent, len(traces))
	// GAP-20261030-01（2026-10-30）：写入回执核对 —— 正文说「已写入」但本轮没有成功的写工具 ⇒ 标注（只标不拦）。
	msgContent = annotateUnbackedWrite(msgContent, traces)
	// GAP-20261026-02：非流式出口同样不许写空串（墙钟掐断时 kres.Content 就是空串）。
	// 这条路径没有 delta（走的是非流式 Infer）⇒ 只有轮次/工具次数可判，草稿为空。
	if strings.TrimSpace(msgContent) == "" {
		msgContent = chatFillEmptyContent("", "", int(atomic.LoadInt64(&obsRoundNS)), len(traces),
			chatExitInterrupted(kres.ExitKind))
	}
	msgReasoning := kres.Reasoning
	assistantMsg := &chat.Message{
		SessionID: id, Role: "assistant", Content: msgContent,
		Reasoning: msgReasoning, Model: se.Model,
		TokenCount: int(kres.Usage.TotalTokens), Active: true, Timestamp: chatNow(),
		ToolCalls: toolCallsStr,
	}
	if _, err := h.store.AddMessage(assistantMsg); err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	// ★ 2026-11-25 修（压缩用量口径）：原来把 **TotalTokens 当输入量**、输出/推理全传 0 ⇒
	//   ① input_tokens 记的是 in+out，② last_prompt_tokens 从来拿不到真值（实测两列长期为 0），
	//   ③ 压缩判定只能回落"只估历史"，每轮少算 system 提示 + 工具 schema（实测差 6.4 万 token）。
	// 现在：输入 = 引擎 prompt_tokens（含 system + tools + 历史）；输出 = total − prompt。
	// ★ 兜底：部分引擎回执只给 total（PromptTokens=0）—— 此时按 total 记输入，
	//   否则会把"真值"覆盖写成 0（实测出现过 127k → 0 的覆盖），压缩判定又回落到估算。
	inTok := kres.Usage.PromptTokens
	if inTok == 0 {
		inTok = int(kres.Usage.TotalTokens)
	}
	outTok := 0
	if tt := int(kres.Usage.TotalTokens); tt > inTok {
		outTok = tt - inTok
	}
	_ = h.store.TouchSession(id, inTok, outTok, 0)
	if se.Title == "" {
		title := autoTitle(req.Content)
		_ = h.store.UpdateSessionTitle(id, title)
		se.Title = title
	}
	out := map[string]any{
		"content": msgContent, "reasoning": msgReasoning,
		"tool_calls": traces, "title": se.Title,
		// ★ 2026-11-26（GAP-20261123-04 片2）：把结局档**告诉壳**。此前只写进日志，
		//   壳分不出「压缩耗尽」与别的未交付 ⇒ 没法只对前者做一次续跑。
		"exit_kind": kres.ExitKind,
	}
	if rot != nil {
		out["rotated_from"] = rot.From
		out["rotated_to"] = rot.To
		out["rotate_reason"] = rot.Reason
		out["rotate_reading"] = rot.Reading.String()
	}
	writeChatJSON(w, http.StatusOK, out)
}

// truncateStr — 截断（工具结果展示）
// （复用 api 包 zerg_controlled_loop.go 的 truncateStr——此处删除防重名）

// chatImagesDirName 对话图片目录在统一状态目录下的目录名。
const chatImagesDirName = "zerg-chat-images"

// chatImagesLegacyDefaultDir 旧硬编码落点字面量（父目录 /tmp/zerg-chat 与旧对话库同区——90 天销毁同区）。
// 只作**迁移兼容的只读来源**：旧图仍按目录回退可读；不删、不改、**永不再写入**。
const chatImagesLegacyDefaultDir = "/tmp/zerg-chat/images"

// legacyChatImagesDir 旧图片目录（包级变量 = 上面的字面量；用例/测试进程隔离可切换）。
var legacyChatImagesDir = chatImagesLegacyDefaultDir

// chatImagesDirOverride 显式覆盖（测试隔离）：非空 ⇒ 写/读都用它，且不复旧目录。
var chatImagesDirOverride = ""

// chatImagesWriteDir 图片写落点：statepath 统一状态目录派生
// （ZERG_STATE_DIR → ~/.zerg/state/zerg-chat-images；目录首次使用自动建）。
//
// 为什么不再写死 /tmp/zerg-chat/images（2026-09-18 修 /tmp 硬编码——口径同本包 tasks_persist.go）:
// macOS 重启 /tmp 即清 + tmp_cleaner 3 天未访问即删（实测本机两者都在）⇒ 历史消息里的 image_path
// 变死链（图上不去、模型「看不见」曾经发的图）；且对话库本身已迁出 /tmp（chat_store_migrate.go 甲批 T1）
// ——图片与库同存亡才自洽。由常量改为函数：常量无法按 ZERG_STATE_DIR 派生，测试也需要可覆盖。
func chatImagesWriteDir() string {
	if p := strings.TrimSpace(chatImagesDirOverride); p != "" {
		return p
	}
	return statepath.File(chatImagesDirName)
}

// chatImageReadDirs 图片读目录序列：写落点永远第一；旧 /tmp/zerg-chat/images 若存在 ⇒ 追加为**只读**入口。
// 目录类口径（同 agent.BashOverflowDir——批 A：**只读保留不搬**）:
//
//	文件类的迁移兼容是「读旧内容一次」（内容会夹除，故新在则必须不看旧）；
//	目录类没有「读内容」这一步——这里是**按文件名的回退查找目录**，不夹除任何内容。
//	去掉旧目录 = 旧版本存下的图从此读不了（真回归）；保留它只是多一个只读查找位置，
//	写路径永远只走新目录（永不写旧目录）。显式覆盖（测试隔离）⇒ 不追加旧目录。
func chatImageReadDirs() []string {
	writeDir := chatImagesWriteDir()
	dirs := []string{writeDir}
	if strings.TrimSpace(chatImagesDirOverride) != "" {
		return dirs // 显式覆盖 ⇒ 不复旧（覆盖即「已指定唯一来源」）
	}
	legacy := strings.TrimSpace(legacyChatImagesDir)
	if legacy == "" || legacy == writeDir {
		return dirs
	}
	if st, err := os.Stat(legacy); err != nil || !st.IsDir() {
		return dirs // 无旧目录——首次运行
	}
	// 每个会话/每条历史消息都会走下这里——迁移提示只喊一次，防日志刷屏
	chatImagesLegacyNoticeOnce.Do(func() {
		log.Printf("📜 对话图片目录迁移兼容: 旧 %s 保留只读（写入只落 %s；旧目录不删不改）\n", legacy, writeDir)
	})
	return append(dirs, legacy)
}

// chatImagesLegacyNoticeOnce 旧目录只读兼容提示（进程内一次）。
var chatImagesLegacyNoticeOnce sync.Once

// readChatImage 读一张对话图片（历史重建 chatMessageToReq 用）。
//
//	① 先按**存库路径原样**读：存量 image_path 是绝对路径（旧版本存的 /tmp/zerg-chat/images/<name>）——
//	   只要旧目录还在就直接命中，零改动可读；
//	② ①失败时按**文件名**在 chatImageReadDirs() 里回退查找（新目录优先，旧目录兜底）——
//	   旧图仍可读（只读保留不搬：不搬文件，只多一个查找位置；找不到才算死链）。
func readChatImage(p string) ([]byte, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil, os.ErrNotExist
	}
	b, err := os.ReadFile(p)
	if err == nil {
		return b, nil
	}
	name := filepath.Base(p)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return nil, err
	}
	for _, dir := range chatImageReadDirs() {
		if raw, rerr := os.ReadFile(filepath.Join(dir, name)); rerr == nil {
			return raw, nil
		}
	}
	return nil, err
}

// saveChatImage — 保存对话图片（data URL base64 → 文件）——返回文件路径
func saveChatImage(dataURL string) string {
	// 格式: data:image/png;base64,xxx
	comma := strings.Index(dataURL, ",")
	if comma < 0 {
		return ""
	}
	header := dataURL[:comma]
	ext := ".png"
	if strings.Contains(header, "jpeg") || strings.Contains(header, "jpg") {
		ext = ".jpg"
	} else if strings.Contains(header, "gif") {
		ext = ".gif"
	} else if strings.Contains(header, "webp") {
		ext = ".webp"
	}
	b64 := dataURL[comma+1:]
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ""
	}
	// 写只写新路径（统一状态目录，目录首次自动建）——旧 /tmp/zerg-chat/images 永不写（2026-09-18）
	dir := chatImagesWriteDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	name := fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return ""
	}
	return path
}

// P4-20 规范化对话内容（模型长文本输出字面 \n（0x5C 0x6E）而非真实换行——
// 统一转真实换行/引号/tab——存库和读取都过一遍——存量数据兼容）
func normalizeChatContent(s string) string {
	s = strings.ReplaceAll(s, "\\n", "\n")
	s = strings.ReplaceAll(s, "\\\"", "\"")
	s = strings.ReplaceAll(s, "\\\t", "\t")
	// P4-24 表格修复：模型常在表头与分隔行之间多打空行（`|..|\n\n|--|`）——
	// markdown 规范要求紧邻——空行导致整个表解析成普通段落
	s = tableSepFix.ReplaceAllString(s, "$1\n$2\n")
	return s
}

// 表头行 + 空行 + 分隔行 → 表头行 + 分隔行（分隔行特征：| - | : | 组合）
var tableSepFix = regexp.MustCompile(`(\|[^\n]*\|)\n\n(\|[-| :]+\|)\n`)

// P4-14 修复: 历史图片只保留最新一条（keepImage）——旧图片转纯文本并标注——
// 根因①Scan缺ImagePath(图从未传出——纯上下文延续) ②Mr2109实测: 发"你好"回复"红色"
func chatMessageToReq(m *chat.Message, keepImage bool) map[string]any {
	m.Content = normalizeChatContent(m.Content)
	// ⚠ 铁律（2026-09-17 实测事故后立）：**思考只能分开，不能合并**（Mr2109：思考不能关，本地模型再关思考就没法打了）。
	// assistant 历史必须带 `reasoning_content`；否则 Qwen3/Gemma 等官方模板在"无该字段且无 </think> 标签"时
	// 会把整段思考当正文 ⇒ 下一轮模型照抄该口吻 ⇒ 正文污染 + 复读。证据：修复前请求体里历史 assistant 键恒为
	// ['content','role']（27/27 条）。分离逻辑与用例见 internal/chat/reasoning_split.go(.test.go)。
	var reasoningContent string
	if m.Role == "assistant" {
		reasoningContent, m.Content = chat.SplitReasoningForHistory(m.Content, m.Reasoning)
		// ★ 压缩·01（2026-11-05）：同 historyMsg —— 坏格式痕迹只在发送面剥，库里原文不动。
		// ★ 2026-11-05 收口：**只对坏格式轮剥**（IsBadToolRound 判据）。对 30 条「真解析出了调用」的正常轮
		//   跑同一剥法有 7 条被误剥（最狠一条正文 23003 B → 1127 B）—— 正常轮里引用的 `<function=` 片段
		//   不是痕迹，剥了就是真消息在发送面丢失。reasoning_content 同剥：库里 21 条 assistant 的思考里
		//   也带着同一族残片，回灌同样教模型照抄。
		if bad, _ := chat.IsBadToolRound(m.Content, m.ToolCalls); bad {
			if stripped, ok := chat.StripBadRound(m.Content, m.ToolCalls); ok {
				m.Content = stripped
			}
			// reasoning 没有自己的 tool_calls 列 ⇒ 走 StripBadReasoning（剥完还残留信封就整段降级）。
			reasoningContent = chat.StripBadReasoning(reasoningContent)
		}
	}
	// 统一出口：assistant 一律附上 reasoning_content（有则带、无则不带，绝不合并）
	finish := func(out map[string]any) map[string]any {
		// ★ #08（2026-11-05）：可疑摘要（suspect=summary_injection）在发送面降级为引用块。
		//   在统一出口做 ⇒ 图片分支/省略标注分支/纯文本分支一个不漏。
		if s, ok := out["content"].(string); ok {
			out["content"] = chat.DegradeSummaryIfSuspect(m.Suspect, s)
		}
		if m.Role == "assistant" && reasoningContent != "" {
			out["reasoning_content"] = reasoningContent
		}
		return out
	}
	if keepImage && m.ImagePath != "" {
		parts := []map[string]any{}
		seen := 0
		for _, p := range strings.Split(m.ImagePath, ",") {
			p = strings.TrimSpace(p)
			if p == "" || seen >= 8 {
				continue
			}
			// 读图（2026-09-18）: 走 readChatImage —— 存库绝对路径优先，失败按文件名回退新旧目录
			// （旧 /tmp/zerg-chat/images 里的图仍读得到——只读保留不搬）
			if raw, err := readChatImage(p); err == nil {
				ext := strings.TrimPrefix(filepath.Ext(p), ".")
				if ext == "" {
					ext = "png"
				}
				parts = append(parts, map[string]any{
					"type": "image_url",
					"image_url": map[string]any{
						"url": "data:image/" + ext + ";base64," + base64.StdEncoding.EncodeToString(raw),
					},
				})
				seen++
			}
		}
		if len(parts) > 0 {
			parts = append([]map[string]any{{"type": "text", "text": m.Content}}, parts...)
			return finish(map[string]any{"role": m.Role, "content": parts})
		}
	}
	// 历史图片消息（或图片读失败）——纯文本 + 省略标注（模型不再延续图片话题）
	if m.ImagePath != "" {
		return finish(map[string]any{"role": m.Role, "content": m.Content + " [用户在此消息附带了图片——当前仅文字可见，图片已省略]"})
	}
	return finish(map[string]any{"role": m.Role, "content": m.Content})
}

// SendMessage — 发消息（C3 流式 + D2 流式工具循环——SSE）
// 流程: 存 user → 流式调网关(带 tools) → delta 转发 → 若 tool_calls: 执行→tool 事件→再流式 → 完成后存 assistant
func (h *ChatHandlers) SendMessage(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var req struct {
		Content     string   `json:"content"`
		Image       string   `json:"image"`         // D3 多模态: data URL base64（单图——兼容）
		Images      []string `json:"images"`        // P2 多图: data URL base64 数组（优先）
		ReuseUserID int64    `json:"reuse_user_id"` // 批次C3: 重跑既有 user 消息（不新增——重生成用）
		NoTools     bool     `json:"no_tools"`      // B0：无工具面会话（仅新会话首轮可用）
		// ReadOnly —— GAP-20261109-13：只读会话（执行侧只放读取面工具；每次请求都可置/清）。
		ReadOnly bool `json:"read_only"`
		// Machine —— GAP-20261026-01：本轮钉哪台机（`chat send --host`）。空 = 按会话记录 `se.Machine`。
		// ★ 只作用于**本轮**（随包 `X-Zerg-Machine`），✗ 不写会话记录 —— 一次性的意图就该一次性。
		Machine string `json:"machine"`
		// OnMissing —— 钉机「该机没有这个模型」时的**本轮**处置（`chat send --on-missing`）。
		// 闭集：""/"fail"（缺省 · fail-closed）/ "fallback"（换到确有驻留的那台，回执点名原因）。
		// ★ 坏值在服务端也拒（400）：命令面已退 2，但别的调用方不该把网关切到未定义态。
		OnMissing string `json:"on_missing"`
		// RequireRepoDelivery —— GAP-20261203-01 第四路「声明触发」：调用方显式声明本轮必须在仓内落件。
		// 只作用于**本轮**（同 `Machine` 的一次性语义）⇒ 本轮零仓内落件就是未交付（`no_repo_delivery`）。
		// ✗ 不靠猜：内核只认显式路径参数与显式声明，解析不出就不算落件。
		RequireRepoDelivery bool `json:"require_repo_delivery"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		writeChatError(w, http.StatusBadRequest, errOrMsg(err, "消息内容为空"))
		return
	}
	se, err := h.store.GetSession(id)
	if err != nil {
		writeChatError(w, http.StatusNotFound, err)
		return
	}
	// ★ GAP-20261026-01：本轮钉机 —— 请求体给了 `machine` 就以它为准（一次性），否则照会话记录。
	// 两者都只用于**这次转发**（`X-Zerg-Machine`）与提示格式的选取；会话记录一字不改。
	// 目标机装没装这个模型由网关 fail-closed 判（`route_pin_model_unavailable`，点名机器/模型/证据/可换的机）。
	pinMachine := se.Machine
	if m := strings.TrimSpace(req.Machine); m != "" {
		pinMachine = m
	}
	// ★ 2026-11-05：`--on-missing fail|fallback` —— 只作用于**本轮**，与钉机同生共死：
	//   没有钉机就没有「钉住那台缺模型」这回事 ⇒ 给处置而不给钉机 = 用法错（400，零副作用）。
	onMissing, oerr := chatOnMissingMode(req.OnMissing)
	if oerr != nil {
		writeChatError(w, http.StatusBadRequest, oerr)
		return
	}
	if onMissing != "" && pinMachine == "" {
		writeChatError(w, http.StatusBadRequest, errors.New("on_missing 只与 machine 同用（没有钉机就无所谓「该机缺模型」）"))
		return
	}
	// 批次D2(2026-09-10): 会话租约——最前置检查（不落库、不动历史；被拒请求零副作用）
	lease, ok := acquireTurnLease(id)
	if !ok {
		writeChatError(w, http.StatusConflict, fmt.Errorf("chat: a turn is already running in this session (wait or stop it first)"))
		return
	}
	defer lease.release()
	// ★ P95 会话自动换血（task-1793899372328337000）：轮次入口判阈值。超了 ⇒ 就地开新会话，
	// 交接头已作为新会话首条消息落库；本轮正文接在它后面（同一条消息，不产生连续两条 user）。
	// 阈值内零副作用；失败 ⇒ 不切、stderr 一行、原会话继续（见 rotateTurn）。
	rot := h.rotateTurn(id, req.ReuseUserID > 0)
	if rot != nil {
		if l2, ok2 := acquireTurnLease(rot.To); ok2 { // 新会话本轮也占租约（同 defer 释放）
			defer l2.release()
		}
		id = rot.To
		if ns, gerr := h.store.GetSession(id); gerr == nil {
			se = ns // 新会话沿用旧会话的 model/machine/title（CreateSessionPinned 已抄）
		}
	}
	// 1. 存用户消息（D3/P2 图片: base64 → 文件 → image_path——多图逗号分隔）
	//    批次C3: reuse_user_id>0 → 不新增（重生成路径——软删其后消息——复用既有 user 消息）
	imagePath := ""
	imgs := req.Images
	if len(imgs) == 0 && req.Image != "" {
		imgs = []string{req.Image}
	}
	if len(imgs) > 0 {
		var paths []string
		for _, d := range imgs {
			if p := saveChatImage(d); p != "" {
				paths = append(paths, p)
			}
		}
		imagePath = strings.Join(paths, ",")
	}
	var userMsgID int64
	if req.ReuseUserID > 0 {
		userMsgID = req.ReuseUserID
		_, _ = h.store.SoftDeleteAfter(id, req.ReuseUserID)
	} else if rot != nil && imagePath == "" {
		// 换血首轮：正文接在交接头那条消息之后（同一条消息 = 交接头 ＋ 本轮正文）。
		// （带图走下面普通新增：交接头那格只承载文字，接进去会把 image_path 丢掉。）
		userMsgID = rot.HandoffID
		content := rot.Handoff + "\n\n" + normalizeChatContent(req.Content)
		if uerr := h.store.UpdateMessageContent(id, userMsgID, content); uerr != nil {
			// 接不上就退成普通新增（交接头仍在首条消息里，换血照样成立）。
			uid, aerr := h.store.AddMessage(&chat.Message{
				SessionID: id, Role: "user", Content: normalizeChatContent(req.Content),
				Active: true, Timestamp: chatNow(), ImagePath: imagePath,
			})
			if aerr != nil {
				writeChatError(w, http.StatusInternalServerError, aerr)
				return
			}
			userMsgID = uid
		}
	} else {
		userMsg := &chat.Message{
			SessionID: id, Role: "user", Content: normalizeChatContent(req.Content),
			Active: true, Timestamp: chatNow(), ImagePath: imagePath,
		}
		userMsgID, err = h.store.AddMessage(userMsg)
		if err != nil {
			writeChatError(w, http.StatusInternalServerError, err)
			return
		}
	}
	// 2. 历史（active 窗口内——压缩后旧消息不重发）
	history, _ := h.store.GetActiveMessages(id)
	msgs := make([]map[string]any, 0, len(history))
	for i, m := range history {
		// P4-12 只有最新一条（当前消息）保留图片——历史图片转纯文本
		keepImage := i == len(history)-1
		msgs = append(msgs, chatMessageToReq(m, keepImage))
	}
	// 3. 流式工具循环（D2——全工具——C7 黑名单 gate）
	// P4-41 身份治本: 系统提示注入真实模型名——模型不用"调查自己"（编造身份根因）
	// P4-46 Hermes 工具指令（治本: 不带 tools 字段——模板 XML 分支不渲染——模型输出 JSON 工具调用）
	// P4-50 渐进式常驻（ZERG_PROGRESSIVE=1 启用——流式主路径同开关）
	var progRT *chat.ToolRuntime
	if progressiveEnabled {
		progRT = h.store.GetToolRuntime(id)
	}
	// 批次A(2026-09-10): 渐进钩子接线（同 send-tool 路径）
	var progHooks loopcore.Hooks
	if progRT != nil {
		progHooks = loopcore.Hooks{IsHidden: progRT.IsHidden, RecordOutcome: progRT.RecordOutcome, SearchStreak: progRT.SearchStreak}
	}
	// 乙批（2026-09-10）：每轮开始清零记忆失败计数（连续 3 次失败后第 4 次返回终止态——不阻塞本轮回复）
	chat.BeginMemoryTurn(id)
	// 乙批（2026-09-10）：记忆块参与系统提示 volatile 层——取自会话冻结快照（会话内字节稳定，写盘不改已发出请求）
	// 丙批 §4.1（2026-09-10）：三档组装 + 会话内冻结——首次构建落库，后续轮原样复用（模型切换自动重建）
	// ★ 2026-11-04 行为①：与非流式同一条口径 —— 格式按机器直算，✗ 经 progRT 中转
	// （渐进关掉时 progRT 为 nil；旧写法只在非 nil 时定格式 ⇒ edge-node 退回 XML）。
	// ★ GAP-20261026-01：格式跟**本轮实际要落的机器**走（pinMachine）—— 只按 se.Machine 算，
	// 钉到另一台时提示会按旧机的 xml/json-in-tag 口径渲染（同一会话两台机要求不同格式 ⇒ 自相矛盾）。
	promptRT := chat.PromptFormatRuntime(progRT, pinMachine, id)
	sysPrompt := h.store.SessionSystemPrompt(id, chatSystemPromptResolved(), se.Model, promptRT)
	// B0 · 无工具面：**只允许新会话**（已冻结过提示的会话再给 ⇒ 明确拒，不静默混用）。
	if req.NoTools {
		// ★ 判「新旧」看**有没有消息**，不看提示是否已冻结 —— 会话在建会话那一刻就把提示冻结了
		//   （所以按 frozen 判会把所有新会话都拦掉：实测 http_400「该会话已带工具面」）。
		//   零消息 ⇒ 还没有任何一轮用过带工具面的提示 ⇒ 可以安全改面无缓存损失。
		// ★ 只数 assistant 轮次：新建会话会预置消息（实测让「零消息」判据把新会话也拦了），
		//   「已聊过」的真实语义是**至少有一轮模型回复**。
		// ★ 判据改成「提示里有没有工具面」，而不是「聊没聊过」：
		//   同一枚无工具面会话**后续轮次**也必须能继续用 --no-tools（实测多轮第 2 轮就被自己挡了）。
		hadTools := false
		if p, _, _ := h.store.FrozenPromptInfo(id); p != "" && strings.Contains(p, "<tools>") {
			hadTools = true
		}
		if hadTools {
			writeChatError(w, http.StatusBadRequest, errors.New("该会话已带工具面（提示里有 <tools>）⇒ 不能用 --no-tools；换一个别名开新会话"))
			return
		}
		sysPrompt = h.store.SessionSystemPromptNoTools(id, chatSystemPromptResolved(), se.Model)
	}
	// ★ GAP-20261109-13：只读会话位 —— 只要本次请求带了 read_only 就置上（幂等），
	//   此后**每一轮**都按会话位判（✗ 只作用首轮：--no-tools 的老毛病就是这样漏的）。
	if req.ReadOnly {
		if err := h.store.SetSessionReadOnly(id, true); err != nil {
			writeChatError(w, http.StatusInternalServerError, err)
			return
		}
	}
	gate := &chat.ChatGate{}
	// P4-46 Hermes 模式: 不带 tools 字段（内核 Deps.Tools=nil——模板 XML 分支不渲染——模型输出 <tool_call>JSON</tool_call>）

	// SSE 响应头
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeChatError(w, http.StatusInternalServerError, fmt.Errorf("SSE not supported"))
		return
	}
	// 流式回调：写 SSE 事件
	// ★ GAP-20261026-02：心跳 goroutine 与本协程会**并发**写同一个 ResponseWriter
	//   （net/http 的 ResponseWriter 不是并发安全的）⇒ SSE 写必须串行化，否则帧会被撕开。
	var sseMu sync.Mutex
	writeSSE := func(evType, data string) {
		sseMu.Lock()
		defer sseMu.Unlock()
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evType, data)
		flusher.Flush()
	}
	// 传输层进度账本（round / hb / 半成品草稿）——只活在 HTTP 层：
	// 不进 loopcore、不进 Deps.Events 的内核语义、不进 msgs/checkpoint。
	prog := newChatTurnProgress(writeSSE)
	defer prog.stop()

	// C4a 上下文压缩（P4-39 T5: SSE 先行——压缩过程可见——Hermes TurnActivityIndicator "compacting"）
	// 批次B(2026-09-10): 运行中轮次注册取消（abort 端点 + 断连部分落库）
	// ★ GAP-20261123-06：同上——取消 + **硬上限**双保险（原来只有 WithCancel，没有上限）。
	runCtx, runCancel := context.WithTimeout(r.Context(), chatTurnMaxWall())
	chatTurnCancels.Store(id, runCancel)
	defer func() { chatTurnCancels.Delete(id); runCancel() }()
	// 批次D1(2026-09-10): 消息不变式守卫（角色交替 + tool 配对——修复记录进日志）
	if fixed, fixes := chat.SanitizeMessages(msgs); len(fixes) > 0 {
		for _, f := range fixes {
			log.Printf("🛡️ chat guard: %s (session %s)", f, id)
		}
		msgs = fixed
	} else {
		msgs = fixed
	}
	// 压缩耗时 10-30s——用户在 UI 看到"正在压缩历史…"而非静默卡住。
	// ★ 2026-10-24（对话面缺陷修复）：事件改由 WithOnStart 在**真的开始压**时发 —— 旧实现无条件发，
	// 于是每轮都打「正在压缩历史」而压缩一次没发生（阈值不足/冷却内/无可压段三条早退）。
	// ★ 2026-11-01（#10）：压缩归对话（loopcore → compress.Apply），主控这条路径不再主动压缩，
	//   也不再发 compacting / compact_done 事件 —— 压缩不再发生就没有「正在压缩」可报。
	//   旧路 chat.MaybeCompact 保留为 legacy（ZERG_CHAT_COMPACT_LEGACY=1 时可回来对照）。

	ec := agent.NewExecContext(chat.ChatToolsWorkDir)
	ec.ReadOnly = h.store.SessionReadOnly(id) // GAP-20261109-13：只读会话 ⇒ 执行侧只放读取面
	// ★ 2026-11-24 Mr2109 推翻「脑写恒零」（设计-主对话树 v0.6）：脑应具备一切权限。
	//   安全改由影响面保障（worktree 隔离 + fs receipt 留痕 + dev rollback + 合流人签）。
	ec.AgentName = "chat"
	ec.Session = id // T1.2 观测：把会话透给工具判定事件（只观测；有会话才落 trace/span 骨架）
	var traces []chat.ToolTrace
	var result *chat.InferResult
	cur := msgs
	emptyArgsStreak := 0
	badFormatStreak := 0
	searchStreak := map[string]int{}
	searchNoUseStreak := 0
	guard := chat.NewLoopGuard(chat.DefaultLoopConfig())
	loopStart := time.Now()

	// 工具循环——2026-09-05 换装 loopcore 内核（对话循环两份合一第一步——
	// 五重防护/心跳/引导收尾全部沉淀进内核——此处只做装配）
	// OBS-1（v2.5.10 前置档②）：**轮次级**时序——包一层 onDelta 即可（chat_infer 无需改动）。
	// 这条打点只在 loopcore 每轮调用处做一次，记录：首字节 / 最长停顿 / 总时长 / 分块数 / 结束原因。
	// 判活仍只看证据（这里只记事实，不做"是否卡死"的判断）。
	var obsRound int64
	inferAdapter := func(ctx context.Context, model, sysPrompt string, m []map[string]any,
		onDelta func(deltaType, text string), toolsParam []map[string]any) (*loopcore.Response, error) {
		n := atomic.AddInt64(&obsRound, 1)
		// 执行者视角留档：本轮实际发出的工具个数（与下面的 ObservePromptCheck 同一份 tool 面）
		// ★ 撤工具（2026-11-12）：内核发显式信号 __no_tools__ ⇒ 本轮重建**无工具系统提示**。
		//   为什么不能只靠 tools 参数为空：对话模式它恒空，nil 置 nil = 空操作（两路查证已定案）。
		sysForRound, toolsForRound, withheld := sysPrompt, toolsParam, false
		if len(toolsParam) == 1 {
			if v, ok := toolsParam[0]["__no_tools__"].(bool); ok && v {
				sysForRound = chat.BuildTieredSystemPromptNoTools(chatSystemPromptResolved(), model, id)
				toolsForRound, withheld = nil, true
			}
		}
		if withheld {
			chat.ObsToolsWithheld(id, int(n))
		} else {
			chat.ObsToolsOffered(id, int(n), len(chat.BuildToolsParam()))
		}
		// GAP-20261026-02：轮次边界 —— 先发 round 再发请求。客户端据此知道「模型这一轮真的开始了」，
		// 而不是只能看到 delta（模型在想、一直不出字时屏幕上什么都没有）。
		prog.nextRound()
		timer := chat.NewObsTimer(id, int(n), model)
		// T3.5（v2.5.10 批次三）：本轮请求的**制度化身份** —— clock_iso 只进事件不进提示；
		// request_seed 由 sha256(会话‖轮次‖时钟) 推导（可复算，回放时注入录制值即可复现）。
		ident := chat.NewRequestIdentity(id, int(n))
		timer.SetRequestIdentity(ident)
		// T3.2/T3.3/T3.5：在**本次实际发出的提示**上落账（约束保留率 + 分段指纹 + 时钟/种子 + 纯净度）。
		// 口径：System/History/Tools 与之下的 InferStream 调用是**同一份对象**（同变量）——
		// 指纹对象必须是"真的发出去的那串字节"，不是另拼一份（H3 的第二半）。
		// Tools 走 sentToolsOf：与 chat_infer 剥掉 __temp__ 标记后的**实际请求体**一致（不把温度标记算进账）。
		if res := chat.ObservePromptCheck(chat.PromptRender{
			Session: id, Round: int(n), Model: model,
			System: sysPrompt, Memory: chat.MemoryBlock(id),
			Tools: sentToolsOf(toolsParam), History: m,
			Sources: history, Identity: ident,
			// T3.4 版本外键 + T3.6 策略（H4/H7）——口径同 chat_strategy.go（本路径的配置事实）
			PromptName: chatPromptName(), PromptLabel: chat.PromptLabelFromEnv(),
			Strategy: chatPromptStrategy(model),
		}); res.System != "" {
			sysPrompt = res.System
		}
		// ⚠ 铁律：**包装不得改变原有语义** —— InferStream 内部对 onDelta 判 nil（非流式路径传 nil），
		// 包一层之后必须保留该保护，否则非流式路径直接空指针 panic（2026-09-16 实测事故）。
		// 第 ① 层（loopcore.callInfer 归一化）已保证内核不再传裸 nil；这里不依赖它 —— 兜底仍判 nil。
		wrapped := wrapObsDelta(timer, onDelta)
		ir, ierr := h.infer.InferStream(chat.WithPinMissing(chat.WithMachine(chat.WithSessionID(ctx, id), pinMachine), onMissing), model, sysForRound, m, wrapped, toolsForRound)
		if ir != nil {
			log.Printf("🧪 SendMessage infer: tools=%d toolCalls=%d content=%d finish=%s", len(toolsForRound), len(ir.ToolCalls), len(ir.Content), ir.Finish)
			// T1.4 批量几何：把上游响应里的 cache_n/prompt_n/cached_tokens/system_fingerprint…
			// 写进本轮观测（拿不到 ⇒ ir.Geometry 为 nil ⇒ 字段缺席，不写 0）。
			timer.SetGeometry(ir.Geometry)
			// T6.2：token 用量落 gen_ai.usage.*（>0 才落；上游不给 ⇒ 字段缺席，不写 0 顶替）
			timer.SetUsage(ir.InputTokens, ir.OutputTokens, ir.ReasoningTokens)
		}
		if ierr != nil {
			timer.SetErrText(ierr.Error()) // 非正常收尾带原文 ⇒ 下次可定案
		}
		timer.Finish(chat.ObsEndReason(ierr))
		if ierr != nil {
			return nil, ierr
		}
		fin := ir.Finish // 上游收尾原因原值（length/tool_calls/stop…）
		if fin == "" {
			fin = "stop" // 空值兜底 ⇒ 保旧行为
		}
		kr := &loopcore.Response{
			Content: ir.Content, Reasoning: ir.Reasoning, Finish: fin,
			TotalTokens:  int64(ir.InputTokens + ir.OutputTokens + ir.ReasoningTokens),
			PromptTokens: ir.InputTokens, // 引擎回报的真值（同上）
			EmptyShells:  ir.EmptyShells,
		}
		for _, tc := range ir.ToolCalls {
			kr.ToolCalls = append(kr.ToolCalls, loopcore.ToolCall{ID: tc.ID, Name: tc.Name, Args: tc.Args, RawArgs: tc.RawArgs})
		}
		return kr, nil
	}
	var tracesMu sync.Mutex
	// ★ 压缩·02（2026-11-05）：与非流式路径同一算式（可写 四量 + 📐 观测行），
	//   不再「流式传空串 ⇒ tools 漏扣」。
	compactRo := chat.CompactThresholdFor(se.Model, sysPrompt, "")
	kres := loopcore.Run(runCtx, loopcore.Config{
		MaxRounds:    chat.MaxToolRounds,
		WallClock:    chat.WallClockFor(se.Model),
		RoundTimeout: chat.RoundTimeoutFor(se.Model),
		// ★ 时间预算闸（设计稿 v0.9）：与非流式路径同一口径 —— 安全底 = 单轮限时的一半。
		BudgetFloor:   chat.RoundTimeoutFor(se.Model) / 2,
		KeepRecent:    3,
		CompactBudget: compactRo.Threshold,
		// ★ GAP-20261124-04：触发用量用**引擎上轮回据**（真值），不再用本地估算。
		// ★ 2026-11-25 修（治本前的最小步）：**绝不能**把 se.InputTokens 当本轮用量 ——
		// 它是会话「终身累计」（chat_session.go 里 `input_tokens = input_tokens + ?`），
		// 只增不减 ⇒ 一旦累计过线，压缩成功后仍判「还超」⇒ 连判 2 次 ⇒ 误报 compression_exhausted
		// （实测：真实历史 58,074，累计 194,757，阈值 109,587 ⇒ 压完照样报废）。
		// ★ 2026-11-25（GAP-20261124-04 治本）：last_prompt_tokens 已作为每轮覆盖写的真值回填到
		// 每轮**覆盖写**，再回填到这里。
		LastPromptTokens: se.LastPromptTokens,
		// ★ 2026-11-07：目标窗口（可用窗口）与触发线分开传 —— compress.Policy.Budget 要的是
		//   「压完要塞进多大的窗口」（与发送面 chatBudgetFor 同一算式），不是「何时该压」。
		CompactWindow: compactRo.Avail,
	}, se.Model, sysPrompt, msgs, loopcore.Deps{
		Infer: inferAdapter,
		// ★ 2026-12-15：只读会话（ec.ReadOnly）⇒ loopcore 豁免「零写盘空转」闸（写不了盘，判据不成立）
		ReadOnly: ec.ReadOnly,
		// ★ 2026-12-15 Mr2109 定：外部网络模型（provider）走标准 OpenAI tools。
		//   对话模式对本地模型 tools 恒空（走提示面工具 + 文本解析 parseTextToolCalls）；
		//   但 DeepSeek 等 provider 在无 API tools 时吐原生 DSML 文本标记，解析器不认
		//   ⇒ 0 次工具调用。⇒ provider id 命中时把 chat.BuildToolsParam() 当 Tools 传下去。
		Tools: func() []map[string]any {
			if chat.IsProviderModel(se.Model) {
				return chat.BuildToolsParam()
			}
			return nil
		}(),
		// 第四路「声明触发」（GAP-20261203-01）：本轮调用方显式要求仓内落件 ⇒ 零落件就是未交付。
		RequireRepoDelivery: req.RequireRepoDelivery,
		PersistMsg: func(rec loopcore.PersistRecord) error {
			// ★ 压缩·12 方案 B：逐步落库 —— 带步骤号 + **真实时间戳**（0 会让新行排到会话最前）；
			//   Content 原样入库（存储面存原文）；错误**原样上抛**给内核（重试一次，再失败整轮报错）。
			_, err := h.store.AddMessage(messageFromPersist(id, rec, se.Model))
			return err
		},
		// ★ 2026-11-25：压缩成功 ⇒ 落一行 compact-log 边界快照（此入口此前不写 ⇒ 恒 0 行）。
		// ★ 压缩开始 ⇒ 标「压缩中」（否则 chat turns 把压缩中报成停滞；GAP-20261125-02）。
		OnCompactStart: func() { MarkSessionCompacting(id, true) },
		OnCompactDone: func(before, after int, mechanism string) {
			_ = h.store.InsertCompactSnapshot(chat.CompactSnapshot{
				SessionID:      id,
				At:             float64(time.Now().Unix()),
				TriggerReason:  "token_budget",
				PreFingerprint: fmt.Sprintf("loopcore:%s:%d:%s", id, before, mechanism),
				TokensUsed:     after,
				TokensAvail:    compactRo.Avail,
			})
		},
		MustSurvive: func() []string {
			var o []string
			for _, c := range chat.SessionConstraints(id) {
				if c.MustSurvive && c.Canonical != "" {
					o = append(o, c.Canonical)
				}
			}
			return o
		},
		// T1.2 观测：会话透给内核（内核侧"工具被隐藏 ⇒ 不执行"这类拒绝要能归因；allow 由工具执行路径记）
		Session: id,
		Hooks:   progHooks,
		CWD:     loopcore.RepoRoot(), // 产出引用的文件解析根（`文件:行` 腿，见 claims_numbers.go）
		Exec: func(ctx context.Context, name string, targs map[string]any) (string, string, error) {
			// ★ 片7：写盘前按其会话补工作树（这条流式闭包原来也不建树）
			if isChatWriteTool(name) && !ec.ReadOnly && GetChatSessionWorkdir(id) == "" && !targetOutsideRepo(targs) {
				wt, werr := ensureChatWorktreeOrErr(id)
				if werr != nil {
					return "", "", werr // ★ fail-closed：建不出树就拒写，✗ 不许回落主树（2026-11-25 事故）
				}
				if wt != "" {
					ec.WorkDir = wt
				}
			}
			// GAP-20261026-02：工具期让位既有 tool_ping（3s 一次）——hb 在此期间不发，不抢同一条通道。
			prog.setPhase("tool")
			defer prog.setPhase("between")
			// P4-36 异步+心跳（工具执行期间 SSE 不断流——UI 实时"执行中 N 秒"）
			type execRes struct {
				content string
				dur     string
				err     error
			}
			startT := time.Now()
			resCh := make(chan execRes, 1)
			go func() {
				var content string
				var dur string
				var execErr error
				// ★ 2026-10-17 二次收窄（GAP-20261017-09）：撤下工具**执行面** fail-closed（与非流式同一条闸）。
				if gErr := chat.ChatExecGuardFace(id, name, targs); gErr != nil {
					resCh <- execRes{"", "", gErr}
					return
				}
				// 批次A(2026-09-10): tool_search 执行器接线（流式主路径）
				if name == "tool_search" {
					agent.ObserveToolAllow(id, name, targs) // T1.2 观测：判定层之外的执行路径同样必须有判定事件
					q, _ := targs["query"].(string)
					content = chat.ToolSearchExecute(q, progRT, 8)
				} else if name == "kb_search" {
					agent.ObserveToolAllow(id, name, targs) // T1.2 观测
					query, _ := targs["query"].(string)
					limit := 10
					if l, ok := targs["limit"].(float64); ok {
						limit = int(l)
					}
					content, execErr = chat.KbSearchExecute(query, limit)
				} else {
					// 乙批验收③修正（2026-09-10）：会话 id 透传（memory 失败计数按会话隔离）
					// ★ 2026-11-04：工具调用没带参数时 targs 为 nil ⇒ 直接写会 panic（stream truncated 的真因之一）。
					if targs == nil {
						targs = map[string]any{}
					}
					targs["_session_id"] = id
					tc := agent.ToolCall{ID: "kernel", Name: name, Args: targs}
					result := ec.ExecuteTool(ctx, name, tc.Args, gate)
					content = result.Content
					// C2: 插话 steer 挂到工具结果
					if st := drainSteer(id); len(st) > 0 {
						content += "\n\n【用户插话·引导】" + strings.Join(st, "\n")
					}
					dur = result.Duration
					if result.Error != "" {
						execErr = fmt.Errorf("%s", result.Error)
					}
				}
				resCh <- execRes{content, dur, execErr}
			}()
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			var res execRes
		waitLoop:
			for {
				select {
				case r := <-resCh:
					res = r
					break waitLoop
				case <-ticker.C:
					pingPayload, _ := json.Marshal(map[string]any{"name": name, "elapsed": int(time.Since(startT).Seconds())})
					writeSSE("tool_ping", string(pingPayload))
				case <-ctx.Done():
					res = execRes{err: fmt.Errorf("cancelled")}
					break waitLoop
				}
			}
			ticker.Stop()
			tracesMu.Lock()
			traces = append(traces, chat.ToolTrace{Round: 0, CallID: "kernel", Name: name, Args: "", Result: res.content, Error: func() string {
				if res.err != nil {
					return res.err.Error()
				}
				return ""
			}(), Duration: res.dur})
			tracesMu.Unlock()
			return res.content, res.dur, res.err
		},
		Events: func(event, payload string) {
			lease.beat() // 执行者心跳（同一判据：事件即进展）
			if event == "delta" {
				// GAP-20261026-02：同一份分片同时进传输层草稿 —— 客户端已经看见的字节，
				// 服务端在中断出口必须还留得住（否则就是「屏幕上有一段、库里什么都没有」）。
				var d struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal([]byte(payload), &d) == nil {
					prog.noteDelta(d.Type, d.Text)
				}
				writeSSE("delta", payload)
				return
			}
			prog.noteEvent(event)
			// #12：压缩读数落观测面（流式路径原本只转 SSE，观测文件里看不到）
			if event == "compact_result" {
				chat.ObsCompactionResultJSON(id, payload)
			}
			writeSSE(event, payload)
		},
	})

	// 内核结果 → 原有落库/收尾形态（result/traces 适配）
	// 批次B(2026-09-10): 中断（abort 或客户端断连）→ 已流出内容落库（不再凭空消失）
	if runCtx.Err() != nil {
		// GAP-20261026-02：中断出口**必须落库已产出**。
		// kres.Content 在工具轮几乎必为空（正文按内核语义进了 kres.Reasoning），
		// 真正「用户已经看见」的那一份在传输层草稿里 —— 两边都取，谁有正文用谁；
		// 两处都没有也**不写空串**：落一条带中断标记的空气泡，好歹是「这轮被打断了」的可查事实。
		pc, pr := stripReasoningFromContent(&chat.InferResult{Content: kres.Content, Reasoning: kres.Reasoning})
		rounds, tools := prog.rounds(), len(kres.Traces)
		var final string
		if strings.TrimSpace(pc) != "" {
			final = pc + "\n\n" + chatTurnExitMark(rounds, tools, true, "")
		} else {
			final = chatFillEmptyContent("", prog.draftText(), rounds, tools, true)
		}
		astID, aerr := h.store.AddMessage(&chat.Message{
			SessionID: id, Role: "assistant",
			Content: final, Reasoning: pr, Model: se.Model,
			Active: true, Timestamp: chatNow(),
		})
		if aerr == nil {
			payload, _ := json.Marshal(map[string]any{
				"message_id": astID, "interrupted": true,
				"out_chars": prog.outCharsCount(), "exit_kind": kres.ExitKind,
				"delivery_verdict": kres.DeliveryVerdict, "delivery_reason": kres.DeliveryReason,
				"delivery_line": kres.DeliveryLine,
			})
			writeSSE("done", string(payload))
		} else {
			payload, _ := json.Marshal(map[string]any{"error": aerr.Error(), "interrupted": true})
			writeSSE("error", string(payload))
		}
		return
	}
	if kres.Err != "" {
		// 推理失败（重试后仍失败）——回滚 user 消息 + SSE 发 error
		_ = h.store.DeleteMessage(id, userMsgID)
		payload, _ := json.Marshal(map[string]any{"error": kres.Err})
		writeSSE("error", string(payload))
		return
	}
	for i := range kres.Traces {
		kres.Traces[i].Round = i + 1
	}
	if len(kres.Traces) > 0 {
		tb, _ := json.Marshal(kres.Traces)
		tracesJSON := string(tb)
		_ = tracesJSON
	}
	chat.DumpInferResult(id, kres.Content, kres.Reasoning) // 取证（默认关，ZERG_DUMP_INFER 开启）
	// 交付轮窄判据切分（Mr2109 语义：思考→工具调用→…→**最后输出正文**）：
	// 正文若以过程叙述开头，把该段并回思考列，正文只留交付内容（判据见 chat/narration_split.go）。
	if narr, nbody := chat.SplitLeadingNarration(kres.Content); narr != "" {
		if kres.Reasoning != "" {
			kres.Reasoning = kres.Reasoning + "\n\n" + narr
		} else {
			kres.Reasoning = narr
		}
		kres.Content = nbody
	}
	// ★ 2026-11-10：内核现在会回 prompt_tokens（Usage.PromptTokens）⇒ 优先用它；
	// 引擎没回（0）才回落总量，并在注释里标明这是回落口径（✗ 静默当成真 input）。
	inTok := kres.Usage.PromptTokens
	if inTok <= 0 {
		inTok = int(kres.Usage.TotalTokens) // 回落：引擎未回报
	}
	result = &chat.InferResult{
		Content: kres.Content, Reasoning: kres.Reasoning,
		InputTokens: inTok,
	}
	traces = traces[:0]
	for _, tr := range kres.Traces {
		tr2 := chat.ToolTrace(tr)
		traces = append(traces, tr2)
		// OBS-3（v2.5.10 前置档②）：工具轮次上日志面（**不改 loopcore** ✓ 只读它交回的轨迹）
		chat.ObsTool(id, tr2.Round, tr2.Name, tr2.Duration, tr2.Error == "", len(traces), chat.MaxToolRounds)
	}
	cur = msgs
	_ = cur
	_ = emptyArgsStreak
	_ = badFormatStreak
	_ = searchStreak
	_ = searchNoUseStreak
	_ = guard
	_ = loopStart
	_ = ec

	// P4-48 最终回答质量检测: content 是推理文本（英文推理开头/无中文——example-35b-v2 通病）→ 重试一次"请用中文直接回答"
	if !isChineseAnswer(result.Content) && len(traces) > 0 {
		// T3.5：这条提醒是**代码注入进提示**的字串 ⇒ 必须过纯净度守卫（提醒里漏 now()/随机数是可判定的）
		//
		// ★ GAP-20261127-04：不许预设「已有工具结果」。
		// 病灶：旧文案无条件写「基于已获取的工具结果」，但 `len(traces) > 0` 只证明**调过工具**，
		// 不证明**拿到了结果** —— 工具全报错时（`tr.Error != ""`），模型会去找不存在的证据 ⇒
		// 反复自问为什么看不到结果 ⇒ 元思考空转烧光预算（实测一类）。
		// ⇒ 按「有没有**成功**回执」分两句：有就据实说，没有就让它说清失败、别硬编。
		okTraces := 0
		for _, tr := range traces {
			if tr.Error == "" {
				okTraces++
			}
		}
		reminder := chineseRetryReminder(okTraces)
		cur = append(cur, map[string]any{"role": "user", "content": reminder})
		var retryRes *chat.InferResult
		// P4-50 重试轮也限时（模型可能继续绕——不答中文——60s 截断）
		retryCtx, retryCancel := context.WithTimeout(runCtx, 60*time.Second)
		// T3.2/T3.3/T3.5：重试是一次**新的请求**（另一份提示）⇒ 另落一笔账（同一套口径）
		retryRound := int(atomic.AddInt64(&obsRound, 1))
		retryIdent := chat.NewRequestIdentity(id, retryRound)
		if res := chat.ObservePromptCheck(chat.PromptRender{
			Session: id, Round: retryRound, Model: se.Model,
			System: sysPrompt, Memory: chat.MemoryBlock(id),
			Tools: nil, History: cur, Reminders: []string{reminder},
			Sources: history, Identity: retryIdent,
			// T3.4 版本外键 + T3.6 策略（H4/H7）——重试是**另一次装配** ⇒ 自带版本外键与步序（step_index +1）
			PromptName: chatPromptName(), PromptLabel: chat.PromptLabelFromEnv(),
			Strategy: chatPromptStrategy(se.Model),
		}); res.System != "" {
			sysPrompt = res.System
		}
		retryRes, _ = h.infer.InferStream(retryCtx, se.Model, sysPrompt, cur, func(deltaType, text string) {
			payload, _ := json.Marshal(map[string]any{"type": deltaType, "text": text})
			writeSSE("delta", string(payload))
		}, []map[string]any{{"__temp__": 0.3}})
		retryCancel()
		if retryRes != nil && retryRes.Content != "" {
			result = retryRes
		}
	}
	// 4. 存 assistant 消息（含工具轨迹——思考分离）
	// P4-31 无工具时存空串（json.Marshal(nil) = "null" 字符串——UI 误判显示"工具调用…"）
	var toolCallsStr string
	if len(traces) > 0 {
		tracesJSON, _ := json.Marshal(traces)
		toolCallsStr = string(tracesJSON)
	}
	// P4-50 Hermes 模式: example-35b-v2 推理写进 content（reasoning_content 空——无 tools 字段时训练格式如此）
	// 2026-09-05 抽公共 stripReasoningFromContent（两路径同构消重复）+ isValidAnswerBody 防误吞正文
	msgContent, msgReasoning := stripReasoningFromContent(result)
	// GAP-20261026-02：墙钟 / 轮超时 / 无进展这些出口都可能**零正文**（正文留在 Reasoning，
	// 或压根没成稿）—— 旧实现照样 AddMessage ⇒ messages 表里稳定出现 content="" 的空气泡。
	// 传输层草稿补齐，永不再写空串。
	if strings.TrimSpace(msgContent) == "" {
		msgContent = chatFillEmptyContent("", prog.draftText(), prog.rounds(), len(traces),
			chatExitInterrupted(kres.ExitKind))
	}
	assistantMsg := &chat.Message{
		SessionID: id, Role: "assistant", Content: msgContent,
		Reasoning: msgReasoning, Model: se.Model,
		TokenCount: result.OutputTokens, Active: true, Timestamp: chatNow(),
		ToolCalls: toolCallsStr,
	}
	astID, err := h.store.AddMessage(assistantMsg)
	if err != nil {
		payload, _ := json.Marshal(map[string]any{"error": err.Error()})
		writeSSE("error", string(payload))
		return
	}
	_ = h.store.TouchSession(id, result.InputTokens, result.OutputTokens, result.ReasoningTokens)
	// 5. 标题自动生成（首轮后——无标题时）
	if se.Title == "" {
		title := autoTitle(req.Content)
		_ = h.store.UpdateSessionTitle(id, title)
		se.Title = title
	}
	// 6. SSE done（含消息 id + 标题 + **落库同一份正文**）
	// ★ GAP-20261017-17：`content` 必给 —— `chat send --json content` 直接读这一格；
	//   ✗ 别取 `result.Content`（那是含 reasoning 的原始串，与 messages 表里落的那一份不同源）。
	donePayload := chatDonePayload(astID, se.Title, msgContent, msgReasoning, result)
	// ★ 交付判（多视角合判）：三路读数并列下发 —— 调用方不必再靠肉眼识别假回执
	donePayload["delivery_verdict"] = kres.DeliveryVerdict
	donePayload["delivery_reason"] = kres.DeliveryReason
	donePayload["delivery_line"] = kres.DeliveryLine
	// T4(2026-11-15)：done 载荷补三格——本轮真跑命令(cmd)/真退码(rc)/关键一行(reading)；
	// cmd 取自本轮最后一条工具调用（traces[len-1] 的 Name+" "+Args）；无工具调用则空串。
	var lastToolCmd string
	if len(traces) > 0 {
		lst := traces[len(traces)-1]
		lastToolCmd = strings.TrimSpace(lst.Name + " " + lst.Args)
	}
	donePayload["cmd"] = lastToolCmd
	var lastToolRC int
	if len(traces) > 0 {
		lastToolRC = traces[len(traces)-1].ExitCode
	}
	donePayload["rc"] = lastToolRC // 来源：ToolTrace.ExitCode（chat_tools.go:49）；无来源时恒 0（ToolCallResult 未捕获进程退出码）
	reading := kres.DeliveryLine
	if strings.TrimSpace(reading) == "" && len(traces) > 0 {
		lines := strings.Split(traces[len(traces)-1].Result, "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.TrimSpace(lines[i]) != "" {
				reading = strings.TrimSpace(lines[i])
				break
			}
		}
	}
	donePayload["reading"] = reading
	// P95 会话自动换血：把「换了」这件事原样回报给客户端（CLI 据此把本轮记到新会话名下）。
	if rot != nil {
		donePayload["rotated_from"] = rot.From
		donePayload["rotated_to"] = rot.To
		donePayload["rotate_reason"] = rot.Reason
		donePayload["rotate_reading"] = rot.Reading.String()
	}
	// C2(2026-09-10): 未命中工具边界的 steer 交还客户端（排队续发——字不丢）
	if st := drainSteer(id); len(st) > 0 {
		donePayload["steer_undrained"] = st
	}
	payload, _ := json.Marshal(donePayload)
	writeSSE("done", string(payload))

	// T7（2026-12-07）：对话「未交付」⇒ 给**父任务**写一条失败事实。
	// 判据抽在 recordChatUndelivered 里，便于单测直接钉（不靠跑真对话）。
	recordChatUndelivered(se.ParentTaskID, kres.DeliveryVerdict, kres.DeliveryReason)
}

// recordChatUndelivered —— 对话未交付 ⇒ 父任务收一条失败事实。
//
// 口径（三选一，别放宽）：
//   - 只记 `undelivered`（`partial` 不记，避免灌水）；
//   - 必须有 `ParentTaskID`（没有消费方就不记）；
//   - 写失败只告警不阻断（账本是旁路，不许把主流程带崩）。
func recordChatUndelivered(parentTaskID, verdict, reason string) {
	if verdict != "undelivered" || parentTaskID == "" {
		return
	}
	if err := failures.Record(failures.Facts{
		Subject:  parentTaskID,
		Kind:     "undelivered",
		Basis:    "api/chat_handlers.go:recordChatUndelivered",
		Evidence: strings.TrimSpace(reason),
		Action:   "report",
	}); err != nil {
		log.Printf("⚠ 失败事实写入失败（不阻断 · task=%s）：%v", parentTaskID, err)
	}
}

// ─────────── 搜索 ───────────

// Search — 会话搜索（FTS5）
func (h *ChatHandlers) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		writeChatJSON(w, http.StatusOK, map[string]any{"results": []any{}})
		return
	}
	session := r.URL.Query().Get("session")
	var results []*chat.SearchResult
	var err error
	if session != "" {
		results, err = h.store.SearchMessagesIn(q, 50, session)
	} else {
		results, err = h.store.SearchMessages(q, 50)
	}
	if err != nil {
		writeChatError(w, http.StatusInternalServerError, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"results": results})
}

// ─────────── 工具 ───────────

// autoTitle — 标题自动生成（首条消息截断——C5 用模型生成）
func autoTitle(content string) string {
	s := strings.TrimSpace(content)
	runes := []rune(s)
	if len(runes) > 20 {
		return string(runes[:20]) + "…"
	}
	return s
}

// chatNow — 当前时间戳（秒）
func chatNow() float64 {
	return float64(time.Now().Unix())
}

// chiURLParam — 取路径参数（chi 官方）
func chiURLParam(r *http.Request, key string) string {
	return chi.URLParam(r, key)
}

// writeChatJSON — JSON 响应
func writeChatJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ───────────────────── GAP-20261026-02：传输层进度面（round / hb / 半成品缓冲）─────────────────────
//
// 病（实测会话 chat_20261104_183022_637e50）：18:32:34 round9 开始 → 120s 零事件 → 18:34:34
// upstream_timeout；断点之后客户端又空等了 151 秒。丢产出的根因不在内核 —— `res.Content` 只在
// 「末轮无工具调用」时由内核赋值，工具轮的正文按内核语义全进 `res.Reasoning` ⇒ 中断出口取
// Content 得空串 ⇒ 不落库；而墙钟出口又无条件 AddMessage ⇒ 稳定产出 content="" 的空气泡。
//
// 本段三条铁律（GAP-20261026-02 硬约束）：
//
//	① 只活在 HTTP 传输层 —— 不进 loopcore、不进 Deps.Events 的内核语义、不进 msgs/checkpoint；
//	② 报出去的**全是可判事实**（轮次边界、距上次进展多久、吐了多少字），不做「还在跑」的推断；
//	   progress_age_ms 超 90s 由 stalled 显式标出 ⇒「卡死」与「在跑」在帧里就能区别；
//	③ 草稿只收**已经发给客户端的 output 分片** —— 服务端内存里多留一份，不改变任何推理语义。
const (
	// chatEvRound —— 每轮模型请求边界一次：{"round","turn_ms","out_chars"}
	chatEvRound = "round"
	// chatEvHeartbeat —— 5s 一次（工具期让位既有 tool_ping）：{"seq","phase","round","turn_ms",
	// "phase_ms","progress_age_ms","out_chars","last_event","last_event_age_ms","stalled"}
	chatEvHeartbeat = "hb"

	// chatProgressStallMS —— 「这么久没有任何可判进展」的判死阈值。本端只做**标注**，
	// 不打断任何东西（打断与否的唯一真源仍在内核的 no_progress/墙钟）。
	chatProgressStallMS = int64(90_000)

	chatDraftCapBytes  = 256 << 10 // 草稿上限（防长任务把内存吃穿）
	chatDraftTailRunes = 8000      // 落库只留尾部（打断时的过程草稿，不冒充结论）
)

// chatHeartbeatEvery — 心跳周期。变量形态只为让测试把 5s 压到毫秒级；生产值不随任何配置漂移。
var chatHeartbeatEvery = 5 * time.Second

// chatTurnProgress — 一轮对话的传输层进度账本（轮号 / 心跳 / 已发出正文的副本）。
// 并发：Events 回调与工具执行都跑在 handler 协程；心跳协程只读本结构 ⇒ 全字段加锁。
type chatTurnProgress struct {
	mu      sync.Mutex
	sink    func(evType, data string)
	now     func() time.Time
	hbEvery time.Duration

	turnStart    time.Time
	phase        string
	phaseStart   time.Time
	lastProgress time.Time
	lastEvent    string
	lastEventAt  time.Time

	round    int
	outChars int
	seq      int

	draft    strings.Builder
	closed   bool
	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// newChatTurnProgress — sink 为 nil 时只记账、不起心跳协程（非流式/无 SSE 场景复用同一本账）。
func newChatTurnProgress(sink func(evType, data string)) *chatTurnProgress {
	now := time.Now
	p := &chatTurnProgress{
		sink: sink, now: now, hbEvery: chatHeartbeatEvery,
		phase: "model", stopCh: make(chan struct{}), doneCh: make(chan struct{}),
	}
	p.turnStart = now()
	p.phaseStart = p.turnStart
	p.lastProgress = p.turnStart
	p.lastEvent = "turn_start"
	p.lastEventAt = p.turnStart
	if sink != nil {
		go p.heartbeatLoop()
	} else {
		close(p.doneCh)
	}
	return p
}

// heartbeatLoop — 固定周期发 hb。工具期由 emitHeartbeat 自己让位（tool_ping 已在那条通道上）。
func (p *chatTurnProgress) heartbeatLoop() {
	defer close(p.doneCh)
	every := p.hbEvery
	if every <= 0 {
		every = 5 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-t.C:
			p.emitHeartbeat()
		}
	}
}

// nextRound — 轮次边界：轮号 +1（从 1 起）、重置进展计时、发一次 round 事件。
func (p *chatTurnProgress) nextRound() int {
	p.mu.Lock()
	p.round++
	n := p.round
	nowT := p.now()
	p.phase, p.phaseStart = "model", nowT
	p.lastProgress = nowT
	p.lastEvent, p.lastEventAt = "round_start", nowT
	payload, _ := json.Marshal(map[string]any{
		"round":     n,
		"turn_ms":   nowT.Sub(p.turnStart).Milliseconds(),
		"out_chars": p.outChars,
	})
	sink := p.sink
	p.mu.Unlock()
	if sink != nil {
		sink(chatEvRound, string(payload))
	}
	return n
}

// setPhase — 阶段切换（model / tool / between）。切阶段本身就是「引擎在动」的可判事实。
func (p *chatTurnProgress) setPhase(phase string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.phase == phase {
		return
	}
	nowT := p.now()
	p.phase, p.phaseStart = phase, nowT
	p.lastProgress = nowT
	p.lastEvent, p.lastEventAt = "phase:"+phase, nowT
}

// noteDelta — 收下**已经发给客户端**的 output 分片：计字数 + 进草稿 + 重置进展计时。
func (p *chatTurnProgress) noteDelta(deltaType, text string) {
	if deltaType != "output" || text == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	nowT := p.now()
	p.outChars += len([]rune(text))
	p.lastProgress = nowT
	p.lastEvent, p.lastEventAt = "delta", nowT
	p.draft.WriteString(text)
	if p.draft.Len() > chatDraftCapBytes {
		s := chatTailBytes(p.draft.String(), chatDraftCapBytes)
		p.draft.Reset()
		p.draft.WriteString(s)
	}
}

// noteEvent — 记一条内核事件的事实（只读事件名，不改内核语义）；「引擎确实动过」的几类重置计时。
func (p *chatTurnProgress) noteEvent(event string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	nowT := p.now()
	p.lastEvent, p.lastEventAt = event, nowT
	switch event {
	case "tool", "tool_start", "retry", "retry_done", "resume":
		p.lastProgress = nowT
	}
}

// emitHeartbeat — 发一帧 hb。工具期不发（让位 tool_ping），但计时照走，切回来第一帧就能看出空窗多久。
func (p *chatTurnProgress) emitHeartbeat() {
	p.mu.Lock()
	if p.closed || p.phase == "tool" {
		p.mu.Unlock()
		return
	}
	nowT := p.now()
	p.seq++
	ageMS := nowT.Sub(p.lastProgress).Milliseconds()
	payload, _ := json.Marshal(map[string]any{
		"seq":               p.seq,
		"phase":             p.phase,
		"round":             p.round,
		"turn_ms":           nowT.Sub(p.turnStart).Milliseconds(),
		"phase_ms":          nowT.Sub(p.phaseStart).Milliseconds(),
		"progress_age_ms":   ageMS,
		"out_chars":         p.outChars,
		"last_event":        p.lastEvent,
		"last_event_age_ms": nowT.Sub(p.lastEventAt).Milliseconds(),
		"stalled":           ageMS >= chatStallMSFor(p.phase),
	})
	sink := p.sink
	p.mu.Unlock()
	if sink != nil {
		sink(chatEvHeartbeat, string(payload))
	}
}

func (p *chatTurnProgress) rounds() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.round
}

func (p *chatTurnProgress) outCharsCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.outChars
}

// draft — 已发出正文的副本（未清洗；落库前过 chatDraftClean）。
func (p *chatTurnProgress) draftText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.draft.String()
}

// stop — 收掉心跳协程（幂等；最多等 2s，绝不因为心跳把 handler 拖住）。
func (p *chatTurnProgress) stop() {
	if p.sink == nil {
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.mu.Unlock()
	p.stopOnce.Do(func() { close(p.stopCh) })
	select {
	case <-p.doneCh:
	case <-time.After(2 * time.Second):
	}
}

// chatTailBytes — 取尾部 n 字节，且不把多字节字符切两半。
func chatTailBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && (s[i]&0xC0) == 0x80 { // 落在续字节 ⇒ 往后挪到下一个字符边界
		i++
	}
	return s[i:]
}

var chatToolCallBlockRE = regexp.MustCompile(`(?s)<tool_call>.*?</tool_call>`)

// chatDraftClean — 草稿落库前的清洗：去 XML 工具块、去首尾空白、只留尾部 8K rune。
func chatDraftClean(s string) string {
	s = chatToolCallBlockRE.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > chatDraftTailRunes {
		s = strings.TrimSpace(string(r[len(r)-chatDraftTailRunes:]))
	}
	return s
}

// chatTurnExitMark — 中断/未成稿标记。可判事实三个：停在第几轮、执行了几次工具、有没有正文。
// 串形固定（测试与 CLI 都按「已中断 · 停在第 N 轮」认）：（已中断 · 停在第 9 轮 · 已执行 30 次工具）
func chatTurnExitMark(round, tools int, interrupted bool, tail string) string {
	if round < 0 {
		round = 0
	}
	if tools < 0 {
		tools = 0
	}
	head := "未成稿"
	if interrupted {
		head = "已中断"
	}
	return fmt.Sprintf("（%s · 停在第 %d 轮 · 已执行 %d 次工具%s）", head, round, tools, tail)
}

// chatExitInterrupted — 内核出口是否属于「被打断」。natural / bad_format 是内核走完全程的
// 两种收尾；其余（wall_clock / round_timeout / no_progress / max_rounds / stream_broken…）
// 都是被某道闸掐断 —— 只判出口名这个事实，不推断原因。
func chatExitInterrupted(exitKind string) bool {
	switch exitKind {
	case "", "natural", "bad_format":
		return false
	}
	return true
}

// chatFillEmptyContent — 出口统一补齐：正文为空时**永不返回空串**。
// 传输层草稿是「客户端确实收到过的那一份」；连草稿都没有就只落标记 —— 空串气泡从此不再入库。
func chatFillEmptyContent(content, draft string, round, tools int, interrupted bool) string {
	if strings.TrimSpace(content) != "" {
		return content
	}
	d := chatDraftClean(draft)
	if d == "" {
		return chatTurnExitMark(round, tools, interrupted, " · 未产出正文")
	}
	return d + "\n\n" + chatTurnExitMark(round, tools, interrupted, " · 以上为过程草稿，不是结论")
}

// writeChatError — 错误响应
func writeChatError(w http.ResponseWriter, status int, err error) {
	msg := "未知错误"
	if err != nil {
		msg = err.Error()
	}
	writeChatJSON(w, status, map[string]any{"error": msg})
}

// errOrMsg — err 为 nil 时用默认消息
func errOrMsg(err error, def string) error {
	if err != nil {
		return err
	}
	return &chatErr{msg: def}
}

type chatErr struct{ msg string }

func (e *chatErr) Error() string { return e.msg }

// isChineseAnswer — 判断回答是否含中文（模型推理文本常为英文——回答应为中文）
func isChineseAnswer(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

// sentToolsOf — 复算 chat_infer 真正塞进请求体的工具定义（剥掉 __temp__ 温度标记的那一步）。
//
// 为什么要它：T3.3 的分段账要求指纹对象是"**渲染后实际发送的**那串字节"。温度标记
// （`{"__temp__":0.3}`）只在 core 内部传递、**不会**进请求体（chat_infer 会剥掉）⇒
// 提示账里也不能把它算进 tools 段，否则账与事实对不上（账比事实多一段 = 假账）。
func sentToolsOf(tools []map[string]any) []map[string]any {
	if len(tools) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		if _, isTemp := t["__temp__"]; isTemp {
			continue
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// wrapObsDelta — OBS-1 轮次计时的 onDelta 包装器。
//
// **必须 nil-safe**：InferStream 允许 onDelta 为 nil（非流式路径），包装后若无条件调用，
// 非流式路径会空指针 panic ⇒ handler 静默死掉 ⇒ 客户端看到"半句话 + 断开"、助手回复不落库。
// 这条是 2026-09-16 实测事故的直接教训，配有用例 TestWrapObsDeltaNilSafe 守门。
//
// nil 语义一律走 loopcore.EmitDelta（真 nil 跳过 / 非 nil 原样透传）——本包内**不得**再出现
// 对可选回调的直接调用（机检守卫：TestOptionalCallbackCallsAreNilGuarded）。
func wrapObsDelta(timer *chat.ObsTimer, onDelta func(deltaType, text string)) func(deltaType, text string) {
	// 注意：即使 onDelta 为 nil，也**必须返回非 nil 的包装器** —— InferStream 只有在 onDelta
	// 非 nil 时才回调；返回 nil 会让计时器不再记分块（观测面丢数据）。
	return func(deltaType, text string) {
		timer.MarkChunk()
		loopcore.EmitDelta(onDelta, deltaType, text)
	}
}

// historyMsg — 把库里的一条历史消息转成发给引擎的 message。
//
// ⚠ 铁律（2026-09-17 实测事故后立）：**思考只能分开，不能合并**（Mr2109：思考不能关）。
// assistant 消息必须把思考放进 `reasoning_content`；否则 Qwen3 等官方模板在
// "无 reasoning_content 且无标签"时会把整段思考当正文 ⇒ 模型照抄该口吻 ⇒ 正文污染、复读。
// 证据：修复前实际请求体里历史 assistant 的键恒为 ['content','role']（27/27 条）。
// messageFromPersist — 内核逐步落库记录 → chat.Message。
//
// ★ 2026-11-07（GAP-20261107-12）：过去这两个 PersistMsg 闭包只搬 role/content/step，
//
//	rec.Meta 里的 tool_calls / tool_call_id / tool_name **整袋丢掉**。后果（实测
//	chat_20261107_174744_a1340f）：27 条 assistant 逐步行 tool_calls 全空、27 条 tool 行
//	tool_name/tool_call_id 全空 ⇒ 历史重装时工具结果成孤儿，模型看不到稳定配对。
//	记账字段一律原样搬运；执行逻辑不经过这里（命令怎么跑不变）。
func messageFromPersist(id string, rec loopcore.PersistRecord, model string) *chat.Message {
	m := &chat.Message{
		SessionID: id, Role: rec.Role, Content: rec.Content,
		Model: model, Active: true, StepIndex: rec.Step, Timestamp: chatNow(),
	}
	if len(rec.Meta) == 0 {
		return m
	}
	if v, ok := rec.Meta["tool_calls"]; ok && v != nil {
		if b, err := json.Marshal(v); err == nil && string(b) != "null" {
			m.ToolCalls = string(b)
		}
	}
	if s, ok := rec.Meta["tool_call_id"].(string); ok {
		m.ToolCallID = s
	}
	if s, ok := rec.Meta["tool_name"].(string); ok {
		m.ToolName = s
	}
	return m
}

// standardToolCalls — 从库里 tool_calls 列挑出**标准 OpenAI 形态**的调用（其余一律丢弃）。
func standardToolCalls(arr []any) []any {
	out := make([]any, 0, len(arr))
	for _, v := range arr {
		obj, ok := v.(map[string]any)
		if !ok {
			continue
		}
		id, _ := obj["id"].(string)
		fn, ok := obj["function"].(map[string]any)
		if strings.TrimSpace(id) == "" || !ok || fn == nil {
			continue
		}
		out = append(out, obj)
	}
	return out
}

func historyMsg(m *chat.Message) map[string]any {
	content := m.Content
	// #03：有剪枝版就发剪枝版；原文永远在库里（Content），不写回、不覆盖。
	if m.Pruned != "" {
		content = m.Pruned
	}
	// ★ #08（2026-11-05）：可疑摘要（suspect=summary_injection）在**发送面**降级为引用块——
	//   库里原文一字不动；模型看到的是「以下为摘要（未执行）」+ > 引用，不再是可执行指令。
	content = chat.DegradeSummaryIfSuspect(m.Suspect, content)
	out := map[string]any{"role": m.Role, "content": content}
	// ★ 2026-11-07（GAP-20261107-12）：**配对记账**随历史一起发。
	//   · tool 行带 tool_call_id ⇒ 不再被端点当孤儿丢掉/被 SanitizeMessages 按条数猜配；
	//   · assistant 行带 tool_calls（库里存的就是 loopcore 造的那一份）⇒ 调用与结果同 id 可对。
	//   只补字段，正文/剥残片逻辑一字未动；老库没有这些字段时行为与改动前逐字节一致。
	if m.Role == "tool" {
		if id := strings.TrimSpace(m.ToolCallID); id != "" {
			out["tool_call_id"] = id
		}
		return out
	}
	if m.Role != "assistant" {
		return out
	}
	if tc := strings.TrimSpace(m.ToolCalls); tc != "" && tc != "null" {
		var arr []any
		if json.Unmarshal([]byte(tc), &arr) == nil {
			// ★ 只发**标准形态**（`{id, type:function, function:{name, arguments}}`）。
			//   收尾那条 assistant 的 tool_calls 列存的是 `chat.ToolTrace`（给 UI 的轨迹），形态不同；
			//   把它当调用发出去会让严格端点报「tool_calls 后面没跟 tool 消息」。形态不合 ⇒ 一个都不发。
			if calls := standardToolCalls(arr); len(calls) > 0 {
				out["tool_calls"] = calls
			}
		}
	}
	rc, clean := chat.SplitReasoningForHistory(m.Content, m.Reasoning)
	// ★ 压缩·01（2026-11-05）：坏格式轮的正文残片**只在这里剥** —— 库里原文一字不动（存储/发送分离），
	//   不剥就每轮回灌一遍 `<tool_call><function=…`，接下来几轮持续变差。
	// ★ 2026-11-05 收口：剥之前先过 IsBadToolRound（assistant ∧ tool_calls 空 ∧ 行首信封）——
	//   不设这道闸，正常轮里被引用的 `<function=` 片段会被当痕迹剥掉（实测 30 条正常轮里 7 条被误剥）。
	if bad, _ := chat.IsBadToolRound(m.Content, m.ToolCalls); bad {
		if stripped, ok := chat.StripBadRound(clean, m.ToolCalls); ok {
			clean = stripped
		}
		// reasoning 走 StripBadReasoning（真库 21 条 assistant 的思考里带同一族残片）。
		rc = chat.StripBadReasoning(rc)
	}
	out["content"] = chat.DegradeSummaryIfSuspect(m.Suspect, clean)
	if rc != "" {
		out["reasoning_content"] = rc
	} else if _, hasTC := out["tool_calls"]; hasTC {
		// ★ 2026-12-15（Hermes 同款 must-echo 兜底）：DeepSeek 思考模式要求每个
		//   assistant(tool_calls) 轮带非空 reasoning_content，缺了 400 ⇒ 缺失补 " "（不编内容）。
		out["reasoning_content"] = " "
	}
	return out
}

// chatKernelToolExec —— 内核执行工具的统一入口（★ 2026-11-18 抽出，纯去重）。
//
// RunTurnCore 里原本内联这段闭包；抽成函数只为让「对话面」与「任务面」共用同一份实现，
// 避免日后一边改、一边漏（当前调度器经 chatRunner 也走 RunTurnCore，因此本来就带工具面）。
func chatKernelToolExec(ctx context.Context, name string, targs map[string]any) (string, string, error) {
	// ★ 片7 补漏：内核入口原来硬写全局 ChatToolsWorkDir —— 会话登记的工作树（以及懒建树）在这儿被绕开，
	// 于是「对话改的仍是主干」。现在：会话有登记 ⇒ 用它；没有且这次是写盘工具 ⇒ 懒建树。
	wd := chat.ChatToolsWorkDir
	if sid, _ := targs["_session_id"].(string); sid != "" {
		if w := GetChatSessionWorkdir(sid); w != "" {
			wd = w
		} else if isChatWriteTool(name) {
			// ★ fail-closed（2026-11-25）：建不出树 ⇒ 拒写，✗ 不许用全局主干目录顶替。
			wt, werr := ensureChatWorktreeOrErr(sid)
			if werr != nil {
				return "", "", werr
			}
			if wt != "" {
				wd = wt
			}
		}
	}
	ec := agent.NewExecContext(wd)
	tc := agent.ToolCall{ID: "kernel", Name: name, Args: targs}
	start := time.Now()
	res := ec.ExecuteTool(ctx, name, tc.Args, nil)
	var eerr error
	if res.Error != "" {
		eerr = fmt.Errorf("%s", res.Error)
	}
	return res.Content, time.Since(start).String(), eerr
}

// destructiveGitRE —— 会改动工作区/git 状态的命令（任务车道一律禁）。
var destructiveGitRE = regexp.MustCompile(`\bgit\s+(stash|checkout|reset|clean|revert|switch)\b`)

// taskKernelToolExec —— 任务车道的执行口：在通用执行口外面加一道**禁改 git 状态**的闸。
//
// ★ 2026-11-19 实测事故：mirror 任务第 3 步自己跑了 `git stash`（想把树弄干净做验证），
// 把自己的改动连工作区一起藏了 ⇒ 判据失败、连试 3 次转人工。任务只该读写文件与跑构建测试，
// 不该复位/暂存整个仓库。
func taskKernelToolExec(ctx context.Context, name string, targs map[string]any) (string, string, error) {
	for _, v := range targs {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if m := destructiveGitRE.FindString(s); m != "" {
			log.Printf("⛔ scheduler: 任务车道拒执改 git 状态：%q", m)
			return "", "", fmt.Errorf("任务车道禁止改 git 状态（%q）—— 只许读写文件、跑构建与测试；要复位代码请人来做", m)
		}
	}
	return chatKernelToolExec(ctx, name, targs)
}

// RunTurnCore —— 供调度器（无 http）跑一轮：发一条用户消息并跑到结束。
// 返回 exitKind（内核结束原因）、delivered（是否真交付）、err。
// 最小必要构造：照抄 send 路径 loopcore.Run 的 Deps 装配，仅保留内核真正需要的
// Infer / PersistMsg / MustSurvive，去掉 SSE·心跳·steer 等 http 层依赖（Exec 留 nil = 纯对话，
// 模型无工具调用即自然收尾）。不依赖 se/sseMu/writeSSE/prog/ec/drainSteer 任一 http 字段。
// RunTurnCore —— 任务执行体的会话入口。回执五格：退出原因 / 是否已交付 / 正文 / 首轮是否已写盘（C4a-2）/ 错误。
func (h *ChatHandlers) RunTurnCore(ctx context.Context, sessionID, model, prompt string) (string, bool, string, bool, error) {
	// 系统提示：按会话冻结键取（nil rt ⇒ 按机器定格式 + 按会话冻结提示）。
	sysPrompt := h.store.SessionSystemPrompt(sessionID, chatSystemPromptResolved(), model, nil)
	// 本轮只发一条用户消息。
	msgs := []map[string]any{{"role": "user", "content": prompt}}

	// 最小 infer 适配：只走 Infer 主调 + 构造 loopcore.Response（无 SSE/观测）。
	inferAdapter := func(ctx context.Context, model, sysP string, m []map[string]any,
		onDelta func(deltaType, text string), toolsParam []map[string]any) (*loopcore.Response, error) {
		ir, ierr := h.infer.Infer(chat.WithSessionID(ctx, sessionID), model, sysP, m)
		if ierr != nil {
			return nil, ierr
		}
		fin := ir.Finish // 上游收尾原因原值（length/tool_calls/stop…）
		if fin == "" {
			fin = "stop" // 空值兜底 ⇒ 保旧行为
		}
		kr := &loopcore.Response{
			Content:      ir.Content,
			Reasoning:    ir.Reasoning,
			Finish:       fin,
			TotalTokens:  int64(ir.InputTokens + ir.OutputTokens + ir.ReasoningTokens),
			PromptTokens: ir.InputTokens,
			EmptyShells:  ir.EmptyShells,
		}
		for _, tc := range ir.ToolCalls {
			kr.ToolCalls = append(kr.ToolCalls, loopcore.ToolCall{ID: tc.ID, Name: tc.Name, Args: tc.Args, RawArgs: tc.RawArgs})
		}
		return kr, nil
	}

	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	// 最小必要构造：Config 取对话默认值（MaxRounds 10 / WallClock 600s / RoundTimeout 120s）。
	log.Printf("🔎 RunTurnCore: model=%q sid=%s msgs=%d tools=%d", model, sessionID, len(msgs), len(chat.BuildToolsParam()))
	// ★ 2026-11-23（Mr2109 定）：**任务路径也必须按模型窗口算压缩预算**。
	//
	// 病：对话路径（HandleChat*）一直传 `CompactBudget/CompactWindow`，而这条任务路径没传 ⇒
	//   loopcore 落到缺省 `compactDefaultBudget=32000`。实测：262K 窗口的 example-35b-v2-1.5 在任务里只用
	//   32K（12%），提示+工具面几轮撞线，连压 2 次仍超 ⇒ 11 轮就 `compression_exhausted`，
	//   29 条任务全部“跑不动”，看着像模型不行，其实是预算给错了。
	//
	// 口径（Mr2109 拍板）：**预算 = 可用窗口的一半**（可用 = ctx − system − tools − 输出预留 − 安全余量）。
	//   一半是折中：预算太小 ⇒ 压缩频繁（每次压缩都是一次完整推理，更慢且丢信息）；
	//   预算太大 ⇒ prefill 更长。半窗能让常规任务几乎不触发压缩。
	//   `ZERG_CHAT_COMPACT_BUDGET`（正整数 token）显式覆盖，运维可临时收紧/放宽。
	compactRo := chat.CompactThresholdFor(model, sysPrompt, "")
	taskBudget, taskAvail := taskCompactBudget(model, sysPrompt, os.Getenv)
	if compactRo.Avail <= 0 {
		taskAvail = compactRo.Avail
	}
	log.Printf("📐 RunTurnCore 压缩预算: ctx=%d 固定开销=%d 可用=%d ⇒ 预算=%d（半窗 · env 覆盖=%q）",
		compactRo.Ctx, compactRo.Ctx-taskAvail, taskAvail, taskBudget, os.Getenv(EnvTaskCompactBudget))
	kres := loopcore.Run(runCtx, loopcore.Config{
		MaxRounds:     0,                  // Mr2109 2026-11-17 定：任务执行器**不设轮数上限**，靠墙钟兜底
		WallClock:     1800 * time.Second, // 30 分钟墙钟
		RoundTimeout:  300 * time.Second,  // 单轮 5 分钟
		KeepRecent:    3,
		CompactBudget: taskBudget,      // 触发线（半窗）
		CompactWindow: compactRo.Avail, // 压完要塞进的目标窗口
	}, model, sysPrompt, msgs, loopcore.Deps{
		Infer: inferAdapter,
		// C5：本轮未 delivered 时把内核判定落进会话，下一轮模型看得见自己的账。
		PersistVerdictNotice: true,
		PersistMsg: func(rec loopcore.PersistRecord) error {
			_, err := h.store.AddMessage(messageFromPersist(sessionID, rec, model))
			return err
		},
		// ★ 2026-11-25：压缩成功 ⇒ 落一行 compact-log 边界快照（任务执行入口，此前不写）。
		// ★ 压缩开始 ⇒ 标「压缩中」（否则 chat turns 把压缩中报成停滞；GAP-20261125-02）。
		OnCompactStart: func() { MarkSessionCompacting(sessionID, true) },
		OnCompactDone: func(before, after int, mechanism string) {
			_ = h.store.InsertCompactSnapshot(chat.CompactSnapshot{
				SessionID:      sessionID,
				At:             float64(time.Now().Unix()),
				TriggerReason:  "token_budget",
				PreFingerprint: fmt.Sprintf("loopcore:%s:%d:%s", sessionID, before, mechanism),
				TokensUsed:     after,
				TokensAvail:    compactRo.Avail,
			})
		},
		// 压缩后必须仍在的约束（会话约束登记表）。
		MustSurvive: func() []string {
			var o []string
			for _, c := range chat.SessionConstraints(sessionID) {
				if c.MustSurvive && c.Canonical != "" {
					o = append(o, c.Canonical)
				}
			}
			return o
		},
		Session: sessionID,           // 只用于观测
		CWD:     loopcore.RepoRoot(), // 产出引用的文件解析根
		// U1（2026-11-16）：执行器必须有工具面 —— 否则模型写不出报告，
		// 每条任务都被验收判「假完成（报告文件不存在）」。
		Tools: chat.BuildToolsParam(),
		// ★ 片7 补漏②：RunTurnCore 的执行口原来**不告诉工具「这是哪个会话」**，
		// 于是 chatKernelToolExec 拿不到会话 ⇒ 树永远绕不过去（任务面同样受害）。
		// 这里把 sessionID 注入 targs（与 chat_handlers 另两处同口径）。
		Exec: func(ctx context.Context, name string, targs map[string]any) (string, string, error) {
			if targs == nil {
				targs = map[string]any{}
			}
			if _, ok := targs["_session_id"]; !ok {
				targs["_session_id"] = sessionID
			}
			return taskKernelToolExec(ctx, name, targs)
		},
		// ★ 2026-12-12（P0 · GAP-20261212-06）：任务面**接上**事件口 —— 此前这里没有 Events，
		//   loopcore 的 `emit("tool", …)` 只在 `d.Events != nil` 时转发 ⇒ 任务跑起来后
		//   工具动作**当场蒸发**，界面与 `task show` 只能看到终态。
		//   现在落成 trace（append-only · 旁路，写失败不改业务退码），供 `zerg task trace` 与界面读。
		Events: func(event, payload string) {
			switch event {
			case "tool_start", "tool":
				ev := TaskTraceFromPayload(sessionID, event, payload)
				// ★ 2026-12-12 实测：执行期会话 id 与任务的 SessionID **不是同一个**（任务会开子会话）
				//   ⇒ trace 必须按任务 id 落，否则 `task activity` 永远读不到。taskID 经 ctx 传下来。
				ev.TaskID = TaskIDFromCtx(ctx)
				AppendTaskTrace(ev)
			}
		},
	})

	delivered := kres.DeliveryVerdict == "delivered"
	// ★ 2026-11-26（GAP-20261123-04）：压缩耗尽不再「整轮白跑」——先落检查点（真源），
	//   下一轮/新会话据此接手；本片只做**落检查点**（自动续跑另起一片，见缺口残面）。
	if kres.ExitKind == "compression_exhausted" {
		writeCompressionCheckpoint(sessionID, kres.ExitKind, kres.Content, kres.Err)
	}
	log.Printf("🔬 RunTurnCore: exit=%q verdict=%q contentLen=%d err=%q", kres.ExitKind, kres.DeliveryVerdict, len(kres.Content), kres.Err)
	if kres.Err != "" {
		return kres.ExitKind, delivered, kres.Content, kres.FirstRoundWroteFile, fmt.Errorf("%s", kres.Err)
	}
	return kres.ExitKind, delivered, kres.Content, kres.FirstRoundWroteFile, nil
}

// chatTurnMaxWall —— 单轮的服务器侧墙钟上限（GAP-20261123-06 兜底）。
// 默认 45 分钟（≥ CLI 默认 --timeout 25m，不至于把正常长轮掐掉）；
// ZERG_CHAT_TURN_MAX 可覆盖（10m / 90m 之类），非法值忽略并回落默认（✗ 不因环境变量写错就无上限）。
func chatTurnMaxWall() time.Duration {
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_TURN_MAX")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
		log.Printf("⚠ chat: ZERG_CHAT_TURN_MAX=%q 解析失败（要 10m/90m 之类）⇒ 回落默认 45m", v)
	}
	return 45 * time.Minute
}

// ── 会话写旗标闸（工作树隔离第 ④ 步）────────────────────────────────────────
//
// 有树的子会话：命中 write-flag 黑名单且目标指向远端/主干 ⇒ 拒执（rc=2），根本不下发。
//   - push：任何情况都拒（不分分支）——本仓含公开仓，一次误 push ≈ 对外发布。
//   - merge：拒（合并即动主干）。
//   - checkout / reset：仅当参数点名 main/master/origin/* 时拒。
//     commit / add / reset(本分支) 落在自家分支 ⇒ 不命中目标语义 ⇒ 放行；无树主会话整道短路。
//
// ★ hit-list 与 tokenizer 复刻 cmd/zerg/family_repo.go 的 repoWriteWords/repoWriteHits；
//
//	internal 包无法 import cmd（main 包），故在此自留一份保守清单并标注同源关系。
var sessionWriteFlagWords = []string{
	"add", "commit", "push", "stage", "amend", "tag", "fetch", "pull", "clone",
	"merge", "rebase", "reset", "revert", "checkout", "restore", "clean", "rm",
	"mv", "apply", "stash", "update-index", "write-tree", "hash-object", "gc",
	"prune", "repack", "unlock", "commit-tree", "symbolic-ref-set", "config-set",
}

func sessionRepoWriteHits(orig []string) []string {
	var hits []string
	for _, tok := range orig {
		t := strings.TrimSpace(tok)
		if t == "" || t == "--" {
			continue
		}
		name := strings.ToLower(strings.Split(strings.TrimLeft(t, "-"), "=")[0])
		if name == "" {
			continue
		}
		if !strings.HasPrefix(t, "-") && strings.ContainsAny(t, "/.,") {
			continue
		}
		for _, w := range sessionWriteFlagWords {
			if name == w {
				hits = append(hits, t)
				break
			}
		}
	}
	return hits
}

// argStrings —— 取 targs 顶层/一层嵌套的 string 值（repo 参数多为单字符串）。
func argStrings(targs map[string]any) []string {
	var out []string
	for _, v := range targs {
		switch s := v.(type) {
		case string:
			out = append(out, s)
		case map[string]any:
			for _, vv := range s {
				if ss, ok := vv.(string); ok {
					out = append(out, ss)
				}
			}
		}
	}
	return out
}

// sessionWriteGateBlocks —— 该不该拒：**按 argv 里的写词判，不按工具名判**。
//
// ★ 实测教训（本片自测抓到的）：工具名恒为 `zerg`/`fs_*`，`push` 藏在**参数**里；
//
//	早先那版拿 `name == "push"` 判 ⇒ push 永远拦不住（闸是空的）。现在：
//	· 命中 push / merge ⇒ 一律拒（push 不分分支；merge 即动主干）
//	· 命中 checkout / reset / rebase / restore ⇒ 仅当参数点名 main/master/origin 才拒
//	· 其余写词（commit/add/…）⇒ 放行（自保）
func sessionWriteGateBlocks(argv []string) bool {
	hits := sessionRepoWriteHits(argv)
	if len(hits) == 0 {
		return false
	}
	needMain := false
	for _, h := range hits {
		n := strings.ToLower(strings.Split(strings.TrimLeft(strings.TrimSpace(h), "-"), "=")[0])
		switch n {
		case "push", "merge":
			return true
		case "checkout", "reset", "rebase", "restore":
			needMain = true
		}
	}
	if !needMain {
		return false
	}
	for _, a := range argv {
		p := strings.Trim(strings.ToLower(a), "-")
		switch p {
		case "main", "master", "origin/main", "origin/master", "origin":
			return true
		}
	}
	return false
}

// chineseRetryReminder —— 「英文推理 → 请用中文直接回答」那一发的提示文案（纯函数，可单测）。
//
// ★ GAP-20261127-04：不许预设「已有工具结果」。
// 调用点条件只保证「调过工具」（`len(traces) > 0`），**不保证拿到了结果** ——
// 工具全报错时若还说「基于已获取的工具结果」，模型会去找不存在的证据 ⇒
// 反复自问为什么看不到 ⇒ 元思考空转烧光预算。
//
// okTraces = 有**成功**回执（`Error == ""`）的工具调用条数。
func chineseRetryReminder(okTraces int) string {
	if okTraces > 0 {
		return "（你的上一条输出是思考过程——不是回答。请用中文直接回答用户的问题——基于已获取的工具结果——简洁总结。）"
	}
	// 零成功回执：让它说清失败，别硬编（也不许反复自问）。
	return "（你的上一条输出是思考过程——不是回答。请用中文直接回答用户的问题——本轮工具调用均未成功、没有可用回执；请如实说明「工具报错、未取到证据」，不要猜、也不要反复自问。简洁总结。）"
}
