package api

// token_class_test.go —— 令牌档位的四条判据（本件只验**接线**，权重/老化/保留位的
// 算法判据在 internal/prioqueue，不在这里重复）。
//
//	① 默认签出 batch；
//	② 显式三档各自正确（闭集外必拒 · 字面量归一）；
//	③ 运行期请求不能改自己的 class（册面自升拒 · 请求面升档 400 · 空 class 不算降档）；
//	④ class 参与打分：interactive 令牌的件排在同刻入队的 batch 件之前。
//
// 只跑本件：
//
//	cd core && go test ./internal/api/ -run '^TestTokenClass' -count=1

import (
	"container/heap"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

// tkclsSubmitWithToken —— 走**真中间件 + 真 handler** 提一笔（令牌档经上下文到落库）。
func tkclsSubmitWithToken(t *testing.T, h *Handlers, shared string, reg *TokenRegistry, token, body string) (int, string, string) {
	t.Helper()
	chain := AuthMiddleware(shared, reg)(http.HandlerFunc(h.SubmitTaskHandler))
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Auth-Token", token)
	w := httptest.NewRecorder()
	chain.ServeHTTP(w, req)
	var resp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp.ID, w.Body.String()
}

// ① 默认签出 batch：没点名档位 ⇒ batch（不是 cocoon —— 任务侧缺省才是 cocoon）。
func TestTokenClassIssueDefaultsToBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token-class.json")
	reg := NewTokenRegistry(path)

	val, rec, err := reg.Issue("", "Mr2109")
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}
	if TokenClassDefault != "batch" {
		t.Fatalf("缺省档常量 = %q，want batch", TokenClassDefault)
	}
	if rec.Class != TokenClassDefault {
		t.Fatalf("缺省档 = %q，want batch", rec.Class)
	}
	if rec.ID != ShortTokenID(val) || len(rec.ID) != tokenShortIDLen {
		t.Fatalf("短 id = %q（want 摘要前 %d 位），len=%d", rec.ID, tokenShortIDLen, len(rec.ID))
	}
	// 五不进之「入库」：册子里只有摘要，且摘要里不许出现令牌值。
	if rec.Digest == val || strings.Contains(rec.Digest, val) {
		t.Fatalf("登记册里出现了令牌值（五不进之入库）：digest=%q", rec.Digest)
	}
	line := TokenIssueLogLine(rec)
	if line != "🔑 token "+rec.ID+" class=batch" {
		t.Fatalf("日志行 = %q，want `🔑 token <短id> class=batch`", line)
	}
	// 五不进之「日志」：日志行里不许出现令牌值。
	if strings.Contains(line, val) {
		t.Fatalf("日志行出现了令牌值（五不进之日志）：%q", line)
	}
	// 落盘 0600（摘要在册即可被冒名比对 ⇒ 读面必须收紧）。
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("登记册没落盘：%v", err)
	}
	if got := st.Mode().Perm(); got != tokenRegistryFileMode {
		t.Fatalf("登记册权限 = %#o，want %#o", got, tokenRegistryFileMode)
	}
	// 重载：仍在册、档位不变（签发是持久的，不是进程内一次性的）。
	reg2 := NewTokenRegistry(path)
	if err := reg2.Load(); err != nil {
		t.Fatalf("重载失败：%v", err)
	}
	got, ok := reg2.Lookup(val)
	if !ok {
		t.Fatal("重载后令牌不在册")
	}
	if got.ID != rec.ID || got.Class != "batch" {
		t.Fatalf("重载后记录 = %+v，want id=%s class=batch", got, rec.ID)
	}
	// 未在册的令牌 ⇒ 不认（鉴权侧不放宽）。
	if _, ok := reg2.Lookup(val + "x"); ok {
		t.Fatal("改一个字符的令牌竟然也在册（鉴权被放宽）")
	}
}

