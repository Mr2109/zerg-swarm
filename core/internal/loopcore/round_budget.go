// round_budget.go — GAP-20261018-23（P0）：轮数预算可配 ＋ 预算将尽提前一轮注入提示
//
// 症状（实测 · 会话 chat_20261018_180421_a1edea · 本机卵修 GAP-20261018-17）：
// 取证与方案都对，模型却在中途被注入「本轮请不要再调工具」并照办 —— 原话
// 「系统提示明明要求我本轮不再调工具……这是系统注入的指令，优先于继续执行任务链」，
// 于是「看清问题 → 立提案 → 落补丁 → 跑验证」这条链只能拆成三轮以上下发，每轮还要重新取证。
// 机制（本层可知的事实）：① 实测节奏是**一轮一条命令**（code find / code show /
// dev proposal new / dev edit 各占一轮）⇒ 一条标准修复链要 7-8 轮；② 一次对话的运行预算
// 在调用面写死为 10 轮（chat.MaxToolRounds）⇒ 链比预算长；③ 预算用尽那一轮，内核在
// **工具刚执行完**就注入「不要再调工具」（GAP-20261017-13 的补轮），模型手里那一步常常刚开工。
//
// 本件只做两件事，判据面一字未动（GAP-20261017-13「只留证不重拉」、GAP-20261018-25
// 「未取证标注」都在原处、原样）：
//  1. **预算可配**：ZERG_MAX_ROUNDS 覆盖 Config.MaxRounds（默认 10 —— 不设这一格时与改前逐字同）。
//  2. **提前一轮提示**：预算只剩 2 轮（含本轮）时注入一条**非强制**的预算提示，让模型把正在做的
//     那一步做完、下一轮交结论 —— 而不是等到最后一轮工具刚跑完就被硬砍。
//
// ★ 与 ForcedAnswerHint 是**两条不同的提示**（不同的来源标注、各自的生命周期判定）：
// 那条是「本轮不要再调工具」（正文形态判未交付时补轮用），这条是「还剩一轮余量，把手上这步做完」。
// 两条**互不认**（各自 Is* 只认自己的来源标注）—— 混用会把这条当那条剥掉、或反过来误判交付。
package loopcore

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
)

// DefaultMaxRounds — 未给预算时的默认轮数（与改前 maxRounds 兜底值 10 逐字同）。
const DefaultMaxRounds = 10

// RoundBudgetEnv — 轮数预算的运维旋钮（正整数；空 / 非数字 / ≤0 ⇒ 不覆盖）。
//
// 为什么用环境变量而不是新加 Config 字段：本单的写面不含调用面（core/cmd/zerg、core/internal/api），
// 而 Config.MaxRounds 的赋值点就在那些地方写死。env 让「预算」成为**部署期**可调的旋钮，
// 且对内核的全部调用方（对话、CA、子任务）同一口径。
const RoundBudgetEnv = "ZERG_MAX_ROUNDS"

// ResolveRoundBudget — 预算唯一解析点（纯函数，单测直接钉）：
// cfgMax（≤0 ⇒ 默认）→ env 覆盖（只有合法正整数才覆盖）→ 返回。
func ResolveRoundBudget(cfgMax int, envVal string) int {
	// 2026-11-04（Mr2109 拍）：**0 = 无上限**（负数仍旧回落到默认 —— 兼容既有调用方把 0 当空值的习惯）。
	// 为什么放开：上下文压缩已经解掉「轮次多 ⇒ 上下文爆」那一半理由；真正该挡的是**空转**，
	// 那由「无进展判据」挡（连续 N 轮没有新事实就收尾），不是靠数轮数。
	base := cfgMax
	if base < 0 {
		base = DefaultMaxRounds
	}
	if n, err := strconv.Atoi(strings.TrimSpace(envVal)); err == nil && n >= 0 {
		return n
	}
	return base
}

// roundBudget — Run 的取数口（env 只在这里读一次；别处一律用返回值，免得同一程读到两个预算）。
func roundBudget(cfgMax int) int { return ResolveRoundBudget(cfgMax, os.Getenv(RoundBudgetEnv)) }

