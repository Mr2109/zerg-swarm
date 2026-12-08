package api

// step_assess.go —— 「评估回合」（Mr2109 2026-11-19 定）。
//
// 命题：一个任务是**普通任务**还是**复合任务（几步）**，由对话自己判定，不由系统预设。
// 所以任务进执行器后先跑一回合「只读评估」：
//   - 这一回合**不挂任何工具**（loopcore.Run 只给 Infer、Tools/Exec 全空）⇒ 物理上只读，
//     不是靠提示词求它别写；
//   - 产出机器可解析的 JSON：{kind: simple|composite, inherit: bool, why: string, steps:[{do,check}]}；
//   - 解析失败 ⇒ 按 simple 跑（一步），并把「评估输出不可解析」记进 Notes —— 不打死任务。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

// StepPlan —— 评估回合的判定结果。
type StepPlan struct {
	Kind       string     `json:"kind"`    // simple | composite
	Inherit    bool       `json:"inherit"` // true = 沿用任务现有步（已带判据，不必重拆）
	Why        string     `json:"why"`
	Steps      []PlanStep `json:"steps"`
	OutputKind string     `json:"output_kind,omitempty"` // 沿用任务性质：code / doc（空 = 未声明，按 do 文本兜底）
}

// PlanStep —— 拆出来的一步。
type PlanStep struct {
	Do         string `json:"do"`
	Check      string `json:"check"`
	OutputKind string `json:"output_kind,omitempty"` // 性质：code / doc（空 = 未声明，按 do 文本兜底）
}

// assessmentPrompt —— 评估回合的提示词（只给判定所需信息，不给答案）。
func assessmentPrompt(task *Task) string {
	var b strings.Builder
	b.WriteString("你是任务规划器。**只做判断，不执行任何操作**。\n\n")
	if task.ForceComposite {
		b.WriteString("⚠ 这个任务此前被判为「一次能交付」，但连续两次零产出跑不出来 ⇒ 本次必须 kind=\"composite\"，至少 2 步。\n\n")
	}
	fmt.Fprintf(&b, "任务描述：\n%s\n\n", strings.TrimSpace(task.Description))
	if task.Acceptance != nil && len(*task.Acceptance) > 0 {
		b.WriteString("验收判据：\n")
		for _, a := range *task.Acceptance {
			fmt.Fprintf(&b, "- %s\n", a)
		}
		b.WriteString("\n")
	}
	if len(task.Steps) > 0 {
		b.WriteString("任务现有步骤（可能来自早期兜底，仅供参考）：\n")
		for _, s := range task.Steps {
			fmt.Fprintf(&b, "- [%d] do=%s check=%s\n", s.N, s.Label(), s.Check)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, `判定要求：
1. 若一件事一次就能交付（单点改动、单条结论），kind="simple"，steps 留空数组。
2. 若需要多段独立交付（各自有产物与判据），kind="composite"，给出 %d 步以内、按执行顺序的步骤。
3. 判据命令**在仓根执行**：本仓 Go 模块根是 core/、Rust 是 ui/ ⇒ 要跑那里的命令必须先 cd 进去（例：cd core && go build ./cmd/zerg）。
4. 每一步都必须有 do（做什么，一句，动词开头）与 check（能真跑的判据命令）：
   check 只许以 zerg / go / git / stat / test / cd 开头；不许写「自己看看」「大概」这类自然语言，
   不许只写 ls / status 这种纯列举。收口步的 check 可用 test -s <报告绝对路径>。
5. 若任务现有步骤已经够用（每步都有 do 与 check），可返回 inherit=true 表示沿用它，不必重拆。
6. **改码类**任务倾向按「改码 → 编译 → 跑测」切成 3 步：第一步 do=改哪一处（check 用 zerg code find <新符号>），
   第二步 do=编译（check 用 cd core && go build ./...），第三步 do=跑相关用例（check 用 cd core && go test ./<包> -run <用例> -count=1）。
   三块各自有产物与判据 ⇒ 中间的失败不会被裹进同一格里。

只输出一个 JSON 对象，不要任何解释文字、不要 markdown 代码块：
{"kind":"simple|composite","inherit":false,"why":"一句理由","steps":[{"do":"...","check":"..."}]}`, refineMaxSteps)
	return b.String()
}

var planJSONRE = regexp.MustCompile(`(?s)\{.*\}`)

// parseStepPlan —— 从模型输出里抠 JSON（容忍前后噪声与代码块围栏）。
func parseStepPlan(content string) (*StepPlan, error) {
	raw := strings.TrimSpace(content)
	if raw == "" {
		return nil, errors.New("评估回合没有产出")
	}
	// 去掉 markdown 围栏
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "```")
	if !strings.HasPrefix(raw, "{") {
		if m := planJSONRE.FindString(raw); m != "" {
			raw = m
		}
	}
	var p StepPlan
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, fmt.Errorf("评估输出不是合法 JSON：%w", err)
	}
	p.Kind = strings.ToLower(strings.TrimSpace(p.Kind))
	if p.Kind != "simple" && p.Kind != "composite" {
		return nil, fmt.Errorf("评估输出的 kind 非法：%q", p.Kind)
	}
	if p.Kind == "composite" {
		if len(p.Steps) == 0 {
			return nil, errors.New("composite 却没有给步骤")
		}
		if len(p.Steps) > 12 {
			return nil, fmt.Errorf("步数 %d 超过上限 12", len(p.Steps))
		}
		for i, s := range p.Steps {
			if strings.TrimSpace(s.Do) == "" {
				return nil, fmt.Errorf("第 %d 步缺 do", i+1)
			}
			if strings.TrimSpace(s.Check) == "" {
				return nil, fmt.Errorf("第 %d 步缺 check", i+1)
			}
		}
	}
	return &p, nil
}