// ② 显式三档各自正确 + 闭集外必拒 + 字面量归一。
func TestTokenClassIssueExplicitThreeTiers(t *testing.T) {
	reg := NewTokenRegistry("") // 纯内存册
	cases := []struct {
		in     string
		want   string
		weight int
	}{
		{"interactive", "interactive", prioqueue.WeightInteractive},
		{"cocoon", "cocoon", prioqueue.WeightCocoon},
		{"batch", "batch", prioqueue.WeightBatch},
	}
	for _, c := range cases {
		val, rec, err := reg.Issue(c.in, "Mr2109")
		if err != nil {
			t.Fatalf("签发 %s 失败：%v", c.in, err)
		}
		if rec.Class != c.want {
			t.Fatalf("签发 %s ⇒ class=%q，want %q", c.in, rec.Class, c.want)
		}
		cls, ok := reg.ClassOf(val)
		if !ok {
			t.Fatalf("签发后 ClassOf(%s) 不在册", c.in)
		}
		if cls.Weight() != c.weight {
			t.Fatalf("%s 的调度权重 = %d，want %d（与 queue-aging 的 200/120/60 对齐）",
				c.want, cls.Weight(), c.weight)
		}
		if line := TokenIssueLogLine(rec); line != "🔑 token "+rec.ID+" class="+c.want {
			t.Fatalf("日志行 = %q，want class=%s", line, c.want)
		}
	}
	// 闭集外：写错必须拒（✗ 静默降档 —— 签错档的人会以为签成了）。
	if _, _, err := reg.Issue("urgent", "x"); err == nil || !errors.Is(err, ErrTokenClassClosedSet) {
		t.Fatalf("闭集外档位没被拒：err=%v", err)
	}
	if n := len(reg.Records()); n != len(cases) {
		t.Fatalf("被拒的签发竟然入册了：在册 %d，want %d", n, len(cases))
	}
	// 大小写/空白归一（人面敲 " INTERACTIVE " 也能签，落盘字面量只有一个形）。
	if _, rec, err := reg.Issue(" INTERACTIVE ", "x"); err != nil || rec.Class != "interactive" {
		t.Fatalf("大写档位归一失败：class=%q err=%v", rec.Class, err)
	}
}

// ③ 运行期不能自升：册面（SetClass）与请求面（带 class 的提交）两处都拒。
func TestTokenClassRuntimeCannotSelfUpgrade(t *testing.T) {
	reg := NewTokenRegistry("")
	val, rec, err := reg.Issue("batch", "Mr2109")
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}

	// (a) 册面：自升 ⇒ ErrClassImmutable；空 class ⇒ 显式拒（不把空当降档）。
	// batch 是**最低**档（60）：连升到 cocoon（120）都得拒 —— 这正是「运行期不可自升」。
	if _, err := reg.SetClass(rec.ID, "interactive"); err == nil || !errors.Is(err, prioqueue.ErrClassImmutable) {
		t.Fatalf("册面自升没被拒：err=%v", err)
	}
	if _, err := reg.SetClass(rec.ID, "cocoon"); err == nil || !errors.Is(err, prioqueue.ErrClassImmutable) {
		t.Fatalf("batch→cocoon 竟然放行（等于让最低档自己爬上去）：err=%v", err)
	}
	if _, err := reg.SetClass(rec.ID, ""); err == nil || !errors.Is(err, ErrTokenClassExplicit) {
		t.Fatalf("空 class 没被拒：err=%v", err)
	}
	if got, _ := reg.Lookup(val); got.Class != "batch" {
		t.Fatalf("被拒的改档竟然生效：class=%q", got.Class)
	}
	// 高档自降放行；降过之后再想升回去照样拒（上限只降不升）。
	_, hiRec, err := reg.Issue("interactive", "Mr2109")
	if err != nil {
		t.Fatalf("签发 interactive 失败：%v", err)
	}
	if down, err := reg.SetClass(hiRec.ID, "batch"); err != nil || down.Class != "batch" {
		t.Fatalf("自降被拒：class=%q err=%v", down.Class, err)
	}
	if _, err := reg.SetClass(hiRec.ID, "interactive"); err == nil {
		t.Fatal("降档后升回 interactive 竟然放行")
	}
	if _, err := reg.SetClass(hiRec.ID, "cocoon"); err == nil {
		t.Fatal("降档后升回 cocoon 竟然放行")
	}

	// (b) 请求面：令牌档 = 上限。batch 令牌请求 interactive ⇒ 400；持平/自降 ⇒ 放行。
	if _, cerr := resolveTaskClassFor("batch", "interactive", ""); cerr == nil || cerr.code != "CLASS_UPGRADE_REJECTED" {
		t.Fatalf("请求面自升没被拒：%+v", cerr)
	}
	if got, cerr := resolveTaskClassFor("batch", "batch", ""); cerr != nil || got != "batch" {
		t.Fatalf("持平被判红：got=%q err=%v", got, cerr)
	}
	if got, cerr := resolveTaskClassFor("interactive", "batch", ""); cerr != nil || got != "batch" {
		t.Fatalf("自降被判红：got=%q err=%v", got, cerr)
	}
	// 不报 class ⇒ 按令牌档走（令牌的档就是它派活的档）。
	if got, cerr := resolveTaskClassFor("interactive", "", ""); cerr != nil || got != "interactive" {
		t.Fatalf("缺省没跟令牌档：got=%q err=%v", got, cerr)
	}
}