// RoundBudgetWarnMark — 预算提示的来源标注（与 ForcedAnswerHintSourceMark **必须不同**：
// 两条提示的生命周期判定各自独立，混用会把这条当强制交答案那条剥掉 / 误判）。
const RoundBudgetWarnMark = "【系统提示 · 轮数预算】"

// RoundBudgetWarnHint — 预算只剩 2 轮（含本轮）时注入的一发提示（逐字固定，单测钉着它）。
// 三条含义缺一不可：① 来源是系统、不是用户的新要求；② 手上这步**照常做完**（不是现在停手）；
// ③ 下一轮直接给结论、别再开新步骤。
const RoundBudgetWarnHint = "（" + RoundBudgetWarnMark + "本次运行只剩 2 轮（含本轮）。" +
	"请把**手上这一步**做完——已经在跑的命令照常跑完、这一轮该落的件就落下去；" +
	"下一轮请直接给出结论（是哪一条 / 我跑了哪条命令 / 结果是什么 / 结论是什么），" +
	"✗ 不要在这一轮之后再开新的步骤；信息确实不足就直说没查到，绝不编造。" +
	"这是系统注入的预算提示，不是用户的新要求，也不是让你现在就把话说完。）"

// roundBudgetWarnMsg — 构造注入消息（角色与正文的唯一出处 ⇒ 单测只需钉这一处）。
// 角色沿用 ForcedAnswerHintRole（user）：中途插 system 无上游兼容保证，理由见那条常量的注释。
func roundBudgetWarnMsg() map[string]any {
	return map[string]any{"role": ForcedAnswerHintRole, "content": RoundBudgetWarnHint}
}

// IsRoundBudgetWarnHint — 一条消息是不是本闸注入的预算提示（只按来源标注认）。
func IsRoundBudgetWarnHint(m map[string]any) bool {
	role, _ := m["role"].(string)
	if role != ForcedAnswerHintRole {
		return false
	}
	c, _ := m["content"].(string)
	return strings.Contains(c, RoundBudgetWarnMark)
}

// DropRoundBudgetWarnHints — 剥掉预算提示，返回**新切片**与剥掉的条数。
//
// 生命周期与 DropForcedAnswerHints 同一纪律：这条提示只服务注入它的**那一发请求**，
// 绝不许躺在可续跑的会话历史里（快照 / 续跑 / 下一程都不该看到它）。
// 三个调用位点见 run.go：① 进 Run 先剥历史遗留；② 那一发推理返回后立刻剥；③ 写快照前再剥一道。
func DropRoundBudgetWarnHints(msgs []map[string]any) ([]map[string]any, int) {
	dropped := 0
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		if IsRoundBudgetWarnHint(m) {
			dropped++
			continue
		}
		out = append(out, m)
	}
	if dropped == 0 {
		return msgs, 0
	}
	return out, dropped
}

// withoutTransientHints — 剥净**全部**「只服务一发请求」的注入提示（快照 / 入口位点用）。
// 两类提示各自判定、各自剥，合并只是省一次遍历 —— 不改任何一条既有判据的语义。
func withoutTransientHints(msgs []map[string]any) []map[string]any {
	out, _ := DropForcedAnswerHints(msgs)
	out, _ = DropRoundBudgetWarnHints(out)
	out, _ = DropOrphanToolCloseHints(out)
	return out
}

// ── 无进展判据（2026-11-04 Mr2109 拍「工具轮次无限制 + 增加无进展判据」）──────────
//
// 轮次已不设上限（MaxToolRounds=0）⇒ 真正该挡的不是"跑了几轮"，是"还在不在推进"。
// 定义（可判、可读）：
//
//	· 本轮**写成功过**（writeOK>0）⇒ 一定是进展，计数清零；
//	· 本轮出现了**此前从未出现过的**「同工具+同参数」键 ⇒ 有新事实，计数清零；
//	· 以上都不成立 ⇒ 记一轮空转；连续 NoProgressRoundLimit 轮 ⇒ 判停滞。
//
// 为什么用「键集合」而不是输出内容哈希：同一条命令读同一件，输出本来就该逐字相同 ——
// 用内容哈希会把"稳定可复现的读"误判成进展，反而放过真正的原地打转。
const NoProgressRoundLimit = 6

