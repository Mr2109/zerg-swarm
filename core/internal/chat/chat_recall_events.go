// chat_recall_events.go — 召回/补取事件打点（RBR_undo 的事件源）。
//
// 口径：一次 recall 调用 = 一次召回动作；若同一轮内对同一会话再次 recall，
//
//	视为「补取」（方向由读数侧判，本处只如实记事件，不做判断）。
//
// 落盘：<state>/chat_recall_events.jsonl（追加一行 JSON；失败只返回 error，不影响主流程）。

package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// recallEvent — 单条召回事件的 JSON 结构。
type recallEvent struct {
	Ts        int64  `json:"ts"`
	SessionID string `json:"session_id"`
	Query     string `json:"query"`
	Hits      int    `json:"hits"`
	Kind      string `json:"kind"`
}

// RecordRecallEvent —— 记一次「召回/补取」事件（RBR_undo 的事件源）。
//
// 口径：一次 recall 调用 = 一次召回动作；若同一轮内对同一会话再次 recall，
//
//	视为「补取」（方向由读数侧判，本处只如实记事件，不做判断）。
//
// 落盘：<state>/chat_recall_events.jsonl（追加一行 JSON；失败只返回 error，不影响主流程）。
func RecordRecallEvent(sessionID, query string, hits int) error {
	dir := statepath.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, "chat_recall_events.jsonl")

	ev := recallEvent{
		Ts:        time.Now().Unix(),
		SessionID: sessionID,
		Query:     query,
		Hits:      hits,
		Kind:      "recall",
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}
