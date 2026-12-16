// token_test.go — 测试 AppToken 的签发与校验（四种越权场景）。
package cocoon

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIssueToken(t *testing.T) {
	root := t.TempDir()

	token, err := IssueToken(root, "app1", "v1", []string{"read", "write"})
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	// 明文 token 是 64 字符 hex。
	if len(token) != 64 {
		t.Fatalf("token 长度 %d，要 64", len(token))
	}

	// 验证盘上存的是 hash（不是明文）。
	path := TokenFilePath(root, "app1")
	tokens, err := loadTokens(path)
	if err != nil {
		t.Fatalf("loadTokens: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("tokens.json 条目数 %d，要 1", len(tokens))
	}
	e := tokens[0]
	if e.Hash == token {
		t.Fatal("盘上存了明文，要存 hash")
	}

	// 验证 hash 确实对应明文。
	h := sha256.Sum256([]byte(token))
	if e.Hash != hex.EncodeToString(h[:]) {
		t.Fatalf("hash 不匹配")
	}

	// 验证元数据。
	if e.AppID != "app1" || e.Version != "v1" {
		t.Fatalf("元数据不对: app=%q version=%q", e.AppID, e.Version)
	}
	if len(e.Scope) != 2 {
		t.Fatalf("scope 长度 %d，要 2", len(e.Scope))
	}
	if e.CreatedAt == "" {
		t.Fatal("CreatedAt 为空")
	}
}

func TestVerifyToken(t *testing.T) {
	root := t.TempDir()

	token, err := IssueToken(root, "app1", "v1", []string{"read", "write"})
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	// 正常路径：正确 token + 正确 app + version + action → nil。
	if err := VerifyToken(root, token, "app1", "v1", "read"); err != nil {
		t.Fatalf("正常校验应通过，got: %v", err)
	}

	// 四种越权场景。
	cases := []struct {
		name    string
		appID   string
		version string
		action  string
	}{
		{"wrong_app", "app2", "v1", "read"},
		{"wrong_version", "app1", "v2", "read"},
		{"action_not_in_scope", "app1", "v1", "delete"},
		{"empty_app", "", "v1", "read"},
	}
	for _, c := range cases {
		err := VerifyToken(root, token, c.appID, c.version, c.action)
		if err == nil {
			t.Fatalf("%s: 应报错，返回 nil", c.name)
		}
		if !errors.Is(err, ErrTokenForbidden) {
			t.Fatalf("%s: 错误不是 ErrTokenForbidden: %v", c.name, err)
		}
	}
}

func TestTokenFilePath(t *testing.T) {
	root := "/tmp/test"
	path := TokenFilePath(root, "myapp")
	expected := filepath.Join(root, "apps", "myapp", "tokens.json")
	if path != expected {
		t.Fatalf("TokenFilePath: got %q, want %q", path, expected)
	}
}

// TestVerifyTokenHashOnly — 确认盘上只存 hash，VerifyToken 对 hash 匹配。
func TestVerifyTokenHashOnly(t *testing.T) {
	root := t.TempDir()
	token, err := IssueToken(root, "app1", "v1", []string{"read"})
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}

	// 用不同 appID 验证 → 越权（token 属于 app1，不属于 app3）。
	if err := VerifyToken(root, token, "app3", "v1", "read"); !errors.Is(err, ErrTokenForbidden) {
		t.Fatalf("不同 app 应越权（ErrTokenForbidden），实得 %v", err)
	}

	// 正确 app + version + action → 通过。
	if err := VerifyToken(root, token, "app1", "v1", "read"); err != nil {
		t.Fatalf("正确校验应通过，got: %v", err)
	}

	// 版本不符 → 越权。
	if err := VerifyToken(root, token, "app1", "v2", "read"); !errors.Is(err, ErrTokenForbidden) {
		t.Fatalf("版本不符应越权，实得 %v", err)
	}

	// scope 不足 → 越权。
	if err := VerifyToken(root, token, "app1", "v1", "write"); !errors.Is(err, ErrTokenForbidden) {
		t.Fatalf("scope 不足应越权，实得 %v", err)
	}

	// 确认文件存在（路径含 tokens.json），且盘上不含明文 token。
	path := TokenFilePath(root, "app1")
	if !strings.Contains(path, "tokens.json") {
		t.Fatal("path 不含 tokens.json")
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), token) {
		t.Fatal("tokens.json 不许存明文 token")
	}
}
