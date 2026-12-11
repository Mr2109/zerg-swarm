package chunkxfer

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// countSub 统计 s 中含子串 sub 的行数。
func countSub(s, sub string) int {
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, sub) {
			n++
		}
	}
	return n
}

func TestHeartbeatEmitsProgress(t *testing.T) {
	var buf bytes.Buffer
	h := NewHeartbeat(&buf, 1000, 10*time.Millisecond, time.Hour)
	defer h.Stop()

	for i := int64(0); i < 3; i++ {
		h.Tick((i + 1) * 100)
		time.Sleep(5 * time.Millisecond)
	}
	// 给 ticker 足够时间触发（interval 10ms）
	time.Sleep(80 * time.Millisecond)

	h.mu.Lock()
	out := buf.String()
	h.mu.Unlock()

	if got := countSub(out, "进度"); got < 2 {
		t.Fatalf("期望至少 2 行「进度」，实际 %d 行\n输出：%q", got, out)
	}
}

func TestHeartbeatDetectsStall(t *testing.T) {
	var buf bytes.Buffer
	h := NewHeartbeat(&buf, 1000, 10*time.Millisecond, 20*time.Millisecond)
	defer h.Stop()

	h.Tick(100) // 建立基线
	time.Sleep(60 * time.Millisecond)

	if !h.Stalled() {
		t.Fatalf("期望 Stalled()==true")
	}

	h.mu.Lock()
	out := buf.String()
	h.mu.Unlock()

	if !strings.Contains(out, "判卡") {
		t.Fatalf("期望输出含「判卡」，实际：%q", out)
	}
}

func TestHeartbeatStopIdempotent(t *testing.T) {
	var buf bytes.Buffer
	h := NewHeartbeat(&buf, 1000, 10*time.Millisecond, time.Hour)
	h.Stop()
	h.Stop() // 幂等
	h.Stop()
}
