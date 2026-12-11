package redact

// summary.go — 摘要正文「入库前」脱敏（压缩·07）。
//
// 与 RedactValue 的分工（两份策略，各有各的口径，✗ 不是两份能漂的规则副本）：
//
//	RedactValue —— **事件字段**的兜底：宁可多遮（任何 IPv4、任何 24 字符以上的
//	               base64 候选都进管线）。判据是「这条值是不是秘密」，错了也只是少一条调试信息。
//	本文件     —— **摘要正文**的定点策略：摘要会跟着上下文走遍全局（检索、重放、导出），
//	               但它同时是压缩后**最该保住的东西**（sha256、版本号、仓内相对路径）。
//	               过度遮蔽在这里不是「保守」，是把事实抹成噪声 ⇒ 四类高置信形态，逐类定点。
//
// 四类与判据（每一类都写明**反例** —— 反例不是注释，是 summary_test.go 里的用例）：
//
//	token        凭据值：Bearer / X-Auth-Token / 键值形态的长 hex、base64
//	             反例：sha1(40)/sha256(64)/md5(32) 摘要、版本号 v1.2.3、普通标识符
//	home         家目录绝对路径：/Users/<u> · /home/<u> · ~/ · C:\Users\<u>
//	             反例：/usr/local/bin、仓内相对路径 core/internal/chat/x.go、/tmp/…
//	internal_ip  内网地址：10/8 · 172.16/12 · 192.168/16 · 169.254/16 · 100.64/10 · IPv6 ULA/LL
//	             反例：公网 8.8.8.8、回环 127.0.0.1、0.0.0.0、版本号 1.2.3
//	email        邮箱
//	             反例：scp 形态远端 git@github.com:org/repo.git（命中后面紧跟 ':' ⇒ 不是邮箱）
//
// 三条纪律：
//  1. **只换不删** —— 命中一律替成 `<REDACTED:kind>`，上下文与「此处被遮过」这个事实都留着；
//     家目录只遮前缀，尾巴（`/a/b/c.go`）原样保留，可读性优先。
//  2. **必要条件是形态，不是启发式** —— 长 hex / base64 只在**凭据键名上下文**里认
//     （`token=`、`"secret":`、`X-Auth-Token:`）。裸的 64 位 hex 就是 sha256，裸的 40 位
//     就是 git commit —— 那是压缩摘要里必须有的事实，凭形态启发式去遮它必然误伤。
//  3. **幂等** —— f(x)==f(f(x))。占位符自身不含任何被认的形态（值字符集排除 '<'）⇒
//     第二遍是恒等变换（重放/二次导出都靠这条）。
//
// 为什么放在 obs/redact 而不是各调用方各写一份：chat 与 loopcore 不能互相 import
// （测试环），本包是零依赖叶包 ⇒ 两侧都能引，规则只剩一份（漂移的种子是第二份）。

import (
	"regexp"
	"sort"
	"strings"
)

// 摘要脱敏的四类命中（占位符的 kind 逐字取这些值）。
const (
	KindToken      = "token"
	KindHome       = "home"
	KindInternalIP = "internal_ip"
	KindEmail      = "email"
)

// SummaryKindOrder — 渲染/比较用的固定顺序（map 遍历无序，日志与表格不许抖）。
var SummaryKindOrder = []string{KindToken, KindHome, KindInternalIP, KindEmail}

// SummaryPlaceholder 返回某一类的占位符（`<REDACTED:token>`）。
// 写法固定成 `<REDACTED:kind>`：尖括号 + 小写 kind ⇒ 与正文里的普通词不会混，
// 也与 RedactValue 的 `[REDACTED]` / `${HOME}` 分开（两套口径各自可判）。
func SummaryPlaceholder(kind string) string { return "<REDACTED:" + kind + ">" }

