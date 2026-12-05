// route_resident_hint_test.go —— 判据：路由失败时的「现驻件」建议（GAP-20261205-11）。
//
// 三态亲测（这一件只给建议、不改路由判定 —— 登记≠拦）：
//
//	① 有现驻件 ⇒ 建议里点名到「名字@机器」；
//	② 状态不可服务（crashed/zombie/stopped）⇒ 不列（在册但已死 ≠ 能服务）；
//	③ 一台驻留都没有 ⇒ 空串（✗ 不编、✗ 拿空话凑）。
package gateway

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/resources"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

func TestResidentHintName(t *testing.T) {
	cases := []struct{ alias, file, want string }{
		{"qwen4-35b", "/data/models/x.gguf", "qwen4-35b"},              // 别名优先
		{"", "/data/models/qwen4/Qwen4-35B-A3B.gguf", "Qwen4-35B-A3B"}, // 别名空 ⇒ 文件名去后缀
		{"", "", ""}, // 都没有 ⇒ 空（不编）
		{"", ".", ""},
		{"", "/", ""},
	}
	for _, c := range cases {
		if got := residentHintName(c.alias, c.file); got != c.want {
			t.Fatalf("residentHintName(%q,%q) = %q，期望 %q", c.alias, c.file, got, c.want)
		}
	}
}

func TestFormatResidentHints(t *testing.T) {
	items := []residentHint{
		{name: "qwen4-35b", host: "Mr2109", state: "ready"},
		{name: "gemma-4-26B", host: "pc01", state: "crashed"}, // 在册但已死 ⇒ 不列
		{name: "example-35b-v2", host: "pc02", state: ""},     // 状态未知 ⇒ 不当「没有」
		{name: "", host: "edge-node", state: "ready"},                // 没名字 ⇒ 不列
	}
	got := formatResidentHints(items, 3)
	if !strings.Contains(got, "qwen4-35b@Mr2109") {
		t.Fatalf("现驻件没被点名：%q", got)
	}
	if strings.Contains(got, "gemma") {
		t.Fatalf("crashed 的件被当可服务：%q", got)
	}
	if !strings.Contains(got, "example-35b-v2@pc02") {
		t.Fatalf("状态未知被当「没有」：%q", got)
	}
	if strings.Contains(got, "@edge-node") {
		t.Fatalf("没名字的件被列：%q", got)
	}
	if n := len(strings.Split(got, " · ")); n != 2 {
		t.Fatalf("期望 2 条，实际 %d 条：%q", n, got)
	}
	if got := formatResidentHints(items, 1); got != "qwen4-35b@Mr2109" {
		t.Fatalf("limit=1 应只列第一条：%q", got)
	}
	if got := formatResidentHints(items, 0); got != "" {
		t.Fatalf("limit<=0 应空（✗ 不当「不限」）：%q", got)
	}
	if got := formatResidentHints(nil, 3); got != "" {
		t.Fatalf("空清单应空：%q", got)
	}
}

// 零值/无配置 ⇒ 空串（不 panic、✗ 不编）。
func TestResidentHintsNoSnapshot(t *testing.T) {
	var g *Gateway
	if got := g.residentHints("Mr2109", 3); got != "" {
		t.Fatalf("零值 Gateway 应回空串：%q", got)
	}
	g2 := &Gateway{}
	if got := g2.residentHints("Mr2109", 3); got != "" {
		t.Fatalf("无配置应回空串：%q", got)
	}
	if got := (&Gateway{}).residentHints("Mr2109", 0); got != "" {
		t.Fatalf("limit<=0 应回空串：%q", got)
	}
}

// 集成判据（GAP-20261205-11）：冷启失败且**无同模型驻留** ⇒ 失败串尾必须点名「现驻件」。
// 病态复现：默认点名一枚（此处用 "m" 代 example-35b-v2），而机群里现驻的是别的件
// ⇒ 旧行为只说「无其它已驻留候选可退」，调用方（Hermes / zerg chat）只能瞎猜该点名谁。
func TestColdStartFailureNamesResidentEgg(t *testing.T) {
	g := evTestGateway(t,
		store.HeartbeatRequest{Machine: "node-a", Healthy: true, Models: []string{"m"}},
		store.HeartbeatRequest{Machine: "node-b", Healthy: true, Resident: []resources.ResidentEntry{resident("qwen4-35b", 20, 0, true, 0)}},
	)
	t.Setenv("ZERG_ROUTE_PIN_UNAVAILABLE", "")
	coldStartFn = func(_ *Gateway, _, _ string) bool { return false }
	defer func() { coldStartFn = nil }()

	_, err := g.pickRoute("m", "", "")
	if err == nil {
		t.Fatal("全冷且冷启全失败时必须报错（不许返回候选）")
	}
	msg := err.Error()
	if !strings.Contains(msg, "现驻件（点名可走）") {
		t.Fatalf("失败串没给现驻件建议：%s", msg)
	}
	if !strings.Contains(msg, "qwen4-35b@node-b") {
		t.Fatalf("建议里没点名现驻的那一枚：%s", msg)
	}
}