// assessTask —— 跑一次只读评估回合（不挂工具）。
//
// 失败（引擎不可用 / 输出不可解析）由调用方决定兜底：这里只返回 error，不擅自改任务。
func (s *MasterScheduler) assessTask(ctx context.Context, task *Task) (*StepPlan, error) {
	inf := s.chatInfer
	if inf == nil {
		return nil, errors.New("推理端未装配（chatInfer=nil）")
	}
	cfg := loopcore.Config{
		MaxRounds:    6, // 允许读几处代码/账本再判定；但不给无限游荡
		WallClock:    300 * time.Second,
		RoundTimeout: 240 * time.Second,
	}
	aprompt := assessmentPrompt(task)
	// 证据面：用系统自己的结构化预检索（按 slice_id/steps 的专名找代码），不猜自然语言。
	var acc []string
	if task.Acceptance != nil {
		acc = *task.Acceptance
	}
	if ev := prefetchWithBudget(task.SliceID, task.Steps, acc, 2*time.Second); strings.TrimSpace(ev) != "" {
		aprompt += "\n\n## 系统预检索到的仓内证据（供判定用）\n" + ev + "\n"
	}
	msgs := []map[string]any{{"role": "user", "content": aprompt}}
	// ★ 只读的**正确**含义（Mr2109 2026-11-19 纠正）：读需要工具，写才禁。
	//   所以：工具表照给（否则它读不到代码，只能凭描述猜），但执行口逐个判
	//   `isReadOnlyToolCall`，写类一律拒 —— 拒在**执行口**，不是靠提示词求它别写。
	roExec := func(ectx context.Context, name string, args map[string]any) (string, string, error) {
		if !loopcore.IsReadOnlyToolCall(name, args) {
			return "", "", fmt.Errorf("评估回合只读：拒绝写操作 %q（本回合只能读）", name)
		}
		return chatKernelToolExec(ectx, name, args)
	}
	res := loopcore.Run(ctx, cfg, task.Model,
		"你是任务规划器：可以读代码与账本取证，但**不许改任何东西**（写操作会被拒）。",
		msgs, loopcore.Deps{Infer: inf, Tools: chat.BuildToolsParam(), Exec: roExec})
	// 控制层默认 block 会把 `zerg` 工具整体拦下（403 control_blocked）——那是安全面，不改它。
	// 拦下时降级：不给工具重跑一次；证据由系统预检索注入（真读盘，不是让模型猜）。
	if res != nil && res.Err != "" && strings.Contains(res.Err, "control_blocked") {
		log.Printf("⚠️ scheduler: task %s 评估回合工具被控制层拦下 ⇒ 改为无工具重跑（带预检索证据）", task.ID)
		res = loopcore.Run(ctx, cfg, task.Model, "你是任务规划器，只做判断，不执行。", msgs, loopcore.Deps{Infer: inf})
	}
	if res == nil {
		return nil, errors.New("评估回合没有返回")
	}
	if res.Err != "" {
		return nil, fmt.Errorf("评估回合失败：%s", res.Err)
	}
	plan, err := parseStepPlan(res.Content)
	if err != nil {
		return nil, err
	}
	log.Printf("🧭 scheduler: task %s 评估 ⇒ kind=%s inherit=%v steps=%d（%s）",
		task.ID, plan.Kind, plan.Inherit, len(plan.Steps), truncateRunes(plan.Why, 40))
	return plan, nil
}

// applyPlan —— 把评估结果落到任务上（只改结构，不动 done/evidence）。
//
// 返回是否走步循环（simple ⇒ false）。
func applyPlan(task *Task, plan *StepPlan) bool {
	if plan == nil {
		return len(task.Steps) > 0 && !stepsShellLike(task.Steps)
	}
	task.Structure = plan.Kind
	if plan.Kind == "simple" {
		// 普通任务：清掉兜底步，走单回合
		task.Steps = nil
		return false
	}
	if plan.Inherit && len(task.Steps) > 0 && !stepsShellLike(task.Steps) {
		return true // 沿用现有步
	}
	steps := make([]TaskStep, 0, len(plan.Steps))
	for i, ps := range plan.Steps {
		ck := ps.Check
		WarnDomainConflict(task, i+1, ps.Do, ck)
		if id, bad := JudgePatternViolation(ck); bad && (id == "vacuous-list" || id == "bad-target-tmp" || id == "test-not-run") {
			log.Printf("🟡 scheduler: 评估给的判据命中规则 %s ⇒ 置空按无判据：%s", id, truncateRunes(ck, 50))
			ck = ""
		}
		steps = append(steps, TaskStep{
			N: i + 1, Kind: "do", Do: ps.Do, Check: ck, Text: ps.Do,
			OutputKind: ps.OutputKind, Doc: strings.EqualFold(ps.OutputKind, "doc"),
		})
	}
	task.Steps = steps
	return true
}
