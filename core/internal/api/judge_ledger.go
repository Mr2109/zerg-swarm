package api

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// judge_ledger.go — 判据账 + Judge 接口 + 写权（判官层 P0·J1，根依赖）
//
// 账本：append-only，落 <state>/judge-ledger.jsonl（state = statepath.Dir()）。
// 一行 = 一条判据记录（RecordVerdict 幂等追加）。
//
// 写权只给调度器（MasterScheduler）；CLI / HTTP 只读。
//   - RecordVerdict / ReadVerdicts 挂在调度器持有唯一实例的 JudgeLedger 上。
//   - HTTP/CLI 走 Handlers.ReadVerdictsHandler（只读封装，拒绝写）。
//
// 结构：
//   - Judge       判官声明：谁能判、判什么、带 side_effects 列。
//   - Assertion   被断言对象：step/task/slice/证据，带引用锚。
//   - Verdict     判决结果：verdict + side_effects 清单。
//   - RecordVerdict 幂等追加一条判决到账本。
//   - ReadVerdicts  只读读出全部判决。

const (
	// JudgeLedgerFile 判据账文件名（append-only jsonl）。
	JudgeLedgerFile = "judge-ledger.jsonl"
	// JudgeLedgerMaxLines 账本上限行数（软顶——超阈值按行号分段滚动，见滚动窗口）。
	JudgeLedgerMaxLines = 100_000
)

// Judge 判官声明。
//
// 一个 Judge 声明「某类判据由谁、如何裁决」，是判据账的入口契约。
// 字段全为字符串，便于账本逐行可读、可 diff。
type Judge struct {
	// ID 判官唯一标识（如 "task_done_judge"）。
	ID string `json:"id"`
	// Name 判官人类可读名。
	Name string `json:"name"`
	// Scope 裁决范围（如 "done-evidence" / "gate" / "claim"）。
	Scope string `json:"scope"`
	// Evidence 可接受的证据种类（manual / judge / anchor…）。
	Evidence string `json:"evidence"`
	// SideEffects 该判官允许触发的副作用种类（见 side_effect 铁律）。
	SideEffects string `json:"side_effects"`
	// Created 创建时间（ISO 8601）。
	Created string `json:"created"`
}

// Assertion 被断言对象。
//
// 断言指向一个具体对象（step / task / slice / 证据），带引用锚，
// 使判决可回溯到被断言者。
type Assertion struct {
	// Kind 断言种类：step / task / slice / evidence / claim。
	Kind string `json:"kind"`
	// TargetID 被断言对象 ID。
	TargetID string `json:"target_id"`
	// ID 断言唯一标识（幂等键 = (JudgeID, AssertionID)）。
	ID string `json:"id"`
	// Anchor 引用锚（task_id / step_id / slice_id 之一，弱锚由 task_done 计算）。
	Anchor string `json:"anchor,omitempty"`
	// Detail 补充说明（可选）。
	Detail string `json:"detail,omitempty"`
}

// Verdict 判决结果。
//
// 一条判决 = 谁（judge_id）对什么（assertion）给出了什么结论（verdict），
// 以及触发了哪些副作用（side_effects）。
type Verdict struct {
	// JudgeID 判官 ID（声明于 Judge）。
	JudgeID string `json:"judge_id"`
	// Verdict 判决结论：pass / fail / weak / unknown。
	Verdict string `json:"verdict"`
	// AssertionID 断言 ID（与 RecordVerdict 的 assertion 对应）。
	AssertionID string `json:"assertion_id,omitempty"`
	// Detail 判决说明（可选，人类可读）。
	Detail string `json:"detail,omitempty"`
	// SideEffects 触发的副作用清单（见 side_effect 铁律——零副作用可省略）。
	SideEffects []string `json:"side_effects,omitempty"`
	// Created 判决时间（ISO 8601）。
	Created string `json:"created"`
}

// JudgeLedgerRow 账本一行（RecordVerdict 落盘形态）。
//
// append-only：每行一条判决记录，不可改写。
type JudgeLedgerRow struct {
	// Seq 单调递增行号（账本内唯一，由 Append 计算）。
	Seq int `json:"seq"`
	// Judge 判官声明快照（冗余落盘——账本自包含，不依赖外部 Judge 表）。
	Judge Judge `json:"judge"`
	// Assertion 被断言对象快照。
	Assertion Assertion `json:"assertion"`
	// Verdict 判决结果。
	Verdict Verdict `json:"verdict"`
}

// JudgeLedger 判据账（append-only）。
//
// 写权只归调度器（MasterScheduler 持有唯一实例）；CLI/HTTP 经 ReadVerdicts 只读。
type JudgeLedger struct {
	mu   sync.Mutex
	path string // 运行时解析（可测试注入）
}

// newJudgeLedger 构造判据账（path 空 ⇒ 运行时解析 statepath.File(JudgeLedgerFile)）。
func newJudgeLedger(path string) *JudgeLedger {
	if path == "" {
		path = statepath.File(JudgeLedgerFile)
	}
	return &JudgeLedger{path: path}
}