var (
	// Bearer 形态：保留 `Bearer` 这个词（它本身不是秘密，且是「这是什么」的证据），
	// 只遮值。值的字符集排除 '<' ⇒ 占位符不会被第二遍再吃一次（幂等）。
	reSumBearer = regexp.MustCompile(`(?i)\b(bearer)(\s+)([A-Za-z0-9._~+/=\-]{8,})`)

	// 键值形态：`token=` / `"secret":` / `X-Auth-Token: ` 一律保留**键名与分隔符**，
	// 只遮值。**长 hex / base64 就靠这一条认**（见纪律 2）：
	//
	//	`api_key=9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08` ⇒ 遮
	//	`sha256: 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08`   ⇒ 不遮（键名不是凭据）
	//
	// 值字符集 `[^\s"',;<>]` 排除引号/逗号/分号/尖括号：摘要里的自然语言（`password 至少 8 位`）
	// 没有分隔符 ⇒ 不命中；`<REDACTED:token>` 以 '<' 开头 ⇒ 第二遍不命中（幂等）。
	reSumCredKV = regexp.MustCompile(`(?i)\b((?:x-auth-token|x-api-key|authorization|access[_-]?token|refresh[_-]?token|api[_-]?key|apikey|token|secret|password|passwd|pwd|passphrase)["']?)(\s*[:=]\s*)(["']?)([^\s"',;<>]{6,})`)

	// 家目录：三种写法。`~` 只认 `~/`（**裸 `~` 不是路径**，遮它只毁可读性 —— 反例见测试）。
	// 注意：`/Users/` 后面必须有用户名；`/Users/` 单独出现（文档里讲路径格式）不遮。
	// ★ Go 的 regexp 是 RE2：**没有 lookahead**（v1 曾写 `~(?=/)` ⇒ 启动即 panic）。
	//   故波浪号这一支把 `/` 一起吃掉，替换时再补回（与 redact.go 的 replaceHomePath 同一口径）。
	reSumHome = regexp.MustCompile(`(?:/(?:Users|home)/[A-Za-z0-9._-]+|[A-Za-z]:\\Users\\[A-Za-z0-9._-]+|~/)`)

	// 内网 IPv4 + 可选端口：10/8 · 172.16/12 · 192.168/16 · 169.254/16（链路本地）·
	// 100.64/10（CGNAT）。**回环 127.0.0.0/8 不在内**：`127.0.0.1` 是常量，不带任何内网拓扑
	// 信息，遮它只毁可读性（反例见测试）。
	// 端口跟着一起遮（`192.168.1.10:8080` ⇒ 一个占位符）：端口是内网拓扑的一部分。
	reSumIPv4 = regexp.MustCompile(`\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}` +
		`|192\.168\.\d{1,3}\.\d{1,3}` +
		`|172\.(?:1[6-9]|2[0-9]|3[01])\.\d{1,3}\.\d{1,3}` +
		`|169\.254\.\d{1,3}\.\d{1,3}` +
		`|100\.(?:6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.\d{1,3}\.\d{1,3})` +
		`(?::\d{1,5})?`)

	// IPv6：ULA（fc00::/7 ⇒ fc/fd 开头）与链路本地（fe80::/10）。
	// ✗ 不认 `::1`（回环，同上）与公网段 —— 那两类不是「内网」。
	reSumIPv6 = regexp.MustCompile(`\[?(?:f[cd][0-9a-fA-F]{2}|fe80)(?::[0-9a-fA-F]{0,4}){2,}\]?`)
)

// RedactSummaryText — 摘要正文入库前脱敏：返回（脱敏后文本, 逐类命中数）。
//
// 未命中 ⇒ **原串原样返回**（调用方可以 `if len(hits)>0` 判是否改写，零分配快路径），
// 命中 ⇒ 只改写命中段，其余字节不动（只换不删）。
//
// ✗ 不打日志、✗ 不回传命中原文：令牌值不进日志/argv 是硬约束，本函数只回计数，
// 调用方也只许把 kind 名与次数写进日志（见 chat/loopcore 两侧的调用点）。
func RedactSummaryText(s string) (string, map[string]int) {
	if s == "" {
		return s, nil
	}
	hits := map[string]int{}
	out := s

	out, n := redactSumCredKV(out)
	if n > 0 {
		hits[KindToken] += n
	}
	out, n = redactSumBearer(out)
	if n > 0 {
		hits[KindToken] += n
	}
	// 裸令牌形态（带固定前缀，如 `ghp_…` / `sk-…` / `AKIA…` / `eyJ…`）：与事件字段侧
	// 共用同一张 reSessTok 表（一份策略，两个消费者 —— D18 的教训）。
	out, n = redactSumTokenShapes(out)
	if n > 0 {
		hits[KindToken] += n
	}
	out, n = redactSumHome(out)
	if n > 0 {
		hits[KindHome] += n
	}
	out, n = redactSumIP(out)
	if n > 0 {
		hits[KindInternalIP] += n
	}
	out, n = redactSumEmail(out)
	if n > 0 {
		hits[KindEmail] += n
	}
	if len(hits) == 0 {
		return s, nil
	}
	return out, hits
}

// SummaryHitTotal — 逐类命中数求和（调用方写日志/表格用；nil ⇒ 0）。
func SummaryHitTotal(hits map[string]int) int {
	n := 0
	for _, c := range hits {
		n += c
	}
	return n
}

// FormatSummaryHits — 把逐类命中数渲染成稳定顺序的一行（只出 kind 名与次数，**不含值**）。
// 例：`token=2,email=1`。nil / 空 ⇒ `-`。
func FormatSummaryHits(hits map[string]int) string {
	if len(hits) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(hits))
	for _, k := range SummaryKindOrder {
		if c := hits[k]; c > 0 {
			parts = append(parts, k+"="+itoa(c))
		}
	}
	// 万一将来加了 kind 却忘了登记进 SummaryKindOrder —— 补齐而不是静默丢（计数对不上是硬错）。
	if len(parts) != len(hits) {
		rest := make([]string, 0, len(hits))
		for k, c := range hits {
			known := false
			for _, o := range SummaryKindOrder {
				if o == k {
					known = true
					break
				}
			}
			if !known && c > 0 {
				rest = append(rest, k+"="+itoa(c))
			}
		}
		sort.Strings(rest)
		parts = append(parts, rest...)
	}
	return strings.Join(parts, ",")
}

