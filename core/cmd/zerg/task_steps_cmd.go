package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// taskStepsParse —— 解析任务件 JSON 的 steps 段（§17 taskStepsDoc）。
// 坏 JSON 返回错误（老任务 steps 为空不算错，见 TestTaskStepsParseEmpty）。
func taskStepsParse(raw []byte) (taskStepsDoc, error) {
	var d taskStepsDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return taskStepsDoc{}, fmt.Errorf("steps 段不是合法 JSON：%w", err)
	}
	// ★ 2026-11-18：老件兼容 —— 服务端老 steps 是 {kind,text,done}，没有 n/do。
	// 不补这两格，`task steps` 就显示「0 [ ]] do= · check=」、`task step done --n 1` 报步号不存在。
	for i := range d.Steps {
		if d.Steps[i].N <= 0 {
			d.Steps[i].N = i + 1
		}
		if strings.TrimSpace(d.Steps[i].Do) == "" {
			d.Steps[i].Do = d.Steps[i].Text
		}
	}
	return d, nil
}

// taskStepsRender —— 生成人类可读的步清单与进度文本。
func taskStepsRender(d taskStepsDoc) string {
	var b strings.Builder
	doneCount := 0
	for _, s := range d.Steps {
		if s.Done {
			doneCount++
		}
	}
	total := len(d.Steps)
	undone := total - doneCount
	// 标题同时含 "done N" 与 "/ N" 两格（供断言与人类读数）。
	fmt.Fprintf(&b, "任务 ·步骤 %d 条（done %d / %d 步，未 done %d）\n", total, doneCount, total, undone)
	for _, s := range d.Steps {
		tag := " ]"
		if s.Done {
			tag = "done"
		}
		fmt.Fprintf(&b, "  %d [%s] do=%s · check=%s\n", s.N, tag, s.Do, s.Check)
	}
	return b.String()
}

// cmdTaskSteps —— `zerg task steps <任务id> [--json]`（只读列步）。
func cmdTaskSteps(inv *invocation, stdout, stderr io.Writer) int {
	// ① 位置参数一枚：任务 id。
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task steps` 要一个任务 id（先 `zerg task ls`）\n", progName)
		return exitUsage
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_targets", "只收一个任务 id")
		fmt.Fprintf(stderr, "%s: 只收一个任务 id，收到 %d 个\n", progName, len(inv.args))
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	// ② 读任务件（复用任务库统一读入口）。
	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账：%v\n", progName, err)
		return exitBlocked
	}
	task, _, _ := taskDoneFind(doc, id)
	if task == nil {
		inv.setErr("blocked", "task_not_found", "任务不存在")
		fmt.Fprintf(stderr, "%s: 账里没有任务 %q（`zerg task ls` 看现存 id）\n", progName, id)
		return exitBlocked
	}

	// ③ 取出该任务本身序列化，喂给解析（只认其中的 steps 段）。
	raw, err := json.Marshal(task)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 任务序列化失败：%v\n", progName, err)
		return exitFail
	}
	d, perr := taskStepsParse(raw)
	if perr != nil {
		inv.setErr("blocked", "steps_unparseable", perr.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, perr)
		return exitBlocked
	}

	if len(d.Steps) == 0 {
		fmt.Fprintf(stdout, "任务 %s 没有步清单（老任务，可 task step add 补）\n", id)
		return exitOK
	}

	if inv.flagVal("--json") != "" {
		out := map[string]any{
			"id":         id,
			"steps":      d.Steps,
			"done_count": countDone(d.Steps),
			"total":      len(d.Steps),
		}
		b, err := json.Marshal(out)
		if err != nil {
			inv.setErr("upstream_error", "encode_failed", err.Error())
			fmt.Fprintf(stderr, "%s: JSON 序列化失败：%v\n", progName, err)
			return exitFail
		}
		fmt.Fprintln(stdout, string(b))
		return exitOK
	}

	fmt.Fprint(stdout, taskStepsRender(d))
	return exitOK
}

// countDone —— 数出已 done 的步数（供 --json 与 render 共用）。
func countDone(steps []taskStep) int {
	n := 0
	for _, s := range steps {
		if s.Done {
			n++
		}
	}
	return n
}

// taskStepsDoneGate —— 全步 done 才许 task done。
// 返回 (未完成步号切片, error)；error 非空 = 有步未做完（fail-closed）。
// 规则：
//   - len(d.Steps) == 0 ⇒ nil（老任务没有步清单，维持现状放行）
//   - 有步且全部 Done==true ⇒ nil
//   - 有步且有任一 Done==false ⇒ 返回错误，逐条点名未完成的步号与 do
//
// stepsUncoveredBy —— `--steps-covered` 的解析与覆盖判定（GAP-20261209-11）。
//
// covered 取值：`all` 或逗号分隔的步号（`1,2,3`）。返回**未被覆盖的未 done 步号**。
// 口径：只允许「申报覆盖」未 done 的步；少报一个就返回它（调用方据此拒），✗ 不许模糊放过。
func stepsUncoveredBy(d taskStepsDoc, covered string) ([]int, error) {
	c := strings.ToLower(strings.TrimSpace(covered))
	if c == "" {
		return nil, fmt.Errorf("--steps-covered 为空")
	}
	allow := map[int]bool{}
	if c != "all" {
		for _, part := range strings.Split(c, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			n, err := strconv.Atoi(p)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("--steps-covered 里有非步号：%q", p)
			}
			allow[n] = true
		}
		if len(allow) == 0 {
			return nil, fmt.Errorf("--steps-covered 读不出任何步号")
		}
	}
	var missing []int
	for _, s := range d.Steps {
		if s.Done {
			continue
		}
		if c == "all" || allow[s.N] {
			continue
		}
		missing = append(missing, s.N)
	}
	return missing, nil
}

func taskStepsDoneGate(d taskStepsDoc) error {
	if len(d.Steps) == 0 {
		return nil
	}
	var undone []int
	for _, s := range d.Steps {
		if !s.Done {
			undone = append(undone, s.N)
		}
	}
	if len(undone) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("还有 %d 步未完成：", len(undone)))
	for i, n := range undone {
		if i > 0 {
			b.WriteString("、")
		}
		for _, s := range d.Steps {
			if s.N == n {
				b.WriteString(fmt.Sprintf("N=%d（%s）", n, s.Do))
				break
			}
		}
	}
	return errors.New(b.String() + " ⇒ 拒 task done")
}
