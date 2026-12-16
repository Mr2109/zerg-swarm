package api

// task_report_wire.go —— 把任务账（Task.Steps + 正文）转成渲染输入（S1.3）。
//
// 纪律：**只搬账上的事实**，✗ 不推断 rc：
//   - 步的 rc 只从 `Evidence` 里的 `rc=N` 取（结账三格）；取不到 ⇒ -1（渲染成「—」，且不计锚点）
//   - 锚点只来自 `ArtifactSHA`（sha256=）与真实 rc；✗ 不从模型正文里抓

import (
	"regexp"
	"strings"
)

var evidenceRCPat = regexp.MustCompile(`rc=\s*(-?\d+)`)

// rcFromEvidence —— 从结账证据三格里取 rc；取不到 ⇒ -1（未知，✗ 当 0）。
func rcFromEvidence(ev string) int {
	m := evidenceRCPat.FindStringSubmatch(ev)
	if len(m) != 2 {
		return -1
	}
	n := 0
	neg := false
	s := m[1]
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n
}

// buildReportInput —— 账 → 渲染输入。正文只进 Conclusion（模型自述段），不进证据区。
func buildReportInput(task *Task, modelNote, diffStat string) ReportInput {
	in := ReportInput{
		TaskID:     task.ID,
		Goal:       repFirstLine(task.Description, 120),
		Status:     string(task.Status),
		Machine:    task.Machine,
		Model:      task.Model,
		Nonce:      NewReportNonce(),
		DiffStat:   diffStat,
		Conclusion: strings.TrimSpace(modelNote),
		NotDone:    []string{},
	}
	for _, st := range task.Steps {
		rc := rcFromEvidence(st.Evidence)
		if !st.Done && rc < 0 {
			rc = -1 // 没结账就别说 rc；✗ 用 0 冒充成功
		}
		// ★ F-5：步声明「不适用」= check 写 `na:<原因>` ⇒ 记 NA，不出 rc 锚点。
		naReason, check := "", strings.TrimSpace(st.Check)
		if strings.HasPrefix(strings.ToLower(check), "na:") {
			naReason = strings.TrimSpace(check[len("na:"):])
			if naReason == "" {
				naReason = "未写原因"
			}
			check, rc = "", -1
		}
		do := st.Label()
		if strings.TrimSpace(do) == "" {
			do = "（未写做什么）"
		}
		in.Rows = append(in.Rows, ReportRow{
			Step:     st.N,
			Do:       do,
			Check:    check,
			RC:       rc,
			SHA:      st.ArtifactSHA,
			Artifact: "",
			NA:       naReason,
		})
		if !st.Done {
			in.NotDone = append(in.NotDone, formatNotDone(st))
		}
	}
	if len(in.NotDone) == 0 {
		in.NotDone = []string{"无"}
	}
	return in
}

// formatNotDone —— 未做项原样落一行（断点步号 + 原因，✗ 改写）。
func formatNotDone(st TaskStep) string {
	why := strings.TrimSpace(st.Evidence)
	if why == "" {
		why = "未结账（无证据）"
	}
	return "第" + repItoa(st.N) + "步：" + repFirstLine(why, 80)
}

func repItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func repFirstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}
