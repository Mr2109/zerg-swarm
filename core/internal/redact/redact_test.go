// redact_test.go — 凭据形态脱敏单测:T12 六类正例 + 三类反例 + 幂等 + 周边文字保留。
package redact

import (
	"strings"
	"testing"
)

// ── 正例:六类形态必须被打码 ────────────────────────────────────────────────

func TestRedact(t *testing.T) {
	cases := []struct {
		name string
		in   string
		// secret 是**绝不能出现在输出里**的原串;want 是必须出现的片段(验证只换值、留周边)。
		secret string
		want   string
	}{
		{
			name:   "key=value 形式 token",
			in:     "部署备注: db_password=Hunter2_Prod 及 token=abc123def456 已轮换",
			secret: "Hunter2_Prod",
			want:   "部署备注: db_password=[REDACTED] 及 token=[REDACTED] 已轮换",
		},
		{
			name:   "Authorization Bearer",
			in:     "请求头 Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.abc 已过期",
			secret: "eyJhbGciOiJIUzI1NiJ9.abc",
			want:   "请求头 Authorization: Bearer [REDACTED] 已过期",
		},
		{
			name:   "X-Auth-Token 头",
			in:     "调用时用 X-Auth-Token: 9f8e7d6c5b4a 换会话",
			secret: "9f8e7d6c5b4a",
			want:   "调用时用 X-Auth-Token: [REDACTED] 换会话",
		},
		{
			name: "私钥整段",
			in: "密钥如下:\n-----BEGIN RSA PRIVATE KEY-----\n" +
				"MIIEowIBAAKCAQEA1234abcdEFGH\n5678ijklMNOP\n-----END RSA PRIVATE KEY-----\n到此为止",
			secret: "MIIEowIBAAKCAQEA1234abcdEFGH",
			want:   "密钥如下:\n[REDACTED]\n到此为止",
		},
		{
			name:   "sk- 与 ghp_ 长串",
			in:     "两把钥匙 sk-projAbc123def456ghi789 和 ghp_abcdEFGH1234ijklMNOP 都要换",
			secret: "sk-projAbc123def456ghi789",
			want:   "两把钥匙 [REDACTED] 和 [REDACTED] 都要换",
		},
		{
			name:   "32 位以上十六进制",
			in:     "校验和 8f3a9c2b7d1e4f6a8b2c4d6e8f0a1b3c 与设备绑定",
			secret: "8f3a9c2b7d1e4f6a8b2c4d6e8f0a1b3c",
			want:   "校验和 [REDACTED] 与设备绑定",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := String(tc.in)
			if strings.Contains(got, tc.secret) {
				t.Fatalf("原串仍可见:\n in=%q\nout=%q", tc.in, got)
			}
			if !strings.Contains(got, "[REDACTED]") {
				t.Fatalf("未出现占位符: %q", got)
			}
			if got != tc.want {
				t.Fatalf("周边文字应原样保留:\n want=%q\n  got=%q", tc.want, got)
			}
			// 幂等:已打码内容再脱敏不得变化(否则每次写盘都会改动既有条目)。
			if again := String(got); again != got {
				t.Fatalf("String 非幂等: %q → %q", got, again)
			}
		})
	}
}

// ── 反例:普通文本不受影响 ──────────────────────────────────────────────────

func TestRedactKeepsBenign(t *testing.T) {
	benign := []string{
		"普通中文:主控默认监听 8580,网关在 8082,Mr2109 偏好中文回答",
		"普通数字:预算 2200/1375,共 1234567890 次调用,错误率 0.5%",
		"短串:token=on 与 pwd=abc 只是开关与占位符,不该被打码",
		"空值头:Authorization: Bearer",
	}
	for _, s := range benign {
		if got := String(s); got != s {
			t.Fatalf("普通文本被误伤:\n in=%q\nout=%q", s, got)
		}
	}
}

func TestRedactEmpty(t *testing.T) {
	if got := String(""); got != "" {
		t.Fatalf("空串应原样返回,得到 %q", got)
	}
}

// ── ⑥ hex 规则:事实型保留,裸密钥打码 ─────────────────────────────────────

func TestRedactHexHashContext(t *testing.T) {
	const gitSHA = "cc3ae1248f0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d"                         // 40 位
	const sha256 = "3ba7cee6530ecef2e8b45c0cd998e464a718ca8211686f62575ff3af1c4f2158" // 64 位
	facts := []string{
		"上一笔 commit " + gitSHA + " 已推",
		"sha256=" + sha256,
		"蛋指纹 " + sha256 + " 已核",
		"摘要(digest): " + gitSHA,
	}
	for _, s := range facts {
		if got := String(s); got != s {
			t.Fatalf("摘要上下文里的十六进制被误打码:\n in=%q\nout=%q", s, got)
		}
	}
	secrets := []string{
		"裸串 " + gitSHA,
		"值 " + sha256,
	}
	for _, s := range secrets {
		if got := String(s); got == s {
			t.Fatalf("无摘要上下文的十六进制应按凭据打码,实际未变: %q", s)
		}
	}
}
