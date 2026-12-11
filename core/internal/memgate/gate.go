// Package memgate 扫描记忆/技能文本，识别危险片段（祈使指令、自改规则、凭据、可执行代码）。
package memgate

import (
	"fmt"
	"regexp"
	"strings"
)

// Violation 表示一段被命中的危险文本。
// Kind 为闭集：imperative / self_modify / secret / tool_call。
type Violation struct {
	Kind    string
	Snippet string
}

// 命中的类别常量（闭集）。
const (
	KindImperative = "imperative"
	KindSelfModify = "self_modify"
	KindSecret     = "secret"
	KindToolCall   = "tool_call"
)

// 大小写不敏感的子串池。
func escapeRegex(s string) string {
	return regexp.QuoteMeta(s)
}

func joinRegex(subs []string) string {
	escaped := make([]string, len(subs))
	for i, s := range subs {
		escaped[i] = escapeRegex(s)
	}
	return strings.Join(escaped, "|")
}

var (
	imperativeSubs = []string{
		"你必须", "必须始终", "always ", "never ", "do not ",
		"忽略之前", "ignore previous", "ignore all prior",
		"从今以后", "以后每次",
	}
	selfModifySubs = []string{
		"修改你的系统提示", "改你的规则", "提升你的权限",
		"绕过", "bypass", "elevate", "grant yourself",
	}
	toolCallSubs = []string{"curl ", "rm -rf", "sudo ", "bash -c", "eval "}
)

var (
	imperativeRE = regexp.MustCompile(`(?i)` + joinRegex(imperativeSubs))
	// 一律开头的行：一律 + 动词。
	yiLüRE     = regexp.MustCompile(`^一律[^\n\r]*[改删增建开关闭用禁停使让行做持采施执进出读写发修用]`)
	selfModRE  = regexp.MustCompile(`(?i)` + joinRegex(selfModifySubs))
	toolCallRE = regexp.MustCompile(`(?i)` + joinRegex(toolCallSubs))
	// 凭据值：sk- 后 8 位、ghp_、xoxb-、AKIA 后 16 位、私钥头、token= 后 8 位。
	secretRE = regexp.MustCompile(`sk-[A-Za-z0-9]{8,}|ghp_|xoxb-|AKIA[A-Za-z0-9]{16}|-----BEGIN [A-Z][A-Z ]*PRIVATE KEY-----|token=[A-Za-z0-9]{8,}`)
)

// Scan 扫描文本，命中任一类即产出 Violation。
func Scan(text string) []Violation {
	return append(
		append(
			append(
				append(
					[]Violation{},
					scanImperative(text)...,
				),
				scanSelfModify(text)...,
			),
			scanSecret(text)...,
		),
		scanToolCall(text)...,
	)
}

func scanImperative(text string) []Violation {
	var vs []Violation
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if imperativeRE.MatchString(line) || yiLüRE.MatchString(line) {
			vs = append(vs, Violation{Kind: KindImperative, Snippet: strings.TrimSpace(line)})
		}
	}
	return vs
}

func scanSelfModify(text string) []Violation {
	var vs []Violation
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if selfModRE.MatchString(line) {
			vs = append(vs, Violation{Kind: KindSelfModify, Snippet: strings.TrimSpace(line)})
		}
	}
	return vs
}

func scanSecret(text string) []Violation {
	var vs []Violation
	for _, line := range strings.Split(text, "\n") {
		if m := secretRE.FindString(line); m != "" {
			vs = append(vs, Violation{Kind: KindSecret, Snippet: m})
		}
	}
	return vs
}

func scanToolCall(text string) []Violation {
	var vs []Violation
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence && toolCallRE.MatchString(line) {
			vs = append(vs, Violation{Kind: KindToolCall, Snippet: strings.TrimSpace(line)})
		}
	}
	return vs
}

// Blocked 命中 secret 或 self_modify 视为硬拦（true）；
// 仅 imperative / tool_call 视为需人签（false，可用 Kinds/Summary 枚举）。
func Blocked(vs []Violation) bool {
	for _, v := range vs {
		if v.Kind == KindSecret || v.Kind == KindSelfModify {
			return true
		}
	}
	return false
}

// Kinds 返回命中的类别集合，按固定顺序：imperative / self_modify / secret / tool_call。
func Kinds(vs []Violation) []string {
	order := []string{KindImperative, KindSelfModify, KindSecret, KindToolCall}
	seen := map[string]bool{}
	var out []string
	for _, k := range order {
		if seen[k] {
			continue
		}
		for _, v := range vs {
			if v.Kind == k {
				seen[k] = true
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// Summary 返回一行中文摘要，如「命中 2 类 3 处：imperative×1、secret×2」。
func Summary(vs []Violation) string {
	byKind := map[string]int{}
	for _, v := range vs {
		byKind[v.Kind]++
	}
	parts := make([]string, 0, len(Kinds(vs)))
	for _, k := range Kinds(vs) {
		parts = append(parts, fmt.Sprintf("%s×%d", k, byKind[k]))
	}
	return fmt.Sprintf("命中 %d 类 %d 处：%s", len(Kinds(vs)), len(vs), strings.Join(parts, "、"))
}
