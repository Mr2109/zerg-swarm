package agent

import "testing"

func TestIsCredentialPath(t *testing.T) {
	// 必真：≥10 条
	trueCases := []string{
		"/Users/x/.ssh/id_rsa",
		"/home/g01/.zerg/token",
		"/tmp/a/.env",
		"/tmp/.env.local",
		"/x/server.pem",
		"/x/tls.key",
		"/x/credentials.json",
		"/x/.netrc",
		"/x/MyToken.txt",
		"/x/secrets/db.yaml",
		"~/.aws/config",
	}
	for _, p := range trueCases {
		if !IsCredentialPath(p) {
			t.Errorf("期望 true，实际 false：%s", p)
		}
	}

	// 必假：≥6 条
	falseCases := []string{
		"/proj/README.md",
		"/proj/token_example.md",
		"/proj/testdata/token.txt",
		"/proj/src/main.go",
		"/proj/.gitignore",
		"/proj/docs/tokenizer.md",
	}
	for _, p := range falseCases {
		if IsCredentialPath(p) {
			t.Errorf("期望 false，实际 true：%s", p)
		}
	}

	// CredentialRefusalMessage 须含白名单件名。
	msg := CredentialRefusalMessage("/home/g01/.zerg/token")
	if !contains(msg, "brain-read-allow.txt") {
		t.Errorf("拒读说明须含 brain-read-allow.txt，实际：%s", msg)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// ★ 负控：~/.zerg 下的**非凭据**件必须可读（这是脑的主要阅读面）。
func TestZergStateIsReadable(t *testing.T) {
	if IsCredentialPath("/Users/ms01/.zerg/state/设计-中枢-初稿-v0.1-20261123.md") {
		t.Fatal("~/.zerg/state 下的设计稿被误判为凭据 ⇒ 脑读不了自己的稿")
	}
	if IsCredentialPath("/Users/ms01/.zerg/state/任务单-中枢-20261123.md") {
		t.Fatal("~/.zerg/state 下的任务单被误判为凭据")
	}
	// 同目录下的真凭据仍要拦
	if !IsCredentialPath("/home/g01/.zerg/token") {
		t.Fatal("~/.zerg/token 必须仍判凭据")
	}
}
