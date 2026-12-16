// chat_refine_wire.go — 「回顾」的**接线面**：把计数触发点挂到用户消息落库路径上。
//
// 分工（改本件前先读）：
//   - chat_refine.go 管判定/单飞/记录（纯逻辑，不改）；chat_refine_prompt.go 管提示词；
//   - **本件只做「什么时候起一个后台回顾」**：真正的执行体（调模型、写记忆/技能）由接线侧
//     通过 SetRefineRunner 注入。没注入 runner 时写一行 skipped_reason=no_runner 并释放单飞，
//     绝不静默占位（占位不放 = 该会话从此不再回顾，是最难发现的失效）。
//
// 三条硬约束：
//  1. **不阻塞调用方**：AddMessage 是热路径。调用方只做「一次 COUNT + 一次抢单飞」，
//     正文拼装与 runner 执行都在 goroutine 里。AddMessage 本身是单条 Exec（无显式事务），
//     钩子放在落库成功之后 ⇒ 不会在事务内起 goroutine。
//  2. **panic 不出 goroutine**：Go 里子 goroutine panic 会带走整个进程。runner、正文拼装、
//     记录写入全部包在 recover 里；panic 也落一行 skipped_reason=panic（退出码/日志之外还有取证）。
//  3. **口径只看 user 轮**：轮数 = 本会话 messages 里 role='user' 且**非**压缩摘要行的条数。
//     摘要消息的角色也是 user（llama-server 要求 system 唯一在开头），不排除就会把摘要当人话，
//     让计数虚高、提前触发。
package chat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// refineRunTimeout — 单次回顾的硬上限。
// 为什么需要：runner 由接线侧提供，若它卡在模型/网络调用上，goroutine 会永久占着单飞条
// （TryBeginRefine 的 30 分钟失效只是兜底，不该当常规路径）。定时取消让执行体能自己收尾。
const refineRunTimeout = 10 * time.Minute

// refineTranscriptMaxBytes — 交给回顾的正文上限（取**尾部**：越近的对话越相关）。
// 回顾读整段没错，但把 50MB 工具输出塞给模型既跑不动也跑不出质量；截断处显式标注。
const refineTranscriptMaxBytes = 256 << 10

// refineMsgMaxRunes — 单条消息上限（工具输出常是几十万字符的一行，必须逐条兜住）。
const refineMsgMaxRunes = 4000

// RefineRunner — 回顾执行体：读会话、判断取舍、产出记忆/技能（**不**由本件实现）。
// 返回的 RefineRun 会被补上缺省字段后落 chat_obs.jsonl；error 只用于观测（写 skipped_reason=error），
// 不重试、不回滚、不 panic。
type RefineRunner func(ctx context.Context, sessionID string, transcript string) (RefineRun, error)

var (
	refineRunnerMu sync.RWMutex
	refineRunner   RefineRunner
)

// SetRefineRunner — 接线侧注入执行体（传 nil = 摘掉，恢复「只记录不执行」）。
// 用锁而不是裸变量：接线发生在启动期、测试发生在并发场景，读写都必须 race-free。
func SetRefineRunner(fn RefineRunner) {
	refineRunnerMu.Lock()
	refineRunner = fn
	refineRunnerMu.Unlock()
}

// currentRefineRunner — 取当前执行体快照（goroutine 里用快照，避免执行期间被换掉）。
//
// ★ 2026-11-07（记忆与技能批次 · T6 接线）：未显式注入时按环境变量自举一次
//
//	（见 chat_refine_boot.go；三枚环境变量不全 ⇒ 仍返回 nil ⇒ 走 skipped_reason=no_runner）。
//	自举结果不写回全局变量 —— 保持「谁注入谁负责」，也让测试的假 runner 永不被环境变量顶掉。
func currentRefineRunner() RefineRunner {
	refineRunnerMu.RLock()
	fn := refineRunner
	refineRunnerMu.RUnlock()
	if fn != nil {
		return fn
	}
	return refineRunnerFromEnv()
}

