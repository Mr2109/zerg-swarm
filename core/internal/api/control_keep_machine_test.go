package api

// control_keep_machine_test.go —— GAP-20261105-03：控制面报错里的「机器可操作性」。
//
// 病灶（`gap show GAP-20261105-03`）：脱敏层把**与本机 OS 用户名同名的主机名**折成 `${USER}`，
// 不止 `resource unpin` 一处（那一处已由 GAP-20261101-02 修好）：
//
//	POST /api/control/load   → MODEL_NOT_DEPLOYED / MACHINE_NOT_FOUND / MACHINE_RETIRED / FORWARD_FAILED
//	POST /api/control/unload → MACHINE_NOT_FOUND / MACHINE_RETIRED / FORWARD_FAILED
//
// 同样把 `Mr2109` 渲染成 `${USER}` ⇒ 操作者看不出「是哪台机」，也照抄不了「请用 machine=…」。
//
// 本格用**运行期取到的用户名**造同形夹具（✗ 不写死 Mr2109，免得换机就假绿），三条断言：
//  ① 正控：同形文案走全局脱敏确实被折（证明测的是真机理，不是文案碰巧）；
//  ② 各报错面：机器名逐字可读（keep 一口保住），且**无** `${USER}` 字面量；
//  ③ 转发类报错补出「哪台 · 哪个端口」（端口取自名册，纯数字不被脱敏），否则「打不到」时无处下手。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
)

// gap1105Fleet —— 名册夹具：`fold`（与本机用户名同名的机器）指向 127.0.0.1:1（必拒连），
// `other` 指向 127.0.0.1:2；模型 m1 只部署在 `fold` 上；m-local 的候选机是已退役的 `local`
// （命中退役档要**先**过「候选机存在」那一关 —— 见 LoadHandler 的判定顺序）。
func gap1105Fleet(fold string) *config.FleetConfig {
	return &config.FleetConfig{
		Models: map[string][]config.ModelCandidate{
			"m1":      {{Host: fold}},
			"m-local": {{Host: "local"}},
		},
		Fleet: map[string]config.FleetNode{
			fold:    {Host: "127.0.0.1", Port: 1},
			"other": {Host: "127.0.0.1", Port: 2},
		},
	}
}

func gap1105Post(h *ControlHandlers, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	if path == "/api/control/unload" {
		h.UnloadHandler(w, req)
	} else {
		h.LoadHandler(w, req)
	}
	return w
}

// mustReadMachine —— 报错里必须逐字印出机器名，且不得出现 `${USER}` 折痕。
func mustReadMachine(t *testing.T, body, want, code string) {
	t.Helper()
	if !strings.Contains(body, code) {
		t.Fatalf("错误码应为 %s，实得 body=%s", code, body)
	}
	if !strings.Contains(body, want) {
		t.Errorf("报错必须逐字回显机器名 %q（GAP-20261105-03），实得 body=%s", want, body)
	}
	if strings.Contains(body, "${USER}") {
		t.Errorf("报错里仍有 ${USER} 字面量（机器名被折掉了），实得 body=%s", body)
	}
}

