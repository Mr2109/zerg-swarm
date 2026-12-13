package api

// task_report.go —— 任务报告由**系统渲染**（2026-12-13 Mr2109 拍板 · F-1）。
//
// 病根（2026-12-12 实测）：报告由模型正文直写（master_scheduler.go 报告落盘那几行），
// 写成功即 delivered=true ⇒ 模型把"我已落盘 3381 字节"当报告交（实际 553 字节），
// 四个 step 文件与报告 100% 同文，锚点全是编的。
//
// 治：**报告是账的投影**——锚点由 runs 账里的 rc / sha / 件:行 产出，模型只填结论与未做项。
// 三条硬约束（缺一返回错误，调用方按 degraded 处理，✗ 不落 report.md）：
//   ① 必须带 gate 注入的 nonce（防"回执改名"冒充）
//   ② 锚点 ≥3（防"证据注水"与空报告）
//   ③ 未做项必须显式给（允许写"无"），✗ 不许留空让人猜

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"fmt"
	"strings"
	"text/template"
)

//go:embed templates/report.md.tmpl
var reportTemplateFS embed.FS

var reportTmpl = template.Must(template.ParseFS(reportTemplateFS, "templates/report.md.tmpl"))

// ReportRow —— 一步的事实行（全部来自 runs 账，不由模型提供）。
type ReportRow struct {
	Step     int    // 步号
	Do       string // 该步声明要做什么
	Check    string // 判据命令原文
	RC       int    // 真退码
	SHA      string // 产物 sha256（可空）
	Artifact string // 产物路径（可空）
	// ★ F-5（2026-12-13）：步声明「不适用」时必须**带原因**（`na:<原因>`），
	//   渲染成「—（na：原因）」且**不计锚点**。✗ 允许静默空着 —— 空着等于给人猜。
	NA string
}

// ReportInput —— 渲染输入。除 Conclusion / NotDone 外，全部由系统填。
type ReportInput struct {
	TaskID     string
	Goal       string
	Status     string
	Machine    string
	Model      string
	Nonce      string      // gate 每轮注入；空 ⇒ 拒绝渲染
	Rows       []ReportRow // runs 账
	DiffStat   string      // git diff --stat（可空）
	Anchors    []string    // 系统产出的「件:行」类锚点（可空）
	Conclusion string      // 模型只填这一段
	NotDone    []string    // 未做项；允许 ["无"]
}

// reportView —— 模板视图（行内空值在 RenderReport 里已落成「—」，✗ 让空串进报告）。
type reportView struct {
	TaskID, Goal, Status, Machine, Model, Nonce, Conclusion, DiffStat string
	Rows                                                              []ReportRow
	Anchors, NotDone                                                  []string
	NoEvidence                                                        bool
	AnchorN                                                           int
}

// NewReportNonce —— 每轮随机 nonce（16 字节 hex）。gate 记一份，渲染时写进报告，
// 校验时两边比对 ⇒ 手写/改名/paste 旧报告都过不了。
func NewReportNonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// reportAnchors —— 把账里的事实转成锚点（rc= / sha256= / 件:行）。
func reportAnchors(in ReportInput) []string {
	var out []string
	out = append(out, in.Anchors...)
	for _, r := range in.Rows {
		if r.NA != "" {
			continue // ★ F-5：声明不适用（na）的步不出 rc 锚点（✗ 拿"没跑"冒充"通过"）
		}
		if r.Check != "" && r.RC >= 0 {
			out = append(out, fmt.Sprintf("rc=%d", r.RC))
		}
		if r.SHA != "" {
			s := r.SHA
			if len(s) > 12 {
				s = s[:12]
			}
			out = append(out, "sha256="+s)
		}
	}
	// 去重（保序）
	seen := map[string]bool{}
	uniq := out[:0]
	for _, a := range out {
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		uniq = append(uniq, a)
	}
	return uniq
}

// RenderReport —— 严格路径：同一套规则，锚点<3 直接拒（正常任务走这条）。
func RenderReport(in ReportInput) ([]byte, error) {
	body, _, err := renderReport(in, false)
	return body, err
}

// RenderReportLenient —— **降级/失败任务**专用（2026-12-13 Mr2109 拍板 · A 案）：
// 锚点不足时仍渲染，但顶栏强制标「⚠️ 无证据交付 · 可核对锚点 N 个（要求≥3）· 不算交付」，
// 且调用方必须保持 delivered=false。理由：失败任务的报告最需要给人看，
// 但"能看"与"算交付"是两件事 —— 报告出得来，账上不许认。
func RenderReportLenient(in ReportInput) (body []byte, noEvidence bool, err error) {
	return renderReport(in, true)
}

func renderReport(in ReportInput, allowNoEvidence bool) ([]byte, bool, error) {
	if strings.TrimSpace(in.Nonce) == "" {
		return nil, false, fmt.Errorf("报告渲染拒绝：缺 nonce（gate 每轮注入；缺 ⇒ 无法证明是本轮产物）")
	}
	if len(in.Rows) == 0 {
		return nil, false, fmt.Errorf("报告渲染拒绝：零步账（没有 runs 行 ⇒ 报告只能是编的）")
	}
	anchors := reportAnchors(in)
	noEvidence := len(anchors) < 3
	if noEvidence && !allowNoEvidence {
		return nil, false, fmt.Errorf("报告渲染拒绝：可核对锚点 %d<3（rc= / sha256= / 件:行 数不出来）", len(anchors))
	}
	notDone := in.NotDone
	if len(notDone) == 0 {
		return nil, false, fmt.Errorf("报告渲染拒绝：未做项为空（允许写「无」，但不许留空）")
	}

	rows := make([]ReportRow, 0, len(in.Rows))
	for _, r := range in.Rows {
		if r.NA != "" {
			// ★ F-5：不适用必须**看得见原因**，不许渲染成空判据。
			r.Check = "na：" + strings.TrimSpace(r.NA)
			r.RC = -1
		}
		if r.Artifact == "" {
			r.Artifact = "—"
		}
		if r.Check == "" {
			r.Check = "—"
		}
		rows = append(rows, r)
	}
	conclusion := strings.TrimSpace(in.Conclusion)
	if conclusion == "" {
		conclusion = "（模型未给结论）"
	}
	view := reportView{
		TaskID: in.TaskID, Goal: in.Goal, Status: in.Status,
		Machine: in.Machine, Model: in.Model, Nonce: in.Nonce,
		Conclusion: conclusion, DiffStat: strings.TrimSpace(in.DiffStat),
		Rows: rows, Anchors: anchors, NotDone: notDone,
		NoEvidence: noEvidence, AnchorN: len(anchors),
	}
	var b strings.Builder
	if err := reportTmpl.Execute(&b, view); err != nil {
		return nil, false, fmt.Errorf("报告模板执行失败：%w", err)
	}
	return []byte(b.String()), noEvidence, nil
}
