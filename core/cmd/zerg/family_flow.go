// family_flow.go —— `zerg flow` 族（V1 只有 `flow append` 一条）。
//
// 为什么要有这一族（flow v0.7 §T5）：复合任务流的核心承诺是「计划是长出来的」——
// 一开始只有两三步，跑到一半才知道下一步该干什么。要做到这点，追加必须：
//
//	① 只增不改 —— 已签过的老步一个字节都不许动（机检 ⑲ 用父件 hash + 逐字比对来咬）；
//	② 可追责   —— 每一版是一个**独立文件**（plan.r2.json），父件永远留在盘上，
//	              就算这一版被改坏了，上一版仍是完整证据（✗ 原地改同一个文件）；
//	③ 有版本号 —— 件里写 revision，消费账的键是 (plan_id, revision)（T5a 已备好），
//	              所以 r1 跑过不影响 r2，r2 也不会顶替 r1。
//
// 本命令**只做**「读父件 → 校验 → 写新件」三件事；机检十八条先跑一遍，不绿就一个字节都不写。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const flowAppendUsage = "zerg flow append <计划件> --step-file <新步件> [--note <为什么追加>] [--json <字段>] --yes"

// flowRevisionRe —— `r<正整数>`；✗ 收 r0 / R1 / r01（两套写法会让消费键分裂）。
var flowRevisionRe = regexp.MustCompile(`^r([1-9][0-9]*)$`)

// flowAppendErr —— 用法/校验类失败统一走这里（退码 2 · 不给结论）。
func flowAppendErr(inv *invocation, stderr io.Writer, msg string) int {
	if inv != nil {
		inv.setErr("usage", "spec_invalid", msg)
	}
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	return exitUsage
}

