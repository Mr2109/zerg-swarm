package api

// traced_mutex.go —— 带「持锁人」追踪的锁（2026-11-16）。
//
// 为什么要它：调度器那把锁已被反复卡死三次（每次整个队列停摆，最长 2.5 小时），
// 而 sync.Mutex 卡住时只能看到「一群 goroutine 在等」，看不到**谁拿着、在哪一行拿的**。
// 之前每次都靠 pprof 逐栈猜，猜错过两次（先怪引擎卸载、再怪预检索）。
//
// 这层只加账、不改行为：Lock/Unlock 与 sync.Mutex 同签名，所有既有调用点零改动。
// 值守协程每 15s 看一次账本：
//   · 有人持锁超过 60s ⇒ 直接打出**持锁行号**与等待人数（一眼知道谁不还）；
//   · 有人在等超过 120s ⇒ 也打一行（说明锁在别人手里、队伍在涨）。
//
// 纪律：本文件只做观测，✗ 不要在这里加任何业务逻辑，也 ✗ 不要用超时强抢锁
// （强抢会把「写一半的状态」放出来，比卡住更坏）。

import (
	"fmt"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// tracedMutex —— 零值可用（与 sync.Mutex 一样），无需初始化。
type tracedMutex struct {
	core sync.Mutex // 真正的互斥

	st       sync.Mutex // 只保护下面这几个账本字段
	seq      int64
	owner    int64
	ownerGid int64
	site     string
	since    time.Time
	waiting  map[int64]waitRec
}

type waitRec struct {
	site  string
	since time.Time
}

var tracedSeq int64

func callerSite() string {
	// 0=callerSite 1=Lock 2=真正调用 Lock 的地方
	_, file, line, ok := runtime.Caller(2)
	if !ok {
		return "?"
	}
	if i := strings.LastIndexByte(file, '/'); i >= 0 {
		file = file[i+1:]
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// goid 取当前 goroutine id（只解析 runtime.Stack 首行，代价小）。
// 用途：抓「同一 goroutine 二次 Lock」——sync.Mutex 不可重入，这种写法会把整机锁死。
func goid() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	s := string(buf[:n])
	s = strings.TrimPrefix(s, "goroutine ")
	if i := strings.IndexByte(s, ' '); i > 0 {
		s = s[:i]
	}
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}

func (m *tracedMutex) Lock() {
	id := atomic.AddInt64(&tracedSeq, 1)
	site := callerSite()
	me := goid()
	m.st.Lock()
	// ★ 自锁检测（2026-11-16 三次同类事故）：同一 goroutine 二次 Lock ⇒ 立刻炸，
	// 报出拿锁点，别让它静默锁死整机（实测把 Start() 锁死后 API 都起不来）。
	if m.ownerGid == me {
		ownerSite := m.site
		m.st.Unlock()
		panic("死锁：同一 goroutine 重复 Lock（已持有于 " + ownerSite + "，本次在 " + site + "）")
	}
	if m.waiting == nil {
		m.waiting = map[int64]waitRec{}
	}
	m.waiting[id] = waitRec{site: site, since: time.Now()}
	m.st.Unlock()

	m.core.Lock()

	m.st.Lock()
	delete(m.waiting, id)
	m.owner, m.ownerGid, m.site, m.since = id, me, site, time.Now()
	m.st.Unlock()
}

func (m *tracedMutex) Unlock() {
	m.st.Lock()
	m.owner, m.ownerGid, m.site, m.since = 0, 0, "", time.Time{}
	m.st.Unlock()
	m.core.Unlock()
}

// snapshot —— 当前持锁人 + 等待情况（只读，供值守与排障取用）。
func (m *tracedMutex) snapshot() (holdSite string, holdFor time.Duration, waits int, oldestWait time.Duration, oldestSite string) {
	m.st.Lock()
	defer m.st.Unlock()
	if m.owner != 0 {
		holdSite = m.site
		holdFor = time.Since(m.since)
	}
	waits = len(m.waiting)
	for _, w := range m.waiting {
		d := time.Since(w.since)
		if d > oldestWait {
			oldestWait, oldestSite = d, w.site
		}
	}
	return
}

// watchTracedMutex —— 值守：持锁超时或排队过久就报一行（默认 15s 一看）。
func (m *tracedMutex) watch(name string) {
	tk := time.NewTicker(15 * time.Second)
	defer tk.Stop()
	for range tk.C {
		holdSite, holdFor, waits, oldestWait, oldestSite := m.snapshot()
		if holdSite != "" && holdFor > 60*time.Second {
			log.Printf("🔒 %s 持锁 %s（持锁点 %s · 等待 %d 个 · 最久等 %s @ %s）",
				name, holdFor.Round(time.Second), holdSite, waits,
				oldestWait.Round(time.Second), oldestSite)
			continue
		}
		if oldestWait > 120*time.Second {
			log.Printf("⏳ %s 有 %d 个在等锁（最久 %s @ %s · 当前持锁点 %q）",
				name, waits, oldestWait.Round(time.Second), oldestSite, holdSite)
		}
	}
}