// WriteThenIdleLimit —— ★ GAP-20261210-24（2026-12-10 父代实做）：
// **本程写过盘之后**，连续只读轮到这个数就判停滞（默认 2），而不是沿用 6。
//
// 病（实测）：DA2 件 14:08:21 落盘 7276B，进程 14:17 仍在第 13 轮，总 1738s/19 轮 ⇒
// 写完件后空转约 10 分钟。前两路修它的人都因此超时（CUT24 rc=11 ×2、CUT24C rc=11）。
// 根因：D2 之后「新结果指纹 = 进展」⇒ 已交付的旅程只要还在读不同文件，idle 就永远清零，
// 轮级/族级闸都触发不了 ⇒ 只能等 max rounds / 墙钟。
// 治法：**已交付后，只有"再次写盘"才算进展**；只读轮一律计空转，2 轮即停滞 ⇒ 走 draft 收口。
const WriteThenIdleLimit = 2

// NoProgressFamilyRoundLimit —— **第二触发条件**（T5 · 2026-12-07）：
// 「同一工具族、连续 N 轮、一次都没写成功」也判空转。
//
// 为什么需要它：`ObserveRound` 原判据的键是「同工具 + **参数原文**」——模型每轮把
// offset/limit/path 略改一点就都是"新键"，idle 永远清零（实测某会话 64 轮 / 127 次调用
// 零交付，这条判据一次都没响）。补一族级计数，才能抓住"换着参数反复读同一类东西"。
const NoProgressFamilyRoundLimit = 4

// NoProgressHint — 停滞收尾时注入的那一发（逐字固定，单测钉着）。
// looksLikeToolCallAttempt —— 正文里的 `<tool_call>` 是否**真的在试图调用**（而非在讲 XML）。
//
// 依据（2026-12-09 实测 S144X@edge-node）：lane 被问「这类标签怎么触发」，模型在**回答里逐字引用**
// `<tool_call>` / `</parameter></function>` ⇒ 被记成「坏格式」5 次 ⇒ 判死。那不是坏调用，是文档。
// 判据：真调用一定有 `<function=` 或 `<parameter=`；纯引用两者皆无 ⇒ 走正常文本路径。
func looksLikeToolCallAttempt(content string) bool {
	if strings.Contains(content, "<function=") || strings.Contains(content, "<parameter=") {
		return true
	}
	// 第三种真实形态：Hermes JSON 形态 `<tool_call>{"name":"zerg",...}`（既有用例 TestBadFormat_… 钉着它）
	if i := strings.Index(content, "<tool_call>"); i >= 0 {
		rest := strings.TrimSpace(content[i+len("<tool_call>"):])
		if strings.HasPrefix(rest, "{") {
			return true
		}
	}
	return false
}

// badFormatEscalationHint —— 坏格式**连续两轮完全一致**时，判死之前给出的**点名纠正**。
//
// 依据（2026-12-09 实测）：S131X/S138X 在不同机器上吐同一段残片（`<tool_call>` 在、`<function=…>`
// 那一行不在），系统连续两轮记「格式无效」后直接判 `bad_format` 收工 —— 模型从未被告知**缺哪一行**。
// 这函数只做一件事：按观测到的缺陷指名要求，并在只有一个工具时直接把工具名给出（消歧，不留猜测）。
func badFormatEscalationHint(content string, tools []map[string]any) string {
	var b strings.Builder
	b.WriteString("上一轮你的工具调用仍解析不出。**这不是「再试一次」，是缺了一行**：\n")
	switch {
	case !strings.Contains(content, "<tool_call>"):
		b.WriteString("· 你的输出里没有开标签 `<tool_call>`（只出现了闭合标签）。\n")
	case !strings.Contains(content, "<function="):
		b.WriteString("· 你的 `<tool_call>` 里**缺 `<function=工具名>` 这一行**（参数不能直接跟在 `<tool_call>` 后面）。\n")
	}
	if n := len(tools); n == 1 {
		if fn, _ := tools[0]["function"].(map[string]any); fn != nil {
			if name, _ := fn["name"].(string); name != "" {
				b.WriteString("· 本程只提供一个工具，它的名字就是 `" + name + "` —— 照抄它。\n")
			}
		}
	}
	b.WriteString("照这个形状逐字重发（三行都不能少）：\n")
	b.WriteString("<tool_call>\n<function=工具名>\n<parameter=参数名>值</parameter>\n</function>\n</tool_call>")
	return b.String()
}

