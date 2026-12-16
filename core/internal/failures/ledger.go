// ledger.go — T1（2026-12-07）：失败事实账本（append-only JSONL）。
// 背景：交付判（loopcore/run.go 的 DeliveryVerdictOfViews）判出非 delivered 时，
// 事实只落在会话 notice 与局部 res 字段里 —— 事后无法按条统计「哪一轮、哪条判据、
// 哪份证据」判了未交付。本件把那条事实落成一行 JSON，供后续对账/回归取数。
// 纪律：审计是证据，只可增不可减 —— O_APPEND 单次 Write 一行（口径照
// core/internal/agent/session_log.go 与 core/internal/agent/ctx_unload.go）；
// 落点走 statepath.File（状态目录唯一真源，✗ 不写死 ~/.zerg）。
// 写失败**只日志不阻断**：账本是观测面，不得反过来把内核循环拖死。
package failures

import (
	"encoding/json"
	"log"
	"os"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ledgerName — 账本文件名（状态目录下）。
const ledgerName = "zerg-failures.jsonl"

// Facts — 一条失败事实（字段名即 JSON 键；At 为空时 Record 补当前 UTC 时间）。
type Facts struct {
	Subject  string `json:"subject"`  // 主体：会话/轮次标识（如 d.Session）
	Kind     string `json:"kind"`     // 类别：undelivered / …
	Basis    string `json:"basis"`    // 判据出处：件:行（如 loopcore/run.go:100）
	Evidence string `json:"evidence"` // 证据一行（人读，如 vd.Detail）
	Action   string `json:"action"`   // 建议动作（可空）
	At       string `json:"at"`       // 时间戳（RFC3339）
	// DedupeKey —— `subject|kind|basis` 的稳定指纹（2026-12-07 补：设计稿 §0.5 早有此格，
	// 实现漏了 ⇒ 同一轮重试两次会记两条，读面看不出是同一个事实）。缺省由 Record 自动补。
	DedupeKey string `json:"dedupe_key,omitempty"`
}

// Record — 追加一条失败事实到 <状态目录>/zerg-failures.jsonl。
// 任何失败（序列化/建目录/打开/写）都只 log 告警并返回 error，调用方不必处理。
func Record(f Facts) error {
	if f.At == "" {
		f.At = time.Now().UTC().Format(time.RFC3339)
	}
	if f.DedupeKey == "" {
		f.DedupeKey = DedupeKeyOf(f)
	}
	b, err := json.Marshal(f)
	if err != nil {
		log.Printf("failures: 序列化失败（不阻断）: %v", err)
		return err
	}
	path := statepath.File(ledgerName)
	if err := os.MkdirAll(statepath.Dir(), 0o755); err != nil {
		log.Printf("failures: 建状态目录失败（不阻断）: %v", err)
		return err
	}
	// Q1（2026-12-07）：先轮转再追加 —— 轮转与写入同一把锁，避免"刚 Stat 完、rename 搬走新行"。
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	rotateIfNeeded(path, LedgerMaxBytes, LedgerMaxBackup)
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("failures: 打开账本失败（不阻断）: %v", err)
		return err
	}
	defer fh.Close()
	if _, err := fh.Write(append(b, '\n')); err != nil {
		log.Printf("failures: 追加账本失败（不阻断）: %v", err)
		return err
	}
	return nil
}

// DedupeKeyOf —— `subject|kind|basis` 的稳定指纹（同一事实的幂等键）。
// 口径：三格都取原文、用 `|` 连接（三格里都不含 `|`：subject 是会话号、kind 是闭集、basis 是 `件:行`）。
func DedupeKeyOf(f Facts) string {
	return f.Subject + "|" + f.Kind + "|" + f.Basis
}
