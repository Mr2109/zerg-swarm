// stream_idle_deadline_test.go —— GAP-20261122-01 的判据（流式空闲超时基准）。
//
// 病（实测）：截止时间原来在「上游读到数据」时就顺延 ⇒ 上游持续吐 SSE、客户端被 SIGSTOP 冻结，
// n>0 照样成立、截止被无限推后 ⇒ 空闲超时形同虚设（45 秒不断连）。
//
// 判据（判顺序，不判时长——时长靠 deadline 值，顺序才是这次修的东西）：
//  1. 首片写入之前**必须**先有一次截止设置（否则首包被冻结时无上限）；
//  2. 每次**写成功之后**才顺延一次 ⇒ 设 = 成功写次数 + 1；
//  3. 写失败之后**不再**顺延（不许给已经废掉的连接续命）。
package server

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// deadlineWriter —— 记录「设截止」与「写」的**先后顺序**，并按脚本让第 N 次写失败。
type deadlineWriter struct {
	sets      int
	writes    int
	order     []string
	failAfter int // >0：第 failAfter+1 次写开始返回错误
}

func (d *deadlineWriter) Header() http.Header { return http.Header{} }
func (d *deadlineWriter) WriteHeader(int)     {}
func (d *deadlineWriter) Flush()              {}
func (d *deadlineWriter) SetWriteDeadline(time.Time) error {
	d.sets++
	d.order = append(d.order, "D")
	return nil
}
func (d *deadlineWriter) Write(p []byte) (int, error) {
	d.writes++
	d.order = append(d.order, "W")
	if d.failAfter > 0 && d.writes > d.failAfter {
		return 0, errors.New("client gone")
	}
	return len(p), nil
}

func TestStreamIdleDeadlineFollowsSuccessfulWrite(t *testing.T) {
	// ① 三片全成功：截止次数 = 成功写 + 1（起始那一次）
	dw := &deadlineWriter{}
	if _, err := copyFlush(dw, &chunkReader{data: []byte("aaaabbbbcccc"), size: 4}); err != nil {
		t.Fatalf("全成功路径不该报错：%v", err)
	}
	if want := dw.writes + 1; dw.sets != want {
		t.Fatalf("① 截止次数应为 成功写(%d)+1=%d，实得 %d（顺序=%v）", dw.writes, want, dw.sets, dw.order)
	}
	if len(dw.order) == 0 || dw.order[0] != "D" {
		t.Fatalf("① 首片之前必须先设截止，实得顺序=%v", dw.order)
	}
	// 严格形态：D W D W D W D
	want := "D" + strings.Repeat("WD", dw.writes)
	got := strings.Join(dw.order, "")
	if got != want {
		t.Fatalf("① 顺序应为 D(W D)*，实得 %v（期望尾串 %s）", dw.order, want)
	}

	// ② 第 2 片写失败：失败之后不许再顺延
	dw2 := &deadlineWriter{failAfter: 1}
	if _, err := copyFlush(dw2, &chunkReader{data: []byte("aaaabbbbcccc"), size: 4}); err == nil {
		t.Fatal("② 写失败必须如实返回错误")
	}
	if dw2.sets != 2 {
		t.Fatalf("② 起始 1 次 + 成功写 1 次 = 2 次截止，实得 %d（顺序=%v）", dw2.sets, dw2.order)
	}
	if last := dw2.order[len(dw2.order)-1]; last != "W" {
		t.Fatalf("② 失败那次写之后不许再设截止，实得顺序尾=%v", dw2.order)
	}
}

// chunkReader —— 每次只吐 size 字节，保证 copyFlush 走多轮「读→写」。
type chunkReader struct {
	data []byte
	size int
	off  int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if c.off >= len(c.data) {
		return 0, io.EOF
	}
	n := c.size
	if n > len(c.data)-c.off {
		n = len(c.data) - c.off
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, c.data[c.off:c.off+n])
	c.off += n
	return n, nil
}
