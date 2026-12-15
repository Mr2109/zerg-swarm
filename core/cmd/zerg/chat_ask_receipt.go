package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// writeAskReceipt —— ★ 2026-12-15 Mr2109 定：`chat ask` 结束默认回执。
// 三面：① 回执账 state/ask-receipts.jsonl ② outbox 一条（虫族既有投递面 outbox-print 会打印 summary）
// ③ stderr 一行（stdout 保持「正文即结果」不动）。
// 关掉：环境变量 ZERG_CHAT_NO_NOTIFY=1。
func writeAskReceipt(alias, sid string, rc int, verdict string, undelivered bool, chars int, stderr io.Writer) {
	if os.Getenv("ZERG_CHAT_NO_NOTIFY") == "1" {
		return
	}
	stateDir := os.Getenv("ZERG_STATE_DIR")
	if stateDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		stateDir = filepath.Join(home, ".zerg", "state")
	}
	now := time.Now()
	final := "done"
	if undelivered {
		final = "undelivered"
	}
	summary := fmt.Sprintf("【chat 回执】%s · rc=%d · verdict=%s · %d 字 · %s", alias, rc, verdict, chars, sid)
	rec := map[string]any{
		"at":         now.Format(time.RFC3339),
		"alias":      alias,
		"session_id": sid,
		"rc":         rc,
		"verdict":    verdict,
		"chars":      chars,
		"summary":    summary,
	}
	if f, err := os.OpenFile(filepath.Join(stateDir, "ask-receipts.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if b, err := json.Marshal(rec); err == nil {
			_, _ = f.Write(append(b, '\n'))
		}
		_ = f.Close()
	}
	ob := filepath.Join(stateDir, "outbox")
	if err := os.MkdirAll(ob, 0o755); err == nil {
		key := "chatask-" + sanitizeReceiptPart(alias) + "-" + fmt.Sprint(now.UnixNano())
		item := map[string]any{
			"key":         key,
			"task_id":     "chat:" + sid,
			"final_state": final,
			"delivered":   !undelivered,
			"summary":     summary,
			"alias":       alias,
			"session_id":  sid,
			"rc":          rc,
			"verdict":     verdict,
			"chars":       chars,
			"at":          now.Format(time.RFC3339),
		}
		if b, err := json.MarshalIndent(item, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(ob, key+".json"), b, 0o644)
		}
	}
	if stderr != nil {
		fmt.Fprintln(stderr, summary)
	}
}

func sanitizeReceiptPart(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, s)
}
