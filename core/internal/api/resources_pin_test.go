package api

// resources_pin_test.go —— POST /api/resources/pin|unpin 的反例优先测试。
//
// 红线（逐条有断言）：
//   - Q5：ttl_s<=0 一律 400（无 TTL 的 pin 等同内存泄漏）；
//   - 未托管绝不接管：未托管项（managed=false）拒绝，且**零调用**动作侧；
//   - 非驻留绝不启动：不在驻留清单里的模型拒绝，且**零调用**动作侧（注入假 manager 断言零调用）。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
	"github.com/Mr2109/zerg-swarm/core/internal/resources"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/go-chi/chi/v5"
)

// fakePinController 记录调用（红线断言：拒绝路径必须零调用）。
type fakePinController struct {
	pinCalls   []string
	unpinCalls []string
	err        error
}

func (f *fakePinController) PinResource(host, model string, ttlS int) error {
	f.pinCalls = append(f.pinCalls, host+"/"+model)
	return f.err
}

func (f *fakePinController) UnpinResource(host, model string) error {
	f.unpinCalls = append(f.unpinCalls, host+"/"+model)
	return f.err
}

// newPinTestRouterAndFake 造路由（同一套 AuthMiddleware）+ 注入假动作侧。
func newPinTestRouterAndFake(h *Handlers) (*chi.Mux, *fakePinController) {
	fake := &fakePinController{}
	h.ResourcePins = fake
	return newResourcesTestRouter(h), fake
}

// machineWithResident 写一台带驻留明细的机器快照。
func machineWithResident(t *testing.T, h *Handlers, machine string, entries ...resources.ResidentEntry) {
	t.Helper()
	h.Store.ReceiveHeartbeat(store.HeartbeatRequest{
		Machine:        machine,
		MemTotalGb:     128,
		MemAvailableGb: 120,
		VramKnown:      true,
		VramTotalGb:    24,
		VramFreeGb:     20,
		Resident:       entries,
	})
}

// ── Q5：ttl_s<=0 一律 400（且零调用） ────────────────────────────────────────

