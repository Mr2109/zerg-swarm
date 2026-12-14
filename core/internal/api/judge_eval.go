package api

import (
	"fmt"
	"strings"
)

const (
	// JudgeVerdictPass / JudgeVerdictFail 判决取值（账本只认这两个 + weak/unknown）。
	JudgeVerdictPass = "pass"
	JudgeVerdictFail = "fail"
)

// JudgeEvaluate 独立评估：逐条重跑「已完成步」的判据，全绿才 pass。
//
// 边界（G13）：只读 —— 不写任务状态、不改步、不落产物；写账由调度器在收口处做，
// 这样「生成方（执行步）」与「验证方（重跑判据）」不是同一个动作。
func JudgeEvaluate(task *Task) (string, string) {
	if task == nil {
		return JudgeVerdictFail, "任务为空"
	}
	// ★ 2026-12-14（缺口①同修）：判官重跑判据也要在任务自己的树里（否则工作树产物主树看不见）。
	dir := taskTreeDir(task)
	if len(task.Steps) == 0 {
		// simple 任务没有步：回落到任务书声明的验收判据（acceptance）。
		// 灰度实测：不回落的版本会把所有 simple 任务判「没有任何可跑判据」⇒ 永卡 waiting_retry。
		if task.Acceptance == nil || len(*task.Acceptance) == 0 {
			return JudgeVerdictFail, "任务没有步、也没有验收判据"
		}
		checkedAcc := 0
		for _, ck := range *task.Acceptance {
			if strings.TrimSpace(ck) == "" {
				continue
			}
			rc, _, err := runStepCheckIn(dir, ck, stepCheckTimeout)
			checkedAcc++
			if err != nil || rc != 0 {
				return JudgeVerdictFail, fmt.Sprintf("验收判据未过（rc=%d）：%s", rc, truncateRunes(ck, 60))
			}
		}
		if checkedAcc == 0 {
			return JudgeVerdictFail, "验收判据全为空"
		}
		return JudgeVerdictPass, fmt.Sprintf("%d 条验收判据全绿", checkedAcc)
	}
	checked := 0
	for i := range task.Steps {
		st := &task.Steps[i]
		if !st.Done {
			return JudgeVerdictFail, fmt.Sprintf("第 %d 步未完成", st.N)
		}
		if strings.TrimSpace(st.Check) == "" {
			continue // 无判据的步不参与评估（由产物判定另管）
		}
		rc, _, err := runStepCheckIn(dir, st.Check, stepCheckTimeout)
		checked++
		if err != nil || rc != 0 {
			return JudgeVerdictFail, fmt.Sprintf("第 %d 步判据未过（rc=%d）", st.N, rc)
		}
	}
	if checked == 0 {
		return JudgeVerdictFail, "没有任何可跑判据"
	}
	return JudgeVerdictPass, fmt.Sprintf("%d 条判据全绿", checked)
}
