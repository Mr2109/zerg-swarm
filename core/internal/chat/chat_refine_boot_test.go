// chat_refine_boot_test.go — 回顾自举的三条判据（T6 接线）
package chat

import (
	"context"
	"testing"
)

// TestRefineRunnerFromEnvOff — 环境变量不全时必须**不接线**（默认关闭，绝不误调模型）。
func TestRefineRunnerFromEnvOff(t *testing.T) {
	t.Setenv(RefineEnvBaseURL, "")
	t.Setenv(RefineEnvModel, "")
	t.Setenv(RefineEnvTokenFile, "")
	if fn := refineRunnerFromEnv(); fn != nil {
		t.Fatalf("环境变量为空时应返回 nil（不接线），实得非 nil")
	}
	if RefineConfigured() {
		t.Fatalf("RefineConfigured 应为 false")
	}
	// 只配一半也不行：缺 model 仍算未配置。
	t.Setenv(RefineEnvBaseURL, "http://127.0.0.1:9400")
	if fn := refineRunnerFromEnv(); fn != nil {
		t.Fatalf("只配 base 不应接线")
	}
	if RefineConfigured() {
		t.Fatalf("只配 base 时 RefineConfigured 应为 false")
	}
}

// TestRefineRunnerFromEnvOn — 三枚齐全时装配出执行器；不触发任何网络。
func TestRefineRunnerFromEnvOn(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	t.Setenv("ZERG_MEMORY_DIR", t.TempDir())
	t.Setenv(RefineEnvBaseURL, "http://127.0.0.1:9400")
	t.Setenv(RefineEnvModel, "ornith-1.5-35b")
	t.Setenv(RefineEnvTokenFile, t.TempDir()+"/token")

	if fn := refineRunnerFromEnv(); fn == nil {
		t.Fatalf("三枚齐全时应装配出执行器，实得 nil")
	}
	if !RefineConfigured() {
		t.Fatalf("三枚齐全时 RefineConfigured 应为 true")
	}
	if again := refineRunnerFromEnv(); again == nil {
		t.Fatalf("重复装配失败")
	}
}

// TestCurrentRefineRunnerPrefersInjected — 显式注入优先于环境变量（测试的假 runner 不被环境变量顶掉）。
func TestCurrentRefineRunnerPrefersInjected(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	t.Setenv("ZERG_MEMORY_DIR", t.TempDir())
	t.Setenv(RefineEnvBaseURL, "http://127.0.0.1:9400")
	t.Setenv(RefineEnvModel, "env-model")

	var seen string
	injected := RefineRunner(func(_ context.Context, sessionID, _ string) (RefineRun, error) {
		seen = "injected:" + sessionID
		return RefineRun{}, nil
	})
	SetRefineRunner(injected)
	defer SetRefineRunner(nil)

	got := currentRefineRunner()
	if got == nil {
		t.Fatalf("注入后 currentRefineRunner 不应为 nil")
	}
	if _, err := got(context.Background(), "sess-1", "t"); err != nil {
		t.Fatalf("注入的 runner 调用失败: %v", err)
	}
	if seen != "injected:sess-1" {
		t.Fatalf("应调用注入的 runner（不被环境变量自举顶掉），实得 seen=%q", seen)
	}
}
