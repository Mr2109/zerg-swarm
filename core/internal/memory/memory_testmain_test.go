// memory_testmain_test.go — 包级测试隔离:整个 internal/memory 的测试**只**写临时目录。
//
// 病(实测):观测落点 = `ZERG_STATE_DIR` > `<记忆根>/../state/memory-usage.jsonl`。
// 若外部环境里 ZERG_STATE_DIR 已被指到真实状态目录(或某测试用 DefaultRoot 起的 Store),
// 一跑整包测试就把 fixture 假观测行追加进用户真账 `~/.zerg/state/memory-usage.jsonl`
// —— 真账里混进不属于用户的读数,事后无法从内容区分真假。
//
// 治法:TestMain 在**跑任何测试之前**把两个旋钮钉到本进程专属的临时目录:
//   - ZERG_STATE_DIR  → <tmp>/state   (观测落点)
//   - ZERG_MEMORY_DIR → <tmp>/memory  (默认记忆根;DefaultRoot 也一并隔离)
//
// 退出时先恢复调用前的取值(原有则还原,原有为空则 unset),再删临时目录。
//
// 注意:os.Exit 不跑 defer ⇒ 恢复与清理必须在 os.Exit 之前用显式函数完成。
//
// ★ 裸 os.Setenv 的登记：本件没有 `*testing.T`（TestMain 里的 `t.Setenv` 用不了），
// 3 处已登记进 `core/cmd/zerg/check_env_knobs_test.go` 的 `cenkTestenvBaseline`；
// 那一道的 AST 判据（`cenkRawSetenvLinesInTFunc`）只给「没有 `*testing.T` 的函数」开口子
// ⇒ **别把这里的存取搬进任何带 `t *testing.T` 的用例**（那里一律 t.Setenv）。
package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 隔离用的两个环境变量名(与 memory.go / memory_usage.go 的解析口径一致)。
const (
	envStateDir  = "ZERG_STATE_DIR"
	envMemoryDir = "ZERG_MEMORY_DIR"
)

// TestMain — 全包唯一的入口。临时目录建不出来就直接 panic:
// 宁可整个包红,也不能在「不知道会写哪儿」的状态下跑测试。
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "zerg-memory-test-")
	if err != nil {
		panic("memory: 建测试隔离临时目录失败(不能在无隔离下跑测试): " + err.Error())
	}

	type savedEnv struct {
		val string
		had bool
	}
	saved := make(map[string]savedEnv, 2)
	for _, k := range []string{envStateDir, envMemoryDir} {
		v, ok := os.LookupEnv(k)
		saved[k] = savedEnv{val: v, had: ok}
	}

	restore := func() {
		for k, s := range saved {
			if s.had {
				_ = os.Setenv(k, s.val)
			} else {
				_ = os.Unsetenv(k) // 原本没有 ⇒ 别给父进程留下空值旋钮
			}
		}
	}

	if err := os.Setenv(envStateDir, filepath.Join(tmp, "state")); err != nil {
		_ = os.RemoveAll(tmp)
		panic("memory: 设置 ZERG_STATE_DIR 失败: " + err.Error())
	}
	if err := os.Setenv(envMemoryDir, filepath.Join(tmp, "memory")); err != nil {
		_ = os.RemoveAll(tmp)
		panic("memory: 设置 ZERG_MEMORY_DIR 失败: " + err.Error())
	}

	code := func() int {
		defer os.RemoveAll(tmp) // 后进先出:先 restore,再删目录
		defer restore()
		return m.Run()
	}()
	os.Exit(code)
}

// TestMemoryTestsRunAgainstTempStateDir — 自证隔离真的生效(防止 TestMain 被删/被绕过)。
// 判据不靠「配置了什么」,而是靠**解析出来的观测路径**落在临时树下、且不在用户真账目录里。
func TestMemoryTestsRunAgainstTempStateDir(t *testing.T) {
	state := strings.TrimSpace(os.Getenv(envStateDir))
	mem := strings.TrimSpace(os.Getenv(envMemoryDir))
	if state == "" || mem == "" {
		t.Fatalf("测试隔离未生效:%s=%q %s=%q(TestMain 应把两者钉到临时目录)", envStateDir, state, envMemoryDir, mem)
	}

	usage := usageFilePathFor(DefaultRoot())
	if got, want := filepath.Dir(usage), filepath.Clean(state); got != want {
		t.Fatalf("观测落点应在 ZERG_STATE_DIR 下:%s vs %s", got, want)
	}
	if memRoot := DefaultRoot(); memRoot != filepath.Clean(mem) {
		t.Fatalf("DefaultRoot 应随 %s:%s vs %s", envMemoryDir, memRoot, mem)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("无 home 目录: %v", err)
	}
	realState := filepath.Join(home, ".zerg", "state")
	for _, p := range []string{usage, DefaultRoot()} {
		if filepath.Clean(p) == realState || strings.HasPrefix(filepath.Clean(p), realState+string(os.PathSeparator)) {
			t.Fatalf("观测路径落进了用户真账目录 %s:%s", realState, p)
		}
	}
}
