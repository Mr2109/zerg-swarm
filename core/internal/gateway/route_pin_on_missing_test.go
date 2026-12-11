// route_pin_on_missing_test.go —— `chat send --on-missing fallback` 的**选路层**牙。
//
// 命令面的三格在 `cmd/zerg/chat_send_host_test.go`；本件钉的是它透传到网关后的判词：
//
//	① 缺省（missingMode="" 且 env 未设）⇒ 仍 fail-closed（负控，与 ⑤ 环境开关件同一格）
//	② 本轮头 fallback + pin 目标「声明有、未驻留」⇒ 回落到确有驻留的机器
//	③ 本轮头 fallback + pin 目标「连声明都没有」⇒ 回落到确有驻留的机器（旧实现这一格硬拒）
//	④ 本轮头 fallback 但别处也无驻留 ⇒ 仍 fail-closed（不瞎猜、不冷启到别处）
package gateway

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestRoutePinOnMissing_HeaderFallback_DeclaredNotResident(t *testing.T) {
	g := evTestGateway(t,
		beatDeclaredOnly("node-a", "m"),
		beatResident("node-b", "m", "/models/m.gguf"),
	)
	// ① 负控：没给本轮意图 ⇒ fail-closed。
	if _, err := g.pickRouteForRequestMode("m", "node-a", "", "", ""); err == nil {
		t.Fatal("缺省（无 --on-missing）本该 fail-closed")
	} else {
		var pinErr *PinModelUnavailableError
		if !errors.As(err, &pinErr) {
			t.Fatalf("缺省拒绝时错误类型不对：%T %v", err, err)
		}
	}
	// ② 显式 fallback ⇒ 落到 node-b。
	r, err := g.pickRouteForRequestMode("m", "node-a", "fallback", "", "")
	if err != nil {
		t.Fatalf("显式 fallback 本该回落：%v", err)
	}
	if r.Host != "node-b" {
		t.Fatalf("回落目标不对：期望 node-b，实得 %s", r.Host)
	}
}

func TestRoutePinOnMissing_HeaderFallback_NotEvenCandidate(t *testing.T) {
	g := evTestGateway(t,
		beatNoModel("node-a"),
		beatResident("node-b", "m", "/models/m.gguf"),
	)
	if _, err := g.pickRouteForRequestMode("m", "node-a", "", "", ""); err == nil {
		t.Fatal("缺省本该 fail-closed（该机连候选都不是）")
	}
	r, err := g.pickRouteForRequestMode("m", "node-a", "fallback", "", "")
	if err != nil {
		t.Fatalf("显式 fallback 本该回落到有驻留的那台：%v", err)
	}
	if r.Host != "node-b" {
		t.Fatalf("回落目标不对：期望 node-b，实得 %s", r.Host)
	}
}

func TestRoutePinOnMissing_HeaderFallback_NoWarmStillFails(t *testing.T) {
	g := evTestGateway(t, beatNoModel("node-a"), beatNoModel("node-b"))
	if _, err := g.pickRouteForRequestMode("m", "node-a", "fallback", "", ""); err == nil {
		t.Fatal("别处也无驻留时 fallback 不许瞎猜（应 fail-closed）")
	}
}

// pinMissingOf 只认逐字 fallback —— 拼错/空 一律当没给（服务端不猜）。
func TestRoutePinOnMissing_HeaderParsing(t *testing.T) {
	req := httptest.NewRequest("POST", "/infer", nil)
	if got := pinMissingOf(req); got != "" {
		t.Fatalf("无头应得空串，实得 %q", got)
	}
	req.Header.Set(pinMissingHeaderName, "Fallback")
	if got := pinMissingOf(req); got != "fallback" {
		t.Fatalf("大小写不敏感应收成 fallback，实得 %q", got)
	}
	req.Header.Set(pinMissingHeaderName, "sometimes")
	if got := pinMissingOf(req); got != "" {
		t.Fatalf("坏值应得空串（走缺省 fail-closed），实得 %q", got)
	}
}
