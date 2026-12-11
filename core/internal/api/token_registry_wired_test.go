// token_registry_wired_test.go —— 钉住「令牌登记册未装配 ⇒ nil」这条 fail-closed 前提。
//
// 为什么要有这一件：签发面（token_class_api.go）在 tokenRegistryGlobal == nil 时
// 必须 fail-closed（返 503），而不是拿一个 nil 登记册去查档。这条前提一旦破——
// 比如有人把 TokenRegistryWired() 改成「未装配就返回零值兜底」——签发面就会
// 静默放行，运行期不可自升那条铁律跟着失效。
//
// 本件只测「装配 / 撤销」这一对语义，不碰 HTTP 面、不碰库。
package api

import "testing"

// TestTokenRegistryWiredFailClosed 三条断言：
//
//  1. 未装配 ⇒ TokenRegistryWired() == nil（fail-closed 前提本身）
//  2. 装配后 ⇒ 非 nil（且就是装配进去的那一个）
//  3. 再装配 nil ⇒ 回到 nil（装配可撤销，不留悬挂指针）
func TestTokenRegistryWiredFailClosed(t *testing.T) {
	// 存原值、测完还原：本件不得给同包其它测试留下「已装配」或「未装配」的残留状态。
	orig := tokenRegistryGlobal
	t.Cleanup(func() { tokenRegistryGlobal = orig })

	// 断言 1：未装配 ⇒ nil。
	tokenRegistryGlobal = nil
	if got := TokenRegistryWired(); got != nil {
		t.Fatalf("未装配时 TokenRegistryWired() 应为 nil，实得 %v", got)
	}

	// 断言 2：装配后 ⇒ 非 nil，且是同一个登记册（不是拷贝、不是兜底零值）。
	reg := &TokenRegistry{}
	RegisterTokenRegistry(reg)
	got := TokenRegistryWired()
	if got == nil {
		t.Fatal("装配后 TokenRegistryWired() 不应为 nil")
	}
	if got != reg {
		t.Fatalf("装配后 TokenRegistryWired() 应返回同一登记册，实得 %p，期望 %p", got, reg)
	}

	// 断言 3：装配 nil 可撤销 ⇒ 回到 nil。
	RegisterTokenRegistry(nil)
	if got := TokenRegistryWired(); got != nil {
		t.Fatalf("装配 nil 后 TokenRegistryWired() 应回到 nil，实得 %v", got)
	}
}
