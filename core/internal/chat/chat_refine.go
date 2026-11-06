// chat_refine.go — 「回顾」子系统的**纯逻辑**（触发判定 · 单飞防重入 · 运行记录）。
//
// 形态照 Hermes：计数触发 → 后台 fork → 空闲时跑 → 写两种产物（记忆 / 技能）。
// 本文件**只做判定与记录**，不接主循环、不调模型、不写记忆库（接线在另一路）。
//
// 三条口径（改本件前先读）：
//  1. **触发只看 user 轮数**：每 `UserTurnsPerRefine` 个 user 轮触发一次，用取模而不是
//     「距上次触发 ≥10」——后者在计数跳变（补写/重放）时会连发。被跳过的那次**不补**：
//     回顾读的是整段对话，少跑一次不丢事实；补跑反而会在空闲窗口里排队。
//  2. **记录是观测面，不是账本**：追加失败只返回错误（调用方按 best-effort 处置），
//     绝不回滚回顾已写下的记忆/技能，也绝不 panic。
//  3. **同一会话同时只跑一个**：单飞键 = 会话 ID。带 started_at 超时接管，理由见
//     `refineFlightStaleAfter` —— 内存表不能因为一次崩溃就永久封死该会话。
//
// 落点：`statepath.Dir()/chat_obs.jsonl`（与既有观测流**同一个文件**，kind=refine 区分）。
package chat

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	// UserTurnsPerRefine — 每多少个 **user** 轮触发一次回顾（assistant/工具轮不计）。
	UserTurnsPerRefine = 10

	// refineKind / refineEventRun — 观测流里的分类与事件名（与 kind=turn/compact/tool 并列）。
	refineKind     = "refine"
	refineEventRun = "refine_run"

	// refineFlightStaleAfter — 单飞条的失效时长。
	// 为什么需要：回顾跑在内存表里，进程不重启但某次回顾卡死/漏 release 时，
	// 若没有超时，该会话**永远**不再回顾（静默失效，最难发现）。
	// 为什么是 30 分钟：回顾是低频后台任务，正常一次远小于它；取值偏大是为了
	// 宁可晚接管一次，也不要在正常长回顾上并发跑出两份（重复写记忆比晚一次更坏）。
	refineFlightStaleAfter = 30 * time.Minute
)

// ShouldRefine — 计数触发判定：每 UserTurnsPerRefine 个 user 轮返回 true。
//
// 边界写死：9 → false、10 → true、11 → false、20 → true；负数/0 → false（没有对话可回顾）。
func ShouldRefine(convTurnsUser int) bool {
	if convTurnsUser < UserTurnsPerRefine {
		return false
	}
	return convTurnsUser%UserTurnsPerRefine == 0
}

// RefineRun — 一次回顾的运行记录（一行 = 一次尝试，**含被跳过的那次**）。
//
// 字段口径：
//   - RunID 由调用方生成并落盘 ⇒ 记忆/技能的写入与这次运行可对账；
//   - At 为空时写入口补当前时刻（RFC3339），与观测流的 ts 同源同值；
//   - TokensIn/TokensOut 用 omitempty：0 = 未知/没测到（与 OBS-4 同口径，不写 0 顶替）；
//   - WroteMemory/WroteSkill **不带** omitempty：false 是「跑了但没写」这个事实，
//     与「字段缺席」必须可分（否则「没跑」和「跑了没写」同形）；
//   - SkippedReason 非空 ⇒ 这次是跳过（此时 wrote_* 必为 false）。
type RefineRun struct {
	RunID         string `json:"run_id"`
	At            string `json:"at"`      // RFC3339；空则由写入口补
	Trigger       string `json:"trigger"` // 触发原因（如 user_turns:10 / manual）
	TokensIn      int    `json:"tokens_in,omitempty"`
	TokensOut     int    `json:"tokens_out,omitempty"`
	WroteMemory   bool   `json:"wrote_memory"`
	WroteSkill    bool   `json:"wrote_skill"`
	SkippedReason string `json:"skipped_reason,omitempty"`
}