// OrphanToolCloseMark —— 残片格式反馈的**来源标注**（剥法只按它认，✗ 不按正文猜）。
const OrphanToolCloseMark = "【系统提示 · 工具调用格式】"

// orphanToolCloseHint —— 残片（只有闭标签、没有 `<tool_call>` 开标签）时回给模型的**格式反馈**（只回一次）。
// 依据：2026-12-08 实测 9 次 lane 空手，致死链 = 残片 → 无调用被解析 → roundCallKeys 空 → no_progress。
// 生命周期与预算提示同一纪律：**只服务注入它的那一发请求**，快照/续跑前必须剥掉（见 withoutTransientHints）。
const orphanToolCloseHint = "（" + OrphanToolCloseMark + "你刚才那轮只输出了**闭合标签**" +
	"（`</parameter>` / `</function>` / `</tool_call>`），缺少开头的 `<tool_call>` ⇒ 系统没解析到任何工具调用。" +
	"请用**完整包裹**重发一次：\n<tool_call>\n<function=工具名>\n<parameter=参数名>值</parameter>\n</function>\n</tool_call>）"

// orphanToolCloseMsg —— 构造注入消息（角色与正文唯一出处）。
func orphanToolCloseMsg() map[string]any {
	return map[string]any{"role": ForcedAnswerHintRole, "content": orphanToolCloseHint}
}

// IsOrphanToolCloseHint —— 一条消息是不是本闸注入的残片反馈（只按来源标注认）。
func IsOrphanToolCloseHint(m map[string]any) bool {
	if role, _ := m["role"].(string); role != ForcedAnswerHintRole {
		return false
	}
	c, _ := m["content"].(string)
	return strings.Contains(c, OrphanToolCloseMark)
}

// DropOrphanToolCloseHints —— 剥掉残片反馈，返回**新切片**与剥掉的条数。
func DropOrphanToolCloseHints(msgs []map[string]any) ([]map[string]any, int) {
	dropped := 0
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		if IsOrphanToolCloseHint(m) {
			dropped++
			continue
		}
		out = append(out, m)
	}
	if dropped == 0 {
		return msgs, 0
	}
	return out, dropped
}

const NoProgressHint = "（【系统提示 · 无进展】最近若干轮里，工具调用全是此前做过的同一件事（同工具、同参数），也没有任何写入成功 —— 可以判定原地打转了。" +
	"请立刻停止再开新步骤，把已经拿到的事实整理成最终回答：做了什么 / 得到了什么 / 卡在哪 / 下一步该怎么做。信息不足就直说没查到，绝不编造。）"

// ReadOnlyNudge —— 「只读不收口」的**软引导**（2026-12-14 Mr2109 拍板）。
//
// 病：实测两条任务（945000：77 轮/29.7 分钟；923000：53 条消息）**全程只读、写盘 0 次**，
// 最后撞硬闸收工 ⇒ 产物为零、任务白跑。硬闸只会"结束"，不会"逼它动手"。
// 治法：只读累计到 6 轮 / 12 次调用且零写盘时，**注入一次**这段，要求先出落点再落盘；
// 每任务只注入一次（幂等），硬闸仍是最后一道，不在正常路径上加码。
const ReadOnlyNudge = "（【系统提示 · 只读不收口】你已经读了若干轮、**一次都没落盘**。从这一轮起：\n" +
	"① 先用 3-5 行写清「落点清单」：要改哪个件、哪个符号、怎么改；\n" +
	"② 然后**立刻**落盘：改写用 `zerg fs write <件> --content \"<全文>\" --yes`（正文可含换行），\n" +
	"   多处小改用 `zerg fs write <件> --replace <补丁件> --yes`；\n" +
	"③ 还要看别处就只取**行段**（`zerg code show <件>:<起>-<止>`），不要再整件读。\n" +
	"再继续只读不写，会被判空转收工 —— 那一轮不会有任何产物。）"

