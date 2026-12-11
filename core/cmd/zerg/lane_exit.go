// lane_exit.go —— 路结束回调（GAP-20261126-09）片1：**结局落盘**。
//
// 为什么要有这一件：`nohup zerg chat ask …` 退出后，父代（人 / 主控 / 另一个对话）
// 只能靠轮询日志或查进程才知道这一路收了。今天两次事故（一路停滞 15 分钟、一路跑 33 分钟
// 零输出）都是「没人被告知」才拖出来的。
//
// 本片只做**写**：任何退出路径都落一条结局记录。回投（片2）与停滞标记（片3）另起。
//
// 落点（两处，各有分工）：
//
//	<state>/lane-exits/<session_id>.json   —— 按会话查（覆盖写：同一会话以最后一次结局为准）
//	<state>/lane-exits/index.jsonl         —— 只追加（供消费方按 offset 增量读）
//
// 纪律：
//   - 写失败不许影响命令退码（记录是旁路，不是主链）——失败只打印一行到 stderr。
//   - 不写秘密：只记会话 id / 别名 / 退码 / 时刻 / 末条消息序号 / 主机 / 启动者。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// laneExitKind —— 结局闭集（✗ 不随意加值：消费方按这六档分支）。
const (
	laneExitNatural     = "natural"     // 正常收（退码 0）
	laneExitUndelivered = "undelivered" // 本轮未交付（退码 9 · 假回执）
	laneExitUsage       = "usage"       // 用法/参数错（退码 2）
	laneExitBlocked     = "blocked"     // 不给结论（退码 8）
	laneExitTimeout     = "timeout"     // 撞了 --timeout 墙钟
	laneExitError       = "error"       // 其它非零（模型失败 / 网络 / 被打断）
)

// laneExitRecord —— 一条结局。
type laneExitRecord struct {
	SessionID string `json:"session_id"`
	Alias     string `json:"alias,omitempty"`
	Kind      string `json:"kind"`
	ExitCode  int    `json:"exit_code"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
	ElapsedMS int64  `json:"elapsed_ms"`
	LastMsgN  int    `json:"last_msg_n,omitempty"`
	Host      string `json:"host,omitempty"`
	StartedBy string `json:"started_by,omitempty"`
}

// laneExitDir —— <state>/lane-exits（与 chat 别名同目录族：别名在 <state>/chat-aliases.json）。
func laneExitDir() string {
	return filepath.Join(filepath.Dir(chatAliasPath()), "lane-exits")
}

// laneExitKindOf —— 退码 ⇒ 结局档（闭集映射，唯一实现）。
func laneExitKindOf(rc int, timedOut bool) string {
	if timedOut {
		return laneExitTimeout
	}
	switch rc {
	case 0:
		return laneExitNatural
	case exitUndelivered:
		return laneExitUndelivered
	case exitCodeOf("usage"):
		return laneExitUsage
	case exitCodeOf("blocked"):
		return laneExitBlocked
	}
	return laneExitError
}

// recordLaneExit —— 落盘（单件 + 只追加索引）。**永不返回错**：旁路失败只提示。
func recordLaneExit(rec laneExitRecord, stderr interface{ Write([]byte) (int, error) }) {
	if rec.SessionID == "" {
		return // 会话都没建起来（连 --as 都没给）⇒ 无路可记
	}
	dir := laneExitDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: 〔旁路〕结局记录未能落盘（%s）：%v\n", progName, dir, err)
		return
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, rec.SessionID+".json"), append(b, '\n'), 0o644); err != nil {
		fmt.Fprintf(stderr, "%s: 〔旁路〕结局记录未能落盘（单件）：%v\n", progName, err)
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "index.jsonl"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 〔旁路〕结局索引未能追加：%v\n", progName, err)
		return
	}
	defer f.Close()
	line, _ := json.Marshal(rec) // 索引一行（不缩进：便于 tail/offset 消费）
	if _, err := f.Write(append(line, '\n')); err != nil {
		fmt.Fprintf(stderr, "%s: 〔旁路〕结局索引写入失败：%v\n", progName, err)
	}
}

// laneExitStartedBy —— 「谁启动了这一路」（Mr2109 2026-11-26 定：推给启动者）。
//
// 对话里派出去的 ⇒ 派生方会在 env 里放 `ZERG_CHAT_STARTED_BY=<会话 id>`；
// 命令行直接起 ⇒ 记 `cli:<pid>@<cwd>`（父代的 pid 拿不到，只能记自己的 pid + 工作目录）。
func laneExitStartedBy() string {
	if v := os.Getenv("ZERG_CHAT_STARTED_BY"); v != "" {
		return v
	}
	wd, _ := os.Getwd()
	return fmt.Sprintf("cli:%d@%s", os.Getpid(), filepath.Base(wd))
}

// notifyLaneStarter —— 片2：**回投启动者**（Mr2109 2026-11-26 定：谁启动就回谁那儿）。
//
// 口径：
//   - 启动者是**对话会话**（`chat_…`）⇒ 往该会话追加一条 system 消息（父会话下次读就看见）
//   - 启动者是 CLI（`cli:…`）⇒ 只落盘（`chat turns` / 后续 notify 面自己看），不发消息
//
// 纪律：这里**永不返回错**——回投失败不能改命令退码（旁路）。库打不开就只提示一句。
func notifyLaneStarter(rec laneExitRecord, stderr interface{ Write([]byte) (int, error) }) {
	if got := rec.StartedBy; !strings.HasPrefix(got, "chat_") {
		return
	}
	store, err := chat.OpenChatStore()
	if err != nil {
		fmt.Fprintf(stderr, "%s: 〔旁路〕回投启动者失败（库打不开）：%v\n", progName, err)
		return
	}
	defer store.Close()
	content := fmt.Sprintf("子路 %s 已结束：kind=%s · 用时 %.1fs · 退码 %d · 会话 %s",
		orDash(rec.Alias), rec.Kind, float64(rec.ElapsedMS)/1000.0, rec.ExitCode, rec.SessionID)
	if _, err := store.AddMessage(&chat.Message{
		SessionID: rec.StartedBy,
		Role:      "system",
		Content:   content,
		Timestamp: float64(time.Now().Unix()), // 与 core/internal/api 的 chatNow() 同单位（Unix 秒 · 不带小数）
	}); err != nil {
		fmt.Fprintf(stderr, "%s: 〔旁路〕回投启动者失败（写消息）：%v\n", progName, err)
	}
}

// laneExitNow —— 统一时间格式（RFC3339 · 本地时区带偏移）。
func laneExitNow() string { return time.Now().Format(time.RFC3339) }
