package cocoon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ── 升级状态机（虫茧 3a · 骨架） ──────────────────────────────────────

// UpgradeStep — 状态机的六个步骤。
const (
	StepPlan     = "plan"
	StepStartNew = "start_new"
	StepProbe    = "probe"
	StepSwap     = "swap"
	StepDrain    = "drain"
	StepStopOld  = "stop_old"
)

// upgradeSteps — 固定顺序（不可改）。
var upgradeSteps = []string{StepPlan, StepStartNew, StepProbe, StepSwap, StepDrain, StepStopOld}

// UpgradeOptions — 状态机输入（显式传参，不依赖 app.go）。
type UpgradeOptions struct {
	AppDir       string
	Commit       string
	Version      string
	Actor        string
	DeploymentID string
	// 批准闸（3b）：true ⇒ 执行前 CheckUpgradeApproval（无 approved 即拒）。
	RequireApproval bool
	// 回滚（3c）：Probe 检查新实例（nil=跳过）；Rollback 反向 flip（nil=视为成功）；
	//   Unrecovered 回滚后未恢复项（env/数据）。
	Probe       func() error
	Rollback    func(reason error, ps *PreState) error
	Unrecovered []string
}

// ── Precheck ──────────────────────────────────────────────────────────

// Precheck 返回错误列表；非空即拒绝升级。
func Precheck(appDir, newVersion string) []error {
	var errs []error

	// 1) 磁盘余量 < 1 GiB ⇒ 拒。
	const minFreeBytes int64 = 1 << 30
	free, err := diskFreeBytes(appDir)
	if err != nil {
		errs = append(errs, fmt.Errorf("precheck: 磁盘读取失败: %w", err))
	} else if free < minFreeBytes {
		errs = append(errs, fmt.Errorf("precheck: 磁盘余量 %d < %d（不足，拒升级）", free, minFreeBytes))
	}

	// 2) 目录里有 migrations/ 且无 snapshot/ ⇒ 拒（提示先快照）。
	migDir := filepath.Join(appDir, "migrations")
	if fi, statErr := os.Stat(migDir); statErr == nil && fi.IsDir() {
		snapDir := filepath.Join(appDir, "snapshot")
		if _, statErr := os.Stat(snapDir); os.IsNotExist(statErr) {
			errs = append(errs, fmt.Errorf("precheck: 有 migrations/ 但无 snapshot/，先快照再升级"))
		}
	}

	return errs
}

// diskFreeBytes — 可测试的磁盘查询；测试里替换此变量。
var diskFreeBytes = func(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return int64(st.Bsize) * int64(st.Bavail), nil
}

// ── 状态机 ────────────────────────────────────────────────────────────

// RunUpgrade 跑完整 6 步状态机；每步成功落一条事件，失败落 failed 事件并停。
func RunUpgrade(opts UpgradeOptions) error {
	if opts.AppDir == "" {
		return fmt.Errorf("upgrade: AppDir 为空")
	}

	evPath := EventsPath(opts.AppDir)

	// Precheck。
	if errs := Precheck(opts.AppDir, opts.Version); len(errs) > 0 {
		return fmt.Errorf("upgrade: precheck 失败: %v", errs[0])
	}

	// 批准闸（3b）：RequireApproval ⇒ 无 approved 事件即拒（fail-closed）。
	if opts.RequireApproval {
		if err := CheckUpgradeApproval(opts.AppDir, opts.Commit, ""); err != nil {
			return err
		}
	}

	// ★ 2026-12-14（助手实测）：**不要**在外层再套 withLock(evPath) —— AppendEvent 自己每次
	//   都 withLock(evPath)（非重入 flock）⇒ 外层持锁再调 AppendEvent 会自锁死（实测 600s 超时）。
	//   锁粒度交给 AppendEvent（每次追加一把），这里顺序跑 6 步即可。
	for _, step := range upgradeSteps {
		kind := stepEventKind(step)
		ev := &AppEvent{
			Kind:         kind,
			Commit:       opts.Commit,
			Version:      opts.Version,
			Actor:        opts.Actor,
			DeploymentID: opts.DeploymentID,
		}
		if _, err := AppendEvent(evPath, ev); err != nil {
			failedEv := &AppEvent{Kind: EventFailed, Commit: opts.Commit, Version: opts.Version, Actor: opts.Actor, DeploymentID: opts.DeploymentID}
			_, _ = AppendEvent(evPath, failedEv)
			return fmt.Errorf("upgrade step %q: %w", step, err)
		}
		// 3c：plan 步写 pre_state（回滚用）。
		if step == StepPlan {
			ps := &PreState{RunID: opts.DeploymentID, State: "running"}
			if ps.RunID == "" {
				ps.RunID = fmt.Sprintf("run-%d", time.Now().UnixNano())
			}
			if werr := WritePreState(opts.AppDir, ps); werr != nil {
				return fmt.Errorf("upgrade step %q: 写 pre_state 失败: %w", step, werr)
			}
		}
		// 3c：probe 失败 ⇒ 自动回滚（反向 flip + 证据）。
		if step == StepProbe && opts.Probe != nil {
			if perr := opts.Probe(); perr != nil {
				return runUpgradeRollback(evPath, opts, perr)
			}
		}
	}

	return nil
}

// stepEventKind — 把步骤映射到事件 kind（用 events.go 已有枚举）。
func stepEventKind(step string) AppEventKind {
	switch step {
	case StepPlan:
		return EventDeployRequested
	case StepStartNew:
		return EventStarted
	case StepProbe:
		return EventProbed
	case StepSwap:
		return EventSwapped
	case StepDrain:
		return EventDrained
	case StepStopOld:
		return EventStopped
	default:
		return EventFailed
	}
}

// ── 锁超时包装 ────────────────────────────────────────────────────────

// ErrUpgradeLockTimeout — 升级锁超时。
var ErrUpgradeLockTimeout = errors.New("cocoon: 升级锁超时（900s）")

func withLockTimeout(path string, timeout time.Duration, fn func() error) error {
	done := make(chan error, 1)
	go func() {
		done <- withLock(path, true, fn)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return ErrUpgradeLockTimeout
	}
}
