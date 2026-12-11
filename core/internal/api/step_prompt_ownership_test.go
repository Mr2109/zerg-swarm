// step_prompt_ownership_test.go —— GAP-20261120-01 的判据（步提示必须点名任务归属）。
//
// 病（实测）：提示只写「第 N/M 步」「这是最后一步：要收口」⇒ 任何会话读到都以为是自己的任务，
// 于是改码会话去干别人的「第 3/3 步收口」、越权读别人的 step-2.md。
//
// 判据：
//  1. 首行含任务 ID（会话据此能判「这不是我的任务」）；
//  2. 最后一步那句也含任务 ID；
//  3. 非最后一步那句同样含任务 ID（✗ 只改一处）；
//  4. 步目标/判据内容本身照旧保留（别为了点名把内容改丢）。
package api

import (
	"strings"
	"testing"
)

func TestStepPromptNamesTask(t *testing.T) {
	task := &Task{
		ID: "task-1799999999999999999",
		Steps: []TaskStep{
			{N: 1, Do: "第一步活", Check: "echo ok"},
			{N: 2, Do: "第二步活", Check: "echo ok"},
		},
	}

	first := stepPrompt(task, 0)
	if !strings.Contains(first, task.ID) {
		t.Fatalf("① 首行必须点名任务 ID，实得：%s", first)
	}
	if !strings.Contains(first, "第一步活") || !strings.Contains(first, "echo ok") {
		t.Fatalf("④ 步目标/判据不许因点名而丢失，实得：%s", first)
	}
	if !strings.Contains(first, task.ID) || !strings.Contains(first, "不是") {
		t.Fatalf("③ 非最后一步那句必须带任务 ID，实得：%s", first)
	}

	last := stepPrompt(task, 1)
	if !strings.Contains(last, task.ID) || !strings.Contains(last, "最后一步") {
		t.Fatalf("② 最后一步那句必须带任务 ID，实得：%s", last)
	}
}