func TestGAP1105_ControlErrorsKeepMachineReadable(t *testing.T) {
	fold := redact.User()
	if fold == "" {
		t.Skip("取不到用户名 ⇒ 用户折叠未启用，这一格不成立（不写成假绿）")
	}

	// ① 正控：同形文案走全局脱敏，机器名确实被折成 ${USER}（本格测的是真机理）
	probe := "模型 m1 在机器 " + fold + " 无部署"
	if got := redactedMessage(probe); !strings.Contains(got, "${USER}") || strings.Contains(got, "在机器 "+fold) {
		t.Fatalf("正控失败：期望全局脱敏折掉机器名，实得 %q", got)
	}

	cfg := gap1105Fleet(fold)

	t.Run("load/MODEL_NOT_DEPLOYED_列出的部署机器可读", func(t *testing.T) {
		h := NewControlHandlers("tok", cfg)
		// m1 只部署在 fold 上；请求 other ⇒ 该机确无部署、且「实际有部署的机器」正是 fold
		w := gap1105Post(h, "/api/control/load", `{"machine":"other","model":"m1"}`)
		if w.Code != http.StatusNotFound {
			t.Fatalf("未部署该 404，实得 %d · body=%s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		mustReadMachine(t, body, fold, "MODEL_NOT_DEPLOYED")
		if !strings.Contains(body, "实际有部署的机器") {
			t.Errorf("必须列出该模型实际有部署的机器（唯一可操作信息），实得 body=%s", body)
		}
	})

	t.Run("load/MACHINE_NOT_FOUND_回显请求里的机器名", func(t *testing.T) {
		h := NewControlHandlers("tok", cfg)
		w := gap1105Post(h, "/api/control/load", `{"machine":"`+fold+`-ghost","model":"m1"}`)
		if w.Code != http.StatusNotFound {
			t.Fatalf("未知机器该 404，实得 %d · body=%s", w.Code, w.Body.String())
		}
		mustReadMachine(t, w.Body.String(), fold+"-ghost", "MACHINE_NOT_FOUND")
	})

	t.Run("load/MACHINE_RETIRED_指出的本机名可照抄", func(t *testing.T) {
		h := NewControlHandlers("tok", cfg)
		w := gap1105Post(h, "/api/control/load", `{"machine":"local","model":"m-local"}`)
		if w.Code != http.StatusGone {
			t.Fatalf("local 已退役该 410，实得 %d · body=%s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "MACHINE_RETIRED") {
			t.Fatalf("错误码应为 MACHINE_RETIRED，实得 body=%s", body)
		}
		if strings.Contains(body, "${USER}") {
			t.Errorf("报错里仍有 ${USER} 字面量，实得 body=%s", body)
		}
		// 本机名运行期派生（不再写死字面量）⇒ 用同一个派生口对账，且「照抄即用」的形状必须在
		name := localMachineName()
		if name == "" {
			t.Skip("取不到本机名 ⇒ 该格只能验「无 ${USER}」")
		}
		if !strings.Contains(body, "machine="+name) {
			t.Errorf("报错必须给出可照抄的 machine=%s，实得 body=%s", name, body)
		}
	})

	t.Run("load/FORWARD_FAILED_补出在哪台哪个端口", func(t *testing.T) {
		h := NewControlHandlers("tok", cfg)
		w := gap1105Post(h, "/api/control/load", `{"machine":"`+fold+`","model":"m1"}`)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("打不到子端该 502，实得 %d · body=%s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		mustReadMachine(t, body, fold, "FORWARD_FAILED")
		// ★ 只钉端口：拨号地址里的 IP 会被脱敏折成 [REDACTED]（有意为之），端口是能读的那一半；
		//   括注的括号会被 foldWidth 归一成半角 ⇒ 断言只钉「端口 N」这段。
		if !strings.Contains(body, "端口 1") {
			t.Errorf("转发失败必须给出名册里该机的子端端口，实得 body=%s", body)
		}
	})

	t.Run("unload/三类报错同样可读", func(t *testing.T) {
		h := NewControlHandlers("tok", cfg)

		if w := gap1105Post(h, "/api/control/unload", `{"machine":"`+fold+`-ghost"}`); w.Code != http.StatusNotFound {
			t.Fatalf("未知机器该 404，实得 %d · body=%s", w.Code, w.Body.String())
		} else {
			mustReadMachine(t, w.Body.String(), fold+"-ghost", "MACHINE_NOT_FOUND")
		}

		if w := gap1105Post(h, "/api/control/unload", `{"machine":"local"}`); w.Code != http.StatusGone {
			t.Fatalf("local 已退役该 410，实得 %d · body=%s", w.Code, w.Body.String())
		} else if b := w.Body.String(); strings.Contains(b, "${USER}") || !strings.Contains(b, "MACHINE_RETIRED") {
			t.Errorf("410 报错须为 MACHINE_RETIRED 且无 ${USER} 折痕，实得 body=%s", b)
		}

		if w := gap1105Post(h, "/api/control/unload", `{"machine":"other"}`); w.Code != http.StatusBadGateway {
			t.Fatalf("打不到子端该 502，实得 %d · body=%s", w.Code, w.Body.String())
		} else if b := w.Body.String(); !strings.Contains(b, "端口 2") || strings.Contains(b, "${USER}") {
			t.Errorf("转发失败须给出名册里该机的子端端口（端口 2），实得 body=%s", b)
		}
	})
}

// TestGAP1105_PortHintNoGuess —— 名册里没有的机器**不**印端口：
// `config.NodeAddr` 对未登记的机器会回退「机器名 + 默认端口」，那是猜测，不得当事实写进报错。
func TestGAP1105_PortHintNoGuess(t *testing.T) {
	fleet := map[string]config.FleetNode{"node-a": {Host: "<cluster-ip>", Port: 8200}}
	if got := machinePortHint(fleet, "node-a"); got != "（端口 8200）" {
		t.Errorf("在册机器应给出名册端口，实得 %q", got)
	}
	if got := machinePortHint(fleet, "ghost"); got != "" {
		t.Errorf("未登记机器不得凭空给端口，实得 %q", got)
	}
	if got := machinePortHint(map[string]config.FleetNode{"node-b": {Port: 8200}}, "node-b"); got != "" {
		t.Errorf("在册但未给 host 的机器不得给端口，实得 %q", got)
	}
	// 在册且未给 port ⇒ 走 NodeAddr 的默认端口口径（不是猜测，是既定回退）
	if got := machinePortHint(map[string]config.FleetNode{"node-c": {Host: "<cluster-ip>"}}, "node-c"); !strings.Contains(got, "8100") {
		t.Errorf("在册但未给 port 应回退默认端口 8100，实得 %q", got)
	}
}
