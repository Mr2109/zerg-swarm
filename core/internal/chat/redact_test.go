package chat

// redact_test.go — #07 判据：摘要入库前抹掉高置信凭据，且不误伤 SHA/普通文本。
//
// 2026-11-05（压缩·07 补）：规则本体上收到 obs/redact（`RedactSummaryText`），本文件只钉
// **chat 侧的入口契约**（占位符口径、命中计数、幂等、SHA 不误伤）；四类形态与反例的
// 全量用例在 `core/internal/obs/redact/summary_test.go`（同一份策略，不抄第二份）。

import (
	"strings"
	"testing"
)

func TestRedactSecrets_MasksCredentials(t *testing.T) {
	cases := []struct {
		in   string
		want string // 期望**不含**的原串
	}{
		{"token 是 ghp_EXAMPLEexampleEXAMPLE12345 去用", "ghp_EXAMPLEexampleEXAMPLE12345"},
		{"Authorization: Bearer abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
		{"password=Hunter2Hunter2", "Hunter2Hunter2"},
		{"api_key=sk-EXAMPLEexampleEXAMPLE123456", "sk-EXAMPLEexampleEXAMPLE123456"},
	}
	for _, c := range cases {
		got, n := RedactSecrets(c.in)
		if n == 0 {
			t.Fatalf("未命中：%q", c.in)
		}
		if strings.Contains(got, c.want) {
			t.Fatalf("未抹掉：%q → %q", c.want, got)
		}
		if !strings.Contains(got, "<REDACTED:token>") {
			t.Fatalf("应打码标记：实得 %q", got)
		}
	}
}

// TestRedactSecrets_FourKinds —— 四类各一条（正文入库前的覆盖面）。
func TestRedactSecrets_FourKinds(t *testing.T) {
	in := "在 /Users/ms01/项目/x.go 里改了 192.168.1.10:8080 的配置，抄送 ops@zerg.internal"
	got, n := RedactSecrets(in)
	if n < 3 {
		t.Fatalf("三类应至少 3 处，实得 %d：%q", n, got)
	}
	for _, bad := range []string{"ms01", "192.168.1.10", "ops@zerg.internal"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%q 未抹掉：%q", bad, got)
		}
	}
	for _, ph := range []string{"<REDACTED:home>", "<REDACTED:internal_ip>", "<REDACTED:email>"} {
		if !strings.Contains(got, ph) {
			t.Fatalf("缺占位符 %s：%q", ph, got)
		}
	}
}

func TestRedactSecrets_KeepsSHAsAndPlainText(t *testing.T) {
	// 40/64 位 SHA 与普通句子必须原样保留 —— 那是压缩后最该保住的东西
	const sha = "9addfe716dee8076098eb9db3e3c202616ed086de5fc432725a3b71164345232"
	in := "commit " + sha + " 修好了压缩阈值的问题（v1.2.3）"
	got, n := RedactSecrets(in)
	if n != 0 || got != in {
		t.Fatalf("不应误伤：n=%d got=%q", n, got)
	}
	// 空串快返
	if s, n := RedactSecrets(""); s != "" || n != 0 {
		t.Fatalf("空串应原样返回")
	}
}

func TestRedactSecrets_Idempotent(t *testing.T) {
	in := "password=Hunter2Hunter2 与 /Users/ms01/a.go"
	once, n1 := RedactSecrets(in)
	twice, n2 := RedactSecrets(once)
	if n1 == 0 || n2 != 0 || twice != once {
		t.Fatalf("应幂等：n1=%d n2=%d once=%q twice=%q", n1, n2, once, twice)
	}
}
