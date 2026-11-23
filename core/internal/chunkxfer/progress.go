package chunkxfer

import (
	"fmt"
	"io"
	"sync"
	"time"
)

// Heartbeat 每 interval 往 w 写一行进度；零推进超过 stall 则回报「判卡」。
//
// 并发安全：Tick / Stalled / Stop 可被多个 goroutine 同时调用。内部所有对
// w 的写都由 ticker 单线程串行产出，读方（测试）须持有 h.mu 再读 w。
type Heartbeat struct {
	w        io.Writer
	total    int64
	interval time.Duration
	stall    time.Duration

	mu       sync.Mutex
	lastTick time.Time // 上次 Tick 时刻（构造时初始化）
	lastDone int64     // 上次 Tick 的 done
	done     int64     // 累计 done
	lastRate float64   // 最近两次 Tick 的速率（字节/秒）
	stalled  bool      // 当前是否处于「判卡」态（仅 ticker 改写）
	stopped  bool      // Stop 是否已触发
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// NewHeartbeat 新建一个 Heartbeat 并启动后台 ticker。
// interval / stall 为 0 时各回落到 5s。
func NewHeartbeat(w io.Writer, total int64, interval, stall time.Duration) *Heartbeat {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if stall <= 0 {
		stall = 5 * time.Second
	}
	h := &Heartbeat{
		w:        w,
		total:    total,
		interval: interval,
		stall:    stall,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
	h.lastTick = time.Now()
	go h.loop()
	return h
}

// loop 是唯一的输出线程：每 interval 输出一行「进度」；判卡仅在态翻转时输出一行。
func (h *Heartbeat) loop() {
	defer close(h.doneCh)
	t := time.NewTicker(h.interval)
	defer t.Stop()

	var prevTime time.Time // ticker 视角的上次触发时刻（用于判定「进度」是否首帧）
	for {
		select {
		case <-h.stopCh:
			return
		case <-t.C:
			h.mu.Lock()
			now := time.Now()
			stalled := now.Sub(h.lastTick) > h.stall
			flip := stalled && !h.stalled
			if flip {
				h.stalled = true
			}
			rate := h.lastRate
			total := h.total
			cur := h.done
			lastTick := h.lastTick
			h.mu.Unlock()

			if flip {
				fmt.Fprintf(h.w, "判卡：%ds 无进展\n", int(now.Sub(lastTick).Seconds()))
			}
			if !prevTime.IsZero() {
				pct := 0.0
				if total > 0 {
					pct = float64(cur) / float64(total) * 100
				}
				fmt.Fprintf(h.w, "进度 %d/%d (%.0f%%) 速率 %.0f/s\n", cur, total, pct, rate)
			}
			prevTime = now
		}
	}
}

// Tick 标记一次进展：更新累计 done 并据最近两次 Tick 算出速率。
func (h *Heartbeat) Tick(done int64) {
	h.mu.Lock()
	now := time.Now()
	if !h.lastTick.IsZero() {
		if el := now.Sub(h.lastTick); el > 0 {
			h.lastRate = float64(done-h.lastDone) / el.Seconds()
		}
	}
	h.lastDone = done
	h.lastTick = now
	h.mu.Unlock()
}

// Stalled 返回「距上次推进是否已超过 stall」。
func (h *Heartbeat) Stalled() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return time.Since(h.lastTick) > h.stall
}

// Stop 停止 ticker 并等待其退出。幂等：重复调用安全。
func (h *Heartbeat) Stop() {
	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		return
	}
	h.stopped = true
	close(h.stopCh)
	h.mu.Unlock()
	<-h.doneCh
}
