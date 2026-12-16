package api

// step_evidence.go —— 取证步的「系统代写证据」（2026-12-13 治本第二步）
//
// 病（实测：意见转化单 …935000）：取证步的模型读了几十条 `件:行`，但**一次也不写盘** ⇒
// 步末判"无产物" ⇒ 整单废（它还白白占了 22 分钟机时）。
// 根因：取证步的产物本应是"它真读到了什么"，而这恰恰**系统手里有**（trace 里每条命令与 rc），
// 却要求模型自己再抄一遍 —— 抄不动就卡死。
// 口径：判据过 + 无产物 ⇒ **系统按 trace 代写 step-<n>.md**（✗ 不编：只列真跑过的命令与 rc），
// 并把 sha 记进步账，让"取证"这件事有可核对的产物。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

type traceEvent struct {
	At   string `json:"at"`
	Tool string `json:"tool"`
	RC   *int   `json:"rc"`
	OK   *bool  `json:"ok"`
	Path string `json:"path"`
}

// systemEvidenceText —— 从 trace 尾部生成证据正文（只列真发生的事：命令类型/rc/落点）。
func systemEvidenceText(taskID string, stepN int, check string, rc int, last int) string {
	p := filepath.Join(statepath.Dir(), "task-trace", taskID+".jsonl")
	raw, err := os.ReadFile(p)
	var evs []traceEvent
	if err == nil {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) > last {
			lines = lines[len(lines)-last:]
		}
		for _, l := range lines {
			var e traceEvent
			if json.Unmarshal([]byte(l), &e) == nil && strings.TrimSpace(e.Tool) != "" {
				evs = append(evs, e)
			}
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# 第 %d 步 · 系统代写证据（本步模型未落件，证据由 trace 生成）\n\n", stepN)
	fmt.Fprintf(&sb, "- 判据：%s · rc=%d\n", check, rc)
	fmt.Fprintf(&sb, "- 生成时刻：%s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&sb, "- trace 事件：%d 条（取尾部 %d）\n\n", len(evs), last)
	sb.WriteString("## 本步真跑过的调用（工具 · rc · 落点）\n")
	if len(evs) == 0 {
		sb.WriteString("- （无 trace 事件：本步没有任何工具调用可证）\n")
	}
	for _, e := range evs {
		rcs := "?"
		if e.RC != nil {
			rcs = fmt.Sprintf("%d", *e.RC)
		}
		path := strings.TrimSpace(e.Path)
		if path != "" {
			fmt.Fprintf(&sb, "- %s · rc=%s · %s\n", e.Tool, rcs, path)
		} else {
			fmt.Fprintf(&sb, "- %s · rc=%s\n", e.Tool, rcs)
		}
	}
	return sb.String()
}

// writeSystemStepArtifact —— 代写 step-<n>.md，返回文件 sha256（失败返回空串）。
func writeSystemStepArtifact(task *Task, stepN int, check string, rc int) (string, string) {
	body := systemEvidenceText(task.ID, stepN, check, rc, 40)
	path := stepArtifactPath(task.ID, stepN)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", ""
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return "", ""
	}
	sum := sha256.Sum256([]byte(body))
	return path, hex.EncodeToString(sum[:])
}