// ③(c) 端到端：真中间件把档带进上下文，真 handler 按它判；共用令牌的旧口径零回归。
func TestTokenClassRequestFaceEndToEnd(t *testing.T) {
	reg := NewTokenRegistry("")
	batchTok, _, err := reg.Issue("batch", "Mr2109")
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}

	h := newTestHandlers()
	h.Scheduler = newQueueTestScheduler(t, 0) // 并发 0 ⇒ 只入队不派发

	// ① batch 令牌请求 interactive ⇒ 400 点名（运行期自升被拒）。
	code, _, raw := tkclsSubmitWithToken(t, h, "shared-token", reg, batchTok,
		`{"description":"自称高优","class":"interactive"}`)
	if code != http.StatusBadRequest || !strings.Contains(raw, "CLASS_UPGRADE_REJECTED") {
		t.Fatalf("batch 令牌自升没被拒：code=%d body=%s", code, raw)
	}

	// ② 同一枚令牌持平提交 ⇒ 202，且任务落 batch（令牌档真的进了任务）。
	code, id, raw := tkclsSubmitWithToken(t, h, "shared-token", reg, batchTok,
		`{"description":"按令牌档走","class":"batch"}`)
	if code != http.StatusAccepted {
		t.Fatalf("持平提交应 202，实得 %d · %s", code, raw)
	}
	tk := findQueuedTask(h, id)
	if tk == nil || tk.Class != "batch" {
		t.Fatalf("任务档位 = %+v，want batch（令牌档没接进落库）", tk)
	}

	// ③ 共用令牌的旧口径零回归：带 class 但没 cocoon ⇒ 仍按「class 只能由茧下发」拒。
	code, _, raw = tkclsSubmitWithToken(t, h, "shared-token", reg, "shared-token",
		`{"description":"共用令牌带 class","class":"interactive"}`)
	if code != http.StatusBadRequest || !strings.Contains(raw, "CLASS_REQUIRES_COCOON") {
		t.Fatalf("共用令牌旧口径被改坏：code=%d body=%s", code, raw)
	}

	// ④ 共用令牌不带 class ⇒ 照旧 202（存量调用方零感知）。
	code, _, raw = tkclsSubmitWithToken(t, h, "shared-token", reg, "shared-token",
		`{"description":"存量调用方"}`)
	if code != http.StatusAccepted {
		t.Fatalf("共用令牌不带 class 应 202，实得 %d · %s", code, raw)
	}

	// ⑤ 未在册的令牌 ⇒ 403（鉴权不放宽）。
	code, _, raw = tkclsSubmitWithToken(t, h, "shared-token", reg, "not-a-token",
		`{"description":"野令牌"}`)
	if code != http.StatusForbidden || !strings.Contains(raw, "AUTH_TOKEN_INVALID") {
		t.Fatalf("野令牌竟然被放行：code=%d body=%s", code, raw)
	}
}

// ④ class 参与打分：同一刻入队，interactive 令牌的件排在 batch 令牌的件之前。
func TestTokenClassDrivesSchedulerWeight(t *testing.T) {
	reg := NewTokenRegistry("")
	iTok, iRec, err := reg.Issue("interactive", "Mr2109")
	if err != nil {
		t.Fatalf("签发 interactive 失败：%v", err)
	}
	bTok, bRec, err := reg.Issue("batch", "Mr2109")
	if err != nil {
		t.Fatalf("签发 batch 失败：%v", err)
	}

	// 令牌 → 档（同一个判定口；两条路径都必须落成任务侧的字面量）。
	iClass, cerr := resolveTaskClassFor(iRec.Class, "", "")
	if cerr != nil {
		t.Fatalf("interactive 令牌定档失败：%v", cerr)
	}
	bClass, cerr := resolveTaskClassFor(bRec.Class, "", "")
	if cerr != nil {
		t.Fatalf("batch 令牌定档失败：%v", cerr)
	}
	if prioqueue.ClassOrDefault(iClass).Weight() <= prioqueue.ClassOrDefault(bClass).Weight() {
		t.Fatalf("两档权重没拉开：interactive=%d batch=%d",
			prioqueue.ClassOrDefault(iClass).Weight(), prioqueue.ClassOrDefault(bClass).Weight())
	}

	// 调度面：同刻入队，只一个槽 ⇒ 先派 interactive 那件。
	s := newQueueTestScheduler(t, 1)
	now := time.Now()
	s.mu.Lock()
	s.queue = TaskQueue{}
	heap.Init(&s.queue)
	s.queue = append(s.queue,
		&Task{ID: "tok-" + bRec.ID, Priority: PriorityInternal, Status: StatusQueued, Class: bClass, CreatedAt: now},
		&Task{ID: "tok-" + iRec.ID, Priority: PriorityInternal, Status: StatusQueued, Class: iClass, CreatedAt: now},
	)
	heap.Init(&s.queue)
	got := s.dispatchDecideLocked()
	s.mu.Unlock()

	if len(got) != 1 {
		t.Fatalf("只一个槽却派了 %d 件", len(got))
	}
	if got[0].ID != "tok-"+iRec.ID {
		t.Fatalf("派发顺序 = %s，want interactive 令牌那件（令牌档没接进打分）", got[0].ID)
	}
	// 两枚令牌的档位没有互相污染（同一册里各是各的）。
	if c, ok := reg.ClassOf(iTok); !ok || c != prioqueue.ClassInteractive {
		t.Fatalf("interactive 令牌查档 = %v ok=%v", c, ok)
	}
	if c, ok := reg.ClassOf(bTok); !ok || c != prioqueue.ClassBatch {
		t.Fatalf("batch 令牌查档 = %v ok=%v", c, ok)
	}
}