// RecordVerdict 幂等追加一条判决到账本。
//
// 幂等：同一 (JudgeID, AssertionID) 已存在 ⇒ 不重复追加（返回 false，不报错）。
// 账本 append-only：只追加，不改写已有行。
// side_effects 铁律：允许触发的副作用种类须 Judge.SideEffects 声明；未声明 ⇒ 硬拒。
func (g *JudgeLedger) RecordVerdict(j Judge, a Assertion, v Verdict) (bool, error) {
	if j.ID == "" {
		return false, errors.New("judge.id 必填")
	}
	if v.Verdict == "" {
		return false, errors.New("verdict 必填（pass/fail/weak/unknown")
	}
	if v.Created == "" {
		v.Created = time.Now().UTC().Format(time.RFC3339)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	// 幂等：逐行扫描，命中同 (judge_id, assertion_id) ⇒ 不追加。
	if exists, err := g.rowExists(j.ID, a.ID); err != nil {
		return false, err
	} else if exists {
		return false, nil
	}

	// side_effects 铁律：逐条校验是否在被声明清单内。
	if err := checkSideEffects(splitSideEffects(j.SideEffects), v.SideEffects); err != nil {
		return false, err
	}

	seq, err := g.nextSeq()
	if err != nil {
		return false, err
	}

	row := JudgeLedgerRow{
		Seq:       seq,
		Judge:     j,
		Assertion: a,
		Verdict:   v,
	}
	return true, g.appendRow(row)
}

// ReadVerdicts 只读读出全部判决（按 seq 升序，账本自身有序故顺序读）。
func (g *JudgeLedger) ReadVerdicts() ([]JudgeLedgerRow, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.readAll()
}

// rowExists 幂等判据：账本里是否已存在 (judge_id, assertion_id)。
func (g *JudgeLedger) rowExists(judgeID, assertionID string) (bool, error) {
	f, err := os.Open(g.path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		var row JudgeLedgerRow
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			// 容忍非 JSON 行（如空行/注释），跳过。
			continue
		}
		if row.Judge.ID == judgeID && row.Assertion.ID == assertionID {
			return true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return false, err
	}
	return false, nil
}

// nextSeq 返回下一条 seq（账本最大 seq + 1；空本 = 1）。
func (g *JudgeLedger) nextSeq() (int, error) {
	max := 0
	f, err := os.Open(g.path)
	if err != nil {
		if os.IsNotExist(err) {
			return 1, nil
		}
		return 0, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		var row JudgeLedgerRow
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			continue
		}
		if row.Seq > max {
			max = row.Seq
		}
	}
	return max + 1, scanner.Err()
}

// appendRow 追加一行（append-only：O_APPEND，原子单次写）。
func (g *JudgeLedger) appendRow(row JudgeLedgerRow) error {
	data, err := json.Marshal(row)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(g.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// readAll 读出全部行（账本自身按 seq 有序，顺序读即升序）。
func (g *JudgeLedger) readAll() ([]JudgeLedgerRow, error) {
	var rows []JudgeLedgerRow
	f, err := os.Open(g.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []JudgeLedgerRow{}, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		var row JudgeLedgerRow
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			continue
		}
		rows = append(rows, row)
	}
	return rows, scanner.Err()
}

// splitSideEffects 逗号分隔的声明串 → []string（trim 空格、去空段）。
func splitSideEffects(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// checkSideEffects side_effects 铁律：被触发的副作用须 Judge.SideEffects 声明。
//
// Judge.SideEffects 为逗号分隔的允许清单；空串 = 允许任意（向后兼容，新判官应显式声明）。
func checkSideEffects(declared, requested []string) error {
	if len(declared) == 0 {
		return nil // 未声明清单 = 允许任意（向后兼容）
	}
	allowed := make(map[string]bool, len(declared))
	for _, d := range declared {
		allowed[strings.TrimSpace(d)] = true
	}
	for _, s := range requested {
		if !allowed[strings.TrimSpace(s)] {
			return &sideEffectError{
				sideEffect: strings.TrimSpace(s),
				allowed:    declared,
			}
		}
	}
	return nil
}

// sideEffectError side_effects 越权错误。
type sideEffectError struct {
	sideEffect string
	allowed    []string
}

func (e *sideEffectError) Error() string {
	return "side_effect 越权：" + e.sideEffect + "（未声明：" + strings.Join(e.allowed, ", ") + "）"
}

// writeDeniedError 写权拒绝错误（HTTP/CLI 试图写账本时返回）。
type writeDeniedError struct{}

func (e *writeDeniedError) Error() string {
	return "判据账只读：写权只归调度器（MasterScheduler），CLI/HTTP 不可写"
}

// WriteDenied 写权拒绝（HTTP/CLI 只读封装用）。
func WriteDenied() error { return &writeDeniedError{} }

// ReadVerdictsHandler 判据账只读 HTTP 处理器（GET /api/judges）。
//
// 只读：拒绝任何写操作。写权只归调度器。
func (h *Handlers) ReadVerdictsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "判据账只读（只收 GET）")
		return
	}

	var rows []JudgeLedgerRow
	var err error
	// 写权只归调度器：HTTP 侧永不持有写实例；此处只读构造账本。
	ledger := newJudgeLedger("")
	rows, err = ledger.ReadVerdicts()
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "JUDGE_LEDGER_READ_ERR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"verdicts": rows})
}

