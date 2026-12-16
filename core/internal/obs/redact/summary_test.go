package redact

// summary_test.go — 摘要正文脱敏的四类正控 + 一组**反例**（判据的另一半）。
//
// 反例不是「顺手加几个」：过度遮蔽与漏脱敏是同一种伤害（D12）。摘要里最该保住的事实
// 恰好都长得像秘密 —— 64 位 sha256 像「长 hex 令牌」、`1.2.3` 像 IP、`/Users/` 像普通路径
// 文档串。故每一类都配一条反例，钉住「不许误伤」的边界。

import (
	"strings"
	"testing"
)

func TestRedactSummaryText_MasksFourKinds(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		secret   string // 必须消失的原串（不许出现在输出里）
		wantKind string
	}{
		{
			name:     "bearer 值",
			in:       "用 Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig 调网关",
			secret:   "eyJhbGciOiJIUzI1NiJ9.payload.sig",
			wantKind: KindToken,
		},
		{
			name:     "X-Auth-Token 头",
			in:       "请求头 X-Auth-Token: 8f3a9c2d1e4b",
			secret:   "8f3a9c2d1e4b",
			wantKind: KindToken,
		},
		{
			name:     "裸令牌前缀 ghp_",
			in:       "把 ghp_EXAMPLEexampleEXAMPLE12345 换掉",
			secret:   "ghp_EXAMPLEexampleEXAMPLE12345",
			wantKind: KindToken,
		},
		{
			name:     "键值形态的长 hex（凭据上下文）",
			in:       "api_key=9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
			secret:   "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
			wantKind: KindToken,
		},
		{
			name:     "键值形态的 base64（凭据上下文）",
			in:       `"secret": "Q2hhbmdlTWVDaGFuZ2VNZUNoYW5nZU1l"`,
			secret:   "Q2hhbmdlTWVDaGFuZ2VNZUNoYW5nZU1l",
			wantKind: KindToken,
		},
		{
			name:     "家目录 macOS",
			in:       "改动在 /Users/ms01/项目/Zerg/core/x.go 里",
			secret:   "ms01",
			wantKind: KindHome,
		},
		{
			name:     "家目录波浪号",
			in:       "配置放在 ~/work/zerg/config.yaml",
			secret:   "~/work",
			wantKind: KindHome,
		},
		{
			name:     "家目录 windows",
			in:       `日志在 C:\Users\me\AppData\zerg.log`,
			secret:   `C:\Users\me`,
			wantKind: KindHome,
		},
		{
			name:     "内网 192.168 + 端口",
			in:       "服务跑在 192.168.1.10:8080 上",
			secret:   "192.168.1.10:8080",
			wantKind: KindInternalIP,
		},
		{
			name:     "内网 10/8",
			in:       "打到 10.2.3.4 的 993 端口",
			secret:   "10.2.3.4",
			wantKind: KindInternalIP,
		},
		{
			name:     "内网 172.16/12",
			in:       "机器 172.20.1.1 掉线",
			secret:   "172.20.1.1",
			wantKind: KindInternalIP,
		},
		{
			name:     "内网 IPv6 ULA",
			in:       "地址 [fd00::1] 是内网",
			secret:   "fd00::1",
			wantKind: KindInternalIP,
		},
		{
			name:     "邮箱",
			in:       "有问题找 ops@zerg.internal 处理",
			secret:   "ops@zerg.internal",
			wantKind: KindEmail,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, hits := RedactSummaryText(c.in)
			if hits[c.wantKind] == 0 {
				t.Fatalf("未命中 %s：in=%q hits=%v got=%q", c.wantKind, c.in, hits, got)
			}
			if strings.Contains(got, c.secret) {
				t.Fatalf("秘密原串仍在输出里：%q → %q", c.secret, got)
			}
			if !strings.Contains(got, SummaryPlaceholder(c.wantKind)) {
				t.Fatalf("缺占位符 %s：%q", SummaryPlaceholder(c.wantKind), got)
			}
			// 只换不删：占位符之外的非秘密文字必须逐字还在（长度不许缩水到只剩占位符）。
			if len(got) < len(SummaryPlaceholder(c.wantKind)) {
				t.Fatalf("整段被删而不是替换：%q", got)
			}
		})
	}
}

