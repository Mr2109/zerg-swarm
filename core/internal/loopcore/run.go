// run.go — 循环内核主循环（唯一实现——流式/非流式同一份代码）
// 沉淀自 chat_handlers.go 流式循环: 五重防护（LoopGuard/空参数/坏格式/重复搜索/搜索无进展）+
// [成功·N字] 标注 + 三层时限 + 心跳事件 + 引导式收尾
package loopcore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/behaviorobs"
	"github.com/Mr2109/zerg-swarm/core/internal/failures"
	"github.com/Mr2109/zerg-swarm/core/internal/ffp"
	"github.com/Mr2109/zerg-swarm/core/internal/retry"
	"github.com/Mr2109/zerg-swarm/core/internal/toolobs"
)

// spinDupLimit —— 同一条调用重复到第 N 次即判「空转」收工（2026-12-13 实测：真任务 5/8
// 各空转 100+ 次工具调用、40 分钟，验收判据其实早已通过）。只掐重复，不砍轮次预算。
const spinDupLimit = 5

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

// tokenBudgetHit —— 总 token 预算判定（limit<=0 ⇒ 恒 false = 不限；0=无上限是 2026-11-04 拍的既有口径）。
func tokenBudgetHit(limit, used int) bool {
	if limit <= 0 {
		return false
	}
	return used >= limit
}