// cmdFlowAppend —— `zerg flow append`：在父件末尾追加步，落成新的 revision 件。
func cmdFlowAppend(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		fmt.Fprintf(stderr, "%s: 用法：%s\n", progName, flowAppendUsage)
		return flowAppendErr(inv, stderr, "flow append 要恰好一件计划件（多给 / 不给都不做）")
	}
	parentPath, err := filepath.Abs(strings.TrimSpace(inv.args[0]))
	if err != nil {
		return flowAppendErr(inv, stderr, "计划件路径解析失败："+err.Error())
	}
	stepFile := strings.TrimSpace(inv.flagVal("--step-file"))
	if stepFile == "" {
		fmt.Fprintf(stderr, "%s: 用法：%s\n", progName, flowAppendUsage)
		return flowAppendErr(inv, stderr, "缺 `--step-file <新步件>`（要追加的步从这件读）")
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}

	parentBytes, err := os.ReadFile(parentPath)
	if err != nil {
		return flowAppendErr(inv, stderr, "父件读不出来："+err.Error())
	}
	pdoc, err := planCheckLoad(parentBytes)
	if err != nil {
		return flowAppendErr(inv, stderr, "父件不是合法意图件："+err.Error())
	}
	planID := strings.TrimSpace(pdoc.PlanID)
	if planID == "" {
		return flowAppendErr(inv, stderr, "父件缺 plan_id —— 追加出来的件会失去身份")
	}
	if len(pdoc.Steps) == 0 {
		return flowAppendErr(inv, stderr, "父件没有步 —— 追加没有起点（先写一份带步的 r1）")
	}

	raw, err := os.ReadFile(stepFile)
	if err != nil {
		return flowAppendErr(inv, stderr, "新步件读不出来："+err.Error())
	}
	newSteps, err := flowParseNewSteps(raw)
	if err != nil {
		return flowAppendErr(inv, stderr, "新步件不是合法 JSON："+err.Error())
	}
	if len(newSteps) == 0 {
		return flowAppendErr(inv, stderr, "新步件里一步都没有 —— 这次追加没有内容")
	}

	// 步号接续：父件有 k 步 ⇒ 新步从 k+1 起，给了号就必须对上（✗ 让作者跳号）。
	merged := make([]planCheckStep, 0, len(pdoc.Steps)+len(newSteps))
	merged = append(merged, pdoc.Steps...)
	next := len(merged) + 1
	for i := range newSteps {
		if newSteps[i].Step == nil {
			n := next
			newSteps[i].Step = &n
		}
		if got := *newSteps[i].Step; got != next {
			return flowAppendErr(inv, stderr, fmt.Sprintf(
				"新步第 %d 条自报 step=%d，但接续位置是 %d（✗ 跳号 / 重号）", i+1, got, next))
		}
		merged = append(merged, newSteps[i])
		next++
	}

	parentRev := flowRevisionOf(pdoc)
	if parentRev == "" {
		parentRev = "r1" // 老件没有版本位 ⇒ 视作基线 r1
	}
	newRev, err := flowNextRevision(parentRev)
	if err != nil {
		return flowAppendErr(inv, stderr, err.Error())
	}

	digest := planSHA256Of(parentBytes)
	doc := map[string]any{
		"plan_id":       planID,
		"revision":      newRev,
		"parent_plan":   parentPath,
		"parent_digest": digest,
		"steps":         merged,
		"total":         len(merged),
	}
	if note := strings.TrimSpace(inv.flagVal("--note")); note != "" {
		doc["revision_note"] = note
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return flowAppendErr(inv, stderr, "新件序列化失败："+err.Error())
	}
	out = append(out, '\n')

	// 机检先跑：不绿 ⇒ 件根本不落盘（✗ 写一份自己都过不了机检的 r(N)）。
	ldoc, lerr := planCheckLoad(out)
	if lerr != nil {
		return flowAppendErr(inv, stderr, "新件读不回来（内部错误）："+lerr.Error())
	}
	if findings := planCheckFindings(ldoc, planCommandRoots()); len(findings) > 0 {
		fmt.Fprintf(stderr, "%s: 新件机检未过（%d 条）⇒ 不落件：\n", progName, len(findings))
		for i, f := range findings {
			if i >= 6 {
				fmt.Fprintf(stderr, "  …另 %d 条\n", len(findings)-i)
				break
			}
			fmt.Fprintf(stderr, "  %s\n", f.line())
		}
		return exitUsage
	}

	outPath := flowRevisionPath(parentPath, newRev)
	if _, err := os.Stat(outPath); err == nil {
		return flowAppendErr(inv, stderr, "目标件已存在："+outPath+"（✗ 覆盖已落盘的版本）")
	} else if !os.IsNotExist(err) {
		return flowAppendErr(inv, stderr, "目标位置探不到："+err.Error())
	}
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		return flowAppendErr(inv, stderr, "新件落盘失败："+err.Error())
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		row := map[string]string{
			"path":          outPath,
			"revision":      newRev,
			"parent":        parentPath,
			"parent_digest": digest,
			"steps":         strconv.Itoa(len(merged)),
			"plan_id":       planID,
		}
		return emitSelected(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row}, nil)
	}
	fmt.Fprintf(stdout, "✓ 已追加 %d 步 ⇒ %s（%s · 共 %d 步）\n",
		len(newSteps), outPath, newRev, len(merged))
	fmt.Fprintf(stdout, "  父件 %s 一个字节没动（sha256 %s…）\n", parentPath, planLedgerSHA16(digest))
	fmt.Fprintf(stdout, "  下一步：zerg plan check %s\n", outPath)
	return exitOK
}

// flowParseNewSteps —— 新步件：收 `[...]` 与 `{"steps":[...]}` 两种形状（与意图件同口径）。
func flowParseNewSteps(b []byte) ([]planCheckStep, error) {
	trim := strings.TrimSpace(string(b))
	if trim == "" {
		return nil, fmt.Errorf("件是空的")
	}
	if strings.HasPrefix(trim, "[") {
		var steps []planCheckStep
		if err := json.Unmarshal([]byte(trim), &steps); err != nil {
			return nil, err
		}
		return steps, nil
	}
	var holder struct {
		Steps []planCheckStep `json:"steps"`
	}
	if err := json.Unmarshal([]byte(trim), &holder); err != nil {
		return nil, err
	}
	return holder.Steps, nil
}

// flowRevisionOf —— 件自报的版本：优先 `sig_revision`（签名绑定的那一版，防件自吹），
// 其次 `revision`；两者都没有 ⇒ 空串（老件）。
func flowRevisionOf(doc planCheckDoc) string {
	if v := strings.TrimSpace(doc.SigRevision); v != "" {
		return v
	}
	return strings.TrimSpace(doc.Revision)
}

