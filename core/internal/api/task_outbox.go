package api

// task_outbox.go —— 收口消息箱（F-19 后半 / F-20 幂等）。
//
// 病：任务收口只写 report.md，**没人通知任何人** —— 实测「跑完一单，聊天里没消息」，
// 要靠人主动 `task ls` / 我起后台命令去查。用户 2026-12-13 明确要「任务结束就收到消息」。
//
// 治：收口时由**系统**写一条消息件（与报告同源：锚点数/未做项都取自账，✗ 不由模型写），
//   Hermes 侧读目录、发完把它搬到 `sent/`：
//     • 幂等键 = `<task_id>__<final_state>`（同一任务同一终态只投一次 —— F-20 的前半）
//     • 写件走 tmp + rename（原子；半截件不会被读到）
//     • 失败也写（降级/中断同样要人知道），`delivered=false` 单独标出
//
// 目录：`<任务根的同级>/outbox`（与 `ZERG_TASK_ROOT` 隔离口径一致，测试不污染真机）。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// outboxMsg —— 一条待投递的收口消息。
type outboxMsg struct {
	Key        string   `json:"key"`
	TaskID     string   `json:"task_id"`
	FinalState string   `json:"final_state"`
	Machine    string   `json:"machine"`
	Model      string   `json:"model"`
	Delivered  bool     `json:"delivered"`   // 账上算不算交付（无证据报告 ⇒ false）
	NoEvidence bool     `json:"no_evidence"` // 锚点不足，只是"可看"
	Anchors    int      `json:"anchors"`
	FileLine   int      `json:"file_line"` // 件:行 锚点数（能不能按行核对）
	NotDone    []string `json:"not_done"`
	ReportPath string   `json:"report_path"`
	At         string   `json:"at"`
	// ★ F-21（2026-12-13）：**摘要与详细版同源** —— 由同一份渲染输入（anchors/notDone/终态）
	//   生成，✗ 不让投递侧另写一套文案逻辑（两套文案必然漂移）。
	Summary string `json:"summary"`
}

// renderReportSummary —— 摘要的唯一实现（与 report.md 同一批事实字段）。
func renderReportSummary(taskID, finalState, machine, model string, delivered, noEvidence bool, anchors, notDone []string) string {
	deliv := "否"
	switch {
	case delivered:
		deliv = "是"
	case noEvidence:
		deliv = "否（无证据）"
	}
	nd := "无"
	switch {
	case len(notDone) == 0:
		nd = "无"
	case len(notDone) <= 2:
		nd = strings.Join(notDone, "；")
	default:
		nd = strings.Join(notDone[:2], "；") + " …(共" + itoaSmall(len(notDone)) + "条)"
	}
	fl := countFileLineAnchors(anchors)
	var b strings.Builder
	fmt.Fprintf(&b, "【任务收口】%s\n", taskID)
	fmt.Fprintf(&b, "· 终态：%s · 算交付：%s\n", finalState, deliv)
	fmt.Fprintf(&b, "· 机器/模型：%s / %s\n", orDash(machine), orDash(model))
	fmt.Fprintf(&b, "· 锚点：%d（件:行 %d）\n", len(anchors), fl)
	fmt.Fprintf(&b, "· 未做项：%s\n", nd)
	if fl > 0 {
		var fileLine []string
		for _, a := range anchors {
			if outboxFileLinePat.MatchString(a) {
				fileLine = append(fileLine, a)
			}
		}
		take := fileLine
		if len(take) > 3 {
			take = take[:3]
		}
		fmt.Fprintf(&b, "· 件:行明细：%s\n", strings.Join(take, "；"))
		if fl > 3 {
			fmt.Fprintf(&b, "· …(共%d个)\n", fl)
		}
	}
	return b.String()
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

var outboxFileLinePat = regexp.MustCompile(`[A-Za-z0-9_./\-]+\.(go|rs|md|sh|json|py|yml|yaml|tmpl):\d+`)

// outboxDir —— 与任务根同级（`ZERG_TASK_ROOT` 设了就跟它走）。
func outboxDir() string {
	return filepath.Join(filepath.Dir(taskWorkRoot()), "outbox")
}

// countFileLineAnchors —— 锚点里「件:行」类的个数（能按行核对的才算）。
func countFileLineAnchors(anchors []string) int {
	n := 0
	for _, a := range anchors {
		if outboxFileLinePat.MatchString(a) {
			n++
		}
	}
	return n
}

// writeOutboxEntry —— 落一条收口消息件（原子写；同键覆盖 = 幂等）。
func writeOutboxEntry(task *Task, finalState string, delivered, noEvidence bool, anchors []string, notDone []string, reportPath string) {
	if task == nil || strings.TrimSpace(task.ID) == "" || strings.TrimSpace(finalState) == "" {
		return
	}
	// ★ 2026-12-13（实测：一条任务发 3 条消息）：只有**真终态**才写收口回执。
	//   waiting_retry / stall 是过程态（已有一条"停滞提示"覆盖），发它们等于把"当时还没好"的
	//   旧结论也推给人 —— 实测 10 条回执里 6 条是过程态。
	switch strings.ToLower(strings.TrimSpace(finalState)) {
	case "done", "failed", "cancelled", "terminated", "stall":
	default:
		return
	}
	dir := outboxDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	key := task.ID + "__" + finalState
	msg := outboxMsg{
		Key:        key,
		TaskID:     task.ID,
		FinalState: finalState,
		Machine:    task.Machine,
		Model:      task.Model,
		Delivered:  delivered,
		NoEvidence: noEvidence,
		Anchors:    len(anchors),
		FileLine:   countFileLineAnchors(anchors),
		NotDone:    notDone,
		ReportPath: reportPath,
		At:         time.Now().Format(time.RFC3339),
	}
	msg.Summary = renderReportSummary(task.ID, finalState, task.Machine, task.Model, delivered, noEvidence, anchors, notDone)
	if strings.TrimSpace(reportPath) != "" {
		msg.Summary += "· 报告：" + reportPath + "\n"
	}
	raw, err := json.MarshalIndent(msg, "", "  ")
	if err != nil {
		return
	}
	tmp := filepath.Join(dir, "."+key+".json.tmp")
	final := filepath.Join(dir, key+".json")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
	}
}
