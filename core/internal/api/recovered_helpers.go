package api

import (
	"os"
	"strconv"
	"time"
)

// recovered_helpers.go —— ⚠ 重建说明（2026-12-11）
//
// 父代把工作树版本整件覆盖回主树 `master_scheduler.go` 时，把该文件里**未提交**的三个
// 小函数/常量一起冲掉了（`WithQuotaCallInfo` 已单独重建在 quota_call_info.go）。
// 现场留下的是同批未提交的**测试件**（`env_int_or_test.go` / `island_stale_test.go`，
// 均为未跟踪新件），本件按那些测试的断言逐条重建，语义以测试为准。
//
// 这是父代的失误（整件覆盖），不是原作者的实现缺陷；若原作者还有额外语义，需按下版缺口补。

// envIntOr 读整数型环境变量：空 / 非法 / <=0 一律回落 def。
// 契约（2026-12-11 测试钉住）：「0=不限」的口子不得被误读成「上限 0 立刻撞线」，
// 所以 0 与负数都必须回落 def，只有合法正整数才原样返回。
func envIntOr(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// islandStale 判「孤岛」（卡住不动的任务）是否已超警戒时长。
//
// 契约（测试钉住四条）：
//
//	a) nil ⇒ false（不拿空指针当结论）
//	b) paused ⇒ false（人为暂停不算卡死）
//	c) 没 UpdatedAt ⇒ 用 CreatedAt 起算
//	d) 有 UpdatedAt ⇒ 以更新的那个为准（活跃过就不算卡住）
func islandStale(t *Task, now time.Time) bool {
	if t == nil {
		return false
	}
	if t.Status == StatusPaused {
		return false
	}
	// 规格原文（2026-12-09 父代口径）：取 CreatedAt 与 UpdatedAt 的**较晚者**作为「开始等」的时刻
	ref := t.CreatedAt
	if t.UpdatedAt.After(ref) {
		ref = t.UpdatedAt
	}
	if ref.IsZero() {
		return false
	}
	return now.Sub(ref).Seconds() > float64(islandWaitWarnSec)
}