// flowNextRevision —— rN ⇒ r(N+1)；形态不对 ⇒ 报错（✗ 猜一个版本号继续走）。
func flowNextRevision(rev string) (string, error) {
	m := flowRevisionRe.FindStringSubmatch(strings.TrimSpace(rev))
	if m == nil {
		return "", fmt.Errorf("现有版本号 %q 不合 `r<正整数>` 形态 ⇒ 认不出下一版是几", rev)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return "", fmt.Errorf("现有版本号 %q 解析不出来", rev)
	}
	return "r" + strconv.Itoa(n+1), nil
}

// flowRevisionPath —— 新件落点：同目录、名字去掉旧的 `.rN` 尾巴再加 `.rN.json`。
//
//	plan.json      → plan.r2.json
//	plan.r1.json   → plan.r2.json
//	plan.foo.json  → plan.foo.r2.json
func flowRevisionPath(parentPath, rev string) string {
	dir := filepath.Dir(parentPath)
	base := strings.TrimSuffix(filepath.Base(parentPath), filepath.Ext(parentPath))
	if m := regexp.MustCompile(`^(.*)\.r[1-9][0-9]*$`).FindStringSubmatch(base); m != nil {
		base = m[1]
	}
	if base == "" {
		base = "plan"
	}
	return filepath.Join(dir, base+"."+rev+".json")
}

// ── T6a：异体审查的**喂料件**（系统侧现算 · 只陈述事实）────────────────────────────
//
// 为什么必须先有这一件（v0.5 §S2 原则）：审查者拿到的若是提案者的自述（"我做完了、符合计划"），
// 它只会顺着点头。喂料件只写**盘上现在是什么**：声明是什么、现算是什么、回执记了什么、
// 机检判了哪几条 —— 一处结论性措辞都不写，让审查者自己去判断。
//
// 三条硬线：
//  ① 每个产物都**现算 sha256**（✗ 引提案者的数字）；
//  ② 回执只照抄（done/partial/not_run/running），✗ 推断「大概跑过了」；
//  ③ 机检判词原样附上（✗ 摘成"都绿"这种结论）。

const flowReviewInputUsage = "zerg flow review-input <计划件> [--receipt <回执件>] [--out <件>] [--json <字段>] [--yes]"

// cmdFlowReviewInput —— 生成审查喂料件（只读 · 零副作用，除 --out 落件）。
func cmdFlowReviewInput(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		fmt.Fprintf(stderr, "%s: 用法：%s\n", progName, flowReviewInputUsage)
		return flowAppendErr(inv, stderr, "flow review-input 要恰好一份计划件")
	}
	planPath, err := filepath.Abs(strings.TrimSpace(inv.args[0]))
	if err != nil {
		return flowAppendErr(inv, stderr, "计划件路径解析失败："+err.Error())
	}
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return flowAppendErr(inv, stderr, "计划件读不出来："+err.Error())
	}
	doc, err := planCheckLoad(raw)
	if err != nil {
		return flowAppendErr(inv, stderr, "计划件不是合法意图件："+err.Error())
	}
	planID := strings.TrimSpace(doc.PlanID)
	if planID == "" {
		return flowAppendErr(inv, stderr, "计划件缺 plan_id —— 喂料件无从定身份")
	}

	// 回执：--receipt 显式给；否则按 (plan_id, revision) 推断（与 plan run 同一口径）。
	var rcpt *planReceipt
	if p := strings.TrimSpace(inv.flagVal("--receipt")); p != "" {
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return flowAppendErr(inv, stderr, "回执件读不出来："+rerr.Error())
		}
		var r planReceipt
		if jerr := json.Unmarshal(b, &r); jerr != nil {
			return flowAppendErr(inv, stderr, "回执件不是合法 JSON："+jerr.Error())
		}
		rcpt = &r
	} else if r, rerr := planReceiptLoad(planID, flowRevisionOf(doc)); rerr == nil && r != nil {
		rcpt = r
	}

	md := flowBuildReviewInput(planPath, raw, doc, rcpt, planCheckFindings(doc, planCommandRoots()))

	if out := strings.TrimSpace(inv.flagVal("--out")); out != "" {
		p, aerr := filepath.Abs(out)
		if aerr != nil {
			return flowAppendErr(inv, stderr, "落点解析失败："+aerr.Error())
		}
		if werr := os.WriteFile(p, []byte(md), 0o644); werr != nil {
			return flowAppendErr(inv, stderr, "喂料件落盘失败："+werr.Error())
		}
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			return emitSelected(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{{
				"path": p, "plan_id": planID, "revision": flowRevisionOf(doc),
				"bytes": strconv.Itoa(len(md)), "sha256": planSHA256Of([]byte(md)),
			}}, nil)
		}
		fmt.Fprintf(stdout, "✓ 喂料件 ⇒ %s（%d 字节 · sha256 %s…）\n", p, len(md), planLedgerSHA16(planSHA256Of([]byte(md))))
		return exitOK
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return emitSelected(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{{
			"path": "", "plan_id": planID, "revision": flowRevisionOf(doc),
			"bytes": strconv.Itoa(len(md)), "sha256": planSHA256Of([]byte(md)),
		}}, nil)
	}
	fmt.Fprint(stdout, md)
	return exitOK
}

