// run.go — 循环内核主循环（唯一实现——流式/非流式同一份代码）
// 沉淀自 chat_handlers.go 流式循环: 五重防护（LoopGuard/空参数/坏格式/重复搜索/搜索无进展）+
// [成功·N字] 标注 + 三层时限 + 心跳事件 + 引导式收尾
package loopcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/behaviorobs"
	"github.com/Mr2109/zerg-swarm/core/internal/ffp"
	"github.com/Mr2109/zerg-swarm/core/internal/toolobs"
)

// Run — 运行工具循环（唯一实现——Deps.Infer 内部决定流式与否，内核只透传 delta 回调）
// appendReasoning — 多轮思考累积（2026-09-10 修复"思考内容不全"）
// 根因: 每轮 res.Reasoning = result.Reasoning 覆盖 → 多轮工具调用只留最后一轮思考。
// UI 实时缓冲是逐轮累加的，落库/刷新后却只剩末轮 → 用户看到"思考不全"。
func appendReasoning(acc, round string) string {
	round = strings.TrimSpace(round)
	if round == "" {
		return acc
	}
	if strings.TrimSpace(acc) == "" {
		return round
	}
	return acc + "\n\n" + round
}

// dropMsgsAt — 按下标一次性摘除消息（下标升序、互不重复；只重建一次）。
//
// 用途：坏格式轮的「格式无效」注入在下一轮成功后整段消失（用户拍板口径：
// 坏格式轮等于没发生）。只摘 msg，不动 tool 执行记录与审计。
func dropMsgsAt(msgs []map[string]any, idx []int) []map[string]any {
	if len(idx) == 0 {
		return msgs
	}
	drop := make(map[int]struct{}, len(idx))
	for _, i := range idx {
		drop[i] = struct{}{}
	}
	out := msgs[:0:0]
	for i, m := range msgs {
		if _, ok := drop[i]; ok {
			continue
		}
		out = append(out, m)
	}
	return out
}