// itoa 是 strconv.Itoa 的本地小包装（本文件只用它渲染计数，省一个 import）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// ── 逐类实现 ────────────────────────────────────────────────────────────────

// redactSumCredKV 遮「凭据键名 + 分隔符 + 值」里的值。
// 值恰好是裸关键字（`authorization: Bearer`）时**这一步不动**：留给 Bearer 规则去吃后面的真值，
// 否则会把 `Bearer` 这个词遮掉、真令牌原样留下（顺序错了就是漏遮）。
func redactSumCredKV(s string) (string, int) {
	n := 0
	out := reSumCredKV.ReplaceAllStringFunc(s, func(m string) string {
		g := reSumCredKV.FindStringSubmatch(m)
		if len(g) < 5 {
			return m
		}
		if reSumBareKeyword.MatchString(g[4]) {
			return m // 交给 reSumBearer（`authorization: Bearer xxx` 的第二段）
		}
		n++
		return g[1] + g[2] + g[3] + SummaryPlaceholder(KindToken)
	})
	return out, n
}

// reSumBareKeyword —— 值本身就是关键字（不是秘密值）的闭集。
var reSumBareKeyword = regexp.MustCompile(`(?i)^(bearer|token|secret|authorization|api[_-]?key|apikey|password|passwd|pwd|passphrase)$`)

// redactSumBearer 遮 `Bearer <值>`，保留 `Bearer` 与分隔空白。
func redactSumBearer(s string) (string, int) {
	n := 0
	out := reSumBearer.ReplaceAllStringFunc(s, func(m string) string {
		g := reSumBearer.FindStringSubmatch(m)
		if len(g) < 4 {
			return m
		}
		n++
		return g[1] + g[2] + SummaryPlaceholder(KindToken)
	})
	return out, n
}

// redactSumTokenShapes 遮**带固定前缀**的裸令牌（`ghp_…` / `sk-…` / `AKIA…` / `eyJ…`）。
// 表直接复用 redact.go 的 reSessTok：事件字段与摘要正文读同一张表，不存在第二份形态清单。
// 反例：`v1.2.3`、`9f86d081…`（无前缀）不在表里 ⇒ 不命中。
func redactSumTokenShapes(s string) (string, int) {
	n := 0
	out := reSessTok.ReplaceAllStringFunc(s, func(string) string {
		n++
		return SummaryPlaceholder(KindToken)
	})
	return out, n
}

// redactSumHome 遮家目录**前缀**，尾巴原样：
//
//	/Users/me/work/a.go   ⇒ <REDACTED:home>/work/a.go
//	~/work/a.go           ⇒ <REDACTED:home>/work/a.go
//	C:\Users\me\work\a.go ⇒ <REDACTED:home>\work\a.go
//
// 为什么只遮前缀：摘要的价值在「哪个文件/哪一层目录」，用户名才是要遮的那一位。
func redactSumHome(s string) (string, int) {
	n := 0
	out := reSumHome.ReplaceAllStringFunc(s, func(m string) string {
		n++
		if m == "~/" { // 波浪号那一支吃掉了 `/`，补回来（`~/a/b` ⇒ `<REDACTED:home>/a/b`）
			return SummaryPlaceholder(KindHome) + "/"
		}
		return SummaryPlaceholder(KindHome)
	})
	return out, n
}

// redactSumIP 遮内网 IPv4（含端口）与 IPv6 ULA/LL。一条命中 ⇒ 一个占位符。
func redactSumIP(s string) (string, int) {
	n := 0
	out := reSumIPv4.ReplaceAllStringFunc(s, func(string) string {
		n++
		return SummaryPlaceholder(KindInternalIP)
	})
	out = reSumIPv6.ReplaceAllStringFunc(out, func(string) string {
		n++
		return SummaryPlaceholder(KindInternalIP)
	})
	return out, n
}

// redactSumEmail 遮邮箱；`user@host:path` 形态（scp 远端）**不遮** —— 那是仓库地址，
// 不是联系方式（典型：`git@github.com:Mr2109/zerg.git`，遮掉就等于把摘要里的仓库地址删了）。
func redactSumEmail(s string) (string, int) {
	idxs := reEmail.FindAllStringIndex(s, -1)
	if len(idxs) == 0 {
		return s, 0
	}
	var b strings.Builder
	b.Grow(len(s))
	prev, n := 0, 0
	for _, rg := range idxs {
		start, end := rg[0], rg[1]
		if end < len(s) && s[end] == ':' { // scp 远端：`git@host:org/repo`
			continue
		}
		b.WriteString(s[prev:start])
		b.WriteString(SummaryPlaceholder(KindEmail))
		prev = end
		n++
	}
	if n == 0 {
		return s, 0
	}
	b.WriteString(s[prev:])
	return b.String(), n
}