// flowBuildReviewInput —— 拼喂料件正文（纯函数 · 便于判据件直接喂夹具）。
func flowBuildReviewInput(planPath string, raw []byte, doc planCheckDoc, rcpt *planReceipt, findings []planFinding) string {
	var b strings.Builder
	rev := flowRevisionOf(doc)
	if rev == "" {
		rev = "（未声明）"
	}
	fmt.Fprintf(&b, "# 审查喂料件 · %s · %s\n\n", doc.PlanID, rev)
	b.WriteString("> 本件由系统现算生成：只陈述盘上事实（声明 / 现算 / 回执 / 机检判词），\n")
	b.WriteString("> **不含提案者的任何自述**。审查者请据此独立判断。\n\n")

	fmt.Fprintf(&b, "## 1 版本与身份\n\n")
	fmt.Fprintf(&b, "- 计划件：`%s`\n", planPath)
	fmt.Fprintf(&b, "- 计划件 sha256：`%s`\n", planSHA256Of(raw))
	if p := strings.TrimSpace(doc.ParentPlan); p != "" {
		fmt.Fprintf(&b, "- 父件：`%s`\n- 父件声明摘要：`%s`\n", p, doc.ParentDigest)
		if pb, err := os.ReadFile(p); err == nil {
			got := planSHA256Of(pb)
			verdict := "✓ 与声明一致"
			if got != strings.TrimSpace(doc.ParentDigest) {
				verdict = "✗ 与声明不一致（父件已被改动）"
			}
			fmt.Fprintf(&b, "- 父件**现算**摘要：`%s` ⇒ %s\n", got, verdict)
		} else {
			fmt.Fprintf(&b, "- 父件**现算**摘要：✗ 读不出来（%v）\n", err)
		}
	} else {
		b.WriteString("- 父件：无（这是首版）\n")
	}
	if doc.RequireReview {
		b.WriteString("- 审查要求：**必须审过才跑**（require_review · 在已签件里）\n")
	} else {
		b.WriteString("- 审查要求：未声明（有审查件则按其判）\n")
	}
	if ps := strings.TrimSpace(doc.ProposerSession); ps != "" || strings.TrimSpace(doc.ProposerModel) != "" {
		fmt.Fprintf(&b, "- 提案者（声明 · 未经系统核验）：会话 %s · 模型 %s · 机器 %s\n",
			flowOrDash(doc.ProposerSession), flowOrDash(doc.ProposerModel), flowOrDash(doc.ProposerMachine))
	} else {
		b.WriteString("- 提案者：未声明（无法核验「审查者是否同一路」）\n")
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "## 2 每一步（声明 vs 现算）\n\n")
	for i, s := range doc.Steps {
		n := i + 1
		if s.Step != nil {
			n = *s.Step
		}
		fmt.Fprintf(&b, "### 步 %d\n\n", n)
		fmt.Fprintf(&b, "- 命令：`%s`\n", strings.TrimSpace(s.Cmd))
		fmt.Fprintf(&b, "- 声明效果：%s · 期望退码：%s\n", flowOrDash(s.Effect), intOrDash(s.ExpectRC))
		if deps := intsText(s.Needs); deps != "" {
			fmt.Fprintf(&b, "- 依赖：%s\n", deps)
		}
		if chk := strings.TrimSpace(s.CheckCmd); chk != "" {
			fmt.Fprintf(&b, "- 自检：`%s` · 期望退码 %s\n", chk, intOrDash(s.CheckExpectRC))
		}
		if len(s.Outputs) == 0 {
			b.WriteString("- 产物：无声明\n")
		} else {
			b.WriteString("\n| 产物 | 路径 | 契约 sha256 | 盘上现算 | 判定 |\n|---|---|---|---|---|\n")
			names := make([]string, 0, len(s.Outputs))
			for k := range s.Outputs {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, nm := range names {
				o := s.Outputs[nm]
				got, verdict := "—", "（未声明 sha256）"
				if pb, err := os.ReadFile(strings.TrimSpace(o.Path)); err == nil {
					got = planSHA256Of(pb)
					if want := strings.ToLower(strings.TrimSpace(o.ExpectSHA256)); want != "" {
						if got == want {
							verdict = "✓ 相符"
						} else {
							verdict = "✗ 不符"
						}
					}
				} else {
					got, verdict = "✗ 读不出来", "✗ 产物不在盘上"
				}
				fmt.Fprintf(&b, "| %s | `%s` | `%s` | `%s` | %s |\n",
					nm, o.Path, flowOrDash(o.ExpectSHA256), got, verdict)
			}
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## 3 过程账（照抄 · ✗ 推断）\n\n")
	if rcpt == nil {
		b.WriteString("- 无回执：这一版**一次都没跑过**\n\n")
	} else {
		fmt.Fprintf(&b, "- done：%s\n", idsText(rcpt.Done))
		fmt.Fprintf(&b, "- partial：%s\n", idsTextNotes(rcpt.Partial))
		fmt.Fprintf(&b, "- not_run：%s\n", idsText(rcpt.NotRun))
		if rcpt.Running != nil {
			fmt.Fprintf(&b, "- running：%s（崩在飞 · 结果未确认）\n", rcpt.Running.ID)
		} else {
			b.WriteString("- running：无\n")
		}
		fmt.Fprintf(&b, "- 守恒：total=%d ⟷ done+partial+not_run=%d\n\n",
			rcpt.Total, len(rcpt.Done)+len(rcpt.Partial)+len(rcpt.NotRun))
	}

	fmt.Fprintf(&b, "## 4 机检判词（%d 条 · 原样）\n\n", len(findings))
	if len(findings) == 0 {
		// ✗ 不能写「全过」：审查模型实测把它读成「计划已经跑通了」，与「无回执」撞成"矛盾"。
		// 只陈述可核事实 —— 机检判的是**计划件本身**，与执行与否无关。
		b.WriteString("- 机检十九条：**均未报红**（只判计划件本身；与是否执行过无关）\n")
	} else {
		for _, f := range findings {
			fmt.Fprintf(&b, "- %s\n", f.line())
		}
	}
	return b.String()
}

func flowOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func intOrDash(p *int) string {
	if p == nil {
		return "—"
	}
	return strconv.Itoa(*p)
}

func intsText(v []int) string {
	if len(v) == 0 {
		return ""
	}
	parts := make([]string, 0, len(v))
	for _, n := range v {
		parts = append(parts, strconv.Itoa(n))
	}
	return strings.Join(parts, ", ")
}

func idsText(steps []planReceiptStep) string {
	if len(steps) == 0 {
		return "（无）"
	}
	parts := make([]string, 0, len(steps))
	for _, s := range steps {
		parts = append(parts, s.ID)
	}
	return strings.Join(parts, ", ")
}

func idsTextNotes(steps []planReceiptStep) string {
	if len(steps) == 0 {
		return "（无）"
	}
	parts := make([]string, 0, len(steps))
	for _, s := range steps {
		if strings.TrimSpace(s.Note) == "" {
			parts = append(parts, s.ID)
			continue
		}
		parts = append(parts, s.ID+"（"+s.Note+"）")
	}
	return strings.Join(parts, ", ")
}
