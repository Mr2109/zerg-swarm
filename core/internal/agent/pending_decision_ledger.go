package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// pending_decision_ledger.go — 待签账：追加式 jsonl，落 <state>/pending_decisions.jsonl
// 一行一事件、同形键集（沿用 edit_ledger.go 的循证结论：追加式流水）。

// PendingDecision — 一条待签决策。四段必填（缺一即拒记）。
type PendingDecision struct {
	ID       string `json:"id"`     // 决策 id
	Need     string `json:"need"`   // 需要什么 —— 一句话
	How      string `json:"how"`    // 怎么做会怎样 —— 一句话
	Blocks   string `json:"blocks"` // 阻塞谁 —— 一句话
	Due      string `json:"due"`    // 到期 —— RFC3339 或 YYYY-MM-DD
	State    string `json:"state"`  // pending|signed|dropped，缺省 pending
	SignedBy string `json:"signed_by"`
	At       string `json:"at"` // 落账时刻
}

const pendingDecisionDateLayout = "2006-01-02"

func pendingDecisionPath() string { return statepath.File("pending_decisions.jsonl") }

// parseDue — 解析 Due：接受 RFC3339 或 YYYY-MM-DD（必须能被 time.Parse 到 2006-01-02 这一档）。
func parseDue(due string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, due); err == nil {
		return t, nil
	}
	return time.Parse(pendingDecisionDateLayout, due)
}

// AppendPendingDecision — 追加一行到 <state>/pending_decisions.jsonl。
// 四段任一为空 ⇒ 返回错误、不落盘（fail-closed）；Due 解析不了 ⇒ 同样拒记。
func AppendPendingDecision(p *PendingDecision) error {
	if p.ID == "" || p.Need == "" || p.How == "" || p.Blocks == "" || p.Due == "" {
		return errors.New("pending_decision: id/need/how/blocks/due 缺一不可")
	}
	if _, err := parseDue(p.Due); err != nil {
		return fmt.Errorf("pending_decision: due 解析失败 %q: %w", p.Due, err)
	}
	if p.State == "" {
		p.State = "pending"
	}
	if p.At == "" {
		p.At = time.Now().Format(time.RFC3339)
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(pendingDecisionPath()), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(pendingDecisionPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(body, '\n'))
	return err
}

// ListPendingDecisions — 读回全部（坏行跳过）。
func ListPendingDecisions() ([]PendingDecision, error) {
	path := pendingDecisionPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []PendingDecision
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var p PendingDecision
		if err := json.Unmarshal(line, &p); err != nil {
			continue // 坏行跳过
		}
		out = append(out, p)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// OverduePendingDecisions — State=="pending" 且 Due < now 的条目。
func OverduePendingDecisions(now time.Time) ([]PendingDecision, error) {
	list, err := ListPendingDecisions()
	if err != nil {
		return nil, err
	}
	var out []PendingDecision
	for _, p := range list {
		if p.State != "" && p.State != "pending" {
			continue
		}
		due, err := parseDue(p.Due)
		if err != nil {
			continue // 解析不了的日期不算过期
		}
		if due.Before(now) {
			out = append(out, p)
		}
	}
	return out, nil
}
