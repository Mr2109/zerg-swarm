package api

// queue_class_test.go —— P1 优先权的**接线**判据（决策逻辑本身的判据在 internal/prioqueue）。
//
// 这里只验三件事（判据在别处的部分不重复断言）：
//   ① 优先级队列的 Less 现在是**稳定全序**（同 priority 按入队先后），不再是堆内部任意序；
//   ② dispatchDecideLocked 真的走 prioqueue.Pick：交互件插到等更久的茧件前，
//      且 queue-class 的三档字面量在**存量 JSON**（无 class 字段）上退化正确（⇒ cocoon，Q-F）；
//   ③ 保留位在 API 层留下可查的痕迹（PriorityShares 读数 + 派发后容量账非零）。
//
// 只跑本件：
//   cd core && go test ./internal/api/ -run '^TestQueueClass|^TestQueueAging|^TestQueueReserve' -count=1

import (
	"container/heap"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

func newQueueTestScheduler(t *testing.T, maxConc int) *MasterScheduler {
	t.Helper()
	isolateTasksFile(t)
	isolateTaskRoot(t)
	t.Setenv("ZERG_SCHED_DEVICE", "")
	return NewMasterScheduler("/bin/echo", maxConc)
}

// ① Less 是稳定全序：同 priority 按 CreatedAt，再按 ID（不再是堆内部任意序）。
func TestQueueClassLessIsStableTotalOrder(t *testing.T) {
	t0 := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	older := &Task{ID: "b", Priority: PriorityExternal, CreatedAt: t0}
	newer := &Task{ID: "a", Priority: PriorityExternal, CreatedAt: t0.Add(time.Second)}
	q := TaskQueue{newer, older}
	if !q.Less(1, 0) {
		t.Fatal("同 priority 时先入队的没有排在前面（Less 不是 FIFO）")
	}
	// 同 priority 同时间 ⇒ 按 ID 字典序（全序必须可判，否则 heap.Remove 的语义不唯一）
	same1 := &Task{ID: "a", Priority: PriorityExternal, CreatedAt: t0}
	same2 := &Task{ID: "b", Priority: PriorityExternal, CreatedAt: t0}
	if !(TaskQueue{same2, same1}).Less(1, 0) {
		t.Fatal("同 priority 同时间没按 ID 断序 ⇒ 不是全序")
	}
	// 高 priority 永远在前（旧口径不能丢）
	hi := &Task{ID: "hi", Priority: PriorityExternal, CreatedAt: t0.Add(time.Hour)}
	lo := &Task{ID: "lo", Priority: PriorityInternal, CreatedAt: t0}
	if !(TaskQueue{lo, hi}).Less(1, 0) {
		t.Fatal("priority 高的一件被排到后面了")
	}
}

// ② 派发决策真的按 class 走：交互件插到"等得更久的茧件"前面。
func TestQueueClassInteractivePreemptsOlderCocoon(t *testing.T) {
	s := newQueueTestScheduler(t, 1)
	now := time.Now()

	s.mu.Lock()
	s.queue = TaskQueue{}
	heap.Init(&s.queue)
	// 茧件已等 10 分钟（老化早已饱和：+50），交互件刚到
	s.queue = append(s.queue,
		&Task{ID: "cocoon-old", Priority: PriorityInternal, Status: StatusQueued, Class: "cocoon", CreatedAt: now.Add(-10 * time.Minute)},
		&Task{ID: "inter-new", Priority: PriorityInternal, Status: StatusQueued, Class: "interactive", CreatedAt: now},
	)
	heap.Init(&s.queue)
	got := s.dispatchDecideLocked()
	s.mu.Unlock()

	if len(got) != 1 || got[0].ID != "inter-new" {
		t.Fatalf("派发顺序 = %v，want [inter-new]（老化饱和的茧件也不许越过交互）", idsOf(got))
	}
}

// ③ 保留位在 API 层留痕：连发低档件后 PriorityShares 的读数不为 0（容量账真的在记）。
func TestQueueReserveLedgerRecorded(t *testing.T) {
	s := newQueueTestScheduler(t, 2)
	now := time.Now()

	s.mu.Lock()
	s.queue = TaskQueue{}
	heap.Init(&s.queue)
	for _, id := range []string{"b1", "b2"} {
		s.queue = append(s.queue, &Task{ID: id, Priority: PriorityInternal, Status: StatusQueued, Class: "batch", CreatedAt: now.Add(-time.Minute)})
	}
	heap.Init(&s.queue)
	got := s.dispatchDecideLocked()
	s.mu.Unlock()

	if len(got) != 2 {
		t.Fatalf("两槽只派了 %d 件", len(got))
	}
	low, batch := s.PriorityShares()
	if low <= 0 || batch <= 0 {
		t.Fatalf("容量账没记上：low=%.2f batch=%.2f", low, batch)
	}
}

// 老盘 JSON（无 class / cocoon_id 字段）必须零回归：解析成零值 ⇒ ClassOrDefault ⇒ cocoon（Q-F）。
func TestQueueClassBackwardCompatibleJSON(t *testing.T) {
	old := `{"id":"t-old","description":"老件","priority":10,"type":"internal","status":"queued","created_at":"2026-10-01T00:00:00Z"}`
	var task Task
	if err := json.Unmarshal([]byte(old), &task); err != nil {
		t.Fatalf("老 JSON 解析失败：%v", err)
	}
	if task.Class != "" || task.CocoonID != "" {
		t.Fatalf("老 JSON 竟然填出了新字段：class=%q cocoon=%q", task.Class, task.CocoonID)
	}
	if cls := prioqueue.ClassOrDefault(task.Class); cls.String() != "cocoon" {
		t.Fatalf("无 class 的存量件落到了 %s，want cocoon（Q-F）", cls)
	}

	// 新件带 class ⇒ 序列化出现该键；不带 ⇒ 逐字节不出现（omitempty）
	b, err := json.Marshal(&Task{ID: "t-new", Class: "interactive", CocoonID: "cocoon-1", Priority: PriorityExternal})
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(b), `"class":"interactive"`) || !strings.Contains(string(b), `"cocoon_id":"cocoon-1"`) {
		t.Fatalf("新字段没进 JSON：%s", b)
	}
	b2, _ := json.Marshal(&Task{ID: "t-old2", Priority: PriorityInternal})
	if strings.Contains(string(b2), "class") || strings.Contains(string(b2), "cocoon_id") {
		t.Fatalf("零值没被 omitempty 省掉（存量件的落盘形态会变）：%s", b2)
	}
}

