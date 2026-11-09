// flow_run.go —— `zerg flow run`：审查件缺就现补，然后整条交回 plan run（T6d）。
//
// 为什么不是「串四条命令」（两路只读勘察的结论 · 2026-11-10）：
//
//	· edge-node（定位）：✗ 硬串四个命令面 handler —— 它们各自重解析 inv.args、自带旗标校验，
//	  串起来要喂四个合成的 inv，最容易在参数层翻车；正解是复用底层入口。
//	· Mr2109（契约）：先钉死 --model / --host 的缺省与退码边界，否则与 plan run 的闸门语义打架。
//
// 父代读盘核实的事实：planRun()（plan_run.go:394-466）内部已经串好
// ① 机检 → ② 验签 → ③ 陈旧 → ④' 审查闸 → ④ 消费 → 执行，且审查闸刻意排在消费**之前**
// （防把一次性批烧掉）。⇒ 本命令的真增量只有一件：**审查件不存在时，先现补一份**。
// 其余一步都不重写 —— 全部交回 planRun()。
//
// 退码：0 = 执行成功 · 1 = 审查没过（reject / need_more / unparsed）或跑到一半对不上 ·
// 2 = 前置不满足（机检判红 / 缺 --yes / 该现审却没给 --model --host）
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const flowRunUsage = "zerg flow run <计划件> [--model <名>] [--host <机>] [--sig <批件>] [--json <字段>] [--dry-run | --yes]"

func cmdFlowRun(inv *invocation, stdout, stderr io.Writer) int {
	planPath, rc := approvalPlanArgOf(inv, stderr)
	if rc != exitOK {
		return rc
	}
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return flowRunErr(stderr, "计划件读不出来："+err.Error())
	}
	chkDoc, err := planCheckLoad(raw)
	if err != nil {
		return flowRunErr(stderr, "计划件不是合法意图件："+err.Error())
	}
	// ① 机检：复用 plan_check 的判据（✗ 在本件重写十九条）。
	if findings := planCheckFindings(chkDoc, planCommandRoots()); len(findings) > 0 {
		for _, f := range findings {
			fmt.Fprintf(stderr, "  %s\n", f.line())
		}
		return flowRunErr(stderr, fmt.Sprintf("① 机检：%d 处判红（首处：%s）—— 先改件，再 `zerg plan check <件>` 复核",
			len(findings), findings[0].line()))
	}
	planID := strings.TrimSpace(chkDoc.PlanID)
	if planID == "" {
		return flowRunErr(stderr, "计划件缺 plan_id —— 审查件与批件都无从定身份")
	}
	rev := flowRevisionOf(chkDoc)
	doc, err := planRunLoad(raw)
	if err != nil {
		return flowRunErr(stderr, "执行视图读不出来："+err.Error())
	}

	model := strings.TrimSpace(inv.modelWant)
	machine := strings.TrimSpace(inv.flagVal("--host"))
	reviewPath := planReviewPath(planID, rev)

	// ② 审查件：盘上没有、而件声明 require_review ⇒ 现补一份。
	// ✗ 让 `require_review: true` 变成死锁 —— 声明必须有审查件，却没有命令能产出。
	rv, rerr := planReviewLoad(planID, rev)
	if rerr != nil {
		return flowRunErr(stderr, "审查件读不出来："+rerr.Error())
	}
	autoReview := false
	switch {
	case rv != nil:
		fmt.Fprintf(stdout, "② 审查：盘上已有审查件（verdict=%s）\n", strings.TrimSpace(rv.Verdict))
	case doc.RequireReview:
		autoReview = true
	default:
		fmt.Fprintf(stdout, "② 审查：本件未声明 require_review，跳过（现有审查件：无）\n")
	}
	if autoReview && (model == "" || machine == "") {
		return flowRunErr(stderr, "本件声明 require_review 且盘上没有审查件 ⇒ 现审需要 --model 与 --host（✗ 壳自己猜审查者，「谁审的」会不可追）")
	}

	if inv.dryRun {
		if autoReview {
			fmt.Fprintf(stdout, "（干跑）审查件缺 ⇒ 真跑会先起只读会话现审（%s@%s）→ %s\n", model, machine, reviewPath)
		}
		fmt.Fprintf(stdout, "（干跑）件：%s · plan_id=%s · 步数 %d · 批件 %s；零副作用：不审、不跑、不消费\n",
			planPath, planID, len(doc.Steps), flowRunSigPath(inv, planID))
		return exitOK
	}
	if autoReview {
		fmt.Fprintf(stdout, "② 审查：盘上没有审查件 ⇒ 先起只读会话现审（%s@%s）\n", model, machine)
		if rc := flowRunAutoReview(planPath, model, machine, stderr); rc != exitOK {
			return rc
		}
	}
	// 走过现审之后，用同一把尺重新判一次（approve 也要能追溯 input_digest）。
	if why, _ := planReviewGate(planID, rev, doc.RequireReview); why != "" {
		fmt.Fprintf(stderr, "%s: ④ 审查：%s（审查件 %s）\n", progName, why, reviewPath)
		return exitFail
	}

	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}

	// ③④⑤ 验签 / 陈旧 / 消费 / 执行：全部交回 planRun（本件不重写任何一段）。
	opts := planRunOpts{DryRun: false, Stdout: stdout, Stderr: stderr}
	var trail bytes.Buffer
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		opts.Stdout = &trail
	}
	sigPath := flowRunSigPath(inv, planID)
	rc = planRun(planPath, sigPath, opts)
	if !inv.jsonGiven {
		return rc
	}
	status := "rejected"
	switch rc {
	case exitOK:
		status = "ok"
	case exitFail:
		status = "partial"
	}
	if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
		"plan_id": planID, "plan_path": planPath, "sig_path": sigPath,
		"mode": "run", "status": status, "rc": strconv.Itoa(rc),
		"output": strings.TrimRight(trail.String(), "\n"),
	}); jrc != exitOK {
		return jrc
	}
	return rc
}

// flowRunSigPath —— 批件路径：`--sig` 优先，其次按 plan_id 推默认落点（同 plan run 口径）。
func flowRunSigPath(inv *invocation, planID string) string {
	sigPath := strings.TrimSpace(inv.flagVal("--sig"))
	if sigPath == "" {
		return approvalSigPathOf(planID)
	}
	if p, e := filepath.Abs(sigPath); e == nil {
		return p
	}
	return sigPath
}

// flowRunAutoReview —— 现审：起一条 `flow review` 子命令（✗ 在本件复制一遍喂料/解析逻辑）。
//
// 只读会话 + 落审查件都在 flow review 里；本函数只负责「起它、看退码」，
// 判 verdict 仍由调用方的 planReviewGate 做（一处口径，✗ 两处各判）。
func flowRunAutoReview(planPath, model, machine string, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		return flowRunErr(stderr, "取不到自身可执行件："+err.Error())
	}
	cmd := exec.Command(self, "flow", "review", planPath, "--model", model, "--host", machine, "--yes")
	// 子命令的人面输出一律走 stderr：本命令的 stdout 契约只有「将要做什么 / 最终 rc」。
	cmd.Stdout = stderr
	cmd.Stderr = stderr
	if cerr := cmd.Run(); cerr != nil {
		fmt.Fprintf(stderr, "%s: 现审失败：%v（先修审查件再跑 flow run；✗ 别把 unparsed 当没意见）\n", progName, cerr)
		return exitFail
	}
	return exitOK
}

func flowRunErr(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	return exitUsage
}
