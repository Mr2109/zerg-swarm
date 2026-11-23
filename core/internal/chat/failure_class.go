package chat

import "strings"

// FailureClass 是对一次失败的中枢分类（第一段·失败分类）。
// 分类只做「判档 + 是否该重试」，不执行任何重试动作。
type FailureClass string

const (
	// FailureTransient 瞬态：超时/连接/限流类，可重试。
	FailureTransient FailureClass = "transient"
	// FailureSystemic 系统态：配置/契约/权限/形状类，回脑不重试。
	FailureSystemic FailureClass = "systemic"
	// FailureFatal 致命/不可重试：停，交人。
	FailureFatal FailureClass = "fatal"
)

// transientKeywords 瞬态关键词。
var transientKeywords = []string{
	"timeout",
	"deadline exceeded",
	"connection refused",
	"connection reset",
	"broken pipe",
	"EOF",
	"429",
	"503",
	"502",
	"temporarily unavailable",
	"try again",
	"context canceled",
}

// systemicKeywords 系统态关键词（按出现顺序）。
var systemicKeywords = []string{
	"no such file or directory",
	"permission denied",
	"capability gate",
	"schema",
	"invalid",
	"missing required",
	"not found in",
	"refusal",
	"拒",
	"未取证",
	"delivery_verdict=partial",
}

// ClassifyFailure 按「返回码 + 错误文本」判档。
//   - rc==0 返回空串 ""（成功，非失败）
//   - 系统态优先于瞬态：同一段里两者都出现时判系统态
//   - 大小写不敏感
//   - 其余 ⇒ FailureFatal
func ClassifyFailure(stderr string, rc int) FailureClass {
	if rc == 0 {
		return ""
	}
	low := strings.ToLower(stderr)

	systemic := false
	for _, kw := range systemicKeywords {
		if strings.Contains(low, strings.ToLower(kw)) {
			systemic = true
			break
		}
	}
	if systemic {
		return FailureSystemic
	}

	for _, kw := range transientKeywords {
		if strings.Contains(low, strings.ToLower(kw)) {
			return FailureTransient
		}
	}

	return FailureFatal
}

// ShouldRetry 只有瞬态返回 true。
func ShouldRetry(c FailureClass) bool {
	return c == FailureTransient
}

// FailureHint 返回一句中文处置建议。
func FailureHint(c FailureClass) string {
	switch c {
	case FailureTransient:
		return "同一机器内重试（默认 1 次）"
	case FailureSystemic:
		return "回脑，不重试"
	case FailureFatal:
		return "停，交人"
	default:
		return ""
	}
}