// MaybeTriggerRefine — 计数触发点（可注入 runner、单飞、不阻塞、panic 兜底）。
//
// 返回是否真的起了后台回顾（便于测试与接线侧观测；调用方可以按语句调用忽略它）。
//   - ShouldRefine(userTurns) 为假 ⇒ 立即返回 false（9/11/19 这类轮次连 COUNT 之外的开销都没有）；
//   - 同会话已有回顾在跑 ⇒ 记一行 skipped_reason=in_flight 后返回 false（**不排队**：回顾读整段，少跑一次不丢事实）；
//   - transcript 为空 ⇒ 由 maybeTriggerRefine 的惰性函数在**后台**拼装（本函数只是把现有正文包成闭包）。
func MaybeTriggerRefine(ctx context.Context, sessionID string, userTurns int, transcript string) bool {
	return maybeTriggerRefine(ctx, sessionID, userTurns, func() string { return transcript })
}

// maybeTriggerRefine — 触发点的内部形态：正文按需拼装（闭包只在后台 goroutine 里被调用一次）。
// buildTranscript 为 nil 时视为空正文（执行体自己决定怎么对待）。
func maybeTriggerRefine(ctx context.Context, sessionID string, userTurns int, buildTranscript func() string) bool {
	if !ShouldRefine(userTurns) {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}

	release, ok := TryBeginRefine(sessionID)
	if !ok {
		// 同会话已在跑：留一行证据（否则「为什么这次没回顾」只能靠猜）。
		// 直接写而同 goroutine：一行 append 是常数开销，且这里没有可复用的后台任务。
		_ = AppendRefineRun(sessionID, RefineRun{
			RunID:         newRefineRunID(),
			Trigger:       refineTrigger(userTurns),
			SkippedReason: "in_flight",
		})
		return false
	}

	go func() {
		// release 必须最后执行（也必须在 panic 后执行）：占位不放 = 该会话永久失效。
		defer release()

		run := RefineRun{
			RunID:   newRefineRunID(),
			At:      time.Now().Format(time.RFC3339),
			Trigger: refineTrigger(userTurns),
		}
		// panic 兜底：runner/拼正文/写记录任一处炸了，都不能把进程带走，也不能只留一个空占位。
		defer func() {
			if r := recover(); r != nil {
				log.Printf("⚠️ chat_refine: 会话 %s 的回顾 panic（已兜底，不影响调用方）：%v", sessionID, r)
				run.WroteMemory = false
				run.WroteSkill = false
				run.SkippedReason = "panic"
				_ = AppendRefineRun(sessionID, run)
			}
		}()

		runner := currentRefineRunner()
		if runner == nil {
			// 没有执行体：明确留证并释放单飞（✗ 什么都不写——那会让「没接线」看起来像「回顾过」）。
			run.SkippedReason = "no_runner"
			_ = AppendRefineRun(sessionID, run)
			return
		}

		var transcript string
		if buildTranscript != nil {
			transcript = buildTranscript()
		}

		// 不继承调用方的取消（HTTP 请求结束不代表回顾该停），但保留其值，并加自己的硬上限。
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refineRunTimeout)
		defer cancel()

		got, err := runner(rctx, sessionID, transcript)
		if err != nil {
			log.Printf("⚠️ chat_refine: 会话 %s 的回顾执行失败：%v", sessionID, err)
			run.SkippedReason = "error"
			_ = AppendRefineRun(sessionID, run)
			return
		}
		// 执行体返回的字段优先；缺省字段用触发点补（至少保证 run_id/at/trigger 三者可对账）。
		if strings.TrimSpace(got.RunID) != "" {
			run.RunID = got.RunID
		}
		if strings.TrimSpace(got.At) != "" {
			run.At = got.At
		}
		if strings.TrimSpace(got.Trigger) != "" {
			run.Trigger = got.Trigger
		}
		run.TokensIn = got.TokensIn
		run.TokensOut = got.TokensOut
		run.WroteMemory = got.WroteMemory
		run.WroteSkill = got.WroteSkill
		run.SkippedReason = got.SkippedReason
		_ = AppendRefineRun(sessionID, run)
	}()
	return true
}

// refineTrigger — 触发原因串（与既有记录口径一致：user_turns:<n>）。
func refineTrigger(userTurns int) string { return fmt.Sprintf("user_turns:%d", userTurns) }