func Run(ctx context.Context, cfg Config, model, sysPrompt string, msgs []map[string]any, d Deps) *Result {
	res := &Result{}
	// C-1/C-2（2026-10-29）：交付正文的两枚事实位 ＋ 唯一写入口。
	// deliver —— 只有**模型真写出正文**的出口才调它（覆盖 = 新交付，草稿标与截断标随之重算）：
	//   · draftPending=false：这一发写出了正文 ⇒ 先前被闸下的草稿已被它替换（不再是草稿）；
	//   · truncated=本发是否 length：交付判定**跟着最后一发**，不是「曾经截断过就永远标」。
	// 为什么要有这个唯一入口：改前正文有 6 处 `res.Content = …` 直写，每处都得自己记得
	// 「上游是 length 吗 / 草稿还算不算数」⇒ 漏一处就是一次丢稿或一次静默截断（见 truncation.go 文件头）。
	var (
		draftPending bool
		truncated    bool
	)
	deliver := func(content, finish string) {
		res.Content = content
		res.Finish = finish
		draftPending = false
		truncated = IsTruncatedFinish(finish)
	}
	// T1.3 观测（会话级结论）：用 defer 在**全部**返回路径上收口 —— 一处接线覆盖所有终局
	// （自然收尾/轮数用尽/墙钟/超时/坏格式/守卫升级/推理失败），且不改任何一条既有 return 的语义：
	// 只**读** res 上报事实，不抛错、不阻塞、不参与判定（叶包 best-effort，见 internal/behaviorobs）。
	// 判据（在叶包里写死）：整会话零「写类工具**成功**」且已给出终答 ⇒ early_exit_suspected。
	// Rounds 用本层的真实轮次计数（不猜：由轮次循环自己数）。
	obsRound := 0
	defer func() {
		behaviorobs.EmitSession(behaviorobs.SessionFact{
			Session:  d.Session,
			Rounds:   obsRound,
			ExitKind: res.ExitKind,
			// 「已给出终答」的唯一判据：正常收尾（模型自己停了工具、交了正文）。
			// **不含**超时/轮数用尽/坏格式等终局 —— 那些是"没干完"而不是"早退交差"（防误报）。
			FinalAnswer: res.ExitKind == "natural" && strings.TrimSpace(res.Content) != "",
		})
	}()
	// ── B 项⑥（B6）成员产出口接线：引用命中校验（receipt.go 的 `VerifyClaims`）──
	// 接线前实测：`VerifyClaims` 在非测试代码里**零调用点**（口径与证据见 output_claims.go 文件头）。
	// 收口纪律与上面 T1.3 观测 defer 同一套：本函数有多个产出出口（自然收尾 `return res` ×2 /
	// 轮数用尽 / 墙钟 / 坏格式 / 守卫升级），逐出口改必漏 ⇒ 用 defer 在**全部**返回路径上过同一道校验。
	// 命中失败（假回执/无据）⇒ 该产出**不得当自然完成交付** ⇒ 交**既有四终局**（`ChooseTerminal`
	// 一行不改；事实位写法见 ApplyOutputClaimFacts）——**不**新建裁决机制、**不**新造状态名。
	// 一次判定、两处出口共用（记忆化）：免得日后「拆掉这一步」只拆到一半。
	var claimCheck OutputClaimCheck
	claimChecked := false
	outputClaims := func() OutputClaimCheck {
		if !claimChecked {
			claims := d.OutputClaims
			if len(claims) == 0 {
				// GAP-20261018-01（P0）：调用方没给引用载体（现网全部如此 —— 本单现状：
				// `grep -rn 'OutputClaims:' core --include='*.go' | grep -v _test` ⇒ 0 命中）⇒
				// 从**本轮定稿的正文**里保守派生「声称成功」类主张（判据与零回归口径见 output_claims_derive.go）：
				// 句子声称成功 ∧ 点名了一条 `zerg …` 命令 ∧ 该命令的回执 rc≠0（⇒ send_back）/ 本轮根本没跑过
				// 那条命令（⇒ retract）⇒ 生成一条主张。真话（回执 rc=0）与无声称成功句的正文**一律派生为空**
				// ⇒ 下方判定面与接线前逐字节一致。
				// 派生位点必须在**第一次调用本闭包之前**（本闭包记忆化、只算一次）：正文 `res.Content` 与
				// 本轮轨迹 `res.Traces` 此刻都已定稿 —— 两个调用点（顶部 defer / ⑤ 非自然出口）都在全部
				// 返回路径的收尾之后，故派生不会读到半成品正文。
				claims = DeriveClaims(res.Content, res.Traces)
				base := VerifyOutputClaims(claims, res.Traces)
				// 第二半（同一条 GAP）：命令**真跑过**时，正文里的硬读数还要逐字核 ——
				// `rc=N` 对那条回执的真实 rc、`文件:行` 对 root 下的真实件（口径与「不误杀」边界见
				// claims_numbers.go 文件头）。裁决走**同一枚** `VerifyClaims`（receipt.go 一行未改）：
				// 这里只把它的命中失败**并进**派生那一批（`mergeNumericClaims`），✗ 不另开一套裁决。
				// 调用方显式给了 `d.OutputClaims` 的那一支不走这里（尊重调用方，见下面那个分支）。
				num := VerifyNumericClaims(res.Content, res.Traces, d.CWD)
				// ★ 分级核的续（GAP-20261018-01 第二半）：① A 类同义形态 `退出码 N`；② B 类 ③
				// 「反引号引文必须真在所指的那一行」——两腿的硬核判红并进**同一批**（同一枚 VerifyClaims，
				// ✗ 不新开第五态）；③ C 类软核（其它计数）的取证分级只落 `output_claim_soft` 事件：
				// ✗ 不进正文、✗ 不判红（口径见 output_claims_verify.go 文件头）。
				gran := VerifyNumericGranular(res.Content, res.Traces, d.CWD)
				if w := gran.WarningPayload(); w != "" && d.Events != nil {
					d.Events("output_claim_soft", w)
				}
				claimCheck = mergeNumericClaims(base, append(num.HardFailed, gran.HardFailed...))
				claimChecked = true
				return claimCheck
			}
			claimCheck = VerifyOutputClaims(claims, res.Traces)
			claimChecked = true
		}
		return claimCheck
	}
	claimTerminalWritten := false
	defer func() {
		if claimTerminalWritten {
			return // 非自然出口那段已带上这次命中失败（同一次退出只出一条终局说明）
		}
		cc := outputClaims()
		if !cc.HasFailure() {
			return // 无引用载体 / 引用全中 / 仅缺引用 ⇒ 产出口一行不改（零回归）
		}
		in, _ := ApplyOutputClaimFacts(cc, TerminalInput{
			CompletedSteps: len(res.Traces),
			Checkpointable: len(res.Traces) > 0,
		})
		st, reason := ChooseTerminal(in)
		res.Content = AppendTerminalNote(res.Content,
			TerminalNote(st, reason+"（"+ClaimFailureDetail(cc)+"；退出原因："+res.ExitKind+"）"))
	}()
	// GAP-20261018-23：预算唯一解析点（Config.MaxRounds 是默认值，ZERG_MAX_ROUNDS 可覆盖；
	// 不设那一格 ⇒ 与改前「≤0 ⇒ 10」逐字同）。
	maxRounds := roundBudget(cfg.MaxRounds)

	// ── C-1/C-2（2026-10-29）：收尾两枚标注 —— 一处覆盖**全部**返回路径（含 `res.Err` 早退）──
	// 为什么用 defer（与上面 T1.3 观测 / B6 引用校验同一纪律）：本函数有 9 个 `return res`，
	// 逐出口改必漏；旧版「草稿只在循环尾巴补回」正是漏在**中途出口**上（实测 DB 留过 content=""）。
	// LIFO：本 defer 注册**晚于**上面那条引用校验 defer ⇒ 先跑，于是这两枚标落在终局说明**之前**。
	defer func() {
		if truncated {
			if strings.TrimSpace(res.Content) == "" {
				// 零正文 + 截断（额度被思考吃光）：没有正文可标，但**必须**让「截断」可见 ——
				// 否则它与「模型没查到」在库里同形（实测 content="" 的会话就是这么白掉的）。
				res.Content = TruncationOnlyNote()
			} else {
				res.Content = AppendTruncationNote(res.Content)
			}
		}
		if draftPending {
			res.Content = AppendDraftKeptNote(res.Content)
		}
	}()
	nowFn := d.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	emit := func(event, payload string) {
		if d.Events != nil {
			d.Events(event, payload)
		}
	}

	// ── T5.6 并发恢复互斥：**执行前置门**（位置本身是语义的一部分）──
	// 这一段必须在**任何节点执行之前**：本函数里第一次推理、第一次工具执行都在它之后。
	// 落败者在这里**直接返回** —— 不推理、不执行工具、**也不写检查点**（不去踩赢家的 run 状态；
	// 否则两个进程会往同一个 JSONL 里交错写，把恢复点写坏）。
	// 依据（实测）：k 个恢复者 ⇒ k 次受闸副作用，窗口 = 节点自身执行时间 ⇒ 事后去重救不回来。
	if d.Lease != nil && strings.TrimSpace(d.Session) != "" {
		holder := strings.TrimSpace(d.Holder)
		if holder == "" {
			holder = defaultHolder()
		}
		ttl := d.LeaseTTL
		if ttl <= 0 {
			ttl = DefaultLeaseTTL
		}
		release, _, err := d.Lease.Enter(d.Session, holder, ttl, nowFn())
		if err != nil {
			// 专项错误码（errors.Is ErrLeaseHeld）+ 当前持有者：调用方能答"谁挡住了我"
			res.ExitKind = "lease_rejected"
			res.Err = err.Error()
			return res
		}
		defer release()
	}

	// ── T5.5 恢复：从最后一份快照继续（**先认领、再恢复**，顺序不能反）──
	startRound := 1
	completedStep := 0
	if d.Resume != nil {
		if !Resumable(d.Resume.State.ExitKind) {
			// 完成过的 run 不再跑第二遍（"并发两次恢复 ⇒ 效果恰好一次"的第二道闸：即使两次恢复
			// 在时间上错开、lease 早已释放，也不重复执行已给出终答的那些节点）。
			res.ExitKind = "already_done"
			res.Err = fmt.Sprintf("loopcore: run=%s 已完成（终局 %q，无待办）⇒ 拒绝再恢复（防重复劳动/重复副作用）",
				d.Resume.RunID, d.Resume.State.ExitKind)
			return res
		}
		msgs = append([]map[string]any(nil), d.Resume.State.Messages...)
		res.Traces = append(res.Traces, d.Resume.State.Traces...)
		res.Usage.TotalTokens = d.Resume.State.TotalTokens
		completedStep = d.Resume.State.StepIndex
		startRound = completedStep + 1
		emit("resume", mustJSON(map[string]any{
			"run_id": d.Resume.RunID, "from_step": completedStep, "start_round": startRound,
			"version_marker": d.Resume.VersionMarker,
		}))
	}
	// 恢复的轮次预算：maxRounds 是**本次运行**可用的轮数（不是全程总数）——
	// 否则 max_rounds 退出后再恢复会因为 startRound > maxRounds 而一步都跑不动（那是死循环式失效）。
	lastRound := startRound - 1 + maxRounds

	// ── GAP-20261018-06：进循环前先剥掉历史里的强制答题提示 ──
	// 来源可能是：旧版快照（本条提示曾写进 Messages 一起落盘）、调用方复用的消息表、
	// 或任何「上一轮遗留」。它只在**注入的那一发请求**里有意义 ⇒ 一律不参与本程。
	// 为什么放在这里（而不是等下一轮 loop 里剥）：这一程的**第一发请求**就可能带毒 ——
	// 实测症状正是「同会话下一条任务一条命令都没跑」，模型自述「用户第一条消息即要求停手」。
	msgs, _ = DropForcedAnswerHints(msgs)
	// GAP-20261018-23：预算提示同属「只服务一发请求」的注入件 —— 历史里的残留一律剥净。
	msgs, _ = DropRoundBudgetWarnHints(msgs)

	// ── T5.5 每步快照（粒度 = 步：一轮收尾后的完整状态；步内不落盘）──
	// 只在"过了前置门"之后接线：落败者/已完成者上面就返回了，一步都不写。
	// 存不下 ⇒ 如实记进 res.CheckpointErr 并发事件，**不改变循环行为**（快照不该变成新的失败点）。
	persist := func(step int, exitKind string) {
		if d.Checkpoints == nil || strings.TrimSpace(d.RunID) == "" || step <= 0 {
			return
		}
		st := CheckpointState{
			RunID: d.RunID, Session: d.Session, StepIndex: step, Round: step,
			// GAP-20261018-06：快照里**不留**强制答题提示 —— 快照是「可续跑的会话历史」，
			// 而那条提示只服务注入它的那一发请求。旧版把它一起落盘 ⇒ 续跑/下一程开局就带毒。
			// GAP-20261018-23：预算提示同一纪律（两类提示各自判定，合并剥法不改各自语义）。
			Messages: withoutTransientHints(msgs), Traces: res.Traces, ExitKind: exitKind,
			TotalTokens: res.Usage.TotalTokens, Model: model,
		}
		if _, err := d.Checkpoints.Save(st); err != nil {
			res.CheckpointErr = fmt.Sprintf("step=%d: %v", step, err)
			emit("checkpoint_failed", mustJSON(map[string]any{
				"run_id": d.RunID, "step": step, "error": err.Error(),
			}))
		}
	}
	if d.Checkpoints != nil && strings.TrimSpace(d.RunID) != "" {
		// 终局快照：一处收口**全部**返回路径（与 T1.3 的观测 defer 同一纪律），
		// 带上 ExitKind ⇒ 下次恢复据此判"还有没有活要干"（Resumable）。
		// 步号的取法（只在这一处分岔，别处不再判）：
		//   · 可继续的终局（max_rounds/wall_clock/…）⇒ 停在**最后一个完整走完的步**上，
		//     恢复时从下一步继续（崩在半路的那一轮会被重跑 —— 跨崩溃 at-least-once）。
		//   · 已给答的终局（natural 等）⇒ 当前这一轮也已收尾 ⇒ 步号跟到本轮（不谎报"还差一步"）。
		defer func() {
			step := completedStep
			if res.ExitKind != "" && !Resumable(res.ExitKind) && obsRound > step {
				step = obsRound
			}
			persist(step, res.ExitKind)
		}()
	}
	// 上下文轻量化（#11b）：走 compress 底座（free 剪枝 / summary / guard 必留闸），
	// 摘要器绑会话自己的模型（model + d.Infer）。压不了或压坏了 ⇒ 一行都不动（保持原样）。
	compact := func() {
		// #12c：条数或 token，谁先到就压（只判条数会漏掉「少条长文」）
		if !shouldCompact(msgs, cfg) {
			return
		}
		if out, ok := compactMessagesViaCompress(ctx, cfg, model, d, msgs); ok {
			msgs = out
		}
	}

	loopStart := time.Now()
	seenCalls := map[string]int{} // 本轮「同工具+同参数」出现次数（治重复劳动：实测 15 轮里同一份设计稿被读 6 次）
	emptyArgsStreak := 0
	badFormatStreak := 0
	searchStreak := map[string]int{}
	guard := loopguardNew()

	// ── GAP-20261017-12（P0）：natural 前置闸的状态（**只给一次补轮**）──
	// 实测（chat_20261017_152630_13f8d2）：工具方向全对、exit_kind=natural，正文却是「下一步打算」。
	// forcedOnce 是「已经补过一轮」的事实位 —— 补过之后**一律照旧收尾**，绝不在收尾处造死循环。
	forcedOnce := false
	// C-2（2026-10-29）：**被闸下的稿**不再寄存在这里等尾巴补回（旧 planFallback）。
	// 现在草稿一直留在 res.Content 里，下面两个事实位只记「它成没成稿 / 是不是被截断」。
	// draftPending —— res.Content 目前是「被 forced_answer 判为打算」的草稿（未成稿）；
	// truncated   —— res.Content 来自 finish_reason=length 的那一发（上游输出上限截断）。
	// GAP-20261018-06：这条提示只服务**一发请求** —— 记下它该在哪一轮被送出，
	// 那一发推理一回来就立刻从 msgs 里剥掉（0 = 当前没有待送出的提示）。
	forcedHintRound := 0

	// ★ 坏格式轮痕迹（2026-11-01 · 用户拍板）：模型吐坏格式（判「工具调用格式无效」）那一轮，
	//   上下文里只会多出一条「格式无效」注入（坏输出本身从不入 msgs）。规则：下一轮一旦
	//   真执行了工具调用，就把这些注入整段摘除，并把该轮 token 与轮次预算一并退还 ——
	//   坏格式轮等于没发生（既不污染上下文，也不吃 token 账、不占轮数）。
	var badNoteIdx []int
	var badRoundTokens int64

	for round := startRound; round <= lastRound; round++ {
		// executedIDs 本**轮**已执行过的 tool_call_id（★ 2026-10-31）。
		// 为什么必须有它：同一发响应里模型偶尔会把**同一条工具调用**重复发出 2~4 份（实测），
		// 而下面的执行循环对每一项都无条件 d.Exec —— 结果是同一条 `fs write` 真的写 4 遍
		// （审计里四条同路径同 before/after sha 就是它）。seenCalls 只在执行**之后**追加提示，
		// 拦不住已经发生的写。所以按 ID 在执行前守卫：同一轮同 ID 只执行一次。
		// ✗ 作用域必须是**每轮**：模型跨轮复用同一个 id 是合法的（历史工具调用回放），
		//   放到回合级会把正常的重复调用误杀（实测撞过 TestInferNeverReceivesNilDelta/守卫升级收尾轮）。
		executedIDs := map[string]struct{}{}
		obsRound = round // T1.3：本层真实轮次（会话级结论用它当 Rounds，不猜）
		// 墙钟
		if cfg.WallClock > 0 && time.Since(loopStart) > cfg.WallClock {
			res.ExitKind = "wall_clock"
			emit("loop_hint", `{"kind":"wall_clock"}`)
			break
		}
		compact()
		// ── GAP-20261018-23：预算将尽 ⇒ **提前一轮**注入预算提示（不是最后一轮硬停）──
		// 为什么提前：等到最后一轮才说「不要再调工具」，模型手里那一步常常刚开工（实测正是
		// 「code find 做完就被要求收尾」）⇒ 提前一轮把「只剩两轮（含本轮）」告诉它，它才可能
		// 把正在做的那一步做完、下一轮交结论。预算=1 时没有「提前一轮」可言 ⇒ 与改前逐字同。
		// ★ 只进**这一发请求**（reqMsgs），不进 msgs：它不该出现在可续跑的会话历史里，
		// 也不该改变历史条数（快照/续跑接续都有既有判据钉着）—— 与 GAP-20261017-13 的补轮同一手法。
		reqMsgs := msgs
		if lastRound-1 >= startRound && round == lastRound-1 {
			reqMsgs = append(append([]map[string]any(nil), msgs...), roundBudgetWarnMsg())
			emit("loop_hint", mustJSON(map[string]any{
				"kind": "round_budget_warn", "remaining": lastRound - round + 1, "budget": maxRounds,
			}))
		}

		// 单轮推理（RoundTimeout 限时——超时=引导收尾）
		var roundCtx context.Context
		var cancel context.CancelFunc
		if cfg.RoundTimeout > 0 {
			roundCtx, cancel = context.WithTimeout(ctx, cfg.RoundTimeout)
		} else {
			roundCtx, cancel = context.WithCancel(ctx)
		}
		var deltaOnce bool
		sink := func(deltaType, text string) {
			deltaOnce = true
			emit("delta", mustJSON(map[string]any{"type": deltaType, "text": text}))
		}
		result, err := d.callInfer(roundCtx, model, sysPrompt, reqMsgs, sink, d.Tools)
		cancel()
		if err != nil && isTimeout(err) {
			res.ExitKind = "round_timeout"
			emit("loop_hint", `{"kind":"round_timeout"}`)
			msgs = append(msgs, map[string]any{"role": "user", "content": "（时间到——请立即把已获得的信息整理成最终回答——不要继续调用工具或推理——直接给出结论——信息不足就说明没找到——绝不编造。）"})
			result, err = d.callInfer(ctx, model, sysPrompt, msgs, NoopDelta, nil) // 收尾轮不带工具（无增量消费者 ⇒ 显式 Noop，不再传裸 nil —— 见 delta.go）
		}
		if err != nil {
			// 瞬时故障重试（502/500——只在未流出 delta 时——防重复输出）
			if !deltaOnce && isTransient(err) {
				retried := false
				for attempt := 1; attempt <= 2; attempt++ {
					time.Sleep(2 * time.Second)
					emit("retry", mustJSON(map[string]any{"attempt": attempt, "reason": "X" + "3 瞬时故障"}))
					result, err = d.callInfer(ctx, model, sysPrompt, reqMsgs, sink, d.Tools) // 重试仍带这一发专属提示
					if err == nil {
						retried = true
						break
					}
				}
				if retried {
					emit("retry_done", "{}")
				}
			}
			if err != nil {
				if deltaOnce {
					res.ExitKind = "stream_broken"
					emit("loop_hint", `{"kind":"stream_broken_midway"}`)
					break
				}
				res.Err = err.Error()
				return res
			}
		}
		// ── GAP-20261018-06：这一发请已经送达模型 ⇒ 立刻把提示从 msgs 拿走 ──
		// 位置是语义的一部分：必须在**本发推理返回之后、任何后续追加之前**（重试也还没走完时
		// 提示仍要在 msgs 里，否则重试那一发就只剩「给结论」这条没头没尾的要求）。
		// 拿走之后：① 本轮若带工具调用，后面的轮次/工具回传都不再看到它；
		// ② 写快照时它已经不在 msgs 里；③ 本程结束也不会有「遗留到下一程」的机会。
		if forcedHintRound == round {
			msgs = withoutForcedAnswerHints(msgs)
			forcedHintRound = 0
		}
		// 2026-09-10 修复"思考内容不全": 多轮时每轮覆盖 → 落库只剩末轮(UI 实时看到的过程全丢)。
		// 中间轮(带工具调用)的正文=模型的思考/过程文本 → 归入思考；末轮才是最终回答。
		if len(result.ToolCalls) > 0 {
			mid := result.Content
			if i := strings.Index(mid, "<tool_call>"); i > 0 {
				mid = mid[:i]
			}
			res.Reasoning = appendReasoning(res.Reasoning, appendReasoning(result.Reasoning, mid))
		} else if strings.TrimSpace(result.Content) != "" {
			deliver(result.Content, result.Finish)
			res.Reasoning = appendReasoning(res.Reasoning, result.Reasoning)
		} else {
			// 空正文**不覆盖**已有稿：旧版这里无条件 `res.Content = result.Content`，把被
			// forced_answer 闸下的草稿抹成 ""，只剩「走到循环尾巴」那条路能补回来（实测丢稿）。
			res.Reasoning = appendReasoning(res.Reasoning, result.Reasoning)
		}
		res.Usage.TotalTokens += result.TotalTokens

		// 无工具调用
		if len(result.ToolCalls) == 0 {
			// T1.3 观测（**一处覆盖本分支全部出口**：终结仲裁引导/坏格式重试/自然收尾/坏格式收尾）：
			// 本轮工具调用数恒为 0 ⇒ 连续零调用轮数 +1、首次调用之前轮数 +1（由叶包累加）。
			obsBehaviorRound(d.Session, round, 0, 0)
			// Terminator 仲裁（CA 契约判定/对话 nil=自然终止）
			if d.Terminator != nil {
				done, feedback := d.Terminator.OnNoToolCall(result)
				if feedback != "" {
					msgs = append(msgs, map[string]any{"role": "user", "content": feedback})
				}
				if done {
					res.ExitKind = "natural"
					return res
				}
				continue // 引导消息已追加——继续循环
			}
			if strings.Contains(result.Content, "<tool_call>") {
				// 坏格式（连续 3 次→收尾）
				badFormatStreak++
				if badFormatStreak >= 3 {
					msgs = append(msgs, map[string]any{"role": "user", "content": "你的工具调用格式一直无效（已 " + fmt.Sprint(badFormatStreak) + " 次）。请停止调用工具——用中文把已知信息整理成最终回答。"})
					res.ExitKind = "bad_format"
					break
				}
				// 记下这条注入的下标与该轮 token：下一轮成功时整段摘除、token 退还。
				badNoteIdx = append(badNoteIdx, len(msgs))
				badRoundTokens += result.TotalTokens
				// 坏格式轮不占轮次预算：上限顺延一轮（连续 3 次仍会收尾，故不会无限跑）。
				lastRound++
				msgs = append(msgs, map[string]any{"role": "user", "content": "工具调用格式无效（<tool_call> 内必须是一个 JSON 对象 {\"name\": \"工具名\", \"arguments\": {...}}）——请重新输出格式正确的工具调用"})
				continue
			}
			// ── GAP-20261017-12（P0）：natural 前置闸（答案没交 ⇒ 补一轮，只补一次）──
			// 本分支到此处的事实：本轮零工具调用、非坏格式 ⇒ 原版此处就是"自然收尾"。
			// 闸判的是**正文形态**（空 / 打算口吻 —— 不判长度、不猜模型意图）：
			// 判「不算交付」⇒ 注入一条「只交答案」的提示再跑一轮；第二次仍不交 ⇒ 照旧收尾（不再追加）。
			// （该提示的来源标注与跨轮清理见 GAP-20261018-06：正文首句声明「系统提示 · 不是用户的新要求」，
			// 且只服务注入它的那一发请求。）
			if forcedOnce {
				// 判据换成**本发自己的正文**（result.Content）：res.Content 在补轮空产出时
				// 仍是上一步留下的草稿 —— 旧版拿它判「有没有结论」，于是把草稿当成终答记 natural。
				if strings.TrimSpace(result.Content) == "" {
					// GAP-20261017-15（P0）：补轮之后**仍然零正文** ⇒ 不得记 natural。
					// natural 的语义是「已交付终答」；这里交付的是被闸下的草稿（带 draft_not_final 标，
					// 见 truncation.go）或什么都没有（那就照旧空产出原样返回、只改 ExitKind 报白）。
					res.ExitKind = "no_conclusion"
					return res
				}
				res.ExitKind = "natural"
				return res
			}
			if need, why := NeedsForcedAnswer(result.Content); need {
				forcedOnce = true
				// C-2（2026-10-29）：草稿**留在 res.Content**（旧版抹成 "" 寄存在 planFallback 里等尾巴补，
				// 中途出口就丢了）。这里只打两个事实位：未成稿 + 这一发是不是被截断。
				draftPending = strings.TrimSpace(result.Content) != ""
				truncated = IsTruncatedFinish(result.Finish)
				res.Finish = result.Finish // 观测面如实带出（这一发的收尾原因就是当前交付的口径）
				// 这一轮正文**不算交付**：过程同样进 Reasoning（过程不丢，但不当结果给用户）
				res.Reasoning = appendReasoning(res.Reasoning, result.Content)
				emit("loop_hint", mustJSON(map[string]any{"kind": "forced_answer", "why": why}))
				// GAP-20261018-06：注入**下一发**才看得见的提示，并记下它只服务那一轮 ——
				// 正文首句写明「来源是系统、不是用户的新要求」（旧文案「停手」被模型当用户命令，
				// 且这条消息留在历史里跨轮生效）。角色仍用 user：依据见 ForcedAnswerHintRole 注释。
				msgs = append(msgs, forcedAnswerHintMsg())
				forcedHintRound = round + 1
				continue
			}
			res.ExitKind = "natural"
			return res // 最终回复
		}
		badFormatStreak = 0

		// 执行工具（逐个）
		// T1.3 观测：本轮**成功**的写类工具计数（只数、不改行为；判据 = 判定层没挡 + 执行无错 + 名字在写类白名单）
		writeOK := 0
		for _, tc := range result.ToolCalls {
			// ★ 2026-10-31：同一发响应里重复出现的 tool_call_id 只执行一次。
			//   ✗ 不是「去重后就当成功」：跳过的那份**不产生任何执行结果**，只发一条观测事件，
			//   让「模型重复发了」这件事在轨迹里看得见（否则它会静默消失，变成查不出的少执行）。
			if tc.ID != "" {
				if _, seen := executedIDs[tc.ID]; seen {
					emit("tool_skip", mustJSON(map[string]any{"id": tc.ID, "name": tc.Name, "reason": "duplicate_tool_call_id"}))
					continue
				}
				executedIDs[tc.ID] = struct{}{}
			}
			normalizeToolArgs(&tc)
			argsJSON := mustJSON(tc.Args)
			callKey := tc.Name + "|" + argsJSON
			seenCalls[callKey]++
			emit("tool_start", mustJSON(map[string]any{"name": tc.Name, "args": argsJSON}))
			startT := time.Now()

			var content, dur string
			var execErr error
			hidden := d.Hooks.IsHidden != nil && d.Hooks.IsHidden(tc.Name) && tc.Name != "tool_search"
			switch {
			case hidden:
				// T1.2 观测：**内核侧拒绝分支** —— 工具被隐藏 ⇒ 本次调用不执行。
				// 没有这一条，"被系统挡下"与"模型根本没调"在观测面同形（本任务要治的盲区）。
				// 注意：allow 一律由工具执行路径（agent.ExecuteTool）记，此处**只记拒绝**，避免同一次调用两条判定。
				toolobs.Emit(toolobs.Decision{
					Session: d.Session, Tool: tc.Name, Decision: toolobs.DecisionDeny,
					Reason: toolobs.ReasonToolHidden, ArgsDigest: toolobs.Digest(tc.Args),
				})
				content = fmt.Sprintf("【系统】工具 %s 本对话已隐藏（连续 3 次执行失败）。请换其他工具或 tool_search 搜索替代。", tc.Name)
			default:
				content, dur, execErr = d.Exec(ctx, tc.Name, tc.Args)
			}
			// T1.3 观测（只数、不改行为）：本次调用是**成功的写类工具**吗？
			// 三条件缺一不可 —— ① 没被隐藏（被系统挡下不算干活）② 执行无错（失败不算写成功）
			// ③ 工具名在写类白名单里（闭集，见 behaviorobs.IsWriteTool；bash 不在其中 ⇒ 本信号取"写"的下界）。
			if !hidden && execErr == nil && behaviorobs.IsWriteTool(tc.Name) {
				writeOK++
			}
			// 耗时兜底（2026-09-17 实测：部分工具 d.Exec 不回耗时 ⇒ 轨迹里 Duration 恒空、观测面拿不到「工具耗了多久」）；空则用真实墙钟补，有值（bash 自带）则尊重原值。
			if dur == "" {
				dur = time.Since(startT).Round(time.Millisecond).String()
			}
			// 重复调用提示（2026-09-17 实测：模型反复读同一文件/同一段代码 ⇒ 轮数被「找东西」吃光）
			// 只做提示、不改结果内容；第 2 次起提示，避免噪声。
			if n := seenCalls[callKey]; n > 1 && execErr == nil {
				content = fmt.Sprintf("【提示】这是本轮第 %d 次完全相同的调用（前次已执行，结果同上）。若信息已足够，请直接给结论或换一种做法；不要重复调用。\n%s", n, content)
			}
			if d.Hooks.RecordOutcome != nil && tc.Name != "tool_search" {
				if execErr != nil {
					typ := errTypeOf(execErr.Error())
					if hint := d.Hooks.RecordOutcome(tc.Name, typ, execErr.Error()); hint != "" {
						content = hint + "\n" + content
					}
				} else if !strings.HasPrefix(content, "【bash") && !strings.HasPrefix(content, "【系统】") {
					d.Hooks.RecordOutcome(tc.Name, "", "")
				}
			}
			if execErr != nil {
				e := execErr.Error()
				if ffp.In(execErr.Error()) {
					// FFP 2026-09-08: 格式错误≠执行失败——教学文本直通,不加"执行失败"包装(否则与首行断言矛盾)
					content = e
				} else {
					content = fmt.Sprintf("工具执行失败: %s（%s）", e, truncateStr(content, 500))
				}
			}
			res.Traces = append(res.Traces, Trace{Round: round, CallID: tc.ID, Name: tc.Name, Args: argsJSON, Result: content, Error: errStr(execErr), Duration: dur})
			emit("tool", mustJSON(map[string]any{"name": tc.Name, "args": argsJSON, "result": truncateStr(content, 300)}))
			if d.OnToolResult != nil {
				d.OnToolResult(tc, content, execErr)
			}

			// 回传（Hermes 包装 + [成功·N字] 标注）
			assistantContent := tc.RawArgs
			if assistantContent == "" {
				assistantContent = fmt.Sprintf("<tool_call>\n{\"name\": \"%s\", \"arguments\": %s}\n</tool_call>", tc.Name, argsJSON)
			}
			status := "[失败]"
			if execErr != nil {
				if ffp.In(execErr.Error()) {
					status = "[格式反馈]" // FFP: 教学轮——非执行失败
				} else {
					status = "[失败]"
				}
			} else {
				status = fmt.Sprintf("[成功·%d字]", len([]rune(content)))
			}
			contentJSON := mustJSON(content)
			toolResp := fmt.Sprintf("<tool_response>\n{\"name\": \"%s\", \"content\": %s}\n</tool_response>", tc.Name, contentJSON)
			msgs = append(msgs,
				map[string]any{"role": "assistant", "content": assistantContent},
				map[string]any{"role": "tool", "tool_call_id": tc.ID, "content": status + " " + toolResp},
			)

			// 空参数计数
			if argsJSON == "{}" || argsJSON == "null" || argsJSON == "" {
				emptyArgsStreak++
			} else {
				emptyArgsStreak = 0
			}
			// 指纹守卫
			guard.Record(tc.Name, tc.Args)
			if ok, reason := guard.Detect(); ok {
				guide, upgrade := guard.BuildGuide(reason, toolNameList(d.Tools))
				if upgrade {
					emit("loop_hint", `{"kind":"loopguard_escalate"}`)
					msgs = append(msgs, map[string]any{"role": "user", "content": guide})
					// 收尾轮——不带工具让它总结
					final, ferr := d.callInfer(ctx, model, sysPrompt, msgs, NoopDelta, nil)
					if ferr == nil {
						deliver(final.Content, final.Finish)
						res.Reasoning = appendReasoning(res.Reasoning, final.Reasoning)
						res.Usage.TotalTokens += final.TotalTokens
					}
					res.ExitKind = "loopguard_escalate"
					// T1.3 观测：本轮确实执行过工具 ⇒ 照常上报（否则这条终局会在行为观测面留一个空档）
					obsBehaviorRound(d.Session, round, len(result.ToolCalls), writeOK)
					return res
				}
				msgs = append(msgs, map[string]any{"role": "user", "content": guide})
			}
			if emptyArgsStreak >= 3 {
				emit("loop_hint", `{"kind":"empty_args"}`)
				msgs = append(msgs, map[string]any{"role": "user", "content": "（连续多次空参数调用。请把到目前为止获得的信息整理成最终回答——信息不足就说明没找到——绝不编造。）"})
				final, ferr := d.callInfer(ctx, model, sysPrompt, msgs, NoopDelta, nil)
				if ferr == nil {
					deliver(final.Content, final.Finish)
					res.Usage.TotalTokens += final.TotalTokens
				}
				res.ExitKind = "empty_args"
				// T1.3 观测：同上——本轮执行过工具，不能因为提前收尾就少一轮信号
				obsBehaviorRound(d.Session, round, len(result.ToolCalls), writeOK)
				return res
			}
			// 重复搜索计数（同一 query ≥2 强制提示）
			if tc.Name == "tool_search" {
				if q, _ := tc.Args["query"].(string); q != "" {
					searchStreak[q]++
					if d.Hooks.SearchStreak != nil {
						d.Hooks.SearchStreak(q)
					}
					if searchStreak[q] >= 2 {
						msgs = append(msgs, map[string]any{"role": "user", "content": "（你已搜索过 \"" + q + "\"——结果已在对话中。直接使用搜到的工具，或换一个思路——不要重复搜索。）"})
					}
				}
			}
			_ = startT
		}
		// T1.3 观测：本轮工具全部执行完 ⇒ 上报轮级行为信号（本轮几次调用 + 其中几次写成功）。
		// 这是**每轮**都要落的一条：它让"跑到第几轮了、到目前为都没写过东西"在观测面直接可读。
		obsBehaviorRound(d.Session, round, len(result.ToolCalls), writeOK)
		// T5.5：**一步收尾**（本轮推理 + 本轮全部工具执行都完成了）⇒ 落这一份快照。
		// 位置是语义的一部分：只在这一步的边界上落，绝不在步内落（半个状态不可执行也不可解释）。
		completedStep = round
		persist(round, "")

		// ★ 坏格式轮痕迹清理（2026-11-01）：本轮真发了工具调用且执行完 ⇒ 之前那些
		//   「工具调用格式无效」注入一律作废：整段摘除 + token 退还 + 连坏计数清零。
		if len(badNoteIdx) > 0 {
			msgs = dropMsgsAt(msgs, badNoteIdx)
			res.Usage.TotalTokens -= badRoundTokens
			badNoteIdx, badRoundTokens, badFormatStreak = nil, 0, 0
		}

		// ── GAP-20261017-13（P0）：末轮带了工具调用 ⇒ **不能就此收工**，必须再给一次「只说结论」的机会 ──
		// 症状（实测两次）：末轮 content 带 tool call ⇒ 工具执行完循环就到头了 ⇒ 模型**再无轮次**写结论，
		// 调用方拿到的只有「工具跑了」，没有「结论是什么」。
		// 本闸只补**一轮**、且补的那一轮**只许文本**：
		//   · 工具结果已在上面的既有路径里作为 tool 消息追加（不重复执行、不改结果）；
		//   · 再补一条 user 提示（逐字见 ForcedTextOnlyHint）说明「结果已附上、直接给结论」；
		//   · 补轮传 nil 工具（模型**结构上**无法再调工具），且与 GAP-12 共用 forcedOnce（只补一次，绝不死循环）。
		// 终局口径不变：轮次预算确实用尽了 ⇒ 仍记 max_rounds（补轮吃的就是最后一轮预算，不虚报 natural）。
		if round >= lastRound && len(result.ToolCalls) > 0 && !forcedOnce {
			forcedOnce = true // 与 GAP-12 的补轮共用同一事实位：两者相加最多补一轮
			res.ExitKind = "max_rounds"
			carry := result.Content // 本轮正文（过程）——补轮空产出时退回它，绝不比补之前更少
			emit("loop_hint", mustJSON(map[string]any{"kind": "forced_text_only"}))
			// 提示只加给**这一次请求的副本**，不写进可续跑的会话历史：max_rounds 是可续跑终局，
			// 真被续跑时「不要再调工具」若留在历史里会毒化下一程（它那时正需要工具）。
			closing := append([]map[string]any(nil), msgs...)
			closing = append(closing, map[string]any{"role": "user", "content": ForcedTextOnlyHint})
			final, ferr := d.callInfer(ctx, model, sysPrompt, closing, NoopDelta, nil)
			if ferr != nil {
				res.Content = carry // 补轮失败 ⇒ 至少不丢本轮正文（不静默吞掉已有内容）
				break
			}
			res.Usage.TotalTokens += final.TotalTokens
			res.Reasoning = appendReasoning(res.Reasoning, final.Reasoning)
			deliver(final.Content, final.Finish)
			if len(final.ToolCalls) > 0 {
				// 补轮仍请求工具 ⇒ **不执行、不再补**（否则就是死循环）⇒ 正文退回已有内容并标明原因
				res.Content = AppendTerminalNote(forcedTextOnlyContent(final.Content, carry), ForcedTextOnlyNote())
			}
			break
		}
	}
	if res.ExitKind == "" {
		res.ExitKind = "max_rounds"
	}
	// ⑤ 四终局（2026-09-17）：预算/轮数用尽**不得只是 return 半成品** ✗ ——
	// 依业界口径：「agent 永不直接崩，它要**做出决定**」；只有"返回答案/抛异常"两种终局是生产级缺口。
	// 依据只取**本层可知的事实**（不猜）：已完成步数=工具轨迹条数；是否还有未完成工作=是否因轮数用尽而退出。
	if res.ExitKind != "natural" && res.ExitKind != "" {
		in := TerminalInput{
			CompletedSteps:   len(res.Traces),
			HasRemainingWork: res.ExitKind == "max_rounds",
			Checkpointable:   len(res.Traces) > 0,
			NeedsHumanJudgment: res.ExitKind == "loopguard_escalate" || res.ExitKind == "round_timeout" ||
				res.ExitKind == "wall_clock" || res.ExitKind == "stream_broken",
			// HasIrreversible：本层看不到"是否已改文件"（在工具层）⇒ 保守留 false，**不猜**；
			// 待 v2.5.11 由工具轨迹带"写类"标记后启用（承接项 S3）。
		}
		// B6：这一出口的产出一并过引用命中校验（只写既有事实位；落哪一终局仍由 ChooseTerminal 定）
		cc := outputClaims()
		var claimFailed bool
		in, claimFailed = ApplyOutputClaimFacts(cc, in)
		detail := "退出原因：" + res.ExitKind
		if claimFailed {
			// 命中失败 ⇒ 说明里点明「凭什么改道」（低基数：条数 + 四态名，不回显产出原文）
			detail = ClaimFailureDetail(cc) + "；" + detail
			claimTerminalWritten = true // 本次退出已带上 ⇒ 顶部那个 defer 不再重复出一条终局说明
		}
		st, reason := ChooseTerminal(in)
		note := TerminalNote(st, reason+"（"+detail+"）")
		// 实验开关（默认关）：ZERG_SENDBACK=1 ⇒ 改为"打回重做"（供 A/B 实测"打回是帮助还是伤害"）
		if SendBackEnabled() && res.ExitKind == "max_rounds" {
			note = SendBackNote(reason + "（" + detail + "）")
		}
		res.Content = AppendTerminalNote(res.Content, note)
	}
	return res
}

