// rate_window.go —— 按机器聚合的「输入/输出 token 速率」滑动窗口（2026-12-06 · 设计-设备模型锁定-v0.5 §4.8）。
//
// 口径（2026-12-07 拆分）：输出速率 = decode tokens ÷ decode 秒；输入速率 = prompt tokens ÷ 预填秒。
// 数据源 = 引擎响应里的 `timings`（prompt_n/prompt_ms、predicted_n/predicted_ms）；
// timings 缺失时退化成旧口径（只记输出，输入留空 —— 不拿混合数冒充输入）。
// 结构：每机 30 个 10 秒桶（覆盖 5 分钟）；定长环形，无 append/裁剪。
package gateway

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const rateBucketSec = 10
const rateBucketCount = 30

// minRateSamples —— 实测速率的最小样本**条数**（GAP-20261212-12）。
// 为什么是条数不是桶数：桶宽 10s，60s 窗口最多 7 个桶 ⇒ 数桶永远达不到 30，实测速率会彻底不出数。
const minRateSamples = 30

type rateBucket struct {
	Start  int64 // 桶起点（Unix 秒，对齐到 10s）
	Tokens int   // 输出（decode）token
	Nanos  int64 // decode 耗时累计（引擎自报 per_second 换算出来的那一侧）
	// 输入侧（预填）：两格同时非零才算样本。
	InTokens int
	InNanos  int64
	// ★ 2026-12-08（GAP-20261207-10 · A+C 的 C）：**实测侧**（用引擎报的 *_ms 反推）。
	// 为什么要它：口径仍是「引擎自报 per_second 优先」（有用例钉住），但引擎自报可能虚高
	// （strata 实测 1782 tk/s）⇒ 面板必须能同时看到「引擎说的」与「按 ms 算的」，否则无从判断谁在撒谎。
	MeasTokens  int
	MeasNanos   int64
	MeasSamples int // 实测侧样本**条数**（不是桶数）—— GAP-12 门槛按它判
}

type hostRate struct {
	buckets [rateBucketCount]rateBucket
}

// RateWindow —— 并发安全的按机速率窗口（零值可用）。
type RateWindow struct {
	mu    sync.Mutex
	hosts map[string]*hostRate
	// ★ 2026-12-09（Mr2109 定「速率与累计计数都要」）：环形桶只覆盖 5 分钟，撑不出「累计」。
	//   这里另记**进程启动以来的单调累计**（token 数，不含耗时），与速率窗口互不影响。
	totIn  map[string]int64
	totOut map[string]int64
	// ★ 2026-12-09（GAP-20261209-16 · Mr2109 报「UI 重编重启后总 token 归零」）：
	//   累计计数原本只在进程内存里 ⇒ 主控/网关一重启就归零，历史不可追。
	//   这里落一份 JSON（每 5s 至多写一次 · tmp+rename 原子替换），启动时读回来当基线。
	totPath   string
	totLastAt int64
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
	// 累计口径：只要拿到 token 数就记账（与耗时是否合法无关 —— 计数不需要耗时）。
	if w.totIn == nil {
		w.totIn, w.totOut = map[string]int64{}, map[string]int64{}
	}
	if inTokens > 0 {
		w.totIn[host] += int64(inTokens)
	}
	if outTokens > 0 {
		w.totOut[host] += int64(outTokens)
	}
	// 落盘节流：至多 5s 一次（AddSplit 是热路径，不能每次都写盘）
	if w.totPath != "" && now-w.totLastAt >= 5 {
		w.totLastAt = now
		w.saveTotalsLocked()
	}
}

// SetTotalsPath —— 指定累计计数的持久化件（空 = 不持久化，测试默认）。
// 调用方应在第一次 AddSplit 之前调用（网关构造时）。
func (w *RateWindow) SetTotalsPath(p string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.totPath = p
	w.loadTotalsLocked()
}

