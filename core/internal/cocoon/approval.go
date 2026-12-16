package cocoon

import (
	"encoding/json"
	"errors"
	"fmt"
)

// approval.go — 批准闸（虫茧 3b）。
//
// 语义（设计 v0.7 §五）：
//   · RequestUpgrade 落 deploy_requested（pending 变更集）
//   · ApproveUpgrade 落 approved 事件（批准人 ≠ 发起人）
//   · CheckUpgradeApproval 执行前四点校验（fail-closed）：
//       ① approved_by 存在且 ≠ requested_by
//       ② approved_commit == 当前 head
//       ③ change_set_sha == 当前变更集 sha（批准后代码一变 ⇒ 批准失效）
//       ④ 该 app 无进行中的升级（单飞）

var (
	ErrApprovalRequired  = errors.New("cocoon: 批准闸：没有 approved 事件（fail-closed）")
	ErrApprovalMismatch  = errors.New("cocoon: 批准闸校验不过")
	ErrUpgradeInProgress = errors.New("cocoon: 该 app 有进行中的升级（单飞）")
)

// ApprovalPayload — approved 事件的 payload。
type ApprovalPayload struct {
	ApprovedBy     string `json:"approved_by"`
	ApprovedCommit string `json:"approved_commit"`
	ChangeSetSHA   string `json:"change_set_sha"`
}

// ParseApprovalPayload — 解 approved 事件的 payload（CLI 读回执用）。
func ParseApprovalPayload(payload []byte, out *ApprovalPayload) error {
	if out == nil {
		return fmt.Errorf("approval: out 为 nil")
	}
	if len(payload) == 0 {
		return fmt.Errorf("approval: payload 为空")
	}
	return json.Unmarshal(payload, out)
}

// ApproveUpgrade — 对最近一条 deploy_requested 写下 approved 事件（批准人≠发起人）。
func ApproveUpgrade(appDir, approvedBy string) (*AppEvent, error) {
	evs, err := LoadEvents(EventsPath(appDir))
	if err != nil {
		return nil, err
	}
	var cs *ChangeSet
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Kind == EventDeployRequested {
			var c ChangeSet
			if json.Unmarshal(evs[i].Payload, &c) == nil {
				if c.ChangeSetSHA == "" {
					c.ChangeSetSHA = ChangeSetSHA256(c.AppID, c.Commit, c.Version)
				}
				cs = &c
			}
			break
		}
	}
	if cs == nil {
		return nil, fmt.Errorf("%w: 没有待批的 deploy_requested", ErrApprovalRequired)
	}
	if approvedBy == "" {
		return nil, fmt.Errorf("%w: approved_by 为空", ErrApprovalMismatch)
	}
	if approvedBy == cs.RequestedBy {
		return nil, fmt.Errorf("%w: 批准人＝发起人（%s）", ErrApprovalMismatch, approvedBy)
	}
	payload, err := json.Marshal(ApprovalPayload{ApprovedBy: approvedBy, ApprovedCommit: cs.Commit, ChangeSetSHA: cs.ChangeSetSHA})
	if err != nil {
		return nil, err
	}
	ev := &AppEvent{Kind: EventApproved, Commit: cs.Commit, Version: cs.Version, Actor: "daemon", Payload: payload}
	return AppendEvent(EventsPath(appDir), ev)
}

// CheckUpgradeApproval — 执行前校验（四点，fail-closed）。
func CheckUpgradeApproval(appDir, currentCommit, currentChangeSetSHA string) error {
	evs, err := LoadEvents(EventsPath(appDir))
	if err != nil {
		return err
	}
	if len(evs) == 0 {
		return ErrApprovalRequired
	}
	var cs *ChangeSet
	csIdx := -1
	apIdx := -1
	var approved *ApprovalPayload
	for i := len(evs) - 1; i >= 0; i-- {
		switch evs[i].Kind {
		case EventDeployRequested:
			if cs == nil {
				var c ChangeSet
				if json.Unmarshal(evs[i].Payload, &c) == nil {
					if c.ChangeSetSHA == "" {
						c.ChangeSetSHA = ChangeSetSHA256(c.AppID, c.Commit, c.Version)
					}
					cs, csIdx = &c, i
				}
			}
		case EventApproved:
			if approved == nil {
				var p ApprovalPayload
				if json.Unmarshal(evs[i].Payload, &p) == nil {
					approved, apIdx = &p, i
				}
			}
		}
	}
	if cs == nil || approved == nil || apIdx < csIdx {
		return ErrApprovalRequired
	}
	if approved.ApprovedBy == "" || approved.ApprovedBy == cs.RequestedBy {
		return fmt.Errorf("%w: 批准人无效/等于发起人", ErrApprovalMismatch)
	}
	if approved.ApprovedCommit != currentCommit {
		return fmt.Errorf("%w: approved_commit(%s) ≠ 当前 head(%s)", ErrApprovalMismatch, approved.ApprovedCommit, currentCommit)
	}
	if currentChangeSetSHA == "" {
		currentChangeSetSHA = ChangeSetSHA256(cs.AppID, currentCommit, cs.Version)
	}
	if approved.ChangeSetSHA != currentChangeSetSHA {
		return fmt.Errorf("%w: change_set_sha 不符（批准后代码变了）", ErrApprovalMismatch)
	}
	// ④ 单飞：approved 之后若已起过升级且没有终态 ⇒ 进行中
	inProg := false
	for i := apIdx + 1; i < len(evs); i++ {
		switch evs[i].Kind {
		case EventStarted, EventDeployStartedLegacy, EventProbed, EventSwapped, EventDrained:
			inProg = true
		case EventStopped, EventFailed, EventRolledBack, EventRollbackIncomplete:
			inProg = false
		}
	}
	if inProg {
		return ErrUpgradeInProgress
	}
	return nil
}
