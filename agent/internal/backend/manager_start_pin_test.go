package backend

// manager_start_pin_test.go —— GAP-20261105-01 残留项：显式启动的 60s 短保护。
//
// 真机现象（2026-11-05 edge-node）：`model start` 刚回 `✓ 权重身份对账通过 35B`，同一秒一条异模型请求
// 就把这枚卵「提前收走」⇒ 显式启动等于白做。修法：显式启动成功后给该模型一段短 pin
// （`ZERG_MODEL_START_PIN_S`，缺省 60s，0=关），窗口内驱逐逻辑不得收走它。
//
// 五组必带验收 + 两条不受影响面（普通加载不设 pin / pin 与空闲 TTL 叠加取更晚）。
// 时钟处理：窗口内/窗口外不是靠真等 59s，而是把 sp.pinUntil 挪成「启动后已过 N 秒」的等价状态
// —— 判定本身就是一次截止时刻比较（pinState），这样测的是真判据，不是替身。

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// startPinManager 造一个「Qwen 已 ready 驻留」的管理器（注册表里另有 Other 可被点名）。
// Start/StartExplicit 走「已驻留直接复用」这条不打进程的真路径。
//
// ★ 2026-11-23：机器级默认模型已删除（原 dpinRegistry/dpinManager 随 default_pin_test.go 一起删），
// 这里改为本地夹具注册表 + 直接构造 Manager —— 只有 start-pin（显式启动 60s 保护）还需要它。
func startPinManager(t *testing.T, pinUntil time.Time) *Manager {
	t.Helper()
	yp := t.TempDir() + "/agent_models.yaml"
	yaml := "Qwen:\n  backend: llama-server\n  file: /tmp/Qwen.gguf\n" +
		"Other:\n  backend: llama-server\n  file: /tmp/Other.gguf\n"
	if err := os.WriteFile(yp, []byte(yaml), 0o644); err != nil {
		t.Fatalf("写夹具注册表失败: %v", err)
	}
	reg, err := registry.New(yp)
	if err != nil {
		t.Fatalf("加载夹具注册表失败: %v", err)
	}
	procs := map[string]*subproc{
		"Qwen": {
			model:    "Qwen",
			entry:    &registry.ModelEntry{Backend: "llama-server", File: "/tmp/Qwen.gguf"},
			port:     9400,
			state:    StateReady,
			lastUsed: time.Now(),
			pinUntil: pinUntil,
		},
	}
	return &Manager{
		procs:          procs,
		loading:        make(map[string]*loadWaiter),
		eggMaxOverride: make(map[string]time.Duration),
		registry:       reg,
	}
}

// pinOf 读某模型的 pin 截止时刻与 pinStart 标记（测试观测用）。
func pinOf(m *Manager, model string) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sp, ok := m.procs[model]
	if !ok {
		return time.Time{}, false
	}
	return sp.pinUntil, sp.pinStart
}

// ① 启动后 59s 内：异模型请求 ⇒ 不被收走（且如实打「收卵推迟」日志）。
func TestStartPin_BlocksOtherModelWithin59s(t *testing.T) {
	t.Setenv(EnvModelStartPin, "60")
	m := startPinManager(t, time.Time{})

	if _, err := m.StartExplicit("Qwen"); err != nil {
		t.Fatalf("显式启动失败: %v", err)
	}
	until, startPin := pinOf(m, "Qwen")
	if until.IsZero() || !startPin {
		t.Fatalf("显式启动成功 ⇒ 应上有 start-pin，实得 until=%v pinStart=%v", until, startPin)
	}

	// 等价于「启动已过 1 秒」：窗口只剩 59s（真等 59s 无意义，判据就是截止时刻比较）
	m.mu.Lock()
	m.procs["Qwen"].pinUntil = time.Now().Add(59 * time.Second)
	m.mu.Unlock()

	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	needUnload, blocked := m.RequestModel("Other")
	log.SetOutput(old)

	if needUnload || !blocked {
		t.Fatalf("start-pin 剩 59s 时异模型请求必须被挡（不预收、只阻塞），实得 needUnload=%v blocked=%v",
			needUnload, blocked)
	}
	if got := m.StateOf("Qwen"); got != StateReady {
		t.Fatalf("被挡的卵状态不得被改动（应仍 ready），实得 %s", got)
	}
	if _, still := m.procs["Qwen"]; !still {
		t.Fatal("窗口内卵被摘出账本了 —— 60s 保护没生效")
	}
	out := buf.String()
	if !strings.Contains(out, "⏸ 收卵推迟：Qwen 在 start-pin 窗口内") {
		t.Fatalf("被挡时必须打「⏸ 收卵推迟：Qwen 在 start-pin 窗口内」，实际日志=%q", out)
	}
	t.Logf("被挡日志真行：%s", strings.TrimSpace(out))
}