// ③(d) 签发面：共用令牌（人）能签高档；低档令牌**签不出**高档（自升在签发面同样被拒）。
func TestTokenClassIssueEndpointRefusesSelfUpgrade(t *testing.T) {
	reg := NewTokenRegistry("")
	RegisterTokenRegistry(reg)
	t.Cleanup(func() { RegisterTokenRegistry(nil) })

	shared := "shared-token"
	batchTok, _, err := reg.Issue("batch", "Mr2109")
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}

	h := &Handlers{}
	router := chi.NewRouter()
	router.Post("/api/tokens", h.TokenIssueHandler)
	router.Patch("/api/tokens/{id}", h.TokenSetClassHandler)
	chain := AuthMiddleware(shared, reg)(router)

	call := func(method, path, token, body string) (int, map[string]any, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Auth-Token", token)
		w := httptest.NewRecorder()
		chain.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out, w.Body.String()
	}

	// ① 人面（共用令牌）签 interactive ⇒ 201，响应体带令牌值（仅此一次）。
	code, out, raw := call(http.MethodPost, "/api/tokens", shared, `{"class":"interactive","issued_by":"Mr2109"}`)
	if code != http.StatusCreated {
		t.Fatalf("人面签 interactive 应 201，实得 %d · %s", code, raw)
	}
	if out["class"] != "interactive" || out["token"] == "" || out["token"] == nil {
		t.Fatalf("签发响应不完整：%s", raw)
	}
	issued := out["token"].(string)

	// ② 那枚 interactive 令牌真的能用（在册 + 档位对）。
	if c, ok := reg.ClassOf(issued); !ok || c != prioqueue.ClassInteractive {
		t.Fatalf("签出的令牌查档 = %v ok=%v", c, ok)
	}

	// ③ batch 令牌想签 interactive ⇒ 403（运行期不可自升）。
	code, _, raw = call(http.MethodPost, "/api/tokens", batchTok, `{"class":"interactive"}`)
	if code != http.StatusForbidden || !strings.Contains(raw, "TOKEN_CLASS_UPGRADE_REJECTED") {
		t.Fatalf("batch 令牌越档签发没被拒：code=%d body=%s", code, raw)
	}
	// ④ batch 令牌签 batch ⇒ 201（持平放行）。
	code, _, raw = call(http.MethodPost, "/api/tokens", batchTok, `{"class":"batch"}`)
	if code != http.StatusCreated {
		t.Fatalf("batch 令牌签 batch 应 201，实得 %d · %s", code, raw)
	}
	// ⑤ 闭集外 ⇒ 400。
	code, _, raw = call(http.MethodPost, "/api/tokens", shared, `{"class":"urgent"}`)
	if code != http.StatusBadRequest || !strings.Contains(raw, "TOKEN_CLASS_INVALID") {
		t.Fatalf("闭集外档位没被拒：code=%d body=%s", code, raw)
	}

	// ⑥ 改档：空 class ⇒ 400（降档必须显式）；升档 ⇒ 409；降档 ⇒ 200。
	iRec, ok := reg.Lookup(issued)
	if !ok {
		t.Fatal("签出的令牌不在册")
	}
	code, _, raw = call(http.MethodPatch, "/api/tokens/"+iRec.ID, shared, `{}`)
	if code != http.StatusBadRequest || !strings.Contains(raw, "TOKEN_CLASS_EXPLICIT") {
		t.Fatalf("空 class 改档没被拒：code=%d body=%s", code, raw)
	}
	// 先把 interactive 降到 batch（合法），再想升回去 ⇒ 409。
	code, _, raw = call(http.MethodPatch, "/api/tokens/"+iRec.ID, shared, `{"class":"batch"}`)
	if code != http.StatusOK {
		t.Fatalf("降档应 200，实得 %d · %s", code, raw)
	}
	code, _, raw = call(http.MethodPatch, "/api/tokens/"+iRec.ID, shared, `{"class":"interactive"}`)
	if code != http.StatusConflict || !strings.Contains(raw, "TOKEN_CLASS_UPGRADE_REJECTED") {
		t.Fatalf("降档后升回没被拒：code=%d body=%s", code, raw)
	}
}
