package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestTaskScopePathsRoundTrip —— 片0 判据：scope_paths 三态必须可分。
//
// ① 带 paths ⇒ 非空；② 没给 ⇒ nil（不建树）；③ 显式空数组 ⇒ 非 nil 的空切片（与没给是两件事）。
func TestTaskScopePathsRoundTrip(t *testing.T) {
	type reqShape struct {
		ScopePaths *[]string `json:"scope_paths,omitempty"`
	}

	// ① 带 paths
	var req1 reqShape
	if err := json.Unmarshal([]byte(`{"scope_paths":["core/internal/api","core/cmd/zerg"]}`), &req1); err != nil {
		t.Fatalf("解 JSON 失败：%v", err)
	}
	got1 := derefStrings(req1.ScopePaths)
	if len(got1) != 2 || got1[0] != "core/internal/api" {
		t.Fatalf("带 paths ⇒ 应读到 2 条，实得 %v", got1)
	}

	// ② 没给
	var req2 reqShape
	if err := json.Unmarshal([]byte(`{}`), &req2); err != nil {
		t.Fatalf("解 JSON 失败：%v", err)
	}
	if got := derefStrings(req2.ScopePaths); got != nil {
		t.Fatalf("没给 ⇒ 应为 nil（表示不建树），实得 %v", got)
	}

	// ③ 显式空数组 ≠ 没给
	var req3 reqShape
	if err := json.Unmarshal([]byte(`{"scope_paths":[]}`), &req3); err != nil {
		t.Fatalf("解 JSON 失败：%v", err)
	}
	got3 := derefStrings(req3.ScopePaths)
	if got3 == nil || len(got3) != 0 {
		t.Fatalf("显式空数组 ⇒ 应是非 nil 空切片（与没给区分），实得 nil=%v len=%d", got3 == nil, len(got3))
	}

	// ④ Task 结构体字段落地
	task := Task{ScopePaths: []string{"core/internal/api"}}
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("序列化 Task 失败：%v", err)
	}
	if !strings.Contains(string(raw), `"scope_paths":["core/internal/api"]`) {
		head := string(raw)
		if len(head) > 200 {
			head = head[:200]
		}
		t.Fatalf("Task 序列化缺 scope_paths：%s", head)
	}
}
