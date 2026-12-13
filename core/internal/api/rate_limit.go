package api

// rate_limit.go —— 派发速率闸（F-2：6/h 稳态 · 8/h 上限 · 8/30min；WIP 才是真闸）。
//
// 病（设计稿 §4.3 · 2026-12-13）：原来只靠 `maxConcurrent`，任务一收口就立刻补位，
// 于是"一小时能连派十几单"，模型侧被反复冷启/抢占，反而更慢；而队列年龄看不出问题。
//
// 治：按**派发时刻**记账（内存滚动窗口），三层闸：
//   • 稳态：近 1 小时 < 6 单 ⇒ 放行
//   • 上限：近 1 小时 < 8 单 **且** 近 30 分钟 < 4 单 ⇒ 才允许突破稳态
//   • 其余 ⇒ 本轮不派（件原样放回队列，不丢、不改优先级）
//
// ★ 为什么"WIP 才是真闸"：并发上限（maxConcurrent）管的是"同时在跑几单"，
//   速率闸管的是"单位时间放进去几单"——两者是不同的病，不能互相替代。

import (
	"fmt"
	"sync"
	"time"
)

const (
	rateSteadyPerHour = 12 // 稳态：每小时（2026-12-13：4 台设备 + 体检 4 路要连续派，6/h 把队列卡死 —— 实测近 1 小时 8 单就全停）
	rateHardPerHour   = 20 // 上限：每小时（真闸是 WIP=maxConcurrent；这里只防瞬时风暴）
	ratePerHalfHour   = 12 // 任意 30 分钟内最多 12 单（2026-12-13：8 也太紧，体检 4 路一轮就顶满）
)

var (
	rateMu     sync.Mutex
	rateStarts []time.Time
)

// ratePruneLocked —— 丢掉 1 小时以前的记录（调用方持锁）。
func ratePruneLocked(now time.Time) {
	cut := now.Add(-time.Hour)
	i := 0
	for i < len(rateStarts) && rateStarts[i].Before(cut) {
		i++
	}
	if i > 0 {
		rateStarts = rateStarts[i:]
	}
}

// rateStats —— 当前窗口计数（自持锁；调用方无需持锁）。
func rateStats(now time.Time) (c1h, c30 int) {
	rateMu.Lock()
	defer rateMu.Unlock()
	ratePruneLocked(now)
	c1h = len(rateStarts)
	c30 = 0
	for _, t := range rateStarts {
		if now.Sub(t) <= 30*time.Minute {
			c30++
		}
	}
	return c1h, c30
}

// rateAllow —— 现在能不能再派一单（只判，不记账）。
func rateAllow(now time.Time) (bool, string) {
	c1h, c30 := rateStats(now)
	switch {
	case c30 >= ratePerHalfHour:
		// 30 分钟闸是**硬闸**：与稳态无关（"4/轮×30min" 比 6/h 更紧，先咬它）
		return false, fmt.Sprintf("近 30 分钟已派 %d（上限 %d）· 近 1 小时 %d", c30, ratePerHalfHour, c1h)
	case c1h < rateSteadyPerHour:
		return true, ""
	case c1h < rateHardPerHour:
		return true, ""
	}
	return false, fmt.Sprintf("近 1 小时已派 %d（稳态 %d · 上限 %d）· 近 30 分钟 %d（上限 %d）",
		c1h, rateSteadyPerHour, rateHardPerHour, c30, ratePerHalfHour)
}

// rateNote —— 记一次派发（派发成功后调用）。
func rateNote(now time.Time) {
	rateMu.Lock()
	defer rateMu.Unlock()
	rateStarts = append(rateStarts, now)
	ratePruneLocked(now)
}

// rateResetForTest —— 单测用：清空窗口。
func rateResetForTest() {
	rateMu.Lock()
	rateStarts = nil
	rateMu.Unlock()
}
