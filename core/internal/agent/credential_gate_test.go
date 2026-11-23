package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 中枢 T4.2 判据：凭据类路径在只读面工具上默认拒读；人签白名单可放行；判失败不放行。
func TestCredentialReadGate(t *testing.T) {
	dir := t.TempDir()
	allow := filepath.Join(dir, "allow.txt")
	t.Setenv("ZERG_BRAIN_READ_ALLOW", allow)

	// 1) 白名单不存在 ⇒ fail-closed：凭据路径必拒
	deny, msg, path := CredentialReadGate("read", map[string]any{"path": "/home/<user>/.zerg/token"})
	if !deny || msg == "" || path != "/home/<user>/.zerg/token" {
		t.Fatalf("白名单缺失时应 fail-closed 拒读，实得 deny=%v msg=%q", deny, msg)
	}
	if !strings.Contains(msg, "brain-read-allow.txt") {
		t.Fatalf("拒读说明应指明白名单件，实得 %q", msg)
	}

	// 2) 非凭据路径 ⇒ 放行
	if deny, _, _ := CredentialReadGate("fs_read", map[string]any{"path": "~/.zerg/state/设计.md"}); deny {
		t.Fatal("~/.zerg/state 下的设计稿不该被拦")
	}

	// 3) 写工具不在本闸作用面（由只读闸另行处理）
	if deny, _, _ := CredentialReadGate("fs_write", map[string]any{"path": "/home/<user>/.zerg/token"}); deny {
		t.Fatal("非读面工具不该被凭据闸拦（这是另一个闸的活）")
	}

	// 4) 人签白名单放行后不拦
	if err := os.WriteFile(allow, []byte("# 人签放行\n/home/<user>/.zerg/token\n"), 0o600); err != nil {
		t.Fatalf("写白名单失败: %v", err)
	}
	if deny, msg, _ := CredentialReadGate("read", map[string]any{"path": "/home/<user>/.zerg/token"}); deny {
		t.Fatalf("白名单已放行仍被拦: %s", msg)
	}

	// 5) 目录前缀放行
	if err := os.WriteFile(allow, []byte("/home/<user>/.ssh/\n"), 0o600); err != nil {
		t.Fatalf("写白名单失败: %v", err)
	}
	if deny, _, _ := CredentialReadGate("read", map[string]any{"path": "/home/<user>/.ssh/id_rsa"}); deny {
		t.Fatal("目录前缀放行应命中")
	}

	// 6) 白名单里的别的路径不许连带放行
	if deny, _, _ := CredentialReadGate("read", map[string]any{"path": "/home/<user>/.zerg/token"}); !deny {
		t.Fatal("白名单未列该路径时应继续拒读")
	}
}
