package api

// queue_aging_slice_test.go —— queue-aging / 同 slice 保留位 的**接线**判据
// （决策本身在 internal/prioqueue，本件只验"调度器真的照它做、并留下可读痕迹"）。
//
//  ③ 同 slice 在跑已满 N ⇒ 第 N+1 件**不前插**（哪怕它是最高档、等了 10 分钟）；
//     该片腾出一槽后才轮到它，且它的 Status 全程没被动过（不改状态机）。
//  ④ 派发日志逐条说明"为何这个先跑"（基础/老化/粘性 + 排名 + 片上限挡下几件）。
//
// 只跑本件：
//
//	cd core && go test ./internal/api/ -run '^TestQueueSliceCap|^TestQueuePickLog' -count=1
import (
	"bytes"
	"container/heap"
	"log"
	"strings"
	"testing"
	"time"
)

func TestQueueSliceCapFifthDoesNotFrontInsert(t *testing.T) {
	t.Setenv("ZERG_QUEUE_RESERVE_N", "4")
	t.Setenv("ZERG_QUEUE_AGING_S", "30")
	s := newQueueTestScheduler(t, 10)
	now := time.Now()

	s.mu.Lock()
	s.queue = TaskQueue{}
	heap.Init(&s.queue)
	// 片 s1 已在跑 4 件 = 上限；队列里的 s1-fifth 是**最高档 + 等最久**，
	// 若上限不起作用，它一定是第一个被选中的（这正是"前插"要防的形状）。
	for _, id := range []string{"run-s1-a", "run-s1-b", "run-s1-c", "run-s1-d"} {
		s.running[id] = &Task{ID: id, Status: StatusRunning, Class: "batch", SliceID: "s1"}
	}
	s1Fifth := &Task{ID: "s1-fifth", Priority: PriorityExternal, Status: StatusQueued,
		Class: "interactive", CreatedAt: now.Add(-10 * time.Minute), SliceID: "s1"}
	other := &Task{ID: "s2-queued", Status: StatusQueued, Class: "batch", CreatedAt: now, SliceID: "s2"}
	s.queue = append(s.queue, s1Fifth, other)
	heap.Init(&s.queue)

	got := s.dispatchDecideLocked()
	s.mu.Unlock()

	if len(got) != 1 || got[0].ID != "s2-queued" {
		t.Fatalf("派发 = %v，want [s2-queued]（s1 满 4 件，第 5 件不许前插）", idsOf(got))
	}

	s.mu.Lock()
	if len(s.queue) != 1 || s.queue[0].ID != "s1-fifth" {
		s.mu.Unlock()
		t.Fatalf("队列 = %v，want 只剩 s1-fifth（被挡的件不许丢）", idsOf(s.queue))
	}
	if s1Fifth.Status != StatusQueued {
		s.mu.Unlock()
		t.Fatalf("被挡件的状态被改了：%s（本单不动状态机）", s1Fifth.Status)
	}
	// 该片腾出一槽 ⇒ 第 5 件才被放行。
	delete(s.running, "run-s1-a")
	got2 := s.dispatchDecideLocked()
	s.mu.Unlock()
	if len(got2) != 1 || got2[0].ID != "s1-fifth" {
		t.Fatalf("腾槽后派发 = %v，want [s1-fifth]", idsOf(got2))
	}
}

func TestQueuePickLogExplainsRanking(t *testing.T) {
	t.Setenv("ZERG_QUEUE_RESERVE_N", "4")
	t.Setenv("ZERG_QUEUE_AGING_S", "30")
	s := newQueueTestScheduler(t, 1)
	now := time.Now()

	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	s.mu.Lock()
	s.queue = TaskQueue{}
	heap.Init(&s.queue)
	s.queue = append(s.queue,
		&Task{ID: "batch-new", Status: StatusQueued, Class: "batch", CreatedAt: now},
		&Task{ID: "batch-31s", Status: StatusQueued, Class: "batch", CreatedAt: now.Add(-31 * time.Second)},
	)
	heap.Init(&s.queue)
	got := s.dispatchDecideLocked()
	s.mu.Unlock()

	if len(got) != 1 || got[0].ID != "batch-31s" {
		t.Fatalf("派发 = %v，want [batch-31s]（等 31 s 的件先跑）", idsOf(got))
	}
	out := buf.String()
	for _, want := range []string{
		"选 batch-31s", "reason=score",
		"基础 60", "老化 10", "等 31s",
		"排名 #1 batch-31s=70", "#2 batch-new=60",
		"同 slice 上限 N=4 挡下 0 件",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("调度日志缺 %q：\n%s", want, out)
		}
	}
}

// 旋钮真的接到 Picker 上（不是只解析了没用）：30 s 缺省 / 0 关闭 / 任意秒数生效。
func TestQueueAgingEnvWiredToPicker(t *testing.T) {
	t.Setenv("ZERG_QUEUE_RESERVE_N", "4")
	t.Setenv("ZERG_QUEUE_AGING_S", "0")
	off := newQueueTestScheduler(t, 0)
	if off.queueKnobs.AgingSeconds != 0 {
		t.Fatalf("AGING_S=0 没读进来：%d", off.queueKnobs.AgingSeconds)
	}
	if got := off.picker.AgingScore(time.Hour); got != 0 {
		t.Fatalf("AGING_S=0 时 1 h 仍加 %d 分（没真关）", got)
	}

	t.Setenv("ZERG_QUEUE_AGING_S", "31")
	odd := newQueueTestScheduler(t, 0)
	if odd.queueKnobs.AgingSeconds != 31 {
		t.Fatalf("AGING_S=31 没读进来：%d", odd.queueKnobs.AgingSeconds)
	}
	if got := odd.picker.AgingScore(31 * time.Second); got != 10 {
		t.Fatalf("31 s 单位下等 31 s 加了 %d 分，want 10", got)
	}
	if got := odd.picker.AgingScore(30 * time.Second); got != 0 {
		t.Fatalf("31 s 单位下等 30 s 就加分了：%d", got)
	}
}
