package api

import "testing"

// TestOnceOnlyNotClearedWhileListedTasksAreRunning —— 名单里两条都在跑时，名单不许被清空。
//
// 事故（2026-11-21 实测）：用户 `zerg sched once 2 <A> <B>` 手动点两条任务，
// 结果跑起来的是 A + 一个**没点名**的 C。根因在 onceOnlyAllGoneLocked：
// 它只查 s.queue，而 A/B 被派发后已进 s.running、不在队列里
// ⇒ 判「全部不在队列」⇒ 名单自动清空 ⇒ 调度器自由派发名单外任务。
//
// 本用例钉死：只要名单成员还在 running（或 waiting / 非终态 history），就不算 gone。
func TestOnceOnlyNotClearedWhileListedTasksAreRunning(t *testing.T) {
	s := newTestScheduler(t)
	s.onceOnly = map[string]bool{"task-A": true, "task-B": true}

	// A、B 都被派出去了：进 running，队列里没有它们
	s.running = map[string]*Task{
		"task-A": {ID: "task-A", Status: StatusRunning},
		"task-B": {ID: "task-B", Status: StatusRunning},
	}

	if s.onceOnlyAllGoneLocked() {
		t.Fatal("名单成员还在 running，却被判「全部已不在队列」⇒ 名单会被清空、调度器开始自由派发（就是手点两条却跑出第三题的根因）")
	}

	// 真结案之后才算 gone
	s.running = map[string]*Task{}
	s.history = map[string]*Task{
		"task-A": {ID: "task-A", Status: StatusDone},
		"task-B": {ID: "task-B", Status: StatusCancelled},
	}
	if !s.onceOnlyAllGoneLocked() {
		t.Fatal("A done + B cancelled 都结案了，名单应判 gone 以便自动清空")
	}

	// 但「搬进 history 却是 paused」不算结案（还有活）
	s.history["task-B"] = &Task{ID: "task-B", Status: StatusPaused}
	if s.onceOnlyAllGoneLocked() {
		t.Fatal("paused 不是结案，名单不该判 gone")
	}
}
