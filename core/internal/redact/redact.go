// Package redact — 凭据形态脱敏(写入前)。
//
// 定位:比 Hermes 更严的一层。Hermes 只在"内容离开 agent 前"脱敏,写盘不脱敏;
// 虫族要求"记忆落盘前就把凭据形态打掉"——磁盘上从一开始就不该出现原串,
// 这样后续 dump/备份/同步/读回渲染都不会再泄露。
//
// 纪律:
//   - 只替换**值**,保留周边文字与结构(键名、引号、大小写、换行都留),便于人读与 grep;
//   - 纯函数、无状态、无外部依赖(叶子包,可被任意 internal 包引用);
//   - 幂等:String(String(s)) == String(s)(已打码的内容不会被二次改写);
//   - 误伤优先于漏伤:宁可多打一条码,不可漏一条真的凭据。
//
// 覆盖形态(六类):
//  1. key=value / key: value 形式的 token / password / secret / api_key(大小写不敏感,值 ≥6 字符)
//  2. Authorization: Bearer xxx / X-Auth-Token: xxx 等鉴权头(保留 scheme,只打值)
//  3. -----BEGIN ... PRIVATE KEY----- 整段(未闭合的截断段也一并吃到底)
//  4. sk- 开头长串(OpenAI/Anthropic 风格)
//  5. ghp_/gho_/ghs_/ghu_/ghr_ 开头(GitHub 令牌)
//  6. 32 位以上十六进制串(裸密钥/摘要形态的凭据)
package redact

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Placeholder — 统一的替换标记。测试与下游都按它断言,别改成带序号的形态(会破坏幂等与 diff)。
const Placeholder = "[REDACTED]"

// minSecretRunes — key=value 的值至少这么长才打码。
// 太短的值(如 token=on / pwd=abc)多半是开关或占位符,误伤成本高于收益。
const minSecretRunes = 6

var (
	// ③ 私钥整段。`\z` 分支兜住"只有 BEGIN 没有 END"的截断段(内存里被截断的 PEM 同样是凭据)。
	pemRE = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|\z)`)

	// ② 鉴权头:保留 "Authorization: Bearer " 前缀,只把凭据换掉。
	authRE = regexp.MustCompile(`(?i)(\b(?:proxy-)?(?:authorization|x-auth-token|x-api-key|x-access-token)\s*:\s*(?:bearer|basic|token)?\s*)` +
		`(?:"([^"\n]*)"|'([^'\n]*)'|([^\s,;&"']+))`)

	// ① key=value 形式的凭据。键名可带前后缀(user_token / db_password / apiKey)。
	// 长度上限 {0,32}/{0,16} 是为了不让正则在长行上退化。
	kvRE = regexp.MustCompile(`(?i)([A-Za-z0-9_.\-]{0,32}(?:token|password|passwd|pwd|secret|api[_-]?key|apikey|access[_-]?key|private[_-]?key)[A-Za-z0-9_.\-]{0,16}\s*[:=]\s*)` +
		`(?:"([^"\n]*)"|'([^'\n]*)'|([^\s,;&"']+))`)

	// ④ sk- 长串。\b 保护 "task-foo" / "mask-…" 这类普通词。
	skRE = regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}`)

	// ⑤ GitHub 令牌族。
	ghRE = regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{12,}`)

	// ⑥ 32+ 十六进制(md5/sha256/裸密钥)。\b 两侧卡住,避免切进更长的字母数字串。
	hexRE = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)

	// ⑥-b 摘要上下文白名单：commit / sha / hash / 指纹 / 摘要 / digest / oid 出现时，
	//     后随的十六进制串是**要保留的事实**（提交号 40 位、sha256 64 位），✗ 打码。
	//     依据：虫族记忆与任务证据里大量存这种串，打掉等于把真事实变成 [REDACTED]。
	hashCtxRE = regexp.MustCompile(`(?i)(commit|sha1|sha256|sha-1|sha-256|hash|digest|oid|指纹|摘要)`)
)

// String — 把 s 里的凭据值替换成 [REDACTED],返回新串;无命中时原样返回(零分配快路径)。
func String(s string) string {
	if s == "" {
		return s
	}
	out := s
	if strings.Contains(out, "-----BEGIN") {
		out = pemRE.ReplaceAllString(out, Placeholder)
	}
	// 鉴权头先于 key=value:否则 "Authorization: Bearer xxx" 会被 kv 规则按值 "Bearer" 误判。
	out = redactKeyed(out, authRE)
	out = redactKeyed(out, kvRE)
	out = skRE.ReplaceAllString(out, Placeholder)
	out = ghRE.ReplaceAllString(out, Placeholder)
	out = redactHex(out)
	return out
}

// redactHex — 32+ 十六进制串打码，但**摘要上下文**（commit/sha/指纹/摘要…）里的串保留：
// 那是提交号或 sha256 事实，不是凭据。前文窗口取 24 字。
func redactHex(s string) string {
	idx := hexRE.FindAllStringIndex(s, -1)
	if len(idx) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	hit := false
	for _, m := range idx {
		start := m[0] - 24
		if start < 0 {
			start = 0
		}
		if hashCtxRE.MatchString(s[start:m[0]]) {
			continue // 事实型：保留原文
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(Placeholder)
		last = m[1]
		hit = true
	}
	if !hit {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// redactKeyed — 处理 "前缀 + 值" 形态:值 ≥minSecretRunes 才换成占位符。
//
// 组约定(两个正则同构):1=必须保留的前缀(键名/分隔符/scheme),2=双引号内值,
// 3=单引号内值,4=裸值。只改值所在区间,引号与前缀原样留在结果里。
func redactKeyed(s string, re *regexp.Regexp) string {
	all := re.FindAllStringSubmatchIndex(s, -1)
	if len(all) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	last := 0
	for _, m := range all {
		vs, ve := valueSpan(s, m)
		if vs < 0 {
			continue
		}
		val := s[vs:ve]
		if isSchemeWord(val) || utf8.RuneCountInString(val) < minSecretRunes {
			continue // 值太短 / 只是鉴权方案名 / 取不到 → 原样保留(last 不动,后续区间照常拼接)
		}
		if vs < last {
			continue // 与上一处命中重叠(理论上不会,防御性跳过)
		}
		b.WriteString(s[last:vs])
		b.WriteString(Placeholder)
		last = ve
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// isSchemeWord — 鉴权方案名本身不是凭据:
// "Authorization: Bearer"(后面没有值)不该把 Bearer 打成码。
func isSchemeWord(v string) bool {
	switch strings.ToLower(v) {
	case "bearer", "basic", "digest", "token", "none", "null":
		return true
	}
	return false
}

// valueSpan — 从匹配结果里取出"值"的字节区间;取不到 → (-1, -1)。
func valueSpan(s string, m []int) (int, int) {
	for _, g := range [][2]int{{4, 5}, {6, 7}, {8, 9}} { // 双引号内 / 单引号内 / 裸值
		i, j := m[g[0]], m[g[1]]
		if i >= 0 && j > i {
			return i, j
		}
	}
	return -1, -1
}
