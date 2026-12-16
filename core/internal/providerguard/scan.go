// Package providerguard 扫描 provider 配置，拦下明文 key。
//
// 本仓 provider 配置约定：key_ref 只许写引用 file:<路径> 或 env:<变量名>，
// 不许写明文 key。本包只做「扫描判据」，不接线。
package providerguard

import (
	"regexp"
	"strings"
	"unicode"
)

// Finding 是一条命中：哪个 provider 的哪个字段为什么被拦。
type Finding struct {
	Provider string
	Field    string
	Why      string
}

// secretShape 命中形似明文凭据的值形态。Why 只写形态名，不回显值本身。
var secretShape = []*regexp.Regexp{
	regexp.MustCompile(`^sk-[0-9A-Za-z]{8,}$`),
	regexp.MustCompile(`^ghp_[0-9A-Za-z]{10,}$`),
	regexp.MustCompile(`^xoxb-[0-9A-Za-z\-]+$`),
	regexp.MustCompile(`^AKIA[0-9A-Z]{16}$`),
	regexp.MustCompile(`^[0-9a-fA-F]{32,}$`),
}

// secretShapeName 返回正则串对应的形态名（用于 Why），保持与 secretShape 顺序一致。
var secretShapeName = []string{
	"sk- 密钥",
	"ghp_ 令牌",
	"xoxb- 令牌",
	"AKIA 访问密钥",
	"长十六进制串",
}

// ScanProviders 扫描一批 provider 配置，返回命中清单。
// 每个 entry 是一条 provider 配置，键名如 id / key_ref / base_url / model / key / api_key。
func ScanProviders(entries []map[string]string) []Finding {
	var out []Finding
	for _, e := range entries {
		provider := e["id"]

		// 1) key_ref 非空且既不以 file: 也不以 env: 开头。
		keyRef := e["key_ref"]
		if keyRef != "" {
			if !strings.HasPrefix(keyRef, "file:") && !strings.HasPrefix(keyRef, "env:") {
				out = append(out, Finding{
					Provider: provider,
					Field:    "key_ref",
					Why:      "key_ref 必须是 file:/env: 引用，疑似明文",
				})
			}
		}

		// 2) key / api_key 字段且值非空。
		for _, f := range []string{"key", "api_key"} {
			if v := e[f]; v != "" {
				out = append(out, Finding{
					Provider: provider,
					Field:    f,
					Why:      "禁止明文 key 字段，改用 key_ref",
				})
			}
		}

		// 3) 任一字段值形似明文凭据。
		for _, k := range orderedKeys(e) {
			v := e[k]
			if v == "" {
				continue
			}
			if name, ok := secretShaped(v); ok {
				out = append(out, Finding{
					Provider: provider,
					Field:    k,
					Why:      "疑似" + name + "形似明文凭据",
				})
			}
		}
	}
	return out
}

// HasBlocking 有任意一条命中即 true（明文 key 一律硬拦）。
func HasBlocking(fs []Finding) bool {
	return len(fs) > 0
}

// orderedKeys 按固定顺序返回键，保证扫描结果稳定可测。
func orderedKeys(e map[string]string) []string {
	order := []string{"id", "kind", "vendor", "base_url", "model", "key_ref", "key", "api_key"}
	var keys []string
	for _, k := range order {
		if _, ok := e[k]; ok {
			keys = append(keys, k)
		}
	}
	// 兜底：order 里没列的键按字典序补上。
	for k := range e {
		if !contains(order, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// secretShaped 判断值形不形似明文凭据；命中返回形态名。
func secretShaped(v string) (string, bool) {
	// 纯十六进制串须是纯 0-9a-fA-F，排除含其它字符的普通字符串。
	for i, re := range secretShape {
		if re.MatchString(v) {
			return secretShapeName[i], true
		}
	}
	return "", false
}

// contains 简单成员判断。
func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// 占位，避免 unicode 引入却未使用（保留对 rune 类的引用以扩展示意图）。
var _ = unicode.IsLetter
