// Package decisionlog 是中枢「运行期决策账」的落盘层：按月轮转的 JSONL，
// 每次决策记一条不可变记录。只新增文件，不改动既有代码。
package decisionlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Entry 是一条决策记录。JSON 标签用 snake_case。
type Entry struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Actor    string    `json:"actor"`
	Action   string    `json:"action"`
	Target   string    `json:"target"`
	Why      string    `json:"why"`
	Evidence string    `json:"evidence"`
	Risk     string    `json:"risk"`
	Outcome  string    `json:"outcome"`
}

// 包级互斥：串行化同一进程内的并发 Append（跨进程靠 O_APPEND）。
var mu sync.Mutex

// Validate 做必填校验：ID、Actor、Action、Why、Evidence 缺一即错，
// 错误信息点名缺失的字段名。
func (e Entry) Validate() error {
	var missing []string
	if e.ID == "" {
		missing = append(missing, "ID")
	}
	if e.Actor == "" {
		missing = append(missing, "Actor")
	}
	if e.Action == "" {
		missing = append(missing, "Action")
	}
	if e.Why == "" {
		missing = append(missing, "Why")
	}
	if e.Evidence == "" {
		missing = append(missing, "Evidence")
	}
	if len(missing) > 0 {
		return fmt.Errorf("decisionlog: missing required field(s): %s", strings.Join(missing, ", "))
	}
	return nil
}

// monthOf 从 e.At 本地时间取月份（UTC+8 由调用方给，函数不自取时钟）。
func monthOf(e Entry) string {
	return e.At.Format("2006-01")
}

// 文件名形如 decisions-2026-11.jsonl。
func monthPath(dir, month string) string {
	return filepath.Join(dir, "decisions-"+month+".jsonl")
}

// Append 原子地追加一条 JSON 行（末尾带换行）到当月文件：
// 打开 → 写一行 JSON → Sync() → Close()。不整文件重写。返回落点路径。
func Append(dir string, e Entry) (string, error) {
	if err := e.Validate(); err != nil {
		return "", err
	}
	mu.Lock()
	defer mu.Unlock()

	month := monthOf(e)
	path := monthPath(dir, month)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", fmt.Errorf("decisionlog: open %s: %w", path, err)
	}

	line, err := json.Marshal(e)
	if err != nil {
		_ = f.Close()
		return "", fmt.Errorf("decisionlog: marshal entry: %w", err)
	}
	line = append(line, '\n')

	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("decisionlog: write to %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("decisionlog: sync %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("decisionlog: close %s: %w", path, err)
	}
	return path, nil
}

// Read 读 dir 下当月文件，逐行 unmarshal。坏行返回错误并指明行号。
func Read(dir string, month string) ([]Entry, error) {
	path := monthPath(dir, month)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("decisionlog: read %s: %w", path, err)
	}

	var entries []Entry
	content := strings.TrimRight(string(data), "\n")
	if content == "" {
		return entries, nil
	}
	for i, raw := range strings.Split(content, "\n") {
		var e Entry
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			return nil, fmt.Errorf("decisionlog: %s line %d: %w", filepath.Base(path), i+1, err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}