// ── 小工具 ──

// obsBehaviorRound — T1.3：把「本轮调了几次工具 / 其中几次是**成功**的写类工具」上报行为观测面
// （internal/behaviorobs 叶子包）。
//
// 纪律（与 T1.2 的 toolobs.Emit 同源）：**只上报事实、没有任何返回值** ⇒ 结构上不可能因它改变循环行为；
// 无会话（chat 侧一定给，CA 侧可能为空）时叶包忽略——行为信号按会话归因才有意义（不编造会话）。
func obsBehaviorRound(session string, round, toolCalls, writeOK int) {
	behaviorobs.EmitRound(behaviorobs.Fact{
		Session: session, Round: round, ToolCalls: toolCalls, WriteOK: writeOK,
	})
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func isTimeout(err error) bool {
	e := err.Error()
	return strings.Contains(e, "context deadline") || strings.Contains(e, "超时")
}

func isTransient(err error) bool {
	e := err.Error()
	return strings.Contains(e, "502") || strings.Contains(e, "500")
}

func errStr(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

func truncateStr(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + fmt.Sprintf("…（共 %d 字符——已截断）", len(s))
}

func toolNameList(tools []map[string]any) []string {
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

// errTypeOf — 错误分类（exec/param/timeout——对齐 chat.ErrTypeOf 语义）
func errTypeOf(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "timeout") || strings.Contains(m, "超时"):
		return "timeout"
	case strings.Contains(m, "参数") || strings.Contains(m, "argument") || strings.Contains(m, "missing"):
		return "param"
	default:
		return "exec"
	}
}

// normalizeToolArgs — 工具参数统一解包（chat 包 NormalizeToolArgs 同逻辑——模型 Hermes 风格
// {name,arguments} 整个塞进 function.arguments——解一层覆盖+剔混入元键）
func normalizeToolArgs(tc *ToolCall) {
	if tc == nil {
		return
	}
	if v, ok := tc.Args["arguments"]; ok {
		switch a := v.(type) {
		case string:
			var m map[string]any
			if json.Unmarshal([]byte(a), &m) == nil {
				tc.Args = m
			}
		case map[string]any:
			tc.Args = a
		}
	}
	for _, k := range []string{"name", "type", "function"} {
		delete(tc.Args, k)
	}
}