// TestRedactSummaryText_KeepsFacts —— 反例组：一条都不许动（逐字节相等 + 零命中）。
func TestRedactSummaryText_KeepsFacts(t *testing.T) {
	cases := []struct{ name, in string }{
		{"sha256 摘要（裸的 64 位 hex 不是令牌）", "sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"},
		{"sha1 摘要（git commit）", "commit 9addfe716dee8076098eb9db3e3c202616ed086d 修好了阈值"},
		{"md5 摘要", "md5 9e107d9d372bb6826bd81d3542a419d6"},
		{"版本号", "go1.25.3 / v0.9.14 / 压缩·v1.2.3 全绿"},
		{"普通系统路径", "/usr/local/bin/go 与 /etc/zerg/config.yaml"},
		{"仓内相对路径", "core/internal/chat/redact.go 与 ./scripts/x.sh"},
		{"公网 IP", "8.8.8.8 与 1.1.1.1 都能通"},
		{"回环地址（常量，不含内网拓扑）", "本地起在 127.0.0.1:8580"},
		{"172.15 / 172.32 不是内网段", "172.15.1.1 与 172.32.1.1"},
		{"scp 形态远端不是邮箱", "git@github.com:Mr2109/zerg.git"},
		{"裸 ~ 不是路径", "家目录记作 ~ 就行"},
		{"自然语言里的口令词", "口令规则：password 至少 8 个字符"},
		{"URL", "https://github.com/Mr2109/zerg/tree/main"},
		{"裸的 40 位 hex 标识（无凭据键名）", "id 0a1b2c3d4e5f60718293a4b5c6d7e8f901234567 是构建号"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, hits := RedactSummaryText(c.in)
			if len(hits) != 0 || got != c.in {
				t.Fatalf("误伤：%q → %q（hits=%v）", c.in, got, hits)
			}
		})
	}
}

// TestRedactSummaryText_Idempotent —— 重放/二次导出都依赖幂等。
func TestRedactSummaryText_Idempotent(t *testing.T) {
	inputs := []string{
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
		"X-Auth-Token: 8f3a9c2d1e4b 与 ops@zerg.internal",
		"/Users/ms01/项目/x.go 在 192.168.1.10:8080 上",
		"~/work/zerg 与 C:\\Users\\me\\a.log",
		"sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
	}
	for _, in := range inputs {
		once, _ := RedactSummaryText(in)
		twice, hits2 := RedactSummaryText(once)
		if twice != once {
			t.Fatalf("不幂等：%q → %q → %q", in, once, twice)
		}
		if len(hits2) != 0 {
			t.Fatalf("第二遍仍命中（占位符被再吃一次）：%q → %v", twice, hits2)
		}
	}
	if s, hits := RedactSummaryText(""); s != "" || len(hits) != 0 {
		t.Fatalf("空串应原样返回：%q %v", s, hits)
	}
}

// TestFormatSummaryHits —— 日志/表格口径：稳定顺序、只出 kind 与次数。
func TestFormatSummaryHits(t *testing.T) {
	hits := map[string]int{KindEmail: 1, KindToken: 2}
	if got, want := FormatSummaryHits(hits), "token=2,email=1"; got != want {
		t.Fatalf("顺序不稳：got %q want %q", got, want)
	}
	if got := FormatSummaryHits(nil); got != "-" {
		t.Fatalf("空表应为 -：%q", got)
	}
	if n := SummaryHitTotal(hits); n != 3 {
		t.Fatalf("求和错：%d", n)
	}
}

// TestRedactSummaryText_DemoTable —— 构造样本的**脱敏前后**逐字对拍（交付证据 ④）。
//
// 为什么断言逐字而不是 contains：这份表同时是对外口径（人看的就是它）——
// 「只换不删」在字节层面成立才算成立。
func TestRedactSummaryText_DemoTable(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{
			name: "令牌 Bearer",
			in:   "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
			want: "Authorization: Bearer <REDACTED:token>",
		},
		{
			name: "令牌 长 hex（凭据上下文）",
			in:   "api_key=9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
			want: "api_key=<REDACTED:token>",
		},
		{
			name: "家目录 + 内网端口",
			in:   "在 /Users/ms01/项目/x.go 里，连 192.168.1.10:8080",
			want: "在 <REDACTED:home>/项目/x.go 里，连 <REDACTED:internal_ip>",
		},
		{
			name: "邮箱 + 波浪号",
			in:   "抄送 ops@zerg.internal；配置在 ~/work/zerg",
			want: "抄送 <REDACTED:email>；配置在 <REDACTED:home>/work/zerg",
		},
		{
			name: "反例：sha256 / 版本号 / 系统路径 / scp 远端（一字不动）",
			in:   "sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 · v1.2.3 · /usr/local/bin/go · git@github.com:Mr2109/zerg.git",
			want: "sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 · v1.2.3 · /usr/local/bin/go · git@github.com:Mr2109/zerg.git",
		},
	}
	for _, c := range cases {
		got, hits := RedactSummaryText(c.in)
		if got != c.want {
			t.Errorf("%s：\n in   = %q\n got  = %q\n want = %q", c.name, c.in, got, c.want)
		}
		t.Logf("%-40s | hits=%v\n  in  : %s\n  out : %s", c.name, hits, c.in, got)
	}
}
