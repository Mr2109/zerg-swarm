package quota

import (
	"fmt"
	"strings"
	"time"
)

// ShowData 一次「额度解释」要展示的全部事实
type ShowData struct {
	Model, Machine, Tier   string
	Window                 string
	WindowStart, WindowEnd int64  // unix 秒
	Zone                   string // IANA 名，如 "Asia/Shanghai"
	Used, Limit            int64  // Limit==0 ⇒ 不限
	UsedInMemory           int64  // 进程内计数
	UsedInDB               int64  // DB SUM
	HitRule                string
	RelaxLimit             int64 // 0 = 无临时放宽
}

// FormatShow 多行人类可读输出（每行一个事实，字段名用中文）
func FormatShow(d ShowData) string {
	var lines []string

	lines = append(lines, fmt.Sprintf("模型: %s", d.Model))
	lines = append(lines, fmt.Sprintf("机器: %s", d.Machine))
	lines = append(lines, fmt.Sprintf("档位: %s", d.Tier))
	lines = append(lines, fmt.Sprintf("窗口: %s", d.Window))
	lines = append(lines, fmt.Sprintf("规则: %s", d.HitRule))

	if d.Limit == 0 {
		lines = append(lines, fmt.Sprintf("已用: %d / 不限", d.Used))
	} else {
		lines = append(lines, fmt.Sprintf("已用: %d / %d（剩余 %d）", d.Used, d.Limit, d.Limit-d.Used))
	}

	loc, err := time.LoadLocation(d.Zone)
	if err != nil {
		loc = time.UTC
		lines = append(lines, fmt.Sprintf("窗口起止: %s → %s (zone 无效，按 UTC)",
			time.Unix(d.WindowStart, 0).In(loc).Format("2006-01-02 15:04:05 -07:00"),
			time.Unix(d.WindowEnd, 0).In(loc).Format("2006-01-02 15:04:05 -07:00")))
	} else {
		lines = append(lines, fmt.Sprintf("窗口起止: %s → %s",
			time.Unix(d.WindowStart, 0).In(loc).Format("2006-01-02 15:04:05 -07:00"),
			time.Unix(d.WindowEnd, 0).In(loc).Format("2006-01-02 15:04:05 -07:00")))
	}

	diff := d.UsedInMemory - d.UsedInDB
	if diff != 0 {
		lines = append(lines, fmt.Sprintf("进程内/DB: %d / %d（差 %d） ⚠ 需对账", d.UsedInMemory, d.UsedInDB, diff))
	} else {
		lines = append(lines, fmt.Sprintf("进程内/DB: %d / %d（差 0）", d.UsedInMemory, d.UsedInDB))
	}

	if d.RelaxLimit > 0 {
		lines = append(lines, fmt.Sprintf("临时放宽: %d（本次生效）", d.RelaxLimit))
	}

	return strings.Join(lines, "\n")
}
