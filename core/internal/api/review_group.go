package api

// review_group.go —— 2026-12-15（Mr2109：单一数据源，UI 不再自己算人工审分组）
//
// 病：UI 在前端按「status 字符串 + 待合并集 + impl 是否存在」自己推「人工审 n」，
//     与后端 reviewable 口径各算一套 ⇒ 同屏数字对不上（17 / 21 vs 6）。
// 治：后端在 GET /api/tasks 的每个任务副本上给一个 review_group 字段（唯一口径），
//     UI 只按该字段渲染与计数。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// computeReviewGroups —— 唯一口径：
//
//	manual_review        → "manual_review"
//	done 且 merge-state pending（非 superseded） → "merge_pending"
//	done 的 idea-* 且未派生 impl-<cid>、同 cid 的 decide 未 cancelled → "idea_waiting_code"
//	其余 → 不写（空）
func computeReviewGroups(tasks []*Task, pendingIDs map[string]bool) map[string]string {
	allSlices := map[string]bool{}
	cancelledDecide := map[string]bool{}
	for _, t := range tasks {
		if t == nil {
			continue
		}
		allSlices[t.SliceID] = true
		if strings.HasPrefix(t.SliceID, "decide-") && t.Status == "cancelled" {
			cancelledDecide[strings.TrimPrefix(t.SliceID, "decide-")] = true
		}
	}
	out := map[string]string{}
	for _, t := range tasks {
		if t == nil {
			continue
		}
		switch {
		case t.Status == StatusManualReview:
			out[t.ID] = "manual_review"
		case t.Status == StatusDone && pendingIDs[t.ID]:
			out[t.ID] = "merge_pending"
		case t.Status == StatusDone && strings.HasPrefix(t.SliceID, "idea-"):
			cid := strings.TrimPrefix(t.SliceID, "idea-")
			if !allSlices["impl-"+cid] && !cancelledDecide[cid] {
				out[t.ID] = "idea_waiting_code"
			}
		}
	}
	return out
}

// readMergePendingIDs —— 读 <state>/merge-state.json 的 pending（非 superseded）任务 id 集。
// 文件缺失/坏 ⇒ 空集（不编数据）。
func readMergePendingIDs() map[string]bool {
	p := filepath.Join(codeoptStateDir(), "merge-state.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return map[string]bool{}
	}
	var doc struct {
		Items []struct {
			Task  string `json:"task"`
			State string `json:"state"`
			Flag  string `json:"flag"`
		} `json:"items"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return map[string]bool{}
	}
	out := map[string]bool{}
	for _, it := range doc.Items {
		if it.State == "pending" && it.Flag != "superseded" && it.Task != "" {
			out[it.Task] = true
		}
	}
	return out
}