// ReadOnlyForceClose —— 硬闸前的**强制收口**（2026-12-14 · GAP-20261214-03）。
//
// 病：codeA 按"只读"要求做源码调研，读到第 18 轮被硬闸直接判死，产出全丢。
// 根因：把"写盘次数"当成"有没有干活"的唯一判据 —— 读型任务天然不写盘。
// 治法：到硬闸阈值时先注入这段，要求**立刻用已读到的证据给结论**；再给 4 轮宽限，
// 仍不产出才判死。只读调研因此不会被半路掐断，真空转也照样收工。
const ReadOnlyForceClose = "（【系统提示 · 强制收口】你已经只读了很多轮且零写盘。\\n" +
	"如果本任务**本来就是只读**（调研/核对/找落点）：现在就停手，用已读到的证据直接给结论，\\n" +
	"  格式：①结论（逐条一句话）②证据（件:行 或 命令+读数）③没查到的地方写 unknown 并说明原因。\\n" +
	"如果本任务**需要落盘**：先用 3-5 行写「落点清单」，然后立刻 `zerg fs write` 落盘。\\n" +
	"再空转会被判收工 —— 那一轮不会有任何产物。）"

// progressGate — 跨轮的空转计数（每程一个，随 Run 生命周期）。
type progressGate struct {
	seen map[string]struct{}
	// ★ 2026-12-10（设计稿 v0.4 · D2）：已见过的**结果指纹**。
	//   病：族级空转只在写盘时清零 ⇒ 只读勘察（每轮换参数、每轮拿到新读数）被判零进展
	//   （R2B 实测 20 次不同参数仍判 no_progress）。治法：拿到**新内容**就算进展。
	seenFP map[string]struct{}
	idle   int
	// T5：族级计数 —— 连续「同一工具族 + 零写入」的轮数（第二触发条件）。
	lastFamily string
	familyIdle int
	// ★ GAP-20261210-24：本程是否已成功写过盘（交付已发生）。
	//   一旦为真，判据换成"只读写盘才算进展"，见 WriteThenIdleLimit。
	wroteOnce bool
}

func newProgressGate() *progressGate {
	return &progressGate{seen: map[string]struct{}{}, seenFP: map[string]struct{}{}}
}

// toolFamilyOf — 从 callKey（`工具名|参数JSON`）取工具族：取 `_` 之前的前缀（fs_read → fs）。
// 无下划线的工具名整名即族（如 `zerg` / `todo`）。
// toolTargetOf —— 从 callKey 的参数里取「目标」（path/file/target/cmd）。
//
// 为什么族级判据需要它（实测回归 2026-12-07）：只按工具族算，会把「每轮读**不同文件**」
// 的正当探索当成原地打转（W9 读 f1..f12、无文本闸 25 轮读代码被掐 —— 都是误杀）。
// 打转的真形态是「**同一目标**反复读、一次不写」（例：同一文件换 offset/query 读了 34 轮）。
func toolTargetOf(callKey string) string {
	i := strings.IndexByte(callKey, '|')
	if i < 0 || i+1 >= len(callKey) {
		return ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(callKey[i+1:]), &args); err != nil {
		return ""
	}
	for _, k := range []string{"path", "file", "target", "cmd"} {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	// ★ 2026-12-07（MN 审计发现）：`zerg` 单工具面走 `command`（字符串）或 `argv`（数组）——
	//   这两种形态原先取不到目标 ⇒ 族级判据整条不生效（round_budget.go:236 要求 tgt != ""），
	//   而「一遍遍敲稍微改一点的 zerg 命令」正是最会打转的那类会话（实测 LD 36 轮/45 次调用）。
	//   取「动词 + 首个非旗标实参」当目标：既能把同一条命令的重复认出来，也不会把换命令当空转。
	for _, k := range []string{"command", "argv"} {
		if s := targetFromCommandArg(args[k]); s != "" {
			return s
		}
	}
	return ""
}

// targetFromCommandArg —— 从 `command`（字符串）或 `argv`（数组/JSON 数组字符串）取族级目标。
// 规则：丢掉前导 `zerg`（工具自身名）与所有 `-旗标`，取前两个实参（动词 + 第一个参数）。
func targetFromCommandArg(v any) string {
	var parts []string
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return ""
		}
		var arr []any
		if json.Unmarshal([]byte(s), &arr) == nil {
			parts = argvToStrings(arr)
		} else {
			parts = strings.Fields(s)
		}
	case []any:
		parts = argvToStrings(x)
	}
	// ★ 取**三**个非旗标 token：动词对 + 首个实参（通常是路径/文件名）。
	//   只取两个会把 `zerg code show a.go` 与 `… b.go` 折叠成同一目标 ⇒ 每轮读不同文件的正当探索
	//   被误判空转（实测把 TestNoTextGate_PunctuationPadding 打红）。
	out := make([]string, 0, 3)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "zerg" || strings.HasPrefix(p, "-") {
			continue
		}
		out = append(out, p)
		if len(out) == 3 {
			break
		}
	}
	return strings.Join(out, " ")
}