// refineObsRecord — 落到 chat_obs.jsonl 的行形态（键名沿用观测流风格：
// ts/kind/event_name/session + 业务字段，snake_case、omitempty 只用于「未知」）。
type refineObsRecord struct {
	TS            string `json:"ts"`
	Kind          string `json:"kind"`
	EventName     string `json:"event_name"`
	Session       string `json:"session,omitempty"`
	RunID         string `json:"run_id"`
	At            string `json:"at"`
	Trigger       string `json:"trigger"`
	TokensIn      int    `json:"tokens_in,omitempty"`
	TokensOut     int    `json:"tokens_out,omitempty"`
	WroteMemory   bool   `json:"wrote_memory"`
	WroteSkill    bool   `json:"wrote_skill"`
	SkippedReason string `json:"skipped_reason,omitempty"`
}

// AppendRefineRun — 追加一行回顾记录到 `<state>/chat_obs.jsonl`（best-effort）。
//
// 复用 obsMu / obsRotate / obsMaxBytes / obsFileName：同一文件只能有一个写锁与一套轮转口径，
// 另起一套会在 8MB 边界上与 obsWrite 互相踩（两个 fd 同时 rename）。
// 返回 error 只为让测试与调用方能看见失败；调用方**不应**因此回滚回顾产物。
func AppendRefineRun(session string, run RefineRun) error {
	if strings.TrimSpace(run.At) == "" {
		run.At = time.Now().Format(time.RFC3339)
	}
	rec := refineObsRecord{
		TS:            run.At, // ts 是观测流统一键；at 是本记录的语义键，同源同值
		Kind:          refineKind,
		EventName:     refineEventRun,
		Session:       session,
		RunID:         run.RunID,
		At:            run.At,
		Trigger:       run.Trigger,
		TokensIn:      run.TokensIn,
		TokensOut:     run.TokensOut,
		WroteMemory:   run.WroteMemory,
		WroteSkill:    run.WroteSkill,
		SkippedReason: run.SkippedReason,
	}

	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	dir := statepath.Dir()
	if dir == "" {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, obsFileName)

	obsMu.Lock()
	defer obsMu.Unlock()

	if fi, err := os.Stat(path); err == nil && fi.Size() >= obsMaxBytes {
		obsRotate(path)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// refineFlight — 单飞条：只记开始时刻（用于超时接管）。
type refineFlight struct {
	startedAt time.Time
}

var (
	refineMu      sync.Mutex
	refineFlights = map[string]*refineFlight{}
)

// TryBeginRefine — 尝试占用某会话的回顾执行权。
//
// 返回 (release, true) ⇒ 本次可以跑；release 可重复调用（sync.Once），
// 且只删除**自己那一条**（比较指针）：超时被接管后，老任务的 release 不得删掉新任务。
// 返回 (noop, false) ⇒ 同会话已有回顾在跑，本次应直接跳过（不排队）。
//
// 空会话一律 false：没有会话键就无法对账，也无从防重入（否则所有无会话调用会共用一把锁）。
func TryBeginRefine(session string) (release func(), ok bool) {
	session = strings.TrimSpace(session)
	if session == "" {
		return func() {}, false
	}
	now := time.Now()

	refineMu.Lock()
	defer refineMu.Unlock()

	if cur, exists := refineFlights[session]; exists {
		if now.Sub(cur.startedAt) < refineFlightStaleAfter {
			return func() {}, false
		}
		log.Printf("⚠️ chat_refine: 会话 %s 的回顾已 %s 未收尾 ⇒ 视为失效并接管",
			session, refineFlightStaleAfter.Round(time.Second))
	}

	f := &refineFlight{startedAt: now}
	refineFlights[session] = f

	var once sync.Once
	return func() {
		once.Do(func() {
			refineMu.Lock()
			defer refineMu.Unlock()
			if refineFlights[session] == f {
				delete(refineFlights, session)
			}
		})
	}, true
}

// RefineInFlight — 观测/运维用：该会话当前是否有回顾在跑（不改表）。
func RefineInFlight(session string) bool {
	session = strings.TrimSpace(session)
	if session == "" {
		return false
	}
	refineMu.Lock()
	defer refineMu.Unlock()
	f, ok := refineFlights[session]
	return ok && time.Since(f.startedAt) < refineFlightStaleAfter
}