// ② 启动后超过 60s：pin 过期 ⇒ 可被异模型请求提前收走（旧行为回来了）。
func TestStartPin_EvictableAfter60s(t *testing.T) {
	t.Setenv(EnvModelStartPin, "60")
	m := startPinManager(t, time.Time{})

	if _, err := m.StartExplicit("Qwen"); err != nil {
		t.Fatalf("显式启动失败: %v", err)
	}
	// 等价于「启动已过 61 秒」：截止点已在过去
	m.mu.Lock()
	m.procs["Qwen"].pinUntil = time.Now().Add(-time.Second)
	m.mu.Unlock()

	needUnload, blocked := m.RequestModel("Other")
	if !needUnload || blocked {
		t.Fatalf("窗口过后异模型请求应赢权收卵，实得 needUnload=%v blocked=%v", needUnload, blocked)
	}
	if got := m.StateOf("Qwen"); got != StateDraining {
		t.Fatalf("赢权后状态应为 draining，实得 %s", got)
	}
}

// ③ ZERG_MODEL_START_PIN_S=0 ⇒ 关闭：显式启动不设 pin，异模型请求立刻能收（旧行为逐字不变）。
func TestStartPin_ZeroDisables(t *testing.T) {
	t.Setenv(EnvModelStartPin, "0")
	m := startPinManager(t, time.Time{})

	if _, err := m.StartExplicit("Qwen"); err != nil {
		t.Fatalf("显式启动失败: %v", err)
	}
	if until, startPin := pinOf(m, "Qwen"); !until.IsZero() || startPin {
		t.Fatalf("=0 表示关闭 ⇒ 不得设 pin，实得 until=%v pinStart=%v", until, startPin)
	}
	if needUnload, blocked := m.RequestModel("Other"); !needUnload || blocked {
		t.Fatalf("=0 时必须退回旧行为（异模型请求立即收卵），实得 needUnload=%v blocked=%v",
			needUnload, blocked)
	}
}

// ④ 非法值（非数字 / 负数）⇒ 回落 60s，且日志点名环境变量与原始值。
func TestStartPin_InvalidFallsBackTo60WithLog(t *testing.T) {
	for _, raw := range []string{"abc", "-5", "1.5"} {
		var buf bytes.Buffer
		old := log.Writer()
		log.SetOutput(&buf)

		got := resolveStartPinFromEnv(func(k string) string {
			if k == EnvModelStartPin {
				return raw
			}
			return ""
		})

		log.SetOutput(old)

		if got != 60*time.Second {
			t.Fatalf("%s=%q 应回落 60s，实得 %v", EnvModelStartPin, raw, got)
		}
		out := buf.String()
		if !strings.Contains(out, EnvModelStartPin) || !strings.Contains(out, "非法") ||
			!strings.Contains(out, raw) {
			t.Fatalf("%s=%q 的回落日志必须点名环境变量+原始值+非法，实际=%q", EnvModelStartPin, raw, out)
		}
	}

	// 未设 / 空 ⇒ 缺省 60s，且不误报非法
	if got := resolveStartPinFromEnv(func(string) string { return "" }); got != 60*time.Second {
		t.Fatalf("未设时应为缺省 60s，实得 %v", got)
	}
	// 正整数按秒生效
	if got := resolveStartPinFromEnv(func(string) string { return "120" }); got != 120*time.Second {
		t.Fatalf("=120 应为 120s，实得 %v", got)
	}
}