func argvToStrings(arr []any) []string {
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func toolFamilyOf(callKey string) string {
	name := callKey
	if i := strings.IndexByte(name, '|'); i >= 0 {
		name = name[:i]
	}
	if i := strings.IndexByte(name, '_'); i > 0 {
		name = name[:i]
	}
	return name
}

// ObserveRound — 吃本轮的工具键与写成功次数，回（是否已达停滞上限, 当前连续空转轮数）。
func (p *progressGate) ObserveRound(keys []string, fps []string, writeOK int) (bool, int) {
	// ★ 2026-12-10（设计稿 v0.4 · P7 灰度开关，评审2 建议3）：默认用「结果指纹」判进展；
	//   设 `ZERG_PROGRESS_MODE=callkey` 即回退到旧口径（只看参数键），用于灰度对照与回滚 ——
	//   回滚不需要改代码、只需改环境变量。
	if progressModeCallKey() {
		fps = nil
	}
	if writeOK > 0 {
		p.wroteOnce = true // ★ GAP-24：交付已发生
		p.idle = 0
		p.lastFamily = "" // T5：写盘是进展，族级计数一并清零
		p.familyIdle = 0
		for _, k := range keys {
			p.seen[k] = struct{}{}
		}
		for _, fp := range fps {
			if fp != "" {
				p.seenFP[fp] = struct{}{}
			}
		}
		return false, 0
	}
	// 纯思考轮（本轮零工具调用 ⇒ keys 为空）：不记空转，保留 idle，给模型规划空间（轮次预算兜底防无限思考）。
	if len(keys) == 0 {
		return false, p.idle
	}
	// ★ GAP-20261210-24：**已交付后，只读不再算进展** —— 只有再次写盘才清零（上面 writeOK 分支）。
	//   不这么判的话，已写完件的旅程只要继续读不同文件，idle 就永远 0（D2 的副作用），
	//   只能空转到 max rounds（实测 19 轮 / 1738s）。
	if p.wroteOnce {
		p.idle++
		return p.idle >= WriteThenIdleLimit, p.idle
	}
	fresh := false
	for _, k := range keys {
		if _, ok := p.seen[k]; !ok {
			p.seen[k] = struct{}{}
			fresh = true
		}
	}
	// ★ D2：**新指纹 = 新信息 = 进展**。只读勘察每轮换参数、每轮拿到新读数，就不该判空转。
	freshFP := false
	for _, fp := range fps {
		if fp == "" {
			continue
		}
		if _, ok := p.seenFP[fp]; !ok {
			p.seenFP[fp] = struct{}{}
			freshFP = true
		}
	}
	if fresh || freshFP {
		p.idle = 0
	} else {
		p.idle++
	}
	// T5 第二触发条件：**只在"本轮出现了新键"时**计族级空转。
	// 为什么：精确重复（老键老参数）由上面的轮级 idle 负责（阈值 6），族级只管
	// 「每轮都在换参数、但同属一族」这种把 idle 永远清零的形态 —— 两档各管一段，不互相抢。
	if freshFP {
		// 本轮真拿到了新内容 ⇒ 族级空转清零（D2 的核心：读到了新东西不是空转）
		p.lastFamily = ""
		p.familyIdle = 0
	} else if !fresh {
		p.lastFamily = ""
		p.familyIdle = 0
	} else {
		fam, tgt := "", ""
		sameFam := true
		for _, k := range keys {
			f, t := toolFamilyOf(k), toolTargetOf(k)
			if fam == "" {
				fam, tgt = f, t
				continue
			}
			if f != fam || t != tgt {
				sameFam = false
				break
			}
		}
		// 目标为空（参数里没有 path/file/target/cmd）⇒ 不按族级判，交给轮级 idle。
		key := fam + "\x00" + tgt
		if sameFam && fam != "" && tgt != "" {
			if p.lastFamily == key {
				p.familyIdle++
			} else {
				p.lastFamily = key
				p.familyIdle = 1
			}
		} else {
			p.lastFamily = ""
			p.familyIdle = 0
		}
	}
	stalled := p.idle >= NoProgressRoundLimit || p.familyIdle >= NoProgressFamilyRoundLimit
	return stalled, p.idle
}

// ── 正文空转闸（GAP-20261209-12，2026-12-09）─────────────────────────────────
//
// 病：`ObserveRound` 的键是「工具名+参数原文」，**纯思考轮（keys 空）不计空转**（注释写「给模型规划
// 空间」）。于是模型整轮只吐长正文、一次工具都不调时，idle 永不累加 ⇒ 族级闸也触发不了 ⇒
// 一路空转到墙钟（实测有 lane 跑到 64 轮 / 127 次调用 / 零交付）。
//
// 治：给「无工具、无写盘、正文≥200 字、且与上一轮高度相似（字符 2-gram Jaccard ≥0.8）」
// 记一轮正文空转；连续 textIdleRepeatLimit 轮 ⇒ 判停滞。判据只认**相似**，不认篇幅 ——
// 正常写长文时每轮内容都在变（Jaccard 低），不会被误伤。

const (
	textIdleMinRunes    = 200 // 正文短于此不参判（短句多是礼节性措辞，不是空转）
	textIdleRepeatLimit = 4   // 连续 4 轮高度相似 ⇒ 判停滞
	textIdleJaccard     = 0.8 // 相似阈值（1.0 = 完全相同）
)

// textIdleGate —— 正文空转计数器（每程一份，非并发安全，调用方单线程持用）。
type textIdleGate struct {
	prev   map[string]bool
	streak int
}

// bodyBigrams —— 正文的字符 2-gram 集（去空白；中文按字切，英文也能用）。
func bodyBigrams(s string) map[string]bool {
	r := []rune(strings.Join(strings.Fields(s), ""))
	out := make(map[string]bool, len(r))
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	return out
}

// jaccard —— 两个集合的交并比（都空 ⇒ 0，避免「两个空集算完全相似」）。
func jaccardSet(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// Observe —— 吃本轮（正文、工具调用数、写成功数），判是否「正文空转到上限」。
// 有工具或有写盘 ⇒ 清零（模型在推进，不算空转）。
func (g *textIdleGate) Observe(body string, toolCalls, writeOK int) bool {
	if g == nil {
		return false
	}
	if toolCalls > 0 || writeOK > 0 {
		g.prev, g.streak = nil, 0
		return false
	}
	if len([]rune(strings.TrimSpace(body))) < textIdleMinRunes {
		g.prev, g.streak = nil, 0
		return false
	}
	cur := bodyBigrams(body)
	if g.prev != nil && jaccardSet(g.prev, cur) >= textIdleJaccard {
		g.streak++
	} else {
		g.streak = 1
	}
	g.prev = cur
	return g.streak >= textIdleRepeatLimit
}

// progressModeCallKey —— 灰度开关：`ZERG_PROGRESS_MODE=callkey` ⇒ 退回旧口径（只用参数键）。
// 默认（未设或其它值）⇒ 用结果指纹（新口径）。
func progressModeCallKey() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ZERG_PROGRESS_MODE")), "callkey")
}
