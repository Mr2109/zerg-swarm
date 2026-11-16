// slice_depends_gap10_test.go —— 缺口 `GAP-20261029-10` 的**负控**: `depends_on` 指向不存在的片时,
// 主控 400 的响应体必须**逐个点名**每个缺失的依赖 id(✗ 只点第一条 —— 那等于让调用方猜)。
//
// 判据(逐条对缺口):
//
//	① 真片先在板上(S1) —— 证明「存在的依赖不误报」
//	② 同一次请求带 3 枚悬空(其中 1 枚重复) ⇒ 400 · code=SLICE_DEPENDS_DANGLING
//	③ 响应体里**每一枚**悬空 id 都出现,且各只出现 1 次(去重,不刷屏)
//	④ 拒绝 ⇒ 不入队(队列长度不变),不是「先入队再报错」
package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSliceMount_DanglingDepErrorNamesEveryMissingID(t *testing.T) {
	s := newSliceTestScheduler(t)
	h := &Handlers{Scheduler: s}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
		w := httptest.NewRecorder()
		h.SubmitTaskHandler(w, req)
		return w
	}

	// ① 板上先挂真片 S1 —— 它是「存在的依赖」,后面不该出现在缺失名单里
	if w := post(`{"description":"依赖片","slice_id":"S1","acceptance":["echo ok"],"steps":[{"kind":"do","text":"跑用例"}]}`); w.Code != http.StatusAccepted {
		t.Fatalf("① 合法片 S1 应 202,实际 %d(body=%s)", w.Code, w.Body.String())
	}
	before := s.QueueLen()

	// ② 同一次提交带多枚悬空(NOPE-A 重复写两次 ⇒ 只该点名一次)
	w := post(`{"description":"多枚悬空","slice_id":"S9","depends_on":["S1","NOPE-A","NOPE-B","NOPE-A"],"acceptance":["echo ok"],"steps":[{"kind":"do","text":"跑用例"}]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("② 悬空依赖必须 400,实际 %d(body=%s)", w.Code, w.Body.String())
	}
	var e struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("② 400 响应体应是 JSON 信封: %v(body=%s)", err, w.Body.String())
	}
	if e.Error.Type != SliceErrDependsDangling {
		t.Fatalf("② code 应为 %s,实际 %q", SliceErrDependsDangling, e.Error.Type)
	}

	// ③ 每一枚缺失 id 都点名(字面量带引号 —— 与命令面逐字对齐)
	for _, want := range []string{`"NOPE-A"`, `"NOPE-B"`, "不存在的片", "怎么改"} {
		if !strings.Contains(e.Error.Message, want) {
			t.Fatalf("③ 400 body 缺字样 %s —— 错误没说清是哪一片缺(message=%s)", want, e.Error.Message)
		}
	}
	if got := strings.Count(e.Error.Message, `"NOPE-A"`); got != 1 {
		t.Fatalf("③ 重复写的同一枚悬空 id 只该点名 1 次,实际 %d 次(message=%s)", got, e.Error.Message)
	}

	// ④ 拒绝 = 不入队(队列只有前面那张真片)
	if got := s.QueueLen(); got != before {
		t.Fatalf("④ 悬空依赖的片不该入队: 期望队列 %d,实际 %d", before, got)
	}
	t.Logf("② ③ ④ 400 原文: %s", e.Error.Message)
}

// TestSliceMount_SingleDanglingStillNamesIt —— 单枚悬空的最简负控(缺口原文那条:
// 「不存在的依赖 → 400 且 body 含该 id」): 板上空 ⇒ S1234 必悬空,body 必须含 S1234。
func TestSliceMount_SingleDanglingStillNamesIt(t *testing.T) {
	s := newSliceTestScheduler(t)
	h := &Handlers{Scheduler: s}
	req := httptest.NewRequest(http.MethodPost, "/api/tasks",
		strings.NewReader(`{"description":"单枚悬空","slice_id":"S5","depends_on":["S1234"],"acceptance":["echo ok"],"steps":[{"kind":"do","text":"跑用例"}]}`))
	w := httptest.NewRecorder()
	h.SubmitTaskHandler(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("悬空依赖应 400,实际 %d(body=%s)", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, "S1234") {
		t.Fatalf("400 body 必须点名缺失的依赖 id S1234,实际: %s", body)
	}
	if s.QueueLen() != 0 {
		t.Fatalf("悬空依赖不该入队,实际队列 %d", s.QueueLen())
	}
}
