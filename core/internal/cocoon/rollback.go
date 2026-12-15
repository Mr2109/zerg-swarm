package cocoon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// rollback.go — 升级回滚 + 证据（虫茧 3c）。
//
// 语义（设计 v0.7 §五/§六）：
//   · plan 步写下 pre_state.json（run_id/state/proxy_record/created_files/drain_window_s/exit_code）
//   · probe 失败 ⇒ 自动回滚（调 opts.Rollback 反向 flip + 再 probe 由调用方实现）
//   · 恢复不全（Rollback 返回错 或 opts.Unrecovered 非空）⇒ 事件 rollback_incomplete，
//     返回 *RollbackIncompleteError（非 nil ⇒ 命令面退出码非 0），Error() 列出未恢复项
//   · 回滚成功 ⇒ 事件 rolled_back，返回 error（升级本身失败了）

// PreState — pre_state.json 的内容。
type PreState struct {
	RunID        string         `json:"run_id"`
	State        string         `json:"state"`
	ProxyRecord  map[string]any `json:"proxy_record,omitempty"`
	CreatedFiles []string       `json:"created_files,omitempty"`
	DrainWindowS int            `json:"drain_window_s,omitempty"`
	ExitCode     int            `json:"exit_code,omitempty"`
}

// PreStatePath — <appDir>/pre_state.json。
func PreStatePath(appDir string) string {
	return filepath.Join(appDir, "pre_state.json")
}

// WritePreState — 原子写（tmp + rename）。
func WritePreState(appDir string, ps *PreState) error {
	if ps == nil {
		return fmt.Errorf("pre_state 为空")
	}
	b, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return err
	}
	path := PreStatePath(appDir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadPreState — 读 pre_state.json（缺件报错）。
func ReadPreState(appDir string) (*PreState, error) {
	b, err := os.ReadFile(PreStatePath(appDir))
	if err != nil {
		return nil, err
	}
	var ps PreState
	if err := json.Unmarshal(b, &ps); err != nil {
		return nil, err
	}
	return &ps, nil
}

// RollbackIncompleteError — 回滚恢复不全（命令面据此退非 0；Error() 必列未恢复项）。
type RollbackIncompleteError struct {
	Cause       error
	Unrecovered []string
}

func (e *RollbackIncompleteError) Error() string {
	return fmt.Sprintf("cocoon: rollback_incomplete（未恢复项: %v）: %v", e.Unrecovered, e.Cause)
}
func (e *RollbackIncompleteError) Unwrap() error { return e.Cause }

// ErrRollbackFailed — 回滚成功（rolled_back）时 upgrade 的返回错误。
var ErrRollbackFailed = fmt.Errorf("cocoon: 升级失败，已自动回滚")

// runUpgradeRollback — probe/步骤失败后的回滚收尾。
func runUpgradeRollback(evPath string, opts UpgradeOptions, cause error) error {
	ps, _ := ReadPreState(opts.AppDir)
	var unrec []string
	if opts.Rollback != nil {
		if err := opts.Rollback(cause, ps); err != nil {
			unrec = append(unrec, "rollback: "+err.Error())
		}
	}
	// opts.Unrecovered 是调用方声明的「回滚后可能没恢复回来的项」（env / 数据 …）
	unrec = append(unrec, opts.Unrecovered...)

	payload, _ := json.Marshal(map[string]any{"cause": cause.Error(), "unrecovered": unrec})
	if len(unrec) > 0 {
		_, _ = AppendEvent(evPath, &AppEvent{Kind: EventRollbackIncomplete, Commit: opts.Commit, Version: opts.Version, Actor: opts.Actor, DeploymentID: opts.DeploymentID, Payload: payload})
		if ps != nil {
			ps.State = "rollback_incomplete"
			ps.ExitCode = 1
			_ = WritePreState(opts.AppDir, ps)
		}
		return &RollbackIncompleteError{Cause: cause, Unrecovered: unrec}
	}
	_, _ = AppendEvent(evPath, &AppEvent{Kind: EventRolledBack, Commit: opts.Commit, Version: opts.Version, Actor: opts.Actor, DeploymentID: opts.DeploymentID, Payload: payload})
	if ps != nil {
		ps.State = "rolled_back"
		ps.ExitCode = 1
		_ = WritePreState(opts.AppDir, ps)
	}
	return fmt.Errorf("%w: %v", ErrRollbackFailed, cause)
}
