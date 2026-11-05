// commit_perf.go —— 提交性能台账（T-06 · N-15）：每笔落地的提交**追加一行**到
// `<state>/commit-perf.jsonl`（JSONL：一行一笔，`jq -s 'sort_by(.total_seconds)'` 直接算中位数）。
//
// 病征（T-06 逐字）：「提交性能没落盘记录 ⇒ 改前/改后对比只能翻日志」—— 门禁日志目录按 TTL 回收，
// 而「这笔提交的墙钟/门禁耗时/复用还是现跑」从来没有一处**机器可读**的落点 ⇒ 提速改造（改1 同指纹复用）
// 拿不出前后对照。本件只记账：**不改判决、不改退码**，落不下也照旧提交（只出声）。
//
// 口径：
//
//	at            —— RFC3339（本机时区）
//	head          —— 提交后的短 SHA
//	files         —— 本笔落地的件数
//	gate_mode     —— `复用`（同指纹直接引用那一趟）/ `现跑`（真跑了门禁脚本）
//	gate_rc       —— 门禁退码（复用那趟恒 0：复用条件本身就要求「阻断步全 PASS」）
//	gate_seconds  —— 门禁段耗时（物化 + 真跑；复用 = 0）
//	total_seconds —— 整笔墙钟（从进门到落库）
//
// ★ 只记**真落地**的那笔（rc=0）：被拦下的提交若也入表，中位数就把「没跑到提交」的趟混进耗时分布。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// commitPerfPath —— 台账落点（与 `commit_audit.jsonl` 同目录：`stateDirOf()` = `ZERG_STATE_DIR` 或 `~/.zerg/state`）。
func commitPerfPath() string { return filepath.Join(stateDirOf(), "commit-perf.jsonl") }

// commitPerfLine —— 台账一行（字段名即 JSON 键；少一格就无法算「改前/改后」）。
type commitPerfLine struct {
	At           string  `json:"at"`
	Head         string  `json:"head"`
	Files        int     `json:"files"`
	GateMode     string  `json:"gate_mode"`
	GateRC       int     `json:"gate_rc"`
	GateSeconds  float64 `json:"gate_seconds"`
	TotalSeconds float64 `json:"total_seconds"`
	// 归因两格（可选）：提交模式（file/only/removed）与门禁日志目录（日志会被 TTL 清，留着便于对回那一趟）。
	Mode   string `json:"mode,omitempty"`
	LogDir string `json:"log_dir,omitempty"`
}

// appendCommitPerf —— 追加一行（O_APPEND：并发两笔提交不会互相覆盖；一行一 json 便于 `jq -s` 聚合）。
// 目录不在 ⇒ 建（`0o755`，与 state 目录同规）。**返回错误而不 os.Exit / panic**：调用方只告警。
func appendCommitPerf(line commitPerfLine) error {
	p := commitPerfPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("建不了台账目录：%w", err)
	}
	b, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("台账行编不出来：%w", err)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// writeCommitPerf —— 记一笔；**失败只告警**（`⚠` 出声 · 不返回退码 · 调用方判决一字不动）。
func writeCommitPerf(stderr io.Writer, line commitPerfLine) {
	if err := appendCommitPerf(line); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 提交性能台账落不下（%s）：%v —— 判决照旧（本行只记账）\n",
			progName, commitPerfPath(), err)
	}
}

// commitPerfRecorder —— 一笔提交的计时器：`t0` = 进门（门新鲜度闸之前），`gateT0` = 门禁段起点。
//
// ★ 为什么不用「日志目录的 mtime」一类现成时间：那是**别人**写的面（TTL 回收 + 外部门脚本），
// 取不到就是取不到；这里在本进程内掐表，与判决同源。
type commitPerfRecorder struct {
	t0, gateT0 time.Time
	mode       string
	files      int
}

func newCommitPerf(mode string, files int) *commitPerfRecorder {
	now := time.Now()
	return &commitPerfRecorder{t0: now, gateT0: now, mode: mode, files: files}
}

// gateStart —— 门禁段起点（物化之前打一次；复用那支不打 ⇒ gate_seconds 恒 0）。
func (r *commitPerfRecorder) gateStart() { r.gateT0 = time.Now() }

// done —— 出一行（`gateMode` 取 `复用`/`现跑`；`logDir` 可空）。
func (r *commitPerfRecorder) done(head, gateMode string, gateRC int, logDir string) commitPerfLine {
	return commitPerfLine{
		At:           time.Now().Format(time.RFC3339),
		Head:         head,
		Files:        r.files,
		GateMode:     gateMode,
		GateRC:       gateRC,
		GateSeconds:  roundMillis(time.Since(r.gateT0).Seconds()),
		TotalSeconds: roundMillis(time.Since(r.t0).Seconds()),
		Mode:         r.mode,
		LogDir:       logDir,
	}
}

// roundMillis —— 秒保留到毫秒（台账给人看也够；中位数计算不缺精度，且同一判据跑两遍数字不抖成 15 位）。
func roundMillis(s float64) float64 {
	return float64(int64(s*1000+0.5)) / 1000
}