func TestResourcePin_TTLRequired(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a", resources.ResidentEntry{Alias: "example-35b-v2", State: "ready", Managed: true})
	r, fake := newPinTestRouterAndFake(h)

	for _, ttl := range []string{"0", "-1", "-600"} {
		body := `{"host":"node-a","model":"example-35b-v2","ttl_s":` + ttl + `}`
		w := doResReq(t, r, http.MethodPost, "/api/resources/pin", "test-token", body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("ttl_s=%s 应 400，实得 %d body=%s", ttl, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "PIN_TTL_REQUIRED") {
			t.Errorf("错误码应为 PIN_TTL_REQUIRED，实得 %s", w.Body.String())
		}
	}
	if len(fake.pinCalls) != 0 {
		t.Fatalf("非法 TTL 的拒绝路径必须零调用动作侧，实得 %v", fake.pinCalls)
	}
}

// ── 红线：pin 不在驻留清单里的模型 → 拒绝且零调用（绝不启动/接管） ──────────────

func TestResourcePin_NotResidentRejectedNoAction(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a") // 驻留清单为空
	r, fake := newPinTestRouterAndFake(h)

	w := doResReq(t, r, http.MethodPost, "/api/resources/pin", "test-token",
		`{"host":"node-a","model":"ghost","ttl_s":600}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("非驻留项应 409，实得 %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "MODEL_NOT_RESIDENT") {
		t.Errorf("错误码应为 MODEL_NOT_RESIDENT，实得 %s", w.Body.String())
	}
	if len(fake.pinCalls) != 0 {
		t.Fatalf("红线被破：非驻留项触发了动作侧调用 %v（等于启动/接管进程）", fake.pinCalls)
	}
}

// ── 红线（Q6）：未托管项拒绝且零调用（绝不接管手工进程） ─────────────────────

func TestResourcePin_UnmanagedRejectedNoAction(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a", resources.ResidentEntry{Alias: "manual", State: "ready", Managed: false})
	r, fake := newPinTestRouterAndFake(h)

	w := doResReq(t, r, http.MethodPost, "/api/resources/pin", "test-token",
		`{"host":"node-a","model":"manual","ttl_s":600}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("未托管项应 409，实得 %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "UNMANAGED_NOT_PINNABLE") {
		t.Errorf("错误码应为 UNMANAGED_NOT_PINNABLE，实得 %s", w.Body.String())
	}
	if len(fake.pinCalls) != 0 {
		t.Fatalf("红线被破：未托管项触发了动作侧调用 %v（等于接管手工进程）", fake.pinCalls)
	}
}

// ── 成功路径：已驻留且托管 → 转发一次（按别名寻址） ──────────────────────────

func TestResourcePin_SuccessCallsControllerOnce(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a",
		resources.ResidentEntry{Digest: "sha256:x", Alias: "example-35b-v2", State: "ready", Managed: true})
	r, fake := newPinTestRouterAndFake(h)

	w := doResReq(t, r, http.MethodPost, "/api/resources/pin", "test-token",
		`{"host":"node-a","model":"example-35b-v2","ttl_s":600}`)
	if w.Code != http.StatusOK {
		t.Fatalf("应 200，实得 %d body=%s", w.Code, w.Body.String())
	}
	if len(fake.pinCalls) != 1 || fake.pinCalls[0] != "node-a/example-35b-v2" {
		t.Fatalf("应恰好转发一次且按别名寻址，实得 %v", fake.pinCalls)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["pinned"] != true || resp["ttl_s"] != float64(600) {
		t.Fatalf("响应应回显 pinned/ttl_s，实得 %v", resp)
	}
}

// ── 未知机器 → 404；unpin 同理的红线 ─────────────────────────────────────────

func TestResourcePin_UnknownMachine(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	r, fake := newPinTestRouterAndFake(h)
	w := doResReq(t, r, http.MethodPost, "/api/resources/pin", "test-token",
		`{"host":"nowhere","model":"m","ttl_s":60}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("未知机器应 404，实得 %d body=%s", w.Code, w.Body.String())
	}
	if len(fake.pinCalls) != 0 {
		t.Fatalf("未知机器拒绝路径必须零调用，实得 %v", fake.pinCalls)
	}
}

func TestResourceUnpin_NotResidentRejectedNoAction(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a")
	r, fake := newPinTestRouterAndFake(h)
	w := doResReq(t, r, http.MethodPost, "/api/resources/unpin", "test-token",
		`{"host":"node-a","model":"ghost"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("非驻留 unpin 应 409，实得 %d body=%s", w.Code, w.Body.String())
	}
	if len(fake.unpinCalls) != 0 {
		t.Fatalf("红线被破：非驻留 unpin 触发了动作侧调用 %v", fake.unpinCalls)
	}
}

func TestResourceUnpin_UnmanagedRejectedNoAction(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a", resources.ResidentEntry{Alias: "manual", State: "ready", Managed: false})
	r, fake := newPinTestRouterAndFake(h)
	w := doResReq(t, r, http.MethodPost, "/api/resources/unpin", "test-token",
		`{"host":"node-a","model":"manual"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("未托管 unpin 应 409，实得 %d body=%s", w.Code, w.Body.String())
	}
	if len(fake.unpinCalls) != 0 {
		t.Fatalf("红线被破：未托管 unpin 触发了动作侧调用 %v", fake.unpinCalls)
	}
}

// ── 未接线（ResourcePins=nil）→ 503（如实承认，不假装成功） ────────────────────

func TestResourcePin_NotWiredReturns503(t *testing.T) {
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "node-a", resources.ResidentEntry{Alias: "example-35b-v2", State: "ready", Managed: true})
	r := newResourcesTestRouter(h) // ResourcePins 保持 nil
	w := doResReq(t, r, http.MethodPost, "/api/resources/pin", "test-token",
		`{"host":"node-a","model":"example-35b-v2","ttl_s":60}`)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("未接线应 503，实得 %d body=%s", w.Code, w.Body.String())
	}
}

// ── 默认动作侧（SubEndPinController）：转发到子端，地址解析/错误如实 ────────────

func TestSubEndPinController_ForwardsPin(t *testing.T) {
	var gotPath, gotModel, gotToken string
	var gotTTL int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Auth-Token")
		var b struct {
			Model string `json:"model"`
			TTLS  int    `json:"ttl_s"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		gotModel, gotTTL = b.Model, b.TTLS
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := &SubEndPinController{Token: "tok", BaseURL: func(host string) (string, bool) { return srv.URL, true }}
	if err := c.PinResource("node-a", "example-35b-v2", 600); err != nil {
		t.Fatalf("转发应成功：%v", err)
	}
	if gotPath != "/pin" || gotModel != "example-35b-v2" || gotTTL != 600 || gotToken != "tok" {
		t.Fatalf("转发内容不对：path=%s model=%s ttl=%d token=%s", gotPath, gotModel, gotTTL, gotToken)
	}
}

func TestSubEndPinController_Non200IsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"not_resident"}`))
	}))
	defer srv.Close()
	c := &SubEndPinController{BaseURL: func(host string) (string, bool) { return srv.URL, true }}
	if err := c.PinResource("node-a", "ghost", 60); err == nil {
		t.Fatal("子端非 200 必须如实报错，不能假装成功")
	}
}

func TestSubEndPinController_NoAddressForLocal(t *testing.T) {
	c := &SubEndPinController{Fleet: map[string]config.FleetNode{}}
	if err := c.PinResource("local", "example-35b-v2", 60); err == nil {
		t.Fatal("本机无独立子端必须明确报错")
	} else if !strings.Contains(err.Error(), "子端地址") {
		t.Fatalf("错误信息应说明无子端地址，实得 %v", err)
	}
}

// ── GAP-20261101-02：主机名回显不被「用户折叠」吃掉 ──────────────────────────────
//
// 实测病灶（2026-11-01 原始复现命令，2026-11-05 复跑仍在）：
//
//	zerg resource unpin Nemotron-3.5-Super-VL-120B-A12B@Mr2109 --yes
//	→ 模型不在该机驻留清单内: Nemotron-3.5-Super-VL-120B-A12B@${USER}(pin 绝不启动/接管进程)
//
// 根因**不是**模板没展开（报错构造侧无 `${USER}` 字面量）：是编码前的脱敏把裸用户名折成
// `${USER}`，而本机主机名与 OS 用户名同名 ⇒ 主机名被一起折掉。本格用**运行期取到的用户名**
// 当主机名造同形夹具（✗ 不写死 `Mr2109`），四种断言：正控证明折叠确实发生、反控证明 keep 一口
// 保得住、整形证明 HTTP 面上主机名逐字可读、安全面证明秘密仍被遮。
func TestResourceUnpin_HostEchoSurvivesUserFold(t *testing.T) {
	foldUser := redact.User()
	if foldUser == "" {
		t.Skip("本机取不到用户名 ⇒ 用户折叠未启用，这一格不成立（不写成假绿）")
	}
	msg := "模型不在该机驻留清单内: ghost@" + foldUser + "（pin 绝不启动/接管进程）"

	// ① 正控：全局脱敏确实把主机名折成 ${USER}（证明本格测的是真机理，不是文案碰巧）
	if got := redactedMessage(msg); !strings.Contains(got, "${USER}") || strings.Contains(got, "@"+foldUser) {
		t.Fatalf("正控失败：期望全局脱敏折掉主机名，实得 %q", got)
	}
	// ② 反控：keep 一口把主机名逐字保住
	if got := redactedMessageKeep(msg, foldUser); !strings.Contains(got, "@"+foldUser) || strings.Contains(got, "${USER}") {
		t.Fatalf("keep 一口没保住主机名：%q", got)
	}
	// ③ 安全面：keep 只保护标识符，**秘密仍须被遮**（同一串里两件事同时成立）
	sec := "token=abcdef0123456789 @" + foldUser
	if got := redactedMessageKeep(sec, foldUser); strings.Contains(got, "abcdef0123456789") || !strings.Contains(got, "REDACTED") {
		t.Fatalf("keep 一口把秘密也放过了（脱敏失效）：%q", got)
	}

	// ④ 真 HTTP 面：本机名当主机名 ⇒ 409 MODEL_NOT_RESIDENT，报错里主机名逐字可读、无 ${USER}
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, foldUser) // 该机有心跳账本，但驻留清单为空
	r, fake := newPinTestRouterAndFake(h)
	w := doResReq(t, r, http.MethodPost, "/api/resources/unpin", "test-token",
		`{"host":"`+foldUser+`","model":"ghost"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("非驻留项应 409，实得 %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "MODEL_NOT_RESIDENT") {
		t.Errorf("错误码应为 MODEL_NOT_RESIDENT，实得 %s", body)
	}
	if !strings.Contains(body, "ghost@"+foldUser) {
		t.Errorf("报错必须逐字回显主机名（GAP-20261101-02），实得 %s", body)
	}
	if strings.Contains(body, "${USER}") {
		t.Errorf("报错里仍有未展开的 ${USER} 字面量，实得 %s", body)
	}
	if len(fake.unpinCalls) != 0 {
		t.Fatalf("红线被破：非驻留项触发了动作侧调用 %v", fake.unpinCalls)
	}
}

// ── GAP-20261101-02（同一句报错的**模型槽**）：主机名保住之后，`X@host` 里的 X 仍会被折 ──
//
// 实测（2026-11-05 · `go -overlay` 只读复跑 HEAD）：`{"host":"edge-node","model":"<用户名>-vl"}` 走到
// MODEL_NOT_RESIDENT 时报错是 `模型不在该机驻留清单内: ${USER}-vl@edge-node（…）` —— 主机名已可读，
// 模型名却被折叠正则（`(?i)` + 用户名，**无词边界**）整段吃掉，操作者看不出是哪个模型。
// keep 契约本就把「主机名 / 模型名这种回显」列为允许项（obs_bridge.go），故与 host 一并 keep。
func TestResourceUnpin_ModelEchoSurvivesUserFold(t *testing.T) {
	foldUser := redact.User()
	if foldUser == "" {
		t.Skip("本机取不到用户名 ⇒ 用户折叠未启用，这一格不成立（不写成假绿）")
	}
	model := foldUser + "-vl" // 含用户名 ⇒ 折叠正则会命中（无词边界）

	// ① 正控：全局脱敏确实把模型名折掉（证明本格测的是真机理，不是文案碰巧）
	if got := redactedMessage("模型不在该机驻留清单内: " + model + "@edge-node（pin 绝不启动/接管进程）"); !strings.Contains(got, "${USER}") {
		t.Fatalf("正控失败：期望全局脱敏折掉模型名，实得 %q", got)
	}

	// ② 真 HTTP 面：模型名与主机名**都**逐字可读、无 ${USER}
	h, _ := newLedgerHandlers(t)
	machineWithResident(t, h, "edge-node") // 该机有心跳账本，但驻留清单为空
	r, fake := newPinTestRouterAndFake(h)
	w := doResReq(t, r, http.MethodPost, "/api/resources/unpin", "test-token",
		`{"host":"edge-node","model":"`+model+`"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("非驻留项应 409，实得 %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, model+"@edge-node") {
		t.Errorf("报错必须逐字回显模型名与主机名（GAP-20261101-02），实得 %s", body)
	}
	if strings.Contains(body, "${USER}") {
		t.Errorf("报错里仍有 ${USER} 折痕，实得 %s", body)
	}
	if len(fake.unpinCalls) != 0 {
		t.Fatalf("红线被破：非驻留项触发了动作侧调用 %v", fake.unpinCalls)
	}
}