// loadTotalsLocked —— 从盘上读回基线（坏件/缺件 ⇒ 从零开始，只告警不阻断）。
func (w *RateWindow) loadTotalsLocked() {
	if w.totPath == "" {
		return
	}
	b, err := os.ReadFile(w.totPath)
	if err != nil {
		return // 首次启动没有这个文件是正常态
	}
	var v struct {
		In  map[string]int64 `json:"in"`
		Out map[string]int64 `json:"out"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		log.Printf("⚠️ rate_window: 累计计数件损坏，按零起算（%s）: %v", w.totPath, err)
		return
	}
	if w.totIn == nil {
		w.totIn, w.totOut = map[string]int64{}, map[string]int64{}
	}
	// 基线并进当前值（当前值可能已有点 —— 相加不覆盖，冷启动时当前值为零）
	for k, n := range v.In {
		w.totIn[k] += n
	}
	for k, n := range v.Out {
		w.totOut[k] += n
	}
	// ★ 可观测：启动时把「载入了多少台、多少 token」打出来 ——
	//   否则「重启后总数没归零」只能靠猜（GAP-20261209-16 的复盘要求）。
	var sumIn, sumOut int64
	for _, n := range v.In {
		sumIn += n
	}
	for _, n := range v.Out {
		sumOut += n
	}
	log.Printf("✅ rate_window: 累计计数基线已载入 %d 台（in=%d · out=%d）← %s",
		len(v.In), sumIn, sumOut, w.totPath)
}

// saveTotalsLocked —— 原子落盘（.tmp + rename）。失败只告警：计数丢一次不阻断推理。
func (w *RateWindow) saveTotalsLocked() {
	if w.totPath == "" {
		return
	}
	b, err := json.Marshal(struct {
		In  map[string]int64 `json:"in"`
		Out map[string]int64 `json:"out"`
		At  int64            `json:"at"`
	}{w.totIn, w.totOut, time.Now().Unix()})
	if err != nil {
		return
	}
	tmp := w.totPath + ".tmp"
	if err := os.MkdirAll(filepath.Dir(w.totPath), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		log.Printf("⚠️ rate_window: 累计计数落盘失败: %v", err)
		return
	}
	if err := os.Rename(tmp, w.totPath); err != nil {
		log.Printf("⚠️ rate_window: 累计计数替换失败: %v", err)
	}
}

// TotalsSplit —— 该机**进程启动以来**的累计 token（输入/输出）；没有样本 ⇒ ok=false。
// 与 SampleSplit 的区别：那个是近 60s 速率，这个是单调累计（面板同时显示两者）。
func (w *RateWindow) TotalsSplit(host string) (in, out int64, ok bool) {
	if w == nil || host == "" {
		return 0, 0, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	in, out = w.totIn[host], w.totOut[host]
	return in, out, in > 0 || out > 0
}

// Sample —— 输出侧速率（tok/s）。窗口 <=0 按 60s；无样本 ⇒ ok=false（不返回 0 假值）。
func (w *RateWindow) Sample(host string, window time.Duration) (rate float64, ok bool) {
	outRate, _, outOK, _ := w.SampleSplit(host, window)
	return outRate, outOK
}

// AddMeasuredOut —— 记一条**实测侧**输出样本（tokens + 引擎报的 *_ms 耗时）。
// 与 AddSplit 并行存在：引擎自报口径不动，这里只多记一份「按 ms 反推」的账。
func (w *RateWindow) AddMeasuredOut(host string, tokens int, gen time.Duration) {
	if w == nil || host == "" || tokens <= 0 || gen <= 0 {
		return
	}
	now := time.Now().Unix()
	w.mu.Lock()
	defer w.mu.Unlock()
	h := w.hosts[host]
	if h == nil {
		h = &hostRate{}
		w.hosts[host] = h
	}
	idx := int((now / rateBucketSec) % rateBucketCount)
	start := now - now%rateBucketSec
	b := &h.buckets[idx]
	if b.Start != start {
		*b = rateBucket{Start: start}
	}
	b.MeasTokens += tokens
	b.MeasNanos += gen.Nanoseconds()
	b.MeasSamples++ // ★ GAP-12：按**样本条数**计数（1b 原实现数"桶数"，60s 窗口最多 7 桶 ⇒ 永远达不到 30，实测速率会彻底不出数）
}

// SampleMeasuredOut —— 实测侧输出速率（近 window），无样本 ⇒ ok=false。
func (w *RateWindow) SampleMeasuredOut(host string, window time.Duration) (rate float64, ok bool) {
	if w == nil || host == "" {
		return 0, false
	}
	if window <= 0 {
		window = 60 * time.Second
	}
	cutoff := time.Now().Unix() - int64(window/time.Second)
	w.mu.Lock()
	defer w.mu.Unlock()
	h := w.hosts[host]
	if h == nil {
		return 0, false
	}
	var tok int
	var ns int64
	var samples int
	for _, b := range h.buckets {
		if b.Start == 0 || b.Start+rateBucketSec <= cutoff {
			continue
		}
		tok += b.MeasTokens
		ns += b.MeasNanos
		samples += b.MeasSamples
	}
	// ★ GAP-20261212-12（2026-12-13）：样本数门槛 —— 短生成时 Σtok/Σns 会被一两条样本放大，
	//   面板上冒出与自报并排的偏高数字（实测 68.3 vs 67.3）。不足 minRateSamples 条 ⇒ 不出数，
	//   让调用方显示「—」（✗ 用不可靠的比例冒充实测）。
	if samples < minRateSamples {
		return 0, false
	}
	if tok > 0 && ns > 0 {
		return float64(tok) / (float64(ns) / 1e9), true
	}
	return 0, false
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