func Run(ctx context.Context, cfg Config, model, sysPrompt string, msgs []map[string]any, d Deps) *Result {
	res := &Result{}
	// 交付判别用：本程写成功累计（defer 里要用，必须早于 defer 声明）
	totalWritesOK := 0
	// ★ 2026-12-04（GAP-20261203-01 · P0）第四路「仓内落件」：写成功里落点在仓**内**的次数。
	// 必须与上一格分开记 —— 写到 scratch / 任务目录 / state 文件不算落件，不能顶数。
	repoWritesOK := 0
	// 第四路的证据面：仓内落件的**路径清单**（收口拿它填 `deliver_evidence`；✗ 自报不许顶数）。
	repoWrites := []string{}
	// 落点解析用的仓根：调用方给了就用调用方的，否则走 RepoRoot()（认不出 ⇒ 空 ⇒ 第四路不判，不猜）。
	repoRoot := d.CWD
	if repoRoot == "" {
		repoRoot = RepoRoot()
	}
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
		// ★ 交付判别（多视角合判）：内核退出原因 × 写盘行为 × 无据断言 —— 单看一路会两边都错：
		//   natural 像成功、early_exit 只是怀疑、无据 2 条能被说成措辞问题。三路同指才判未交付。
		requireRepo := d.RequireRepoDelivery || claimsAssertRepoDelivery(res.Content, repoRoot)
		unsupClaims := countUnsupportedClaims(res.Content)
		vd := DeliveryVerdictOfViews(res.ExitKind, totalWritesOK, repoWritesOK, unsupClaims, requireRepo)
		// ★ 2026-12-10（设计稿 v0.4 · D3）：任务类型声明分档。
		//   只读任务（expect=read）以「自然收尾 + 零写入 + 无无据断言」交付；✗ 声明不能用来逃写盘判据
		//   （真写过盘的仍按原判 —— 此处的 totalWritesOK/repoWritesOK==0 就是那道闸）。
		if strings.EqualFold(strings.TrimSpace(effectiveExpect(d)), ExpectRead) &&
			totalWritesOK == 0 && repoWritesOK == 0 &&
			res.ExitKind == "natural" && unsupClaims == 0 && vd.Verdict != "delivered" {
			vd.Verdict, vd.Reason = "delivered", "ok_read_only"
			vd.HitViews = append(vd.HitViews, "expect")
		}
		res.DeliveryVerdict, res.DeliveryReason, res.DeliveryLine = vd.Verdict, vd.Reason, vd.Line()
		// T1：**只记最终失败**（undelivered）。partial 不记 —— 它包含「只读任务天然零写盘」
		// 这类**不是失败**的情形，入账会灌水（口径见设计稿 §3.1 / OTel「已处理的不记为错」）。
		if res.DeliveryVerdict == "undelivered" {
			_ = failures.Record(failures.Facts{
				Subject:  d.Session,
				Kind:     "undelivered",
				Basis:    "loopcore/run.go:100",
				Evidence: vd.Detail,
				Action:   "按判据继续，不得自判为完成",
			})
		}
		res.RepoWritesOK = repoWritesOK
		res.RepoWrites = repoWrites
		// 非用户新要求收口：本轮未判定为 delivered 时，把这条判定**落进会话**（不是只改局部 msgs ——
		// defer 里 append 到形参切片，函数返回后无人再读，等于空写）。
		// 落库后下一轮历史里就有它，模型看得见自己的账；无 PersistMsg 时保持原行为不变。
		if d.PersistVerdictNotice && res.DeliveryVerdict != "delivered" && d.PersistMsg != nil {
			notice := "【内核判定 · 非用户新要求】本轮 delivered=" + res.DeliveryVerdict +
				"，正文不作为最终交付。请基于已有证据继续，不得自判为完成。"
			_ = d.PersistMsg(PersistRecord{
				Round:   obsRound,
				Role:    "system",
				Content: notice,
				Meta:    map[string]any{"kernel_notice": "delivery_verdict", "verdict": res.DeliveryVerdict},
			})
		}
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
				// 从**本轮定稿的正文**里派生引用主张（口径与零回归边界见 output_claims_derive.go）：
				// 只有**明确引用**才算 —— 句子里出现可核对的回执 id（`x-<8hex>` / `call_<轮>_<序>`）；
				// 引用了不存在的 id ⇒ retract（假回执）。裸提命令名 / 文件名**不**构成引用
				// （引用校验误伤修复单：那类句子只是行文里提到命令名，派生出来就是误降级）。
				// 正文里没有回执 id ⇒ 派生为空 ⇒ 下方判定面与接线前逐字节一致。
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
				claimCheck = mergeNumericClaims(base, append(num.HardFailed, gran.HardFailed...), res.Traces)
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
		// ★ 2026-11-08（Mr2109 拍板按 B）：思考溢进正文 ⇒ 打一枚「未成稿·推理溢出」标。
		// 不做任何改写/删减（原文一字不动），只让「这不是交付」可见。
		if LooksLikeReasoningOverflow(res.Content, res.Finish) {
			res.Content = AppendReasoningOverflowNote(res.Content)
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

	// ── 压缩·12 方案 B：**逐步落库** ──────────────────────────────────────
	// 每完成一条消息（assistant 工具调用 / tool 结果）立刻写一行，带步骤号；
	// 崩溃后已写的步仍在库里（重启可搂回），压缩边界因此能对齐**真消息 id**。
	// 开关：默认开；ZERG_LOOP_PERSIST=off ⇒ 一行都不落（回到整轮批量口径，轨迹逐字节不变）。
	// 失败：钩子 error ⇒ 同一条重试一次；再失败 ⇒ 整轮失败并报错（★ 不静默吞）。
	stepSeq := 0
	persistOn := loopPersistEnabled()
	persistStep := func(round int, role, content string, meta map[string]any) bool {
		if !persistOn || d.PersistMsg == nil {
			return true
		}
		stepSeq++
		rec := PersistRecord{Step: stepSeq, Round: round, Role: role, Content: content, Meta: meta}
		err := d.PersistMsg(rec)
		if err != nil {
			// 只重试**同一发**：内容/步骤号/顺序都不变（不放大成两行；幂等由调用方按 Step 去重）。
			err = d.PersistMsg(rec)
		}
		if err != nil {
			res.ExitKind = "persist_failed"
			res.Err = fmt.Sprintf("loopcore: 逐步落库失败（step=%d role=%s）：%v", rec.Step, rec.Role, err)
			emit("loop_hint", mustJSON(map[string]any{
				"kind": "persist_failed", "step": rec.Step, "role": rec.Role, "error": err.Error(),
			}))
			return false
		}
		emit("persist_step", mustJSON(map[string]any{"step": rec.Step, "round": round, "role": role}))
		return true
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
	if maxRounds <= 0 {
		// 无上限（见 round_budget.go）：用一个"到不了"的上界，保持下面所有比较逐字成立。
		lastRound = int(^uint(0) >> 1)
	}

	// ── GAP-20261018-06：进循环前先剥掉历史里的强制答题提示 ──
	// 来源可能是：旧版快照（本条提示曾写进 Messages 一起落盘）、调用方复用的消息表、
	// 或任何「上一轮遗留」。它只在**注入的那一发请求**里有意义 ⇒ 一律不参与本程。
	// 为什么放在这里（而不是等下一轮 loop 里剥）：这一程的**第一发请求**就可能带毒 ——
	// 实测症状正是「同会话下一条任务一条命令都没跑」，模型自述「用户第一条消息即要求停手」。
	msgs, _ = DropForcedAnswerHints(msgs)
	// GAP-20261018-23：预算提示同属「只服务一发请求」的注入件 —— 历史里的残留一律剥净。
	msgs, _ = DropRoundBudgetWarnHints(msgs)
	// ★ 2026-12-09：残片格式反馈同属「只服务一发请求」⇒ 历史残留一律剥净。
	msgs, _ = DropOrphanToolCloseHints(msgs)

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
	// 压缩尝试计数（T5）：成功压下来就清零；连压仍超到上限 ⇒ 终态（见闭包内注释）。
	compactTries := 0
	compactExhausted := false
	hardPruned := false // 降级裁剪只做一次（做成循环会反复丢上下文）
	compact := func() bool {
		// #12c：条数或 token，谁先到就压（只判条数会漏掉「少条长文」）
		// ★ 2026-11-05：预压**不在**这里（原在本闭包、amend 之前）。真压与预压的取位要分开：
		//   真压看「条数或 token」谁先到；预压只看用量比例，且必须看到**本轮 amend 之后**的 msgs
		//   —— 否则它算的那一段比撞线那一轮要压的那一段少一次追加，键必不中。调用位见本轮末尾。
		if compactExhausted {
			return false
		}
		if !shouldCompact(msgs, cfg) {
			return false
		}
		if out, ok := compactMessagesViaCompress(ctx, cfg, model, d, msgs); ok {
			msgs = out
		} else {
			// ★ 2026-12-08 假死修：压缩器这一轮**没动历史**（它自报 below_threshold/无段可压）⇒
			//   引擎上一轮自报的 LastPromptTokens 已过期（实测：压缩器 usage=7592，
			//   引擎旧数却仍按旧窗判「超」⇒ 连压 2 次判 compression_exhausted，上下文只用了 3%）。
			//   两套口径里，压缩器刚刚实测过这一份 msgs ⇒ 以它为准：估算在预算内就作废旧数。
			//   （仍在预算外则保留旧数，避免把真溢出当成没事。）
			cfg.LastPromptTokens = compactUsageAfterIdle(cfg, msgs)
		}
		// ★ P0 压缩终态（T5）：压完**仍超**才算一次失败尝试。
		//   连压 compactMaxTries 次仍超 ⇒ 终态 compression_exhausted：
		//   ① 不再反复摘要（每次摘要都是一次完整推理，白烧） ② **不动 transcript**
		//   （不截断、不删消息；留全量给人工/新会话接手）。
		var exhausted bool
		// ★ GAP-20261123-05：终态只认「用量仍超预算」，不认条数/单条闸（否则单条长回执会把它judge死）
		compactTries, exhausted = compactTryVerdict(compactTries, compactOverBudget(msgs, cfg))
		if exhausted {
			// ★ 降级（GAP-20261124-04 / Hermes「不可压缩地板」口径）：摘要压不下来时，
			//   先**硬裁旧工具回执**（保留最近 6 条 + 全部 user/assistant 结论），再判终态。
			//   实测 285KB 会话里大半是可丢的 fs_read / code show 输出；直接判死等于把会话报废。
			if !hardPruned && compactDegradeEnabled() {
				hardPruned = true
				before := len(msgs)
				msgs = hardPruneToolResults(msgs, 6)
				cfg.LastPromptTokens = 0 // 真值已过期（msgs 变了）⇒ 回退估算
				if !compactOverBudget(msgs, cfg) {
					compactTries = 0
					log.Printf("✂ 降级裁剪成功（%d 条 → 工具回执只留最近 6 条）⇒ 不再判死", before)
					return true
				}
				log.Printf("✂ 降级裁剪后仍超预算（%d 条）⇒ 继续判终态", len(msgs))
			} else if !hardPruned {
				// Mr2109 2026-11-24 定：**默认关闭**。当前主线是测压缩本身 ——
				// 压不下去就要让它报错（compression_exhausted），方便查"为什么压不动"；
				// 自动裁剪会把病因盖住。要救急时置 ZERG_COMPACT_DEGRADE=on。
				log.Printf("⛔ 压不动且降级裁剪已关闭（ZERG_COMPACT_DEGRADE=on 可临时开启）⇒ 直接判终态")
			}
			compactExhausted = true
			log.Printf("⛔ 连压 %d 次仍超上下文（含降级裁剪）⇒ 终态 compression_exhausted（transcript 原样保留 %d 条）",
				compactTries, len(msgs))
			return true
		}
		return false
	}

	loopStart := time.Now()
	// ── 时间预算闸（设计稿 v0.9 · 方案 S = RFC 6298 SRTT 三行公式）──
	// 目的：墙钟到点前主动判断「再来一轮来不及」⇒ 不开新轮、转体面收尾。
	// 零值 = 闸不启用（cfg.BudgetFloor <= 0 ⇒ bs == nil，全部判断短路）。
	// 已知边界：本闸防不了「当前这一轮本身」跑超 —— 那是 RoundTimeoutFor 的职责。
	bs := newBudgetState(cfg.BudgetFloor)
	budgetExhausted := false
	budgetReason := ""
	var prevRoundStart time.Time // 上一轮起点（用于轮末 observe；零值 = 还没有上一轮）
	if cfg.WallClock <= 0 {
		emit("loop_hint", `{"kind":"time_budget_skipped","why":"wall_clock_zero"}`)
	} else if bs == nil {
		emit("loop_hint", `{"kind":"time_budget_skipped","why":"floor_zero"}`)
	}
	seenCalls := map[string]int{}
	// ★ 无进展判据（2026-11-04）：轮次不设上限后，真正的闸在这里
	pg := newProgressGate() // 本轮「同工具+同参数」出现次数（治重复劳动：实测 15 轮里同一份设计稿被读 6 次）
	emptyArgsStreak := 0
	badFormatStreak := 0
	bareToolHinted := false
	searchStreak := map[string]int{}
	guard := loopguardNew()

	// ── GAP-20261017-12（P0）：natural 前置闸的状态（**只给一次补轮**）──
	// 实测（chat_20261017_152630_13f8d2）：工具方向全对、exit_kind=natural，正文却是「下一步打算」。
	// forcedOnce 是「已经补过一轮」的事实位 —— 补过之后**一律照旧收尾**，绝不在收尾处造死循环。
	forcedOnce := false
	// ★ 2026-12-10（设计稿 v0.4 · D5/A6）：残片纠正从「只回一次」提到 **3 次**。
	//   实测：残片被纠一次后模型仍吐残片 ⇒ 直接走到「无工具调用」⇒ 判零进展收尾（R2C 跑 17 分钟零落件）。
	//   仍然有上限（3 次），✗ 不放成死循环；3 次不过 ⇒ 交给既有 bad_format 通道如实报出原文片段。
	orphanToolNudges := 0
	const orphanToolNudgeLimit = 3
	// ★ 2026-12-09（实测 S138X 在 pc01 仍死）：坏格式连击「输出相同」时**先纠一次**再判死。
	badFormatEscalated := false
	// GAP-20261105-01（P0）：两个新事实位 ——
	//   toolsNudged：本程已经给过「必须调工具」那一发（只给一次，防死循环）；
	//   gateFired  ：收尾闸真响过 ⇒ 交付正文才带内核统计后缀（正常交付不带）。
	toolsNudged := false
	// ★ 2026-12-10（GAP-20261210-18 治本）：本程**真执行过的工具调用数**。
	//   原来算证据用 `len(res.Traces)`，而 Traces 会从 d.Resume.State.Traces 继承历史 ⇒
	//   首轮就可能 len>0 ⇒ `ev.ZeroTools()` 为假 ⇒ 「必须调工具」补救被跳过 ⇒ 直接 forced_answer，
	//   模型一次工具都没机会调就交卷（实测 rc=9 空手）。这里单独计数，不掺历史。
	toolCallsRun := 0
	gateFired := false
	// emptyShellNudged —— 空壳兜底提示「同一会话只注入一次」（✗ 不每轮都加）。
	emptyShellNudged := false
	// writesOK —— 本程**成功**的写类工具累计次数（无进展判据与收尾统计同一口径）。
	writesOK := 0
	// ★ 建议-08：本程输出 token 累计 + 起始时刻（收尾统计用；上游不给 token 就恒 0）
	tokensOut := 0
	totalTokens := 0 // 累计 token（总预算闸用）
	tokSeen := false // 上游整程有没有回过 usage（没回 ⇒ 输出 token 记「未知」而不是 0）
	// C-2（2026-10-29）：**被闸下的稿**不再寄存在这里等尾巴补回（旧 planFallback）。
	// 现在草稿一直留在 res.Content 里，下面两个事实位只记「它成没成稿 / 是不是被截断」。
	// draftPending —— res.Content 目前是「被 forced_answer 判为打算」的草稿（未成稿）；
	// truncated   —— res.Content 来自 finish_reason=length 的那一发（上游输出上限截断）。
	// GAP-20261018-06：这条提示只服务**一发请求** —— 记下它该在哪一轮被送出，
	// 那一发推理一回来就立刻从 msgs 里剥掉（0 = 当前没有待送出的提示）。
	forcedHintRound := 0

	// ── GAP-20261109-10/12：正文闸与截断重跑的事实位 ──
	// noTextStreak：连续「有工具调用但零正文」的轮数（任何一轮有正文即清零）。
	// noTextNudged：本程已硬收口过一次（只一次，防死循环）。
	// noToolsNext ：下一发**不带工具**（系统硬禁 —— 不是提示词里的一句请求）。
	// truncRetried：零正文截断已补过一发「只交结论」。
	noTextStreak := 0
	noTextNudges := 0 // 已硬收口次数（上限 2：一次收口后仍空转就再来一次，✗ 无限）
	noToolsNext := false
	// lastRoundWrote —— 上一轮是否有**成功的写类工具**（进展）。
	// ★ 2026-11-11：施工类任务常常「读若干轮 → 写」，正文闸只认正文会把这类链误杀
	//   （实测 E2/E3 两路都在写完前被撤工具）。有进展 ⇒ 该轮不算空转。
	lastRoundWrote := false
	truncRetries := 0 // 已补轮次数（上限 2：补轮自己也可能被截断/报错）

	// ★ 坏格式轮痕迹（2026-11-01 · 用户拍板）：模型吐坏格式（判「工具调用格式无效」）那一轮，
	//   上下文里只会多出一条「格式无效」注入（坏输出本身从不入 msgs）。规则：下一轮一旦
	//   真执行了工具调用，就把这些注入整段摘除，并把该轮 token 与轮次预算一并退还 ——
	//   坏格式轮等于没发生（既不污染上下文，也不吃 token 账、不占轮数）。
	var badNoteIdx []int
	var badRoundTokens int64
	var lastBadSnippet string // 上一次坏格式的正文片段（判「无进展」用）

	lastRoundSeen := startRound - 1
	// ★ GAP-20261104-02：这几个只**记录证据**，不参与任何控制流 ⇒ 写它们不改变循环行为。
	var lastInferErr error      // 最近一次推理错误（收尾时用来判「上游超时」）
	lastIdleRounds := 0         // 进度门最近一次观察到的连续空转轮数（用来判「无进展」）
	textIdle := &textIdleGate{} // ★ GAP-20261209-12：正文空转计数（无工具、长文、轮间高度相似）
	// 终止器最后一句反馈（"继续/补一轮"时给的话）——收尾兜底判不出具体终局时作证据带上，
	// 否则「被判不出」这件事永远看不出是谁把它留在了循环里。
	var lastTermMsg string
	// ★ 2026-11-27（对话空转治本 · 整轮工具回执无刹车）：单次回执早有限额（8000 字符 + 落盘），
	//   但**整轮累计**没人管 —— 实测一路 33 轮 × ~9.5KB ⇒ 上下文与输出额度一起被吃光，
	//   模型只剩思辨自语、撞 finish=length。这里按字符记累计，超预算后只留片段并点名收口。
	toolCharsUsed := 0
	turnBudgetNudged := false
	// ★ 2026-11-29（拆墙补门）：预算分池把只读工具排除出记账后，`seenCalls[callKey]`
	//   挡不住「换参数反复读同一文件」—— 键是 `工具名|完整参数`，换 `--ctx 15` → `--ctx 16`
	//   就是两次不同调用。实测一条路因此跑了 85 轮零写盘、撞预算 0 次（墙没了，也没门）。
	//   这里按**文件路径**另行计数（见 file_spin.go），同一文件第 3 次起提示一次。
	fileReads := map[string]int{}
	// ★ 2026-12-13（实测：意见转化任务 168 次只读、0 次写盘、22 分钟不收口）：
	//   空转不只"同一条调用重复"这一种 —— 还有"**换着参数只读，一次都不写**"。
	//   后者的指纹每次不同，dup 判据抓不到，实测把取证步拖成无限。口径：
	//   连续 N 轮零写盘 ⇒ 判"只读不收口"收工（让任务带证据收口，别耗机时）。
	noWriteRounds := 0
	softNudged := false
	// hardNudged：硬闸先"强制收口一次"（GAP-20261214-03），再给宽限 —— 只读任务天然零写盘，
	// 不能拿写盘次数当"有没有干活"的唯一判据，否则正当的只读调研会被半路掐死。
	hardNudged := false
	firstWriteRound := 0
	for round := startRound; round <= lastRound; round++ {
		lastRoundSeen = round
		// ★ 2026-12-08（Mr2109 拍板 · 优雅停 · 检查点① 轮边界）：
		//   改前取消只能靠「当前那次上游调用失败」被动传导 ⇒ 一轮里连跑多个工具时要等整轮走完才生效。
		//   这里每轮开头主动看一眼：被取消就干净收尾（已产出的正文照常落库，不烂在半句上）。
		if ctx.Err() != nil {
			emit("turn_aborted", mustJSON(map[string]any{"at": "round_boundary", "round": round}))
			break
		}
		// executedIDs 本**轮**已执行过的 tool_call_id（★ 2026-10-31）。
		// 为什么必须有它：同一发响应里模型偶尔会把**同一条工具调用**重复发出 2~4 份（实测），
		// 而下面的执行循环对每一项都无条件 d.Exec —— 结果是同一条 `fs write` 真的写 4 遍
		// （审计里四条同路径同 before/after sha 就是它）。seenCalls 只在执行**之后**追加提示，
		// 拦不住已经发生的写。所以按 ID 在执行前守卫：同一轮同 ID 只执行一次。
		// ✗ 作用域必须是**每轮**：模型跨轮复用同一个 id 是合法的（历史工具调用回放），
		//   放到回合级会把正常的重复调用误杀（实测撞过 TestInferNeverReceivesNilDelta/守卫升级收尾轮）。
		executedIDs := map[string]struct{}{}
		roundCallKeys := make([]string, 0, 4) // 本轮用过的「同工具+同参数」键（喂无进展判据）
		// ★ 2026-12-10（设计稿 v0.4 · D2/A3）：本轮每个工具的**结果指纹**（同轮同序，与 roundCallKeys 并行）。
		//   证「拿到新内容」= 进展；只读勘察因此不再被判空转。
		roundFingerprints := make([]string, 0, 4)
		obsRound = round // T1.3：本层真实轮次（会话级结论用它当 Rounds，不猜）
		// ★ 时间预算闸：先把**上一轮**的实际耗时喂给估计器（本轮起点之前）。
		// 放在轮首而不是轮末 —— 轮末有多处 break（墙钟/压缩/闸自己），漏一处就少一个样本。
		if !prevRoundStart.IsZero() && bs != nil {
			bs.observe(time.Since(prevRoundStart))
		}
		prevRoundStart = time.Now()
		// ★ 进度可见（2026-11-27）：每轮起点给客户端一个可读脉搏。
		// 动机：长任务跑到第 13、14 轮时，客户端只看到「还在转」，不知道在第几轮、
		// 还剩多少时间预算 ⇒ 观感与「连接不上」无法区分。这一条不改变任何控制流，
		// 只是把「现在第几轮 / 已用多久 / 墙钟还剩多少」如实播出去。
		// 无轮数上限时 lastRound 是 int 最大值（哨兵）⇒ 播 0，让客户端按「无上限」显示。
		{
			roundsCap := maxRounds
			if roundsCap <= 0 {
				roundsCap = 0
			}
			elapsedS := int(time.Since(loopStart).Seconds())
			remainS := -1
			if cfg.WallClock > 0 {
				remainS = int((cfg.WallClock - time.Since(loopStart)).Seconds())
				if remainS < 0 {
					remainS = 0
				}
			}
			emit("round_start", mustJSON(map[string]any{
				"round":        round,
				"start_round":  startRound,
				"rounds_cap":   roundsCap, // 0 = 无轮数上限
				"elapsed_s":    elapsedS,
				"wall_clock_s": int(cfg.WallClock.Seconds()),
				"remaining_s":  remainS, // -1 = 未设墙钟
			}))
		}
		// 墙钟
		if cfg.WallClock > 0 && time.Since(loopStart) > cfg.WallClock {
			res.ExitKind = "wall_clock"
			emit("loop_hint", `{"kind":"wall_clock"}`)
			break
		}
		// ── 时间预算闸（设计稿 v0.9）：剩余 < 本轮预估 + 安全底 ⇒ 不开新轮、转收尾 ──
		// 为什么要它：墙钟是「到点硬掐」，手里那一步只做了一半；这一条在还有余量时
		// 就判断「再来一轮来不及」，把已完成的说清楚、未完成的列出来，正常返回。
		// 预估用 RFC 6298 的 SRTT（见 budget.go）：n=1 就能用，且不会被一次异常慢轮永久污染。
		if bs != nil && cfg.WallClock > 0 {
			remaining := cfg.WallClock - time.Since(loopStart)
			if est := bs.estimate(); est > 0 && remaining < est+cfg.BudgetFloor {
				budgetExhausted = true
				budgetReason = fmt.Sprintf("剩余 %ds < 本轮预估 %ds + 安全底 %ds",
					int(remaining.Seconds()), int(est.Seconds()), int(cfg.BudgetFloor.Seconds()))
				res.ExitKind = "time_budget_exhausted"
				res.ExitReason = ExitReasonLine("time_budget_exhausted", budgetReason)
				emit("loop_hint", mustJSON(map[string]any{
					"kind":        "time_budget_exhausted",
					"remaining_s": int(remaining.Seconds()),
					"est_s":       int(est.Seconds()),
					"floor_s":     int(cfg.BudgetFloor.Seconds()),
					"samples":     bs.samples,
					"rounds_done": round - startRound,
				}))
				break
			}
		}
		if compact() { // 压缩已用尽 ⇒ 本程收口（不删 transcript）
			res.ExitKind = "compression_exhausted"
			emit("loop_hint", `{"kind":"compression_exhausted"}`)
			break
		}
		// ── GAP-20261018-23：预算将尽 ⇒ **提前一轮**注入预算提示（不是最后一轮硬停）──
		// 为什么提前：等到最后一轮才说「不要再调工具」，模型手里那一步常常刚开工（实测正是
		// 「code find 做完就被要求收尾」）⇒ 提前一轮把「只剩两轮（含本轮）」告诉它，它才可能
		// 把正在做的那一步做完、下一轮交结论。预算=1 时没有「提前一轮」可言 ⇒ 与改前逐字同。
		// ★ 只进**这一发请求**（reqMsgs），不进 msgs：它不该出现在可续跑的会话历史里，
		// 也不该改变历史条数（快照/续跑接续都有既有判据钉着）—— 与 GAP-20261017-13 的补轮同一手法。
		reqMsgs := msgs
		if maxRounds > 0 && lastRound-1 >= startRound && round == lastRound-1 {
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
		// 正文闸已判「跑偏」⇒ 这一发**真的不给工具**（d.Tools=nil 是循环里既有的"收尾轮不带工具"口径）。
		toolsForRound := d.Tools
		if noToolsNext {
			// ★ 2026-11-12（两路查证后）：nil 在对话模式**无差别**（d.Tools 本就 nil、工具在系统提示面）
			//   ⇒ 撤工具改成**显式信号**，由调用方（api 层）据此重建本轮系统提示（去掉【工具面】段）。
			toolsForRound = []map[string]any{{"__no_tools__": true}}
			noToolsNext = false // 只禁这一发
		}
		result, err := d.callInfer(roundCtx, model, sysPrompt, reqMsgs, sink, toolsForRound)
		// 建议-08：累计本程输出 token（上游不给就是 0，✗ 不编造）
		if err == nil && result != nil {
			// 内核只留 Total/Prompt 两格 ⇒ 输出 = 总量 − 提示量（上游不给就跳过，✗ 不编造）
			if result.TotalTokens > 0 || result.PromptTokens > 0 {
				tokSeen = true // 至少有一轮真回过 usage ⇒ 下游才敢把它当读数
			}
			if out := int(result.TotalTokens) - result.PromptTokens; out > 0 {
				tokensOut += out
			}
			// 总 token 预算闸：本轮用量累加（TotalTokens=0 时用 PromptTokens 估）
			roundTok := int(result.TotalTokens)
			if roundTok == 0 {
				roundTok = result.PromptTokens
			}
			totalTokens += roundTok
			if tokenBudgetHit(cfg.MaxTotalTokens, totalTokens) {
				res.ExitKind = "token_budget"
				emit("loop_hint", mustJSON(map[string]any{"kind": "token_budget", "used": totalTokens, "limit": cfg.MaxTotalTokens}))
				cancel() // ★ 先放掉本轮 ctx 再跳出：直接 break 会漏掉 cancel ⇒ go vet「possible context leak」
				break
			}
		}
		roundCtxErr := roundCtx.Err() // ★ 必须在 cancel() 之前取证：只有它 == DeadlineExceeded 才是「本层轮超时」
		cancel()
		if err != nil && isTimeout(err) {
			// ★ GAP-20261104-02：同样是「超时」，两种真因不能混（isTimeout 认不出上游文本，
			// 上游超时要么被误记 round_timeout、要么留空后落到收尾兜底）：
			//   · 本层 roundCtx 到点 ⇒ round_timeout（既有语义逐字不变）
			//   · 本层没到点、是上游自己超时/网关 504 ⇒ upstream_timeout
			if roundCtxErr != context.DeadlineExceeded && isUpstreamTimeoutErr(err) {
				res.ExitKind = "upstream_timeout"
				res.ExitReason = "上游推理超时：" + err.Error()
				emit("loop_hint", `{"kind":"upstream_timeout"}`)
			} else {
				res.ExitKind = "round_timeout"
				emit("loop_hint", `{"kind":"round_timeout"}`)
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": "（时间到——请立即把已获得的信息整理成最终回答——不要继续调用工具或推理——直接给出结论——信息不足就说明没找到——绝不编造。）"})
			result, err = d.callInfer(ctx, model, sysPrompt, msgs, NoopDelta, nil) // 收尾轮不带工具（无增量消费者 ⇒ 显式 Noop，不再传裸 nil —— 见 delta.go）
		}
		if err != nil {
			// 瞬时故障重试（502/500——只在未流出 delta 时——防重复输出）
			if !deltaOnce && isTransient(err) {
				retried := false
				// 统一闸（T-08）：这一发推理的「首次尝试」已经用掉 ⇒ Attempted=1，
				// 上限仍是 3 次（含首次）；退避 2s 起指数 + 抖动、封顶 4s。
				// 分类器固定 AlwaysRetry：能进这道闸的前提已经是 isTransient（与旧实现一致）。
				_ = retry.DoContext(ctx, retry.Policy{
					Op:        "推理调用（瞬时故障）",
					Max:       retry.MaxAttempts(),
					Attempted: 1,
					Base:      2 * time.Second,
					Cap:       4 * time.Second,
					Retryable: retry.AlwaysRetry,
					OnRetry: func(attempt int, err error, delay time.Duration) {
						emit("retry", mustJSON(map[string]any{"attempt": attempt - 1, "reason": "X" + "3 瞬时故障"}))
					},
				}, func() error {
					r, e := d.callInfer(ctx, model, sysPrompt, reqMsgs, sink, d.Tools) // 重试仍带这一发专属提示
					result, err = r, e
					if e != nil {
						return e
					}
					retried = true
					return nil
				})
				if retried {
					emit("retry_done", "{}")
				}
			}
			if err != nil {
				lastInferErr = err
				if deltaOnce {
					res.ExitKind = "stream_broken"
					emit("loop_hint", `{"kind":"stream_broken_midway"}`)
					break
				}
				res.Err = err.Error()
				// ★ GAP-20261104-02：这条 return 以前**不经过**循环末尾的收尾兜底 ⇒ ExitKind 留空，
				// 观测面就读不到真因（实测上游超时被记成轮次用尽）。空 = 未定，按证据回填；
				// 已经标过的（如上面超时分支标的 round_timeout/upstream_timeout）不许覆盖。
				if res.ExitKind == "" {
					res.ExitKind, res.ExitReason = resolveExitKind(exitEvidence{
						ctxErr:        ctx.Err(),
						lastErr:       lastInferErr,
						wallClock:     cfg.WallClock,
						elapsed:       time.Since(loopStart),
						lastRound:     lastRound,
						lastRoundSeen: lastRoundSeen,
						idleRounds:    lastIdleRounds,
						idleLimit:     NoProgressRoundLimit,
						lastToolErr:   lastToolError(res.Traces),
						termReason:    lastTermMsg,
					})
				}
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
		if result.PromptTokens > 0 {
			res.Usage.PromptTokens += result.PromptTokens // 引擎回报的真值（逐轮累加；0 表示该轮没回）
		}

		// ── GAP-20261109-10：正文闸（连续 K 轮只调工具不说话 ⇒ 硬收口）──
		// 判的是「跑了很久却一句话没交付」，✗ 判「跑了多少轮」（轮次不设上限是有意的）。
		// 与 final_answer_gate 互补：那道闸只在**终轮**判，空转根本走不到终轮。
		if hasText := hasMeaningfulText(result.Content); !hasText && len(result.ToolCalls) > 0 {
			if lastRoundWrote {
				// 上一轮真的写出了东西 ⇒ 这是「在干活」，不是空转（✗ 拿正文当唯一进展）。
				noTextStreak = 0
			} else {
				noTextStreak++
			}
			// ★ Mr2109 2026-11-12 拍板（方案 A）：**撤工具只由「重复调用」决定**。
			//   正文闸退为观察面：只计数、不再撤工具、不再中断本轮
			//   （实测反例：连续 25 轮读代码找位置 —— 有进展、只是不出声，却被告知"在空转"）。
			//   真正的死循环由 progressGate 判（同工具+同参数、无写入、连续 NoProgressRoundLimit 轮）
			//   ⇒ 走 no_progress 收尾并硬性给一次「只说结论」的终答。
			_ = noTextNudges
			_ = noToolsNext
		} else if hasText {
			noTextStreak = 0
		}

		// ── GAP-20261109-12：finish_reason=length 且零正文 ⇒ 补一发「不许推理，只交结论」──
		// 只补一次；补到就当场交付（否则交给后面既有的收尾路径照旧报 no_conclusion）。
		// 条件里限定「本轮无工具调用」：截断在工具往返途中时不能把工具面掐掉（那会丢已完成的工作）。
		if IsTruncatedFinish(result.Finish) && meaningfulLen(result.Content) < truncRetryMinText &&
			len(result.ToolCalls) == 0 && truncRetries < maxTruncRetries {
			truncRetries++
			retryMsgs := append(append([]map[string]any(nil), msgs...), noReasoningHintMsg())
			emit("loop_hint", mustJSON(map[string]any{"kind": "trunc_retry", "round": round}))
			rctx := ctx
			cancelRetry := func() {}
			if cfg.RoundTimeout > 0 {
				rctx, cancelRetry = context.WithTimeout(ctx, cfg.RoundTimeout)
			}
			if r2, e2 := d.callInfer(rctx, model, sysPrompt, retryMsgs, NoopDelta, nil); e2 == nil && hasMeaningfulText(r2.Content) {
				res.Reasoning = appendReasoning(res.Reasoning, r2.Reasoning)
				result = r2
				deliver(result.Content, result.Finish)
			}
			cancelRetry()
		}

		// GAP-20261207-01（2026-12-07）：模型吐「缺函数名」的 <tool_call><parameter=...> 时，
		// 按工具 schema 唯一认领（参数名全落在某工具声明内且候选唯一）；多义/零候选 ⇒ 不认，交原判定。
		// 为什么不猜：认错工具会执行错的活；宁可判坏格式也不能错跑。
		// ★ 2026-12-08（定因用 · 临时探针）：S2X/S4X/S5X 三路正文里带完整 `<tool_call>` 块、工具面也给了
		//   （`tools_offered.count=8`），但 `bare_toolcall_repaired` 事件一次都没出现 ⇒ 守卫三格中至少一格
		//   与预期不符。这里把三格实测值打出来，复现一次即可定死（定完删掉本段）。
		if len(result.ToolCalls) == 0 && strings.Contains(result.Content, "<tool_call>") {
			emit("bare_toolcall_probe", mustJSON(map[string]any{
				"round":  round,
				"tools":  len(d.Tools),
				"calls":  len(result.ToolCalls),
				"hasTag": strings.Contains(result.Content, "<tool_call>"),
				"argvOk": func() bool { _, ok := soleToolFor([]string{"argv"}, toolProps(d.Tools)); return ok }(),
			}))
		}
		if len(result.ToolCalls) == 0 && len(d.Tools) > 0 && strings.Contains(result.Content, "<tool_call>") {
			if calls := repairBareXMLToolCalls(result.Content, d.Tools); len(calls) > 0 {
				result.ToolCalls = calls
				result.Content = stripBareXMLToolCalls(result.Content)
				emit("bare_toolcall_repaired", mustJSON(map[string]any{
					"round": round,
					"n":     len(calls),
					"name":  calls[0].Name,
				}))
			}
		}

		// ★ 2026-12-09（Mr2109 报「lane 空手」· 实测 6 次）：**只有闭标签、没有 `<tool_call>` 开标签**的残片。
		//   两个修复器（repairBareXMLToolCalls / repairUnclosedToolCall）都以前置开标签为条件 ⇒
		//   它既不被修复、也不被当成调用 ⇒ 一路走到「无工具调用」⇒ 连续两轮同输出即判无进展死掉。
		//   这里先认出来，回一轮**格式反馈**（不计空转、不算交付，只回一次）。
		if len(result.ToolCalls) == 0 && len(d.Tools) > 0 && HasOrphanToolCloseTag(result.Content) && orphanToolNudges < orphanToolNudgeLimit {
			orphanToolNudges++
			emit("loop_hint", mustJSON(map[string]any{"kind": "orphan_tool_close", "round": round, "nudge": orphanToolNudges, "limit": orphanToolNudgeLimit}))
			msgs = append(msgs, orphanToolCloseMsg())
			continue
		}

		// 无工具调用
		if len(result.ToolCalls) == 0 {
			// 空壳观测（2026-11-10 · 空壳教学任务的 ③）：只要这轮是空壳就记一条，
			// 放在 nudge 判断**之前** ⇒ 连续两次空壳会各记一条（统计退化频率要看真实发生次数，不是只看被提示过几次）。
			if result.EmptyShells {
				emit("empty_toolcalls", mustJSON(map[string]any{
					"round":   round,
					"session": d.Session,
					"nudged":  emptyShellNudged,
				}))
			}
			// 空壳兜底：模型发了 >0 片空调（空壳增量）但一条有名字都没有 ⇒ 补一次提示再跑一轮。
			// 同一会话只补一次（emptyShellNudged），✗ 不每轮都加。
			if result.EmptyShells && !emptyShellNudged {
				emptyShellNudged = true
				msgs = append(msgs, map[string]any{"role": "system", "content": "你上一条工具调用的 name 与参数都是空的，系统没有执行它。请重发一条带 name 与参数的调用。"})
			}
			// T1.3 观测（**一处覆盖本分支全部出口**：终结仲裁引导/坏格式重试/自然收尾/坏格式收尾）：
			// 本轮工具调用数恒为 0 ⇒ 连续零调用轮数 +1、首次调用之前轮数 +1（由叶包累加）。
			obsBehaviorRound(d.Session, round, 0, 0)
			// Terminator 仲裁（CA 契约判定/对话 nil=自然终止）
			if d.Terminator != nil {
				done, feedback := d.Terminator.OnNoToolCall(result)
				if feedback != "" {
					lastTermMsg = feedback // 证据：终止器说了什么（判不出终局时连带带出）
					msgs = append(msgs, map[string]any{"role": "user", "content": feedback})
				}
				if done {
					res.ExitKind = "natural"
					return res
				}
				continue // 引导消息已追加——继续循环
			}
			// GAP-20261207-01 续治（2026-12-07）：裸 <parameter=> 若**多义**认领不了（如 parameter=command
			// 同时匹配多个工具），不要立刻判死 —— 先教一次正确格式（每会话一次），把形制错误当教学而非失败。
			if strings.Contains(result.Content, "<tool_call>") && !bareToolHinted && hasBareParameterTag(result.Content) {
				bareToolHinted = true
				msgs = append(msgs, map[string]any{"role": "system", "content": "你上一条工具调用缺函数名。请严格用这种格式重发：\n<tool_call>\n<function=工具名>\n<parameter=参数名>值</parameter>\n</function>\n</tool_call>"})
				continue
			}
			if strings.Contains(result.Content, "<tool_call>") && looksLikeToolCallAttempt(result.Content) {
				// ★ 2026-11-04 治本：坏格式独立计数（不碰轮次预算）+ 停的条件是「无进展」而不是「第 3 次」。
				// 旧写法给 lastRound++ 顺延预算，无上限时 MaxInt 溢出成负数 ⇒ 每轮都判预算用尽 ⇒ 谎报 max_rounds。
				badFormatStreak++
				snippet := strings.TrimSpace(result.Content)
				if rs := []rune(snippet); len(rs) > 200 {
					snippet = string(rs[:200]) + "…"
				}
				noProgress := snippet == lastBadSnippet
				lastBadSnippet = snippet
				// ★ 2026-12-09（实测 S138X/S131X：同一残片连续两轮完全一致 ⇒ 直接判 bad_format 死，lane 空手）：
				//   模型不是「不想修」，是**没被告知缺什么**。判死之前先纠一次，纠正信息指名缺件：
				//   · 缺 `<function=…>` 行 ⇒ 明说「必须在 <tool_call> 下一行写 <function=工具名>」；
				//   · 有闭标签无开标签 ⇒ 明说「你的 <tool_call> 开标签没输出」。
				//   只纠一次（badFormatEscalated 事实位）⇒ 纠后仍重复才按原判据判死，不造死循环。
				if noProgress && badFormatStreak >= 2 && !badFormatEscalated {
					badFormatEscalated = true
					msgs = append(msgs, map[string]any{"role": "user", "content": badFormatEscalationHint(result.Content, d.Tools)})
					badNoteIdx = append(badNoteIdx, len(msgs)-1)
					if lastRound < int(^uint(0)>>1) {
						lastRound++
					}
					continue
				}
				if badFormatStreak >= 5 || (noProgress && badFormatStreak >= 2 && badFormatEscalated) {
					reason := fmt.Sprintf("工具调用解析失败 %d 次；最后一次输出片段：%s", badFormatStreak, snippet)
					if noProgress {
						reason += "；连续两轮输出相同 ⇒ 判定无进展"
					}
					msgs = append(msgs, map[string]any{"role": "user", "content": "停止调用工具，直接给出结论。"})
					res.ExitKind = "bad_format"
					res.Err = reason // 报错说人话：带次数与原文片段，不再只写 max_rounds
					break
				}
				badNoteIdx = append(badNoteIdx, len(msgs))
				badRoundTokens += result.TotalTokens
				// 坏格式轮**不占**轮次预算（既有语义，TestBadFormat_…BudgetKept 钉着它）⇒ 顺延一轮；
				// 但必须饱和递增：无上限时 lastRound=MaxInt，直接 ++ 会溢出成负数（这是 max_rounds 谎报的真因）。
				if lastRound < int(^uint(0)>>1) {
					lastRound++
				}
				msgs = append(msgs, map[string]any{"role": "user", "content": "工具调用格式无效：上一轮输出里的 <tool_call> 没有被解析成一个调用。可接受形态：①<tool_call><function=工具名><parameter=参数名>值</parameter></function></tool_call>；②<tool_call>{\"name\":\"工具名\",\"arguments\":{…}}</tool_call>；③单工具场景下只写参数对象也可。请只重发一条合法调用，不要解释。"})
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
					// ★ 2026-12-10（设计稿 v0.4 · D4）：被闸按停、这一发空产出，但**本程已有半成品**
					//   ⇒ 按 draft 交付，✗ 不许判 no_conclusion 把几十轮工具成果全丢掉
					//   （实测 G01：48 轮 / 46 次工具调用，最后一轮被 600s 闸砍断 ⇒ 判无结论 ⇒ 全废）。
					if draftPending && strings.TrimSpace(res.Content) != "" {
						res.ExitKind = "draft_not_final"
						res.Content = DraftDeliveryNotice + res.Content
						emit("loop_hint", mustJSON(map[string]any{"kind": "draft_delivered", "why": "半成品交付（被闸按停）"}))
						return res
					}
					// ★ 2026-12-10（GAP-20261210-19）：正文空但有工具成果 ⇒ 交付工具摘要，不判 no_conclusion。
					if len(res.Traces) > 0 {
						res.ExitKind = "draft_not_final"
						res.Content = toolCallSummary(res.Traces)
						emit("loop_hint", mustJSON(map[string]any{"kind": "tool_evidence_delivered", "why": "正文空但有工具成果（被闸按停）"}))
						return res
					}
					// GAP-20261017-15（P0）：补轮之后**仍然零正文**且无半成品 ⇒ 不得记 natural。
					// natural 的语义是「已交付终答」；这里交付的是被闸下的草稿（带 draft_not_final 标，
					// 见 truncation.go）或什么都没有（那就照旧空产出原样返回、只改 ExitKind 报白）。
					res.ExitKind = "no_conclusion"
					return res
				}
				res.ExitKind = "natural"
				if gateFired {
					// GAP-20261105-01：交付正文后缀内核真实统计 ⇒「系统不让我干」这类自述无法成立。
					res.Content = appendGateStats(res.Content, runEvidence(lastRoundSeen, startRound, len(res.Traces), writesOK, tokensOut, int(time.Since(loopStart).Seconds()), tokSeen), res.ExitKind, fmt.Sprintf("round %d", round))
				}
				return res
			}
			// ★★ GAP-20261126-07：本闸**设计前提是"本轮零工具调用"**（见 final_answer_gate.go:132 注释），
			//   但实现丢了这个前提 ⇒ 只读片"本轮只有工具调用、正文为空"也命中 `empty`
			//   ⇒ 注入「不要再调工具」把正在干活的一轮按停（实测 2 次只读定位零写盘）。
			//   这里把设计前提补回：**本轮有工具调用 ⇒ 不进闸**（判据在闸内一字不动）。
			if need, why := NeedsForcedAnswer(result.Content); need && len(result.ToolCalls) == 0 {
				// ★ GAP-20261105-01：**先看本程证据**。一次工具都没执行过 ⇒ 不许喊「不要再调工具」
				//   （喊了模型手里零事实，只能交白卷再把白卷解释成「系统不让我干」）。
				//   只改这一格：已有证据时下面的闸逐字照旧。
				ev := runEvidence(round, startRound, toolCallsRun, writesOK, tokensOut, int(time.Since(loopStart).Seconds()), tokSeen)
				// 只在**真的给了工具**时才要工具（工具面为空 ⇒ 要工具就是死路，退回原闸）。
				if ev.ZeroTools() && !toolsNudged && len(d.Tools) > 0 {
					toolsNudged = true
					res.Reasoning = appendReasoning(res.Reasoning, result.Content)
					emit("loop_hint", mustJSON(map[string]any{"kind": "tools_required", "why": why, "rounds": ev.Rounds}))
					msgs = append(msgs, toolsRequiredMsg(ev))
					continue
				}
				// ★ 2026-12-10（GAP-20261210-18 取证）：走到这里说明"本轮零工具 + 想交答案"却没走上面的
				//   tools_required 补救。把**判定依据**打出来，下一跑就能看出是三选一里哪一条：
				//   ① toolsNudged 已为真（本程已经补过一发）② 工具面为空（len(d.Tools)==0）③ 别的。
				emit("loop_hint", mustJSON(map[string]any{"kind": "forced_answer_precheck", "why": why,
					"tools_nudged": toolsNudged, "tools_offered": len(d.Tools), "tool_calls_run": toolCallsRun,
					"traces": len(res.Traces)}))
				forcedOnce = true
				gateFired = true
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
				msgs = append(msgs, forcedAnswerHintMsgWithStats(ev))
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
		for ti, tc := range result.ToolCalls {
			// ★ 2026-12-08（Mr2109 拍板 · 优雅停 · 检查点② 工具边界）：
			//   一轮里模型可能一次发多条工具；只在轮边界检查的话，叫停要等**整轮**跑完才生效，
			//   长命令（全量测试/bwrap）期间形同无效。这里每件工具执行前都看一眼。
			if ctx.Err() != nil {
				emit("turn_aborted", mustJSON(map[string]any{"at": "tool_boundary", "round": round, "index": ti}))
				break
			}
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
			// ★ 2026-11-05（协议 · GAP-20261105-04）：本地模型（XML / 正文兜底）常常不回
			//   tool_call.id ⇒ 旧行为是「空 id 的 tool 消息」。配对闸（compress_wire.
			//   sanitizeToolPairing / bridgeToolCalls）只认**非空** id ⇒ 这种 tool 消息当场
			//   被判孤儿丢掉，模型只看到自己调了工具、拿不到结果。这里按「轮 + 序号」补一个
			//   稳定 id：**只在空时补**，已有 id 一律不动（老会话与已带 id 的调用逐字不变）。
			if tc.ID == "" {
				tc.ID = fmt.Sprintf("call_%d_%d", round, ti+1)
			}
			argsJSON := mustJSON(tc.Args)
			callKey := tc.Name + "|" + argsJSON
			roundCallKeys = append(roundCallKeys, callKey)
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
				// ★ 2026-11-29（设计稿 v0.3 §8 步 3 · 清单透传）：大只读回执换成骨架清单。
				//   位置很讲究：**必须在记账（toolCharsUsed）之前** —— 换完更短，记账也少，
				//   等于「既不占上下文、也不吃预算」，双赢。
				//   判据全在 receipt_skeleton.go：只换「整件读一个仓内源码文件且 > 8000 字符」，
				//   带 offset/limit 的（模型明确要某段）不换，抽不出骨架的（非源码件）不换。
				if execErr == nil {
					if nc, replaced := maybeSkeletonizeReceipt("", tc.Name, tc.Args, content); replaced {
						content = nc
					}
				}
			}
			// T1.3 观测（只数、不改行为）：本次调用是**成功的写类工具**吗？
			// 三条件缺一不可 —— ① 没被隐藏（被系统挡下不算干活）② 执行无错（失败不算写成功）
			// ③ 工具名在写类白名单里（闭集，见 behaviorobs.IsWriteTool；bash 不在其中 ⇒ 本信号取"写"的下界）。
			// ★ 2026-11-07：对话只有一个 `zerg` 工具，`fs write` / `dev edit`
			//   是**子命令**而不是工具名 ⇒ 旧判据（只认工具名白名单）恒不成立，
			//   实测写成功 10 次仍报「写成功 0 次」。模型自己会读这行统计，读到 0 更不敢下笔
			//   （今天多轮空转的直接诱因之一）。补一条：`zerg` 调用的子命令是写面命令 ⇒ 同样算。
			if !hidden && execErr == nil && (behaviorobs.IsWriteTool(tc.Name) || isWriteSubcommandCall(tc.Name, tc.Args)) {
				writeOK++
				// 第四路：这一发的落点解析到仓内才算落件（口径见 repo_delivery.go；解析不出 ⇒ 不猜）
				if p := writePathOf(tc.Args, repoRoot); pathInsideRepo(p, repoRoot) {
					repoWritesOK++
					repoWrites = append(repoWrites, strings.TrimPrefix(p, repoRoot+"/"))
				}
			}
			// 耗时兜底（2026-09-17 实测：部分工具 d.Exec 不回耗时 ⇒ 轨迹里 Duration 恒空、观测面拿不到「工具耗了多久」）；空则用真实墙钟补，有值（bash 自带）则尊重原值。
			if dur == "" {
				dur = time.Since(startT).Round(time.Millisecond).String()
			}
			// 重复调用提示（2026-09-17 实测：模型反复读同一文件/同一段代码 ⇒ 轮数被「找东西」吃光）
			// 只做提示、不改结果内容；第 2 次起提示，避免噪声。
			if n := seenCalls[callKey]; n > 1 && execErr == nil {
				// ★ 2026-12-13（实测空转 · 真任务5/8）：第 5 次同一条调用 ⇒ **判空转收工**。
				//   实测：outbox-fileline 的验收判据早已通过，模型仍调了 100+ 次 zerg 工具、空转 40 分钟。
				//   为什么不是砍轮次：Mr2109 定过「任务执行器不限轮」—— 有用功可以长跑；
				//   但**同一条调用重复 + 零信息增益**不是有用功。只掐这一种，不动长跑能力。
				if n >= spinDupLimit {
					log.Printf("🛑 loopcore: 空转判据命中 —— 同一条调用第 %d 次（%s）⇒ 收工", n, tc.Name)
					emit("spin_stop", mustJSON(map[string]any{"kind": "dup", "n": n, "tool": tc.Name}))
					obsBehaviorRound(d.Session, round, len(result.ToolCalls), writeOK)
					res.ExitKind = "spin"
					res.Err = fmt.Sprintf("空转：同一条调用第 %d 次（%s）⇒ 判无进展收工", n, tc.Name)
					return res
				}
				// ★ 2026-11-26（Mr2109 采纳报告建议3 · 降级为不阻断）：旧文案只喊「换一种做法」，
				//   把一次正当的复现（再跑一遍同一判据确认）也说成错。改为**带上结果指纹**：
				//   模型可直接采信/直接判定「结果没变」，不必再换路子重跑。
				sum := sha256.Sum256([]byte(content))
				content = fmt.Sprintf("【提示】本轮第 %d 次完全相同的调用 · 结果指纹 sha256=%s（与前次一致即同一读数）。\n  只是复核 ⇒ 直接采信这个读数，✗ 别为「换做法」再跑一遍；要新证据就换命令/参数/文件。这不表示收工——该落的件、该跑的验证仍须完成。\n%s",
					n, hex.EncodeToString(sum[:])[:16], content)
			}
			// ★ 2026-11-29（拆墙补门 · file_spin.go）：按**文件**计数的打转提示。
			//   与上面的 seenCalls 分工：那条管「一模一样的调用」（带 sha256 指纹），
			//   这条管「同一个文件换参数反复读」—— 后者是只读不再记账之后新露出的口子。
			//   只提示、不阻断、不改结果内容（与上面那条同性质）。
			if p, n, warn := noteFileRead(fileReads, tc.Name, tc.Args); warn && execErr == nil {
				content = fileSpinWarn(p, n) + "\n" + content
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
			toolCallsRun++
			res.Traces = append(res.Traces, Trace{Round: round, CallID: tc.ID, Name: tc.Name, Args: argsJSON, Result: content, Error: errStr(execErr), Duration: dur})
			// ★ D2/A3：结果指纹在**执行完之后**取（content 此时已就绪）
			roundFingerprints = append(roundFingerprints, ResultFingerprint(tc.Name, argsJSON, content))
			// ★ 2026-11-25（B1 治本）：事件面补 rc / exit_code / error 三个结构化字段。
			// 为什么必须补：S1「连续出错」此前只能靠「同名同参数」猜 —— 工具失败与成功在事件里长得一样，
			// 判进去就是编证据（违反"无证据不落库"）。同参数 + 同错误 = 确定卡死；同参数不同结果 = 可能在试探。
			// 数据来源已在作用域内：execErr（执行错误）、Trace.Error/ExitCode（同源结构体，kernel.go:238-241）。
			emit("tool", mustJSON(toolEventPayload(tc.Name, argsJSON, content, execErr)))
			if d.OnToolResult != nil {
				d.OnToolResult(tc, content, execErr)
			}

			// 回传（Hermes 包装 + [成功·N字] 标注）
			assistantContent := tc.RawArgs
			if assistantContent == "" {
				assistantContent = fmt.Sprintf("<tool_call>\n{\"name\": \"%s\", \"arguments\": %s}\n</tool_call>", tc.Name, argsJSON)
			}
			// 整轮累计预算：**只对「写类」工具记账**（2026-11-29 · 预算分池 · 设计稿 v0.3 §4.9）
			//
			// 病（2026-11-28 夜四路 0 写盘实录）：所有工具回执共用一个 40000 池 ⇒
			// 模型「先看骨架、再取片段」这两步就把预算吃光，**还没动手就被迫收口** ⇒ 零交付。
			// 更要命的是 clipByTurnBudget 会连**单次层造出来的「全文路径」指针**一起截掉
			//（单次层 >8000 字符已落盘并给路径，累计层又把它剪成前 1500 字符）⇒ 模型不知道全文在哪。
			// 这正是 Cline issue #13263 的同源坑（硬截断 ⇒ 读了等于没读）。
			//
			// 治：只读工具（read / code show / code find / grep …）**幂等、无副作用**，
			// 记进预算只会饿死「采集」这一步，不防任何真·空转 ⇒ **不记账**。
			// 写类工具与有副作用的子命令照旧记账（真空转的形态是「反复写不进去」，该刹）。
			// 打转另由 seenCalls 兜（见上方「重复调用提示」），那里还给 sha256 指纹，比字数更准。
			if shouldChargeTurnBudget(tc.Name, tc.Args) {
				toolCharsUsed += len([]rune(content))
				if toolCharsUsed > turnToolBudgetChars {
					content = clipByTurnBudget(content, toolCharsUsed)
				}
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
			// ★ 2026-11-09 撤回：曾在成功结果末尾追加 `[CALL <tc.ID>]` 让模型引用真 id。
			//   实测它会让 compact_10step 用例从「走摘要器」掉成「纯 mask」（每个工具结果多出的
			//   字节改变了压缩判据的 token 形状）⇒ 该特性必须与测试校准一起落地，✗ 单独上。
			//   见 GAP-20261109-02 的第二段（文案半已生效，真 id 可见性待与测试一起做）。
			toolResultContent := status + " " + toolResp
			// ★ 2026-11-05（协议 · GAP-20261105-04）：assistant 回传必须带**标准 tool_calls**
			//   `[{id, type:"function", function:{name, arguments}}]`，且 id 与紧随其后的 tool
			//   消息同值配对 —— 否则严格端点（以及本仓 compress 的配对闸）把 tool 消息当孤儿
			//   丢弃：模型只看到自己「调了工具」、永远拿不到结果（2026-10-31 实测：tool 事件
			//   result=ok、history 在涨，模型仍回 "I have not received any output"）。
			//   文本形态（assistantContent 与 <tool_response>）一字不动 ⇒ 弱模型兼容不变；
			//   无工具轮不产生任何 assistant 回传 ⇒ 该字段不会出现（老口径沿用）。
			//   一条 assistant 只挂它自己那一次调用：工具结果与引导消息（loopguard /
			//   empty_args / 重复搜索）在执行循环里交错追加，合并成「一轮一条多调用
			//   assistant」会把引导消息夹进 tool 段、后面的结果反成孤儿。
			toolCallEntry := map[string]any{
				"id":   tc.ID,
				"type": "function",
				"function": map[string]any{
					"name":      tc.Name,
					"arguments": argsJSON,
				},
			}
			assistantMsg := map[string]any{"role": "assistant", "content": assistantContent, "tool_calls": []any{toolCallEntry}}
			// ★ 2026-12-15（DeepSeek 思考模式实测）：API 要求把上一轮 assistant 的
			//   reasoning_content 原样回传；缺了会 400「The `reasoning_content` in the
			//   thinking mode must be passed back to the API」。非空才带（本地模型不受影响）。
			if result != nil && result.Reasoning != "" {
				assistantMsg["reasoning_content"] = result.Reasoning
			}
			msgs = append(msgs,
				assistantMsg,
				map[string]any{"role": "tool", "tool_call_id": tc.ID, "content": toolResultContent},
			)
			// 预算用尽 ⇒ 只催一次收口（不进 reqMsgs 之外的历史改动，后续照原样跑）
			if toolCharsUsed > turnToolBudgetChars && !turnBudgetNudged {
				turnBudgetNudged = true
				msgs = append(msgs, map[string]any{"role": "user", "content": turnBudgetNudgeMsg})
				emit("loop_hint", `{"kind":"turn_tool_budget_exhausted"}`)
			}
			// ★ W8 / 压缩·12 方案 B：**逐步落库**（默认开）。每完成一条消息即落一行、带步骤号。
			//   落库失败 ⇒ persistStep 已置 persist_failed 并报错 ⇒ 这里立刻整轮失败返回（不继续跑）。
			if !persistStep(round, "assistant", assistantContent, map[string]any{
				"round": round, "tool_calls": []any{toolCallEntry},
			}) {
				return res
			}
			if !persistStep(round, "tool", toolResultContent, map[string]any{
				"round": round, "tool_call_id": tc.ID, "tool_name": tc.Name,
			}) {
				return res
			}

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
					// 收尾轮——不带工具让它总结。
					// ★ 2026-11-12：原来传 nil，但对话模式 nil 与"有工具"无差别（工具在提示面）
					//   ⇒ 改传显式信号，api 侧据此重建无工具提示（真撤）。
					final, ferr := d.callInfer(ctx, model, sysPrompt, msgs, NoopDelta, []map[string]any{{"__no_tools__": true}})
					if ferr == nil {
						deliver(final.Content, final.Finish)
						res.Reasoning = appendReasoning(res.Reasoning, final.Reasoning)
						res.Usage.TotalTokens += final.TotalTokens
					}
					res.ExitKind = "loopguard_escalate"
					res.ExitReason = ExitReasonLine("loopguard_escalate", "同工具同参数反复命中指纹守卫 ⇒ 收尾轮已撤工具")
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
		// GAP-20261105-01：本程写成功累计（口径 = 上面那三条件，一字不改）
		writesOK += writeOK
		totalWritesOK = writesOK
		lastRoundWrote = writeOK > 0
		// C4：首轮（round==1）就有写类工具成功 ⇒ 记「没先拆解就动手」，上层据此判是否作废重派。
		if round == 1 && writeOK > 0 {
			res.FirstRoundWroteFile = true
		}
		// 【压缩·14】预压起点：**本轮所有 amend 都已落进 msgs 之后**再看用量（2026-11-05 挪位）。
		// 为什么位在这里（原在 compact() 里、即 amend 之前）：预压算的是「撞线那一轮要被摘要的
		//   那一段」，取位错了连「同一份 msgs」都拿不到 ⇒ 必不中。
		//   ★ 但取位只是必要条件，不是充分条件：2026-11-05 同一节奏实测 原位 4/120=3% → 新位 4/120=3%，
		//     抬不上去的根因是「段边界随每次追加移动」（撞线 60 次里段变 56 次），属键口径（压缩·15），
		//     不是取位能修的；夹具那个 120/120 是「预压与撞线同 msgs」的上限对照（零提前量）。
		// 为什么不跟真压共用 shouldCompact 那道闸：条数闸（compactMinMsgs=30）在小消息节奏下先于
		//   token 线触发 ⇒ 借它判预压时预压带 [0.9B,B) 永远走不到（预压一次都不起）。
		//   条数闸只回答「要不要真压」；预压只回答「用量进没进预压带」（判据见 compactPrewarmEligible）。
		// 幂等：单飞闸 / min gap / 新鲜缓存都在 maybePrewarmCompaction 里，多调一次不会多烧摘要。
		maybePrewarmCompaction(ctx, cfg, model, d, msgs)
		// ★ 无进展判据（2026-11-04 Mr2109 拍）：轮次已不设上限 ⇒ 判断标准是「还在不在推进」。
		//   本轮没有新事实（工具调用全是此前出现过的同工具同参数）且没写成功 ⇒ 记一轮空转；
		//   连续 NoProgressRoundLimit 轮 ⇒ 收尾（带明确理由），而不是空转到天亮。
		stalled, idleRounds := pg.ObserveRound(roundCallKeys, roundFingerprints, writeOK)
		lastIdleRounds = idleRounds // 只留证据；判定仍由下一句 stalled 决定（判据本身一字未改）
		// ★ GAP-20261209-12：正文空转（无工具+无写盘+长文+轮间高度相似）也判停滞 ——
		//   上面那条闸对「纯文本轮」天然不响（keys 空 ⇒ idle 不增），这道补上那一格。
		if textIdle.Observe(result.Content, len(result.ToolCalls), writeOK) {
			stalled = true
			emit("loop_hint", mustJSON(map[string]any{"kind": "text_idle", "streak": textIdle.streak}))
		}
		if stalled {
			emit("loop_hint", mustJSON(map[string]any{"kind": "no_progress", "idle_rounds": idleRounds}))
			msgs = append(msgs, map[string]any{"role": "user", "content": NoProgressHint})
			// ★ 2026-11-12：原来传 nil（"不给工具"）在对话模式**无差别**（工具在系统提示面）⇒ 改传显式信号
			final, ferr := d.callInfer(ctx, model, sysPrompt, msgs, NoopDelta, []map[string]any{{"__no_tools__": true}})
			if ferr == nil {
				deliver(final.Content, final.Finish)
				res.Reasoning = appendReasoning(res.Reasoning, final.Reasoning)
				res.Usage.TotalTokens += final.TotalTokens
			}
			res.ExitKind = "no_progress"
			res.ExitReason = ExitReasonLine("no_progress", fmt.Sprintf("连续 %d 轮无新事实 · 收尾轮已撤工具", idleRounds))
			// T1.3 观测：本轮执行过工具 ⇒ 照常上报（与其它提前收尾同一口径）
			obsBehaviorRound(d.Session, round, len(result.ToolCalls), writeOK)
			return res
		}
		// T1.3 观测：本轮工具全部执行完 ⇒ 上报轮级行为信号（本轮几次调用 + 其中几次写成功）。
		// 这是**每轮**都要落的一条：它让"跑到第几轮了、到目前为都没写过东西"在观测面直接可读。
		if writeOK == 0 {
			noWriteRounds++
		} else {
			noWriteRounds = 0
			// ★ 首写轮次埋点（2026-12-14）：判断「软引导」有没有把"第一次动手"提前。
			//   判据：中位数从 >20 降到 <8 才算有效（一周数据）。
			if firstWriteRound == 0 {
				firstWriteRound = round
				emit("first_write", mustJSON(map[string]any{"round": round, "calls": toolCallsRun}))
			}
		}
		// ★ 软引导（先逼它出落点再落盘）—— 每任务只注入一次，位置在硬闸之前
		if !d.ReadOnly && writeOK == 0 && noWriteRounds >= 6 && toolCallsRun >= 12 && !softNudged {
			softNudged = true
			emit("read_only_nudge", mustJSON(map[string]any{"rounds": noWriteRounds, "calls": toolCallsRun}))
			msgs = append(msgs, map[string]any{"role": "user", "content": ReadOnlyNudge})
			log.Printf("💡 loopcore: 只读 %d 轮 / %d 次调用、零写盘 ⇒ 注入落盘引导", noWriteRounds, toolCallsRun)
		}
		if !d.ReadOnly && noWriteRounds >= 12 && toolCallsRun >= 24 && !hardNudged {
			// ★ 2026-12-14（GAP-20261214-03 实测）：硬闸直接杀会**误杀正当的只读任务**。
			//   codeA 按"只读"要求读源码到第 18 轮被判死，产出全丢 —— 读型任务天然不写盘，
			//   写盘次数不是"有没有干活"的可靠判据。
			//   改成两段：先**强制收口一次**（要求它现在就用已读到的证据给结论），
			//   再给宽限；仍不产出才判死。这样长只读调研不会被半路掐断。
			hardNudged = true
			emit("read_only_hard_nudge", mustJSON(map[string]any{"rounds": noWriteRounds, "calls": toolCallsRun}))
			msgs = append(msgs, map[string]any{"role": "user", "content": ReadOnlyForceClose})
			log.Printf("🛑 loopcore: 只读 %d 轮 / %d 次调用 ⇒ 注入**强制收口**（不再直接判死）", noWriteRounds, toolCallsRun)
		}
		if !d.ReadOnly && noWriteRounds >= 16 && toolCallsRun >= 32 && hardNudged {
			log.Printf("🛑 loopcore: 只读不收口 —— 连续 %d 轮零写盘（工具调用 %d 次）⇒ 收工", noWriteRounds, toolCallsRun)
			emit("spin_stop", mustJSON(map[string]any{"kind": "no_write", "rounds": noWriteRounds, "calls": toolCallsRun}))
			res.ExitKind = "spin"
			res.Err = fmt.Sprintf("空转：连续 %d 轮零写盘（%d 次调用）⇒ 判只读不收口，收工", noWriteRounds, toolCallsRun)
			return res
		}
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

		// ★ 2026-12-09（两态判据实测抓出）：残片格式反馈同样**只服务一发** ——
		//   成功一轮后必须剥净，否则下一轮模型会再看到「你上次格式坏了」，等于把已修的错当成仍在错。
		msgs, _ = DropOrphanToolCloseHints(msgs)

		// ── GAP-20261017-13（P0）：末轮带了工具调用 ⇒ **不能就此收工**，必须再给一次「只说结论」的机会 ──
		// 症状（实测两次）：末轮 content 带 tool call ⇒ 工具执行完循环就到头了 ⇒ 模型**再无轮次**写结论，
		// 调用方拿到的只有「工具跑了」，没有「结论是什么」。
		// 本闸只补**一轮**、且补的那一轮**只许文本**：
		//   · 工具结果已在上面的既有路径里作为 tool 消息追加（不重复执行、不改结果）；
		//   · 再补一条 user 提示（逐字见 ForcedTextOnlyHint）说明「结果已附上、直接给结论」；
		//   · 补轮传 nil 工具（模型**结构上**无法再调工具），且与 GAP-12 共用 forcedOnce（只补一次，绝不死循环）。
		// 终局口径不变：轮次预算确实用尽了 ⇒ 仍记 max_rounds（补轮吃的就是最后一轮预算，不虚报 natural）。
		// ★ 探针（2026-11-04）：查 max_rounds 到底怎么触发的（只打日志，不改行为）。
		log.Printf("[roundprobe] round=%d lastRound=%d maxRounds=%d startRound=%d toolcalls=%d", round, lastRound, maxRounds, startRound, len(result.ToolCalls))
		if round >= lastRound && len(result.ToolCalls) > 0 && !forcedOnce && ctx.Err() == nil {
			forcedOnce = true // 与 GAP-12 的补轮共用同一事实位：两者相加最多补一轮
			res.ExitKind = "max_rounds"
			// ★ Mr2109 2026-11-12（两路意见后修订）：收尾补轮是**唯一真正"撤工具就终止"的出口**，
			//   它必须同批把真因交给模型 —— 否则模型只能从"手没了"推原因（实测三次编出"正文闸收回工具"）。
			res.ExitReason = ExitReasonLine("max_rounds", fmt.Sprintf("round %d/%d · 收尾补轮只许文本", round, lastRound))
			carry := result.Content // 本轮正文（过程）——补轮空产出时退回它，绝不比补之前更少
			emit("loop_hint", mustJSON(map[string]any{"kind": "forced_text_only"}))
			// 提示只加给**这一次请求的副本**，不写进可续跑的会话历史：max_rounds 是可续跑终局，
			// 真被续跑时「不要再调工具」若留在历史里会毒化下一程（它那时正需要工具）。
			closing := append([]map[string]any(nil), msgs...)
			// ★ 同批发：撤工具的理由 + 未完成项要求（模型看得见 ⇒ 不必猜）
			closing = append(closing, map[string]any{"role": "user", "content": ForcedTextOnlyHint + "\n" + res.ExitReason +
				"\n【必须】若仍有未完成事项，逐条列出（哪一步、卡在哪）；✗ 解释自己为什么被停 —— 停止原因以上面那行为准。"})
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
				res.Content = AppendTerminalNote(forcedTextOnlyContentWithReasoning(final.Content, carry, final.Reasoning), ForcedTextOnlyNote())
			}
			break
		}
	}
	if budgetExhausted {
		// ── GAP-20261128-04：闸触发 ⇒ 不开新轮，但**补一次收尾推理**让人拿到完整交付 ──
		// 与 max_rounds 收尾轮（run.go:1169）同构，**两处关键差异**：
		//   ① 提示语用 ForcedAnswerHint（保留工具能力），不是 ForcedTextOnlyHint ——
		//      2026-11-25 Mr2109 已否决「一刀切禁工具」（实测后果：连续两路 0 写盘）；
		//   ② 提示语带 EvidenceStats（内核口径台账：轮数/工具数/写成功数/token/耗时），
		//      让「已完成什么」有可核的数字垫底，而不是全靠模型自述。
		carry := res.Content // 本轮正文（可能为空）—— 补轮空产出时退回它，绝不比补之前更少
		ev := runEvidence(lastRoundSeen, startRound, len(res.Traces), writesOK,
			tokensOut, int(time.Since(loopStart).Seconds()), tokSeen)
		emit("loop_hint", mustJSON(map[string]any{"kind": "forced_text_only"}))
		closing := append([]map[string]any(nil), msgs...)
		hint := forcedAnswerHintMsgWithStats(ev)
		hint["content"] = hint["content"].(string) + "\n" + res.ExitReason +
			"\n【必须】逐条列出：① 已完成什么 ② 还差什么（哪一步、卡在哪）。✗ 解释自己为什么被停 —— 停止原因以上面那行为准。"
		closing = append(closing, hint)

		if final, ferr := d.callInfer(ctx, model, sysPrompt, closing, NoopDelta, nil); ferr != nil {
			// 收尾轮失败 ⇒ 至少不丢已有正文（不静默吞）
			res.Content = AppendTerminalNote(carry, "（收尾轮调用失败："+ferr.Error()+" · "+budgetReason+"）")
		} else {
			res.Usage.TotalTokens += final.TotalTokens
			res.Reasoning = appendReasoning(res.Reasoning, final.Reasoning)
			deliver(final.Content, final.Finish)
			if len(final.ToolCalls) > 0 {
				// 收尾轮仍请求工具 ⇒ 不执行、不再补（否则死循环）⇒ 退回已有正文并标因
				res.Content = AppendTerminalNote(forcedTextOnlyContentWithReasoning(final.Content, carry, final.Reasoning), ForcedTextOnlyNote())
			} else {
				res.Content = final.Content
			}
		}
	}
	if res.ExitKind == "" {
		// ★ GAP-20261104-02（2026-11-04）：兜底**不许**一律写 max_rounds。
		// 为什么：墙钟到点、ctx 被取消、上游超时、以及其它提前 break 都会走到这里；
		// 一律记 max_rounds ⇒ 把「超时」报成「轮次用尽」，排查被带偏（实测 chat_obs 里
		// rounds=1 / tools=0 的会话也被记成 max_rounds）。
		// 口径：**先看证据、后给结论**；判不出具体终局 ⇒ 走 loopExitUnknown（unknown +
		// 最后一条工具错误 / 终止器最后一句反馈），绝不冒充 max_rounds。
		res.ExitKind, res.ExitReason = resolveExitKind(exitEvidence{
			ctxErr:        ctx.Err(),
			lastErr:       lastInferErr,
			wallClock:     cfg.WallClock,
			elapsed:       time.Since(loopStart),
			lastRound:     lastRound,
			lastRoundSeen: lastRoundSeen,
			idleRounds:    lastIdleRounds,
			idleLimit:     NoProgressRoundLimit,
			lastToolErr:   lastToolError(res.Traces),
			termReason:    lastTermMsg,
		})
		log.Printf("[exit-resolve] 兜底回填 exit_kind=%s（%s）", res.ExitKind, res.ExitReason)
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
		if res.ExitReason != "" {
			// 兜底回填时把「凭什么这么判」一并写清（unknown 时就是「为何判不出」）。
			detail += "（" + res.ExitReason + "）"
		}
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

// isTransient —— 判定「可重试的瞬时故障」。
//
// ★ 2026-12-07（T4）：原只认 "500"/"502" ⇒ 429/503/超时这类**最典型的瞬时故障反而被判永久失败**，
// 等于把该重试的当死信。这里扩到：5xx 常见码 + 429 + 超时/连接类文案（大小写不敏感）。
// ⚠ 边界：用子串匹配 "500" 会命中 "1500ms" 这类数字串 —— 保持与旧实现同风格（旧实现也是子串），
//
//	若要更严，后续改成解析 HTTP 状态码 / 错误类型断言（不在本片范围）。
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	e := strings.ToLower(err.Error())
	for _, mark := range []string{
		"500", "502", "503", "504", "429",
		"timeout", "deadline exceeded", "connection reset", "connection refused",
		"unexpected eof", "broken pipe", "超时",
	} {
		if strings.Contains(e, mark) {
			return true
		}
	}
	return false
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

// exitEvidence — 收尾时**能拿到的全部事实**。这里只装证据、不装结论（判定全部在 resolveExitKind）。
type exitEvidence struct {
	ctxErr        error         // 运行 ctx 的结束原因（nil = 未结束）
	lastErr       error         // 最近一次推理错误（nil = 没有推理失败）
	wallClock     time.Duration // 墙钟预算（0 = 未设）
	elapsed       time.Duration // 本次运行已耗时
	lastRound     int           // 预算末轮（无上限时为 MaxInt）
	lastRoundSeen int           // 实际跑到第几轮
	idleRounds    int           // 进度门最近一次观察到的连续空转轮数
	idleLimit     int           // 判停滞的空转阈值
	lastToolErr   string        // 最后一条工具执行错误（"工具名: 原文"；空 = 一路没有工具失败）
	termReason    string        // 终止器最后一句反馈（空 = 没有终止器或它没给话）
}

// lastToolError — 轨迹里**最近一条**工具错误（"工具名: 原文"；没有则空）。
// 为什么取「最近」而不是「全部」：兜底归因要找的是「停下之前最后一次硬失败」，
// 一串历史错误会把真因埋掉（早期的一次参数错与导致收工的那次无关）。
func lastToolError(traces []Trace) string {
	for i := len(traces) - 1; i >= 0; i-- {
		if e := strings.TrimSpace(traces[i].Error); e != "" {
			return traces[i].Name + ": " + e
		}
	}
	return ""
}

// loopExitUnknown — exit_kind 兜底判不出具体终局时的归因（GAP-20261104-02）。
//
// 纪律：**不许**拿 max_rounds 顶（轮次没用尽就不是它）；值取 unknown（= 当前口径，
// checkpoint.Resumable 按「没给终答、可续跑」处理；旧值 unknown_exit 同义、仍可读）。
// 但「unknown」本身不能是终点：必须把手上最后一条硬证据写进原因 ——
//
//	· 最后一条工具错误（模型/工具面为什么停）
//	· 终止器最后一句反馈（谁把它留在了循环里）
//
// 两者都没有也要**明说「无」**：这样「判不出」与「懒得判」在观测面可区分。
func loopExitUnknown(ev exitEvidence) (kind, reason string) {
	var b strings.Builder
	fmt.Fprintf(&b, "判不出具体终局：第 %d/%d 轮提前结束，且 ctx 未结束、无推理错误、无空转记录", ev.lastRoundSeen, ev.lastRound)
	if s := strings.TrimSpace(ev.lastToolErr); s != "" {
		b.WriteString("；最后一条工具错误：" + truncateStr(s, 300))
	} else {
		b.WriteString("；最后一条工具错误：无")
	}
	if s := strings.TrimSpace(ev.termReason); s != "" {
		b.WriteString("；终止器最后一句反馈：" + truncateStr(s, 200))
	} else {
		b.WriteString("；终止器最后一句反馈：无")
	}
	return "unknown", b.String()
}

// resolveExitKind — ExitKind 为空（= 未定）时**按证据**回填终局；真判不出就 unknown + 理由。
//
// 顺序即优先级：越靠前越具体、越能解释「为什么提前结束」。
// 纪律：任何一支都不得默认成 max_rounds —— max_rounds 只在**轮次确实用尽**时成立。
// exitKinder —— 「错误自带终局名」的最小接口（quota.HitError 实现它）。
type exitKinder interface{ ExitKind() string }

func exitKindOf(err error) string {
	var k exitKinder
	if errors.As(err, &k) {
		if v := strings.TrimSpace(k.ExitKind()); v != "" {
			return v
		}
	}
	return ""
}

func resolveExitKind(ev exitEvidence) (kind, reason string) {
	switch {
	case ev.lastErr != nil && exitKindOf(ev.lastErr) != "":
		// ★ 2026-12-09：错误自己知道终局（如额度撞线 quota_exceeded）⇒ 认它，
		//   不再往下猜。用**接口嗅探**而非具体类型，避免 loopcore 反向依赖业务包。
		return exitKindOf(ev.lastErr), "闸门拦下：" + ev.lastErr.Error()
	case ev.lastErr != nil && isUpstreamTimeoutErr(ev.lastErr):
		// 上游模型调用超时（含网关 504 / Client.Timeout）⇒ 既不是墙钟，也不是轮次。
		return "upstream_timeout", "上游推理超时：" + ev.lastErr.Error()
	case ev.wallClock > 0 && ev.elapsed >= ev.wallClock:
		return "wall_clock", "墙钟预算 " + ev.wallClock.String() + " 已用尽（实耗 " + ev.elapsed.Round(time.Millisecond).String() + "）"
	case ev.ctxErr == context.DeadlineExceeded:
		return "wall_clock", "运行 ctx 已截止：调用方给的运行期限到了"
	case ev.ctxErr == context.Canceled:
		return "stream_broken", "运行 ctx 被取消：调用方中止了本次运行"
	case ev.idleLimit > 0 && ev.idleRounds >= ev.idleLimit:
		return "no_progress", fmt.Sprintf("连续 %d 轮无新事实（阈值 %d）", ev.idleRounds, ev.idleLimit)
	case ev.lastRound > 0 && ev.lastRoundSeen >= ev.lastRound:
		return "max_rounds", fmt.Sprintf("轮次确实用尽：跑到第 %d/%d 轮", ev.lastRoundSeen, ev.lastRound)
	default:
		return loopExitUnknown(ev)
	}
}

// isUpstreamTimeoutErr — 上游超时（**不是**本层的 round_timeout，也不是墙钟）。
// 上游超时常以网关文本回来，isTimeout() 只认 "context deadline" / "超时"，认不出下面这些形态
// （实测 `upstream_timeout: … Client.Timeout exceeded while awaiting headers` 就被漏判）。
// loopPersistEnabled — 逐条落库开关（压缩·12 方案 B）。
// **默认开**（未设 / 空 / 任何真值都没关系）；只有显式 off/0/false/no 才退回**整轮批量**口径，
// 此时内核一行都不落，轨迹与接线前逐字节一致。
func loopPersistEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_LOOP_PERSIST"))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

func isUpstreamTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	e := strings.ToLower(err.Error())
	return strings.Contains(e, "upstream_timeout") ||
		strings.Contains(e, "client.timeout exceeded") ||
		strings.Contains(e, "i/o timeout") ||
		strings.Contains(e, "tls handshake timeout") ||
		strings.Contains(e, "gateway timeout")
}

// toolEventPayload —— `tool` 事件的结构化载荷（2026-11-25 · B1 治本）。
//
// 为什么单独抽出来：S1「连续出错」此前只能靠「同名同参数」猜（工具成功与失败在事件里长得一样），
// 补了 rc / error / exit_code 之后才能区分「同参数 + 同错误 = 确定卡死」与「同参数但结果不同 = 在试探」。
// 抽成纯函数是为了有判据（事件面字段一旦丢，detector 就退回猜）。
func toolEventPayload(name, argsJSON, content string, execErr error) map[string]any {
	rc := 0
	exitCode := 0 // exec 层未捕获真实退码时恒 0（与 Trace.ExitCode 注释同口径）
	if execErr != nil {
		rc = 1
		exitCode = -1 // -1 = 未知，绝不与「成功(0)」混同
	}
	return map[string]any{
		"name":      name,
		"args":      argsJSON,
		"result":    truncateStr(content, 300),
		"rc":        rc,
		"error":     errStr(execErr),
		"exit_code": exitCode,
	}
}

// ── 整轮工具回执预算（2026-11-27 · 对话空转治本）────────────────────────────
//
// 病（实测 chat_20261127_023413_ef21eb）：一路跑 33 轮、transcript 166KB、单次回执 ~9.5K 字符，
// 上下文与输出额度一起被采集吃光 ⇒ 模型只剩思辨自语、finish=length、零交付。
// 单次限额（chat 侧 8000 字符 + 落盘）管不住**累计**，所以在循环层加一道整轮刹车：
//
//	· 累计 ≤ turnToolBudgetChars ⇒ 原样透传（行为不变）
//	· 超过 ⇒ 本条回执只留前 turnToolHardClipChars，并附一行「已用 X/Y」
//	· 首次超过 ⇒ 追加一条收口提示（只一次，不刷屏）
//
// 为什么是 40K：实测一路 33 轮 × 9.5K ≈ 313K；40K ≈ 4~5 条满额回执，够做完一个小任务。
const (
	// truncRetryMinText —— 截断后正文短于此（字符数）就仍算「没交东西」⇒ 补一发收尾。
	truncRetryMinText = 200

	turnToolBudgetChars   = 40000
	turnToolHardClipChars = 1500
	turnBudgetNudgeMsg    = "（整轮工具回执预算已用尽：后续回执只给片段。**现在必须收口** —— 用已有证据给最终结论，≤15 行；读不到的就写「未取证」，✗ 不要再采集。）"
)

// clipByTurnBudget —— 把超额回执压成片段（保留头部，点名已用多少）。
func clipByTurnBudget(s string, used int) string {
	r := []rune(s)
	head := r
	if len(r) > turnToolHardClipChars {
		head = r[:turnToolHardClipChars]
	}
	return fmt.Sprintf("【⚠ 整轮工具回执已用 %d / %d 字符：本次只给前 %d 字符】\n%s\n…（其余略）",
		used, turnToolBudgetChars, len(head), string(head))
}

// effectiveExpect —— 任务类型声明取值：Deps 显式给优先；否则读环境变量 `ZERG_EXPECT`
// （本轮先用环境变量接线，最小可验证；后续由任务书字段直接注入）。
func effectiveExpect(d Deps) string {
	if v := strings.TrimSpace(d.Expect); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("ZERG_EXPECT"))
}
