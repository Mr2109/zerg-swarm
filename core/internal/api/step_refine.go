package api

// step_refine.go —— 「单步撞墙 ⇒ 细分该步」（Mr2109 2026-11-19 拍的阶梯第三条）。
//
// 阶梯（按代价递增，先便宜后贵）：
//   ① 有产出但没跑完  ⇒ 续跑（见 step_loop.go 的 Partial）
//   ② 零产出第 1 次    ⇒ 原样重试（多半是抖动：引擎忙/网关 5xx）
//   ③ 零产出第 2 次    ⇒ 细分该步（本文件）—— 一步装不下，不是它不想做
//   ④ 普通任务零产出 2 次 ⇒ 升级为复合（见 assessTask(forceComposite)）
//
// 边界：细分深度 ≤2、总步数 ≤12、每任务升级 ≤1 次。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

const (
	refineMaxDepth    = 2  // 子步最多再拆一层子步
	refineMaxSteps    = 12 // 总步数上限
	refineChildSteps  = 3  // 一次最多拆成几个子步
	refineMinChildren = 2  // 至少拆成两个才叫"细分"
)

// refinePrompt —— 只给"这一步要做什么"，让它拆，不给答案。
func refinePrompt(task *Task, st *TaskStep) string {
	var b strings.Builder
	b.WriteString("这一步太重，一次跑不完（连续两次零产出）。把它拆成 2–3 个更小的子步。\n\n")
	fmt.Fprintf(&b, "任务：%s\n", truncateRunes(task.Description, 800))
	fmt.Fprintf(&b, "这一步（第 %d 步）：%s\n", st.N, st.Label())
	if strings.TrimSpace(st.Check) != "" {
		fmt.Fprintf(&b, "它的判据：%s\n", st.Check)
	}
	if task.Acceptance != nil && len(*task.Acceptance) > 0 {
		b.WriteString("任务验收：\n")
		for _, a := range *task.Acceptance {
			fmt.Fprintf(&b, "- %s\n", a)
		}
	}
	b.WriteString(`
要求：
1. 子步按执行顺序，各自有独立产物与可跑判据；
2. check 只许以 zerg / go / git / stat / test / cd 开头，不许自然语言，不许只写 ls/status；
   判据**在仓根执行**（Go 模块根是 core/、Rust 是 ui/）⇒ 跑那里的命令要先 cd 进去（例：cd core && go build ./cmd/zerg）；
3. 子步合起来必须覆盖原步的全部工作（只许拆，不许减）；
4. 只输出 JSON，不要解释、不要代码块：
{"steps":[{"do":"...","check":"..."}]}`)
	return b.String()
}

// parseRefineSteps —— 解析细分子步（复用 parseStepPlan 的容忍度）。
func parseRefineSteps(content string) ([]PlanStep, error) {
	raw := strings.TrimSpace(content)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "```")
	if !strings.HasPrefix(raw, "{") {
		if m := planJSONRE.FindString(raw); m != "" {
			raw = m
		}
	}
	var wrap struct {
		Steps []PlanStep `json:"steps"`
	}
	if err := json.Unmarshal([]byte(raw), &wrap); err != nil {
		return nil, fmt.Errorf("细分输出不是合法 JSON：%w", err)
	}
	if len(wrap.Steps) < refineMinChildren || len(wrap.Steps) > refineChildSteps {
		return nil, fmt.Errorf("子步数 %d 不在 %d–%d 之间", len(wrap.Steps), refineMinChildren, refineChildSteps)
	}
	for i, s := range wrap.Steps {
		if strings.TrimSpace(s.Do) == "" || strings.TrimSpace(s.Check) == "" {
			return nil, fmt.Errorf("第 %d 个子步缺 do/check", i+1)
		}
	}
	return wrap.Steps, nil
}

// refineStep —— 把一步换成 2–3 个子步（只拆不减），返回是否真的拆了。
//
// 失败（推理不可用/输出不可解析/超边界）⇒ 返回 false + error，调用方按原样重试，不打死任务。
func (s *MasterScheduler) refineStep(ctx context.Context, task *Task, st *TaskStep) (bool, error) {
	if st.Depth >= refineMaxDepth {
		return false, fmt.Errorf("已是第 %d 层子步（上限 %d），不再拆", st.Depth, refineMaxDepth)
	}
	if len(task.Steps) >= refineMaxSteps {
		return false, fmt.Errorf("任务已有 %d 步（上限 %d），不再拆", len(task.Steps), refineMaxSteps)
	}
	inf := s.chatInfer
	if inf == nil {
		return false, errors.New("推理端未装配")
	}
	cfg := loopcore.Config{MaxRounds: 1, WallClock: 120 * time.Second, RoundTimeout: 110 * time.Second}
	msgs := []map[string]any{{"role": "user", "content": refinePrompt(task, st)}}
	// 拆解只要判断，不需要读盘 ⇒ 无工具回合，避免控制层 403 与多余轮次。
	res := loopcore.Run(ctx, cfg, task.Model, "你是任务规划器：只做拆分判断，不执行。", msgs, loopcore.Deps{Infer: inf})
	if res == nil {
		return false, errors.New("细分回合没有返回")
	}
	if res.Err != "" {
		return false, fmt.Errorf("细分回合失败：%s", res.Err)
	}
	kids, err := parseRefineSteps(res.Content)
	if err != nil {
		return false, err
	}

	idx := -1
	for i := range task.Steps {
		if task.Steps[i].N == st.N {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false, fmt.Errorf("步号 %d 不在任务里", st.N)
	}
	if len(task.Steps)-1+len(kids) > refineMaxSteps {
		return false, fmt.Errorf("拆完会超过 %d 步", refineMaxSteps)
	}
	out := make([]TaskStep, 0, len(task.Steps)+len(kids))
	out = append(out, task.Steps[:idx]...)
	for _, k := range kids {
		out = append(out, TaskStep{
			Kind: "do", Do: k.Do, Check: k.Check, Text: k.Do, Depth: st.Depth + 1,
		})
	}
	out = append(out, task.Steps[idx+1:]...)
	for i := range out {
		out[i].N = i + 1
	}
	task.Steps = out
	log.Printf("✂️ scheduler: task %s 第 %d 步过重 ⇒ 细分为 %d 个子步（depth=%d，总步 %d）",
		task.ID, st.N, len(kids), st.Depth+1, len(task.Steps))
	return true, nil
}