// ⑤ 已有更晚的 pin（如默认模型长 pin）⇒ 不被 60s 短保护覆盖/缩短（更晚者胜）。
func TestStartPin_KeepsLaterExistingPin(t *testing.T) {
	t.Setenv(EnvModelStartPin, "60")
	later := time.Now().Add(30 * time.Minute)
	m := startPinManager(t, later)

	if _, err := m.StartExplicit("Qwen"); err != nil {
		t.Fatalf("显式启动失败: %v", err)
	}
	until, startPin := pinOf(m, "Qwen")
	if !until.Equal(later) {
		t.Fatalf("既有 30 分钟 pin 不得被 60s 覆盖，want=%v got=%v", later, until)
	}
	if startPin {
		t.Fatal("既有长 pin 被改标成 start-pin 了（日志口径错）")
	}
	// 长 pin 仍在窗口内 ⇒ 异模型请求照样被挡
	if needUnload, blocked := m.RequestModel("Other"); needUnload || !blocked {
		t.Fatalf("长 pin 未到期应继续挡，实得 needUnload=%v blocked=%v", needUnload, blocked)
	}
}

// 不受影响面 A：普通加载（Start：/infer 自动装载、队列重校验复用）不得设 start-pin。
func TestStartPin_NormalLoadDoesNotArm(t *testing.T) {
	t.Setenv(EnvModelStartPin, "60")
	m := startPinManager(t, time.Time{})

	if _, err := m.Start("Qwen"); err != nil {
		t.Fatalf("普通加载失败: %v", err)
	}
	if until, startPin := pinOf(m, "Qwen"); !until.IsZero() || startPin {
		t.Fatalf("普通加载不得设 start-pin（否则每次模型轮转都白等 60s），实得 until=%v pinStart=%v",
			until, startPin)
	}
}

// 不受影响面 B：空闲 TTL 与 pin 叠加取更晚 —— pin 到期后仍要等 TTL 到期才卸；
// pin 未到期但 TTL 早过 ⇒ 仍不许卸。
func TestStartPin_IdleTTLStacksLater(t *testing.T) {
	t.Setenv(EnvModelStartPin, "60")
	now := time.Now()
	m := startPinManager(t, time.Time{})
	m.SetIdleTTL(300 * time.Second)
	m.mu.Lock()
	sp := m.procs["Qwen"]
	sp.state = StateIdleArmed
	sp.lastUsed = now
	sp.pinUntil = now.Add(60 * time.Second)
	sp.pinStart = true
	// 每卵空窗阈值 300s（与总开关同值）——判据取每卵阈值，不是 idleTTL
	sp.entry = &registry.ModelEntry{Backend: "llama-server", File: "/tmp/Qwen.gguf", IdleUnloadS: 300}
	m.mu.Unlock()

	// pin 刚过（61s），但空闲才 61s < TTL 300s ⇒ 两者叠加取更晚 ⇒ 不卸
	if reaped := m.ReapIdle(now.Add(61 * time.Second)); len(reaped) != 0 {
		t.Fatalf("pin 到期但 TTL 未到期 ⇒ 不得卸，实得 %v", reaped)
	}
	// 过了 TTL（301s，pin 更早到期）⇒ 可卸
	if reaped := m.ReapIdle(now.Add(301 * time.Second)); len(reaped) != 1 || reaped[0] != "Qwen" {
		t.Fatalf("pin 与 TTL 都已过 ⇒ 应卸 Qwen，实得 %v", reaped)
	}
}
