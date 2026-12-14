package cocoon

// request.go — 任务交付 → 待批变更集（虫茧 4-2）。
//
// RequestUpgrade 把「某应用要升到 commit/version」落成一条待批 ChangeSet，
// 并在 events.jsonl 追加一条 deploy_requested 事件（requested_by=zerg）。
// 审批流程见 approval.go / events.go（本件不依赖 approval.go 是否存在）。

import (
	"encoding/json"
	"time"
)

// ChangeSet — 待批的升级请求。
type ChangeSet struct {
	AppID       string `json:"app_id"`
	Commit      string `json:"commit"`
	Version     string `json:"version"`
	RequestedBy string `json:"requested_by"`
	At          string `json:"at"`
	Status      string `json:"status"` // pending / approved / rejected
}

// RequestUpgrade — 生成 pending ChangeSet；eventsPath 非空时追加 deploy_requested 事件。
func RequestUpgrade(appID, commit, version, eventsPath string) (*ChangeSet, error) {
	cs := &ChangeSet{
		AppID:       appID,
		Commit:      commit,
		Version:     version,
		RequestedBy: "zerg",
		At:          time.Now().UTC().Format(time.RFC3339),
		Status:      "pending",
	}
	if eventsPath != "" {
		payload, err := json.Marshal(cs)
		if err != nil {
			return cs, err
		}
		e := &AppEvent{
			Kind:    AppEventKind("deploy_requested"),
			Commit:  commit,
			Version: version,
			Actor:   "zerg",
			Payload: payload,
		}
		if _, err := AppendEvent(eventsPath, e); err != nil {
			return cs, err
		}
	}
	return cs, nil
}
