package main

// task_audit.go —— `zerg task audit <id>`：一条命令给出「跑过的任务」五格验收。
//
// 为什么要有它（2026-12-12 Mr2109 定）：接手一条跑过的任务，原来要在六处手拼
// （state / 轨迹 / 产物 / worktree diff / 判据 / 缺口），每次都靠记性；
// 记漏一处就会出现「看着 done、其实没产物」或「trace=0 却报告说做完了」。
//
// 只读：不写任务账、不跑验收命令（要跑命令显式加 `--run-check`）。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// taskAuditTrace —— 轨迹文件里一行（只取判定要用的键）。
type taskAuditTrace struct {
	At    string `json:"at"`
	Event string `json:"event"`
	Tool  string `json:"tool"`
	Path  string `json:"path"`
}

func cmdTaskAudit(inv *invocation, stdout, stderr io.Writer) int {
	id := ""
	for _, a := range inv.args {
		if a != "" && !strings.HasPrefix(a, "-") {
			id = a
			break
		}
	}
	if id == "" {
		inv.setErr("usage", "missing_task_id", "缺少任务 id")
		fmt.Fprintf(stderr, "%s: `task audit` 要一个任务 id（例：%s task audit task-1797084052209089000）\n", progName, progName)
		return exitUsage
	}

	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账：%v\n", progName, err)
		return exitBlocked
	}
	rawMap, _, _ := taskDoneFind(doc, id)
	if rawMap == nil {
		inv.setErr("blocked", "task_not_found", id+" 不在任务账上")
		fmt.Fprintf(stderr, "%s: 任务账里找不到 %s（`%s task ls --where 'id=%s'` 核一下）\n", progName, id, progName, id)
		return exitBlocked
	}
	raw, _ := json.Marshal(rawMap)

	var t struct {
		ID           string   `json:"id"`
		Status       string   `json:"status"`
		Machine      string   `json:"machine"`
		Model        string   `json:"model"`
		SliceID      string   `json:"slice_id"`
		GapID        string   `json:"gap_id"`
		WorktreePath string   `json:"worktree_path"`
		Acceptance   []string `json:"acceptance"`
		Steps        []struct {
			N     int    `json:"n"`
			Kind  string `json:"kind"`
			Label string `json:"label"`
			State string `json:"state"`
		} `json:"steps"`
	}
	_ = json.Unmarshal(raw, &t)

	stateDir := statepath.Dir()
	traceFile := filepath.Join(stateDir, "task-trace", id+".jsonl")
	artDir := filepath.Join(stateDir, "zerg-tasks", id)

	// ── ① 状态格
	statusLine := fmt.Sprintf("%s · 机器 %s · 模型 %s", dash(t.Status), dash(t.Machine), dash(t.Model))
	if t.SliceID != "" {
		statusLine += " · 片 " + t.SliceID
	}
	if t.GapID != "" {
		statusLine += " · 缺口 " + t.GapID
	} else {
		statusLine += " · 缺口 无关联"
	}

	// ── ② 轨迹格
	var traceN int
	var last taskAuditTrace
	var staleS int64 = -1
	if fi, e := os.Stat(traceFile); e == nil {
		staleS = int64(time.Since(fi.ModTime()).Seconds())
		if b, e2 := os.ReadFile(traceFile); e2 == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				ln = strings.TrimSpace(ln)
				if ln == "" {
					continue
				}
				var ev taskAuditTrace
				if json.Unmarshal([]byte(ln), &ev) == nil {
					traceN++
					last = ev
				}
			}
		}
	}
	silent := staleS < 0 || staleS > 600
	traceLine := fmt.Sprintf("%d 条事件", traceN)
	if traceN > 0 {
		traceLine += fmt.Sprintf(" · 最后 %s/%s", dash(last.Event), dash(last.Tool))
		if last.Path != "" {
			traceLine += " · " + last.Path
		}
	}
	if staleS >= 0 {
		traceLine += fmt.Sprintf(" · 静默 %ds", staleS)
	} else {
		traceLine += " · 无轨迹文件"
	}

	// ── ③ 产物格
	var reportBytes int64
	reportFirst := ""
	var stepFiles []string
	if ents, e := os.ReadDir(artDir); e == nil {
		for _, en := range ents {
			name := en.Name()
			if name == "report.md" {
				if fi, e2 := en.Info(); e2 == nil {
					reportBytes = fi.Size()
				}
				if b, e2 := os.ReadFile(filepath.Join(artDir, name)); e2 == nil {
					for _, ln := range strings.Split(string(b), "\n") {
						if s := strings.TrimSpace(ln); s != "" {
							reportFirst = truncRunes(s, 60)
							break
						}
					}
				}
				continue
			}
			if strings.HasPrefix(name, "step-") && strings.HasSuffix(name, ".md") {
				stepFiles = append(stepFiles, name)
			}
		}
		sort.Strings(stepFiles)
	}
	artLine := "无 report.md"
	if reportBytes > 0 {
		artLine = fmt.Sprintf("report.md %dB", reportBytes)
		if reportFirst != "" {
			artLine += " · " + reportFirst
		}
	}
	if len(stepFiles) > 0 {
		artLine += fmt.Sprintf(" · 步件 %d 份（%s）", len(stepFiles), truncRunes(strings.Join(stepFiles, ","), 50))
	}

	// ── ④ 改动格（只认 diff，不认整件覆盖）
	wt := strings.TrimSpace(t.WorktreePath)
	if wt == "" {
		if home, e := os.UserHomeDir(); e == nil {
			cand := filepath.Join(home, "zerg-wt", id)
			if fi, e2 := os.Stat(cand); e2 == nil && fi.IsDir() {
				wt = cand
			}
		}
	}
	diffLine := "无工作树"
	var diffFiles int
	if wt != "" {
		out, e := exec.Command("git", "-C", wt, "status", "--porcelain").Output()
		if e == nil {
			var names []string
			for _, ln := range strings.Split(string(out), "\n") {
				if s := strings.TrimSpace(ln); s != "" {
					names = append(names, s)
				}
			}
			diffFiles = len(names)
			// ★ 2026-12-14（Mr2109 实测）：模型已把改动 **commit 在工作树分支上**
			//   （`zerg(task-…) 第N步`）；只数 `git status` 会把它判成「工作树干净 0 件」
			//   ⇒ 真交付被当成没做（差一次被退回）。改动 = 未提交 diff ＋ 分支相对 main 的提交。
			if diffFiles == 0 {
				if out2, e2 := exec.Command("git", "-C", wt, "diff", "--name-only", "main...HEAD").Output(); e2 == nil {
					for _, ln := range strings.Split(string(out2), "\n") {
						if s := strings.TrimSpace(ln); s != "" {
							names = append(names, "分支提交:"+s)
						}
					}
					diffFiles = len(names)
				}
			}
			if diffFiles == 0 {
				diffLine = "工作树干净（0 件）"
			} else {
				diffLine = fmt.Sprintf("%d 件改动：%s", diffFiles, truncRunes(strings.Join(names, " · "), 80))
			}
		} else {
			diffLine = "工作树读不到 git 状态：" + truncRunes(e.Error(), 40)
		}
	}

	// ── ⑤ 判据格
	accLine := "未写判据"
	if len(t.Acceptance) > 0 {
		accLine = fmt.Sprintf("%d 条：%s", len(t.Acceptance), truncRunes(strings.Join(t.Acceptance, " ｜ "), 90))
	}

	// ── 裁决（规则写死，✗ 靠感觉）
	var reasons []string
	switch {
	case reportBytes == 0:
		reasons = append(reasons, "无 report.md（没交付）")
	case traceN == 0:
		reasons = append(reasons, "轨迹 0 条（无从证明它跑过）")
	case silent && (t.Status == "running" || t.Status == "queued"):
		reasons = append(reasons, fmt.Sprintf("在跑却静默 %ds", staleS))
	}
	// ── 两条判据（2026-12-12 Mr2109 拍板）：
	//   ① 可核对锚点（件:行 / rc= / sha256）< 3 ⇒ 待核 —— 回执的特征就是零锚点
	//   ② step-*.md 与 report.md 行重合 > 90% ⇒ 待核 —— 疑似一次落盘复制多份
	//   两条都**只报警**，锚点原值打印出来，人可自判。
	var reportText string
	if reportBytes > 0 {
		if b, e := os.ReadFile(filepath.Join(artDir, "report.md")); e == nil {
			reportText = string(b)
		}
	}
	anchors := countAnchors(reportText)
	if anchors < 3 {
		reasons = append(reasons, fmt.Sprintf("可核对锚点 %d<3（件:行 / rc= / sha256 数不出来）", anchors))
	}
	// ── 增量判据：有锚点但无 件:行 形式 ⇒ 裁决追加「无法按行核对」—— 只报警不阻断。
	if anchors > 0 && len(reAnchorFileLine.FindAllString(reportText, -1)) == 0 {
		reasons = append(reasons, "无法按行核对")
	}
	if len(stepFiles) > 0 && reportText != "" {
		rs := lineSet(reportText)
		for _, sf := range stepFiles {
			if b, e := os.ReadFile(filepath.Join(artDir, sf)); e == nil {
				if r := overlapRatio(rs, lineSet(string(b))); r > 0.9 {
					reasons = append(reasons, fmt.Sprintf("%s 与 report.md 行重合 %.0f%%（疑似同一段复制）", sf, r*100))
					break
				}
			}
		}
	}

	// ── 增量判据：report.md 须含系统渲染标记（32-hex）——缺失或非32-hex ⇒ 待核。
	if reportText != "" && !reReportMark.MatchString(reportText) {
		reasons = append(reasons, "待核：报告非系统渲染")
	}

	verdict := "可接（产物 + 轨迹齐）"
	if len(reasons) > 0 {
		verdict = "待核：" + strings.Join(reasons, "；")
	}

	if inv.flagVal("--json") != "" {
		obj := map[string]any{
			"id": t.ID, "status": t.Status, "machine": t.Machine, "model": t.Model,
			"trace_events": traceN, "stale_s": staleS, "report_bytes": reportBytes,
			"diff_files": diffFiles, "anchors": anchors, "verdict": verdict,
		}
		b, _ := json.MarshalIndent(obj, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return exitOK
	}

	fmt.Fprintf(stdout, "任务 %s\n", id)
	fmt.Fprintf(stdout, "  ① 状态 : %s\n", statusLine)
	fmt.Fprintf(stdout, "  ② 轨迹 : %s\n", traceLine)
	fmt.Fprintf(stdout, "  ③ 产物 : %s\n", artLine)
	fmt.Fprintf(stdout, "  ④ 改动 : %s\n", diffLine)
	fmt.Fprintf(stdout, "  ⑤ 判据 : %s\n", accLine)
	fmt.Fprintf(stdout, "  ⇒ %s\n", verdict)
	fmt.Fprintf(stdout, "（只读；要跑判据命令加 --run-check —— 本轮未跑）\n")
	return exitOK
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// ── 判据助手（文件作用域 · 2026-12-12 Mr2109 拍板「只两条」）──

var (
	reAnchorFileLine = regexp.MustCompile(`[\w./-]+\.(?:go|md|rs|py|sh|json|ya?ml|ts|tsx|sql|txt):\d+`)
	reAnchorRC       = regexp.MustCompile(`rc=\s*-?\d+`)
	reAnchorSHA      = regexp.MustCompile(`sha256=[0-9a-fA-F]{8,}`)
	reReportMark     = regexp.MustCompile(`- 本轮标记：[0-9a-fA-F]{32}`)
)

// countAnchors —— 数一份正文里有多少可核对锚点（✗ 判语义，只数可复核的形状）。
func countAnchors(text string) int {
	return len(reAnchorFileLine.FindAllString(text, -1)) +
		len(reAnchorRC.FindAllString(text, -1)) +
		len(reAnchorSHA.FindAllString(text, -1))
}

// lineSet —— 正文非空行集合（去首尾空白 · 丢 <8 字节噪声行）。
func lineSet(text string) map[string]bool {
	m := map[string]bool{}
	for _, ln := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(ln); len(t) >= 8 {
			m[t] = true
		}
	}
	return m
}

// overlapRatio —— 行重合率（|交集| ÷ |较小集合|；两边空 ⇒ 0）。
func overlapRatio(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	small := a
	if len(b) < len(a) {
		small = b
	}
	inter := 0
	for k := range small {
		if a[k] && b[k] {
			inter++
		}
	}
	return float64(inter) / float64(len(small))
}
