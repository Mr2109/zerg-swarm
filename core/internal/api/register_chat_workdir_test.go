package api

import "testing"

// TestRegisterChatWorkdirFailClosed 钉住 RegisterChatWorkdir 的 fail-closed 口径
// （GAP-20261209-10/15）：空会话 id、空目录、不存在的目录一律拒绝登记；
// 合法登记后 GetChatSessionWorkdir 必须取回同一目录。
func TestRegisterChatWorkdirFailClosed(t *testing.T) {
	// 断言1：空会话 id ⇒ 错（即便目录本身合法）
	if err := RegisterChatWorkdir("", "/tmp"); err == nil {
		t.Errorf(`RegisterChatWorkdir("", "/tmp") = nil, want error`)
	}

	// 断言2：空目录 ⇒ 错
	if err := RegisterChatWorkdir("s1", ""); err == nil {
		t.Errorf(`RegisterChatWorkdir("s1", "") = nil, want error`)
	}

	// 断言3：目录不存在 ⇒ 错
	if err := RegisterChatWorkdir("s2", "/nonexistent-zerg-dir-xyz"); err == nil {
		t.Errorf(`RegisterChatWorkdir("s2", "/nonexistent-zerg-dir-xyz") = nil, want error`)
	}

	// 断言4：合法登记 ⇒ 无错，且 GetChatSessionWorkdir 取回同一目录
	dir := t.TempDir()
	if err := RegisterChatWorkdir("s3", dir); err != nil {
		t.Fatalf(`RegisterChatWorkdir("s3", %q) = %v, want nil`, dir, err)
	}
	if got := GetChatSessionWorkdir("s3"); got != dir {
		t.Errorf(`GetChatSessionWorkdir("s3") = %q, want %q`, got, dir)
	}

	// 收尾清账：防污染其它用例
	chatWorkdirs.Delete("s3")
}
