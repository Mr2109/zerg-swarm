package codeopt

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// UnitState represents the lifecycle state of a code optimization unit.
type UnitState string

const (
	StatePending  UnitState = "pending"
	StateScanning UnitState = "scanning"
	StatePatched  UnitState = "patched"
	StatePooled   UnitState = "pooled"
	StateDone     UnitState = "done"
	StateFailed   UnitState = "failed"
	StateSkipped  UnitState = "skipped"
)

// ProgressRow is one line in the JSONL progress file.
type ProgressRow struct {
	UnitKey    string    `json:"unit_key"`
	Path       string    `json:"path"`
	State      UnitState `json:"state"`
	Candidates int       `json:"candidates"`
	DurationS  int       `json:"duration_s"`
	Err        string    `json:"err,omitempty"`
	TS         string    `json:"ts"`
}

// Progress manages the JSONL progress file and in-memory state map.
type Progress struct {
	dir     string
	rows    map[string]ProgressRow
	corrupt int
}

// validTransitions defines the allowed state machine edges.
var validTransitions = map[UnitState][]UnitState{
	StatePending: {StateScanning},
	// ★ scanning → scanning 必须允许（2026-12-11 实测）：进程在 scanning 态被杀后，
	// 进度件留下的那条行会让该件**永远无法被重扫** —— SetState(scanning) 判非法 ⇒
	// scanOne 第一步就返回错，tick 被静默吞掉，表现为「选件成功但什么都不发生」。
	// 重入是幂等的（同一 unit_key、同一 sha），恢复语义正确。
	StateScanning: {StateScanning, StatePatched, StateFailed, StateSkipped},
	StatePatched:  {StatePooled, StateFailed},
	StatePooled:   {StateDone},
	// failed → scanning：失败必须可重试（MaxRetries 的落点）。没有这条边，
	// 一次 502 就把该件永久钉死在 failed —— 实测症状与 scanning 自锁完全一样。
	StateFailed: {StateScanning},
}

// UnitKey builds the idempotent key: path + "@" + sha[:16].
func UnitKey(path, contentSHA string) string {
	if len(contentSHA) > 16 {
		contentSHA = contentSHA[:16]
	}
	return path + "@" + contentSHA
}

// OpenProgress opens (or creates) the JSONL progress file in dir and loads existing rows.
func OpenProgress(dir string) (*Progress, error) {
	p := &Progress{
		dir:  dir,
		rows: make(map[string]ProgressRow),
	}

	fpath := filepath.Join(dir, "progress.jsonl")
	f, err := os.OpenFile(fpath, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0644)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}

	// 逐行读 —— json.Decoder.More() 只适用于数组；坏行时 Decode 失败但游标不前进 ⇒ 死循环。
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var row ProgressRow
		if err := json.Unmarshal(line, &row); err != nil {
			p.corrupt++
			continue
		}
		p.rows[row.UnitKey] = row
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	return p, nil
}

// Get returns the current row for a unit key.
func (p *Progress) Get(unitKey string) (ProgressRow, bool) {
	row, ok := p.rows[unitKey]
	return row, ok
}

// SetState transitions a unit to a new state, validating the transition.
func (p *Progress) SetState(unitKey, path string, st UnitState, errMsg string) error {
	current := StatePending
	if row, ok := p.rows[unitKey]; ok {
		current = row.State
	}

	allowed := validTransitions[current]
	if !contains(allowed, st) {
		return fmt.Errorf("invalid transition: %s -> %s", current, st)
	}

	row := ProgressRow{
		UnitKey: unitKey,
		Path:    path,
		State:   st,
		TS:      time.Now().UTC().Format(time.RFC3339Nano), // R1#6：秒精度会让同秒多件无法排序
		Err:     errMsg,
	}

	fpath := filepath.Join(p.dir, "progress.jsonl")
	f, err := os.OpenFile(fpath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()

	line, err := json.Marshal(row)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}

	p.rows[unitKey] = row
	return nil
}

// Watermark returns the path of the last unit in done state.
func (p *Progress) Watermark() string {
	// R1 审阅 #5：map 遍历无序 ⇒ 原来返回哪个 done 件是随机的。
	// 这里按 TS（RFC3339Nano，可字典序比较）取最晚那个。
	var lastTS, lastPath string
	for _, row := range p.rows {
		if row.State != StateDone {
			continue
		}
		if row.TS > lastTS || lastTS == "" {
			lastTS = row.TS
			lastPath = row.Path
		}
	}
	return lastPath
}

// CountByState returns a map of state -> count.
func (p *Progress) CountByState() map[UnitState]int {
	m := make(map[UnitState]int)
	for _, row := range p.rows {
		m[row.State]++
	}
	return m
}

// CorruptCount returns the number of corrupt lines encountered on load.
func (p *Progress) CorruptCount() int {
	return p.corrupt
}

func contains(s []UnitState, v UnitState) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
