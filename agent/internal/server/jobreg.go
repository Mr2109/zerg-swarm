// jobreg.go —— 推理任务登记表（设计稿 §38.1 · G1 的「显式取消 + X-Zerg-Job」）。
//
// 为什么需要：客户端断开已经能取消（`req.ctx` 传播），但**同一连接上的长请求**、
// 或经由网关转发后连接不复用时，调用方还需要一个**显式**的取消入口。
//
// 语义：
//   - 每个 /infer 请求生成一个 id（回 `X-Zerg-Job`），登记其 cancel；
//   - `POST /infer/cancel?job=<id>` ⇒ 命中即取消（真停引擎侧生成），返回 {cancelled:true}；
//   - 请求结束（正常/失败/取消）必调 finish 摘除，避免表无限增长。
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

type jobRegistry struct {
	mu sync.Mutex
	m  map[string]context.CancelFunc
}

func newJobRegistry() *jobRegistry {
	return &jobRegistry{m: map[string]context.CancelFunc{}}
}

// newJobID —— 时间前缀 + 8 字节随机（可按时间排序，且不需要引入 ULID 依赖）。
func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b[:])
}

// start 登记一个任务，返回 id。
func (j *jobRegistry) start(cancel context.CancelFunc) string {
	id := newJobID()
	j.mu.Lock()
	j.m[id] = cancel
	j.mu.Unlock()
	return id
}

// finish 摘除（幂等）。
func (j *jobRegistry) finish(id string) {
	j.mu.Lock()
	delete(j.m, id)
	j.mu.Unlock()
}

// cancel 取消并摘除；返回是否命中。
func (j *jobRegistry) cancel(id string) bool {
	j.mu.Lock()
	c, ok := j.m[id]
	if ok {
		delete(j.m, id)
	}
	j.mu.Unlock()
	if ok {
		c()
	}
	return ok
}

// size 当前在飞任务数（观测用）。
func (j *jobRegistry) size() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.m)
}
