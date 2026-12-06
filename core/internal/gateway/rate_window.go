// rate_window.go —— 按机器聚合的「输入/输出 token 速率」滑动窗口（2026-12-06 · 设计-设备模型锁定-v0.5 §4.8）。
//
// 口径（2026-12-07 拆分）：输出速率 = decode tokens ÷ decode 秒；输入速率 = prompt tokens ÷ 预填秒。
// 数据源 = 引擎响应里的 `timings`（prompt_n/prompt_ms、predicted_n/predicted_ms）；
// timings 缺失时退化成旧口径（只记输出，输入留空 —— 不拿混合数冒充输入）。
// 结构：每机 30 个 10 秒桶（覆盖 5 分钟）；定长环形，无 append/裁剪。
package gateway

import (
	"sync"
	"time"
)

const rateBucketSec = 10
const rateBucketCount = 30

type rateBucket struct {
	Start  int64 // 桶起点（Unix 秒，对齐到 10s）
	Tokens int   // 输出（decode）token
	Nanos  int64 // decode 耗时累计
	// 输入侧（预填）：两格同时非零才算样本。
	InTokens int
	InNanos  int64
}

type hostRate struct {
	buckets [rateBucketCount]rateBucket
}

// RateWindow —— 并发安全的按机速率窗口（零值可用）。
type RateWindow struct {
	mu    sync.Mutex
	hosts map[string]*hostRate
}

// Add —— 旧口径：只记输出（tokens>0、gen>0、host 非空才记）。
func (w *RateWindow) Add(host string, tokens int, gen time.Duration) {
	w.AddSplit(host, 0, 0, tokens, gen)
}

// AddSplit —— 记一次请求的输入（预填）与输出（生成）两侧样本。
// 任一侧不合法就只记另一侧；两侧都不合法 ⇒ 不记（不造 0 样本）。
func (w *RateWindow) AddSplit(host string, inTokens int, inGen time.Duration, outTokens int, outGen time.Duration) {
	if host == "" {
		return
	}
	if inTokens < 0 || outTokens < 0 || inGen < 0 || outGen < 0 {
		return
	}
	if inTokens == 0 && outTokens == 0 {
		return
	}
	now := time.Now().Unix()
	idx := int((now / rateBucketSec) % rateBucketCount)
	start := now - now%rateBucketSec

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hosts == nil {
		w.hosts = map[string]*hostRate{}
	}
	h := w.hosts[host]
	if h == nil {
		h = &hostRate{}
		w.hosts[host] = h
	}
	b := &h.buckets[idx]
	if b.Start != start {
		*b = rateBucket{Start: start}
	}
	if outTokens > 0 && outGen > 0 {
		b.Tokens += outTokens
		b.Nanos += outGen.Nanoseconds()
	}
	if inTokens > 0 && inGen > 0 {
		b.InTokens += inTokens
		b.InNanos += inGen.Nanoseconds()
	}
}

// Sample —— 输出侧速率（tok/s）。窗口 <=0 按 60s；无样本 ⇒ ok=false（不返回 0 假值）。
func (w *RateWindow) Sample(host string, window time.Duration) (rate float64, ok bool) {
	outRate, _, outOK, _ := w.SampleSplit(host, window)
	return outRate, outOK
}

// SampleSplit —— 返回输出速率与输入速率（各自独立判 ok）。
func (w *RateWindow) SampleSplit(host string, window time.Duration) (outRate float64, inRate float64, outOK bool, inOK bool) {
	if window <= 0 {
		window = 60 * time.Second
	}
	cutoff := time.Now().Unix() - int64(window/time.Second)

	w.mu.Lock()
	defer w.mu.Unlock()
	h := w.hosts[host]
	if h == nil {
		return 0, 0, false, false
	}
	var outTok, inTok int
	var outNs, inNs int64
	for _, b := range h.buckets {
		if b.Start == 0 || b.Start+rateBucketSec <= cutoff {
			continue
		}
		outTok += b.Tokens
		outNs += b.Nanos
		inTok += b.InTokens
		inNs += b.InNanos
	}
	if outTok > 0 && outNs > 0 {
		outRate = float64(outTok) / (float64(outNs) / 1e9)
		outOK = true
	}
	if inTok > 0 && inNs > 0 {
		inRate = float64(inTok) / (float64(inNs) / 1e9)
		inOK = true
	}
	return outRate, inRate, outOK, inOK
}
