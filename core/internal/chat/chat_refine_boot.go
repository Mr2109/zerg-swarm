// chat_refine_boot.go — 回顾执行器的自举（T6 最后一块接线）
//
// 设计口径（2026-11-07 · 记忆与技能批次）：
//
//	· 默认**关闭**：三枚环境变量不全 ⇒ 返回 nil ⇒ 调用方走 skipped_reason=no_runner（不猜、不乱调模型）。
//	· 三枚环境变量：
//	    ZERG_REFINE_BASE_URL     本地网关/引擎的 OpenAI 兼容根（如 http://127.0.0.1:9400）
//	    ZERG_REFINE_MODEL        模型名
//	    ZERG_REFINE_TOKEN_FILE   令牌文件路径（★ 令牌只从盘读；✗ 进 argv / ✗ 进日志 / ✗ 进错误文案）
//	· 令牌文件缺省 ~/.zerg/token；存在即用，不存在则由 NewHTTPModelCall 在首次调用时报错（延迟报错）。
//	· ✗ 不在这里改任何全局开关；调用方仍可显式 SetRefineRunner 覆盖。
package chat

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/memory"
)

// RefineEnv — 回顾自举所需的三枚环境变量名（对外暴露，便于文档与自检引用）。
const (
	RefineEnvBaseURL   = "ZERG_REFINE_BASE_URL"
	RefineEnvModel     = "ZERG_REFINE_MODEL"
	RefineEnvTokenFile = "ZERG_REFINE_TOKEN_FILE"
)

// refineRunnerFromEnv — 按环境变量装配一个回顾执行器；缺项返回 nil（= 不接线）。
//
// ★ 只做装配，不联网；真正的 HTTP 调用发生在回顾触发之后。
func refineRunnerFromEnv() RefineRunner {
	base := strings.TrimSpace(os.Getenv(RefineEnvBaseURL))
	model := strings.TrimSpace(os.Getenv(RefineEnvModel))
	if base == "" || model == "" {
		return nil
	}
	tokenFile := strings.TrimSpace(os.Getenv(RefineEnvTokenFile))
	if tokenFile == "" {
		// 缺省落点：与 CLI 其余令牌同处；文件不存在不算错（首次调用才报）。
		if home, err := os.UserHomeDir(); err == nil {
			tokenFile = filepath.Join(home, ".zerg", "token")
		}
	}
	call := NewHTTPModelCall(ModelCallOptions{
		BaseURL:   base,
		Model:     model,
		TokenFile: tokenFile,
	})
	mem := memory.Open("")
	return NewRefineRunner(mem, call)
}

// RefineConfigured — 回顾是否已由环境变量配好（供启动自检/诊断用；不触发任何网络）。
func RefineConfigured() bool {
	base := strings.TrimSpace(os.Getenv(RefineEnvBaseURL))
	model := strings.TrimSpace(os.Getenv(RefineEnvModel))
	return base != "" && model != ""
}