// newRefineRunID — run_id：时间前缀（可读、可按天筛）+ 8 字节随机（并发不撞）。
func newRefineRunID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand 在 macOS/Linux 上失败等于系统级故障；退回纳秒计数保证仍可对账。
		return fmt.Sprintf("run-%d", time.Now().UnixNano())
	}
	return "run-" + time.Now().Format("20060102T150405") + "-" + hex.EncodeToString(b[:])
}

// maybeRefineAfterUserTurn — 用户消息**落库成功后**的钩子（AddMessage 调用，唯一调用点）。
//
// 口径（计数与正文都按此口径，改一处必须改两处）：
//   - 轮数 = 本会话 messages 里 role='user' 且 content 不以「【历史摘要】」开头的条数
//     —— 摘要行角色也是 user，算进去会让计数虚高、提前触发；
//   - 正文 = 该会话 messages 全量（含 tool 行，工具结果是事实），单条与整体都有上限，取**尾部**。
//
// 本函数自带 recover：钩子炸了绝不能影响「消息已经写进库」这件事的返回值。
func (s *ChatStore) maybeRefineAfterUserTurn(m *Message) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("⚠️ chat_refine: 触发点异常（已忽略，不影响落库）：%v", r)
		}
	}()
	if s == nil || s.db == nil || m == nil {
		return
	}
	if strings.HasPrefix(m.Content, summaryMarker) {
		return // 压缩摘要不是人的一轮
	}

	n, err := s.countUserTurns(m.SessionID)
	if err != nil || !ShouldRefine(n) {
		return
	}

	sessionID := m.SessionID
	maybeTriggerRefine(context.Background(), sessionID, n, func() string {
		return s.refineTranscript(sessionID)
	})
}

// countUserTurns — 库内真实 user 轮数（口径见 maybeRefineAfterUserTurn）。
func (s *ChatStore) countUserTurns(sessionID string) (int, error) {
	if strings.TrimSpace(sessionID) == "" {
		return 0, nil
	}
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM messages
		  WHERE session_id = ? AND role = 'user' AND content NOT LIKE '【历史摘要】%'`,
		sessionID,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("chat: 数 user 轮失败: %w", err)
	}
	return n, nil
}

// refineTranscript — 拼回顾正文（只在后台 goroutine 里被调用）。
//
// 为什么读全量而不读 active：回顾的价值在「整段对话里反复出现的东西」，压缩掉的段落同样是事实；
// 上下文预算的问题由上限（单条 4k rune / 整体 256KB，取尾部）解决，不靠丢历史。
// 读库失败 ⇒ 返回空串（执行体会看到空正文，这一行仍会落记录，不会静默消失）。
func (s *ChatStore) refineTranscript(sessionID string) string {
	msgs, err := s.ListMessages(sessionID)
	if err != nil {
		log.Printf("⚠️ chat_refine: 会话 %s 拼正文失败（按空正文继续）：%v", sessionID, err)
		return ""
	}
	var b strings.Builder
	for _, m := range msgs {
		if m == nil || strings.TrimSpace(m.Content) == "" {
			continue
		}
		role := m.Role
		if m.ToolName != "" {
			role = m.Role + "(" + m.ToolName + ")"
		}
		b.WriteString(role)
		b.WriteString(": ")
		b.WriteString(truncateRunes(m.Content, refineMsgMaxRunes))
		b.WriteString("\n")
	}
	out := b.String()
	if len(out) > refineTranscriptMaxBytes {
		out = "…（前文已截断，仅保留最近 " + fmt.Sprintf("%dKB", refineTranscriptMaxBytes>>10) + "）\n" +
			tailBytesAtRuneBoundary(out, refineTranscriptMaxBytes)
	}
	return out
}

// truncateRunes — 按 rune 截断（不切碎中文/emoji），超限时显式标注省了多少字符。
func truncateRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + fmt.Sprintf("…（已截断 %d 字符）", len(r)-max)
}

// tailBytesAtRuneBoundary — 取尾部 n 字节，并退到 UTF-8 字符边界（避免尾部出现半个字符）。
func tailBytesAtRuneBoundary(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	cut := len(s) - n
	for cut < len(s) && (s[cut]&0xC0) == 0x80 { // 跳过续字节 10xxxxxx
		cut++
	}
	return s[cut:]
}
