// task_trace.go —— 任务运行轨迹（trace）的落盘与解析（P0 · 2026-12-12）。
//
// 病（GAP-20261212-06 实测）：任务每步判定只 `log.Printf` 到 core.log，`loopcore` 的 `tool` 事件
// 在任务面**当场蒸发**（`Deps.Events` 没接）⇒ 界面与 `task show` 只能看到终态 `paused`，
// 看不到「停在第几步、为什么停、在改哪个文件」。
//
// 本文件只做两件事：
//
//	① `AppendTaskTrace` —— 把事件落成一行 JSON（append-only · 单行 < PIPE_BUF ⇒ O_APPEND 并发安全）
//	② `ReadTaskTrace`  —— 读出（坏行 ⇒ 报错，✗ 不静默当空）
//
// 落点：`<状态目录>/task-trace/<会话 id>.jsonl` —— 按**会话**分文件（任务是「按会话跑」的，
// 一个任务一个会话；`task trace <任务 id>` 先查 task.SessionID 再读同一条文件）。
//
// 隐私口径：`note` 只写判定语（≤200 字），**不抄正文**；参数里只取 `path`/`file_path` 两类键，
// 其余原样丢弃（题面里可能的凭据/长文本不进 trace）。
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// TaskTraceEvent —— trace 一行（闭集字段；新增字段只许追加，✗ 改语义）。
type TaskTraceEvent struct {
	At        string `json:"at"`
	TaskID    string `json:"task_id,omitempty"` // 任务 id（trace 按它分文件 —— 执行期会话 id 与任务 SessionID 不一定相同）
	SessionID string `json:"session_id,omitempty"`
	Event     string `json:"event"`          // tool_start / tool / note
	Tool      string `json:"tool,omitempty"` // 工具名（zerg / fs_write / bash …）
	Path      string `json:"path,omitempty"` // 该工具动作指向的仓内件（能从参数里取到时）
	RC        *int   `json:"rc,omitempty"`   // 工具回执的 rc（取不到就不写）
	OK        *bool  `json:"ok,omitempty"`   // 成败（rc==0 ⇒ true）
	Note      string `json:"note,omitempty"` // ≤200 字判定语（✗ 不抄正文）
	// ★ 2026-12-14（实测 idea-…-58/-30 空转 80–110 次、trace 里只有 tool 名，事后无法复盘）：
	//   记命令头（≤200 字）。没有它，"调了 80 次 zerg" 就只是一个数字，谁也看不出在重复哪一条。
	Cmd       string `json:"cmd,omitempty"`
	DurationM int    `json:"duration_ms,omitempty"`
}

// TaskTracePath —— 轨迹件路径（按 key：任务 id 优先，缺则会话 id）。
func TaskTracePath(key string) string {
	return filepath.Join(statepath.Dir(), "task-trace", sanitizeTraceID(key)+".jsonl")
}

// ctxKeyTaskID —— 把任务 id 从调度器传到执行体（执行体只知道会话 id，两者不一定相同）。
type ctxKeyTaskID struct{}

// WithTaskID —— 在 ctx 里带任务 id。
func WithTaskID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKeyTaskID{}, id)
}

// TaskIDFromCtx —— 取 ctx 里的任务 id（无 ⇒ 空串）。
func TaskIDFromCtx(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyTaskID{}).(string); ok {
		return v
	}
	return ""
}

// sanitizeTraceID —— 只留字母数字与 `-_`（会话 id 本身是 ASCII，这里防路径穿越）。
func sanitizeTraceID(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

// AppendTaskTrace —— 记一条 trace（写失败**不改业务退码**：轨迹是旁路）。
func AppendTaskTrace(ev TaskTraceEvent) {
	key := ev.TaskID
	if strings.TrimSpace(key) == "" {
		key = ev.SessionID
	}
	if strings.TrimSpace(key) == "" {
		return
	}
	if ev.At == "" {
		ev.At = time.Now().UTC().Format(time.RFC3339)
	}
	if len([]rune(ev.Note)) > 200 {
		ev.Note = string([]rune(ev.Note)[:200])
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	p := TaskTracePath(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// TaskTraceFromPayload —— 把 loopcore 的 `tool`/`tool_start` 事件载荷转成一行 trace。
//
// 载荷形如 `{"name":"zerg","args":{...},"rc":0,"ok":true,"duration_ms":12}`
// （字段名以 loopcore.toolEventPayload 为准；取不到的键一律留空，✗ 不编）。
func TaskTraceFromPayload(sessionID, event, payload string) TaskTraceEvent {
	ev := TaskTraceEvent{SessionID: sessionID, Event: event}
	var m map[string]any
	if json.Unmarshal([]byte(payload), &m) != nil {
		return ev
	}
	if s, ok := m["name"].(string); ok {
		ev.Tool = s
	}
	// args 可能是对象，也可能是一层 JSON 字符串（实测两种都出现）⇒ 都要解。
	argsMap := map[string]any{}
	switch a := m["args"].(type) {
	case map[string]any:
		argsMap = a
	case string:
		var tmp map[string]any
		if json.Unmarshal([]byte(a), &tmp) == nil {
			argsMap = tmp
		}
	}
	for _, k := range []string{"path", "file_path", "filename"} {
		if sv, ok := argsMap[k].(string); ok && sv != "" {
			ev.Path = sv
			break
		}
	}
	// ★ 2026-12-14：命令头也记一行（≤200）。取不到就不写，✗ 不编。
	for _, k := range []string{"command", "cmd", "argv", "args", "line", "script"} {
		switch v := argsMap[k].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				ev.Cmd = traceHead(s, 200)
			}
		case []any:
			var parts []string
			for _, x := range v {
				if sv, ok := x.(string); ok {
					parts = append(parts, sv)
				}
			}
			if len(parts) > 0 {
				ev.Cmd = traceHead(strings.Join(parts, " "), 200)
			}
		}
		if ev.Cmd != "" {
			break
		}
	}
	// ★ 2026-12-12 实测：`tool_start` 是「将要执行」，此时给 rc/ok 是**编数**（payload 里 rc 缺省 0
	//   会被读成「已经成功了」）⇒ 只有执行后的 `tool` 事件才取 rc/ok。
	if event != "tool_start" {
		if v, ok := m["rc"].(float64); ok {
			n := int(v)
			ev.RC = &n
			b := n == 0
			ev.OK = &b
		}
	}
	if v, ok := m["duration_ms"].(float64); ok {
		ev.DurationM = int(v)
	}
	return ev
}

// ReadTaskTrace —— 读某会话的全部轨迹（件不存在 ⇒ 空切片 + nil 错，表示「无轨迹记录」）。
func ReadTaskTrace(sessionID string) ([]TaskTraceEvent, error) {
	p := TaskTracePath(sessionID)
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []TaskTraceEvent
	for i, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev TaskTraceEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("%s 第 %d 行不是合法 JSON：%w", p, i+1, err)
		}
		out = append(out, ev)
	}
	return out, nil
}

// traceHead —— 截断到 n 个 rune（按字符不按字节，CJK 不会被切烂）。
func traceHead(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
