package quota

import (
	"fmt"
	"strings"
)

// HitLog 一次撞线/放行判定要落的全部字段（评审 B1：缺 hit_rule 就解释不了「为什么是这个上限」）
type HitLog struct {
	TS          int64 // unix 秒
	TaskID      string
	SessionID   string
	Model       string
	Machine     string
	Tier        string
	Window      string
	WindowStart int64
	Used        int64
	Estimate    int64
	Limit       int64
	HitRule     string // 命中的配置行（精确 / 通配哪条 / default）
	Decision    string // "allow" / "reject" / "overshoot_complete"
	Source      string // 恒为 "quota_window"（与既有 token_budget 区分，评审 B6）
}

// FormatHitLog 输出单行 key=value（空格分隔），字段顺序固定、值里的空格换成下划线
func FormatHitLog(h HitLog) string {
	v := func(s string) string {
		return strings.ReplaceAll(s, " ", "_")
	}
	return fmt.Sprintf(
		"ts=%d task_id=%s session_id=%s model=%s machine=%s tier=%s window=%s window_start=%d used=%d estimate=%d limit=%d hit_rule=%s decision=%s source=quota_window",
		h.TS,
		v(h.TaskID),
		v(h.SessionID),
		v(h.Model),
		v(h.Machine),
		v(h.Tier),
		v(h.Window),
		h.WindowStart,
		h.Used,
		h.Estimate,
		h.Limit,
		v(h.HitRule),
		v(h.Decision),
	)
}