// ── 档位入口（queue-class）：④ 运行时改 class ⇒ 拒 ─────────────────

func TestResolveTaskClassRules(t *testing.T) {
	prev := cocoonClassLookup
	cocoonClassLookup = nil
	t.Cleanup(func() { cocoonClassLookup = prev })

	// ① 什么都不带 ⇒ 空（队列侧落 cocoon，存量调用方零感知）
	if got, err := resolveTaskClass("", ""); err != nil || got != "" {
		t.Fatalf("空提交 = (%q,%v)，want (空,nil)", got, err)
	}
	// ② 带 class 没 cocoon_id ⇒ 拒（否则谁都能自称 interactive）
	if _, err := resolveTaskClass("interactive", ""); err == nil || err.code != "CLASS_REQUIRES_COCOON" {
		t.Fatalf("缺 cocoon_id 没被拒：%v", err)
	}
	// ③ 没装配查询函数 ⇒ fail-closed 拒
	if _, err := resolveTaskClass("cocoon", "cocoon-1"); err == nil || err.code != "CLASS_LOOKUP_UNWIRED" {
		t.Fatalf("未装配时没拒：%v", err)
	}

	// 装配：cocoon-1 冻结在 cocoon
	cocoonClassLookup = func(id string) (string, bool) {
		if id == "cocoon-1" {
			return "cocoon", true
		}
		return "", false
	}
	// ⑤ 查不到茧 ⇒ 拒（不能拿"查不到"当"随便给"）
	if _, err := resolveTaskClass("cocoon", "cocoon-404"); err == nil || err.code != "COCOON_NOT_FOUND" {
		t.Fatalf("茧不存在时没拒：%v", err)
	}
	// ④ 自升 ⇒ 拒；持平/自降 ⇒ 放行
	if _, err := resolveTaskClass("interactive", "cocoon-1"); err == nil || err.code != "CLASS_UPGRADE_REJECTED" {
		t.Fatalf("自升没被拒：%v", err)
	}
	if got, err := resolveTaskClass("cocoon", "cocoon-1"); err != nil || got != "cocoon" {
		t.Fatalf("持平被拒：%q %v", got, err)
	}
	if got, err := resolveTaskClass("batch", "cocoon-1"); err != nil || got != "batch" {
		t.Fatalf("自降被拒：%q %v", got, err)
	}
	// 大写/空白归一化（落盘只留三个字面量之一）
	if got, err := resolveTaskClass(" BATCH ", "cocoon-1"); err != nil || got != "batch" {
		t.Fatalf("归一化失败：%q %v", got, err)
	}
}

// 端到端：POST /api/tasks 带自升 ⇒ 400 且不入队；带自降 ⇒ 入队且 Task.Class 落对。
func TestSubmitTaskClassEntryEndToEnd(t *testing.T) {
	prev := cocoonClassLookup
	t.Cleanup(func() { cocoonClassLookup = prev })
	cocoonClassLookup = func(id string) (string, bool) { return "cocoon", id == "cocoon-1" }

	h := newTestHandlers()
	// 并发 0 ⇒ 只入队不派发（本件验的是"入口收不收、字段落没落"，不验执行；
	// 派发会建任务目录，那是别人的判据、也避免在真机 /tmp 留垃圾）。
	h.Scheduler = newQueueTestScheduler(t, 0)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.SubmitTaskHandler(w, req)
		return w
	}

	// 自升 ⇒ 400 CLASS_UPGRADE_REJECTED
	w := post(`{"description":"想插队","class":"interactive","cocoon_id":"cocoon-1","steps":[{"kind":"do","text":"x"}]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("自升竟然没 400：%d %s", w.Code, w.Body.String())
	}
	if code, _ := apiErr(t, w); code != "CLASS_UPGRADE_REJECTED" {
		t.Fatalf("错因码不是 CLASS_UPGRADE_REJECTED：%q", code)
	}

	// 自降 ⇒ 200，且落进任务
	w = post(`{"description":"后台活","class":"batch","cocoon_id":"cocoon-1","steps":[{"kind":"do","text":"x"}]}`)
	if w.Code != http.StatusOK && w.Code != http.StatusCreated && w.Code != http.StatusAccepted {
		t.Fatalf("自降被拒：%d %s", w.Code, w.Body.String())
	}
	h.Scheduler.mu.Lock()
	defer h.Scheduler.mu.Unlock()
	found := false
	for _, tk := range h.Scheduler.queue {
		if tk.Class == "batch" && tk.CocoonID == "cocoon-1" {
			found = true
		}
	}
	for _, tk := range h.Scheduler.running {
		if tk.Class == "batch" && tk.CocoonID == "cocoon-1" {
			found = true
		}
	}
	if !found {
		t.Fatal("自降提交没落进队列（Class/CocoonID 丢了）")
	}
}

func idsOf(ts []*Task) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
