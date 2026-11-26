// chat_checkpoint.go —— 压缩耗尽时的检查点（GAP-20261123-04 片1）。
//
// 病（2026-11-23 实测）：长轮调研/取证会话连压 2 次仍超上下文 ⇒ 终态 compression_exhausted，
// 整轮标 undelivered；transcript 留着，但**没有任何「该从哪续」的记号** ⇒ 人只能从头再问一遍，
// 前面几十分钟的取证白烧。
//
// 本片只做**落检查点**（唯一真源）：出终态时写一条记录，指出
//
//	· 哪个会话、什么时候、什么结局
//	· 最后一条消息下标与正文字数（够新会话/下一轮接手时定位）
//
// 自动续跑（自己再起一轮）另起一片 —— 它会改轮次生命周期，必须单独拍板，不塞在这一片里。
package api

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// compressionCheckpoint —— 一条检查点（JSON 落盘，字段名即契约）。
type compressionCheckpoint struct {
	SessionID  string `json:"session_id"`
	ExitKind   string `json:"exit_kind"`
	At         string `json:"at"`
	ContentLen int    `json:"content_len"`
	ErrText    string `json:"err,omitempty"`
	// MsgCount / LastMessageID 在写入时由调用方给（拿不到就 0 / 空 —— 宁缺不编）。
	MsgCount      int    `json:"msg_count,omitempty"`
	LastMessageID string `json:"last_message_id,omitempty"`
}

// checkpointDir —— <state>/chat-checkpoints（与 lane-exits / chat-resumes 同族目录）。
func checkpointDir() string {
	return filepath.Join(filepath.Dir(statepath.File("chat-aliases.json")), "chat-checkpoints")
}

// writeCompressionCheckpoint —— 落检查点。**永不 panic、永不改退码**（旁路）。
func writeCompressionCheckpoint(sessionID, exitKind, content, errText string) {
	if sessionID == "" {
		return
	}
	dir := checkpointDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("⚠️ 检查点目录建不出来（%s）：%v", dir, err)
		return
	}
	rec := compressionCheckpoint{
		SessionID:  sessionID,
		ExitKind:   exitKind,
		At:         time.Now().Format(time.RFC3339),
		ContentLen: len(content),
		ErrText:    errText,
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return
	}
	// 两个落点：按时刻归档（可回溯）+ latest（稳定路径，接手方只认这一条）。
	stamped := filepath.Join(dir, fmt.Sprintf("%s-%d.json", sessionID, time.Now().Unix()))
	if err := os.WriteFile(stamped, append(b, '\n'), 0o644); err != nil {
		log.Printf("⚠️ 检查点写入失败（%s）：%v", stamped, err)
		return
	}
	latest := filepath.Join(dir, sessionID+".latest.json")
	if err := os.WriteFile(latest, append(b, '\n'), 0o644); err != nil {
		log.Printf("⚠️ 检查点 latest 写入失败（%s）：%v", latest, err)
		return
	}
	log.Printf("📍 压缩耗尽检查点已落盘：%s（exit=%s · 正文 %d 字节）—— 接手请读 latest", stamped, exitKind, len(content))
}
