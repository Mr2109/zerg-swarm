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
