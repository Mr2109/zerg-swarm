package retry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"strings"
	"testing"
	"time"
)

// captureLog — 把标准 logger 的输出接进 buffer（本包全部日志都走 log.Printf）。
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	oldOut, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(oldOut)
		log.SetFlags(oldFlags)
	})
	return &buf
}

// stubSleep — 替掉真实 sleep，记录每次退避值（顺序 = 实际发生顺序）。
func stubSleep(record *[]time.Duration) func() {
	old := sleepFn
	sleepFn = func(_ context.Context, d time.Duration) bool {
		*record = append(*record, d)
		return true
	}
	return func() { sleepFn = old }
}

func logLines(buf *bytes.Buffer) []string {
	s := strings.TrimSpace(buf.String())
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// ① 可重试错误 ⇒ 恰好 3 次尝试后放弃（缺省上限，含首次）。
func TestRetryableErrorExhaustsAfterExactlyThreeAttempts(t *testing.T) {
	t.Setenv(EnvMax, "")
	var delays []time.Duration
	defer stubSleep(&delays)()
	buf := captureLog(t)

	want := errors.New("connection reset by peer")
	calls := 0
	err := Do("建连", func() error {
		calls++
		return want
	})

	if calls != 3 {
		t.Fatalf("可重试错误应恰好尝试 3 次，实得 %d 次", calls)
	}
	if !errors.Is(err, want) {
		t.Fatalf("应返回最后一次错误，实得 %v", err)
	}
	lines := logLines(buf)
	if len(lines) != 3 {
		t.Fatalf("应 2 行重试 + 1 行耗尽，实得 %d 行：%q", len(lines), lines)
	}
	if wantLine := "♻️ 重试 2/3 建连 因 connection reset by peer · 退避 "; !strings.HasPrefix(lines[0], wantLine) {
		t.Fatalf("第 1 行重试日志不符：%q", lines[0])
	}
	if !strings.Contains(lines[0], "ms") {
		t.Fatalf("重试日志缺退避毫秒：%q", lines[0])
	}
	if wantLine := "♻️ 重试 3/3 建连 因 connection reset by peer"; !strings.HasPrefix(lines[1], wantLine) {
		t.Fatalf("第 2 行重试日志不符：%q", lines[1])
	}
	if lines[2] != "❌ 重试耗尽 建连（3/3）⇒ 放弃：connection reset by peer" {
		t.Fatalf("耗尽日志不符：%q", lines[2])
	}
	if len(delays) != 2 {
		t.Fatalf("应发生 2 次退避，实得 %d 次", len(delays))
	}
}

// ② 不可重试错误（参数错/权限/不存在）⇒ 1 次即停，不重试。
func TestNonRetryableErrorStopsAfterOneAttempt(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"显式永久错误", Permanent(errors.New("参数缺失：--model"))},
		{"权限", fmt.Errorf("读配置: %w", fs.ErrPermission)},
		{"不存在", fmt.Errorf("打开件: %w", fs.ErrNotExist)},
		{"参数错（文本）", errors.New("invalid argument: --ttl 必须是正数")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(EnvMax, "")
			var delays []time.Duration
			defer stubSleep(&delays)()
			buf := captureLog(t)

			calls := 0
			err := Do("写件", func() error {
				calls++
				return c.err
			})
			if calls != 1 {
				t.Fatalf("不可重试错误应只尝试 1 次，实得 %d 次", calls)
			}
			if !errors.Is(err, c.err) {
				t.Fatalf("应原样返回该错误，实得 %v", err)
			}
			if len(delays) != 0 {
				t.Fatalf("不可重试错误不应退避，实得 %v", delays)
			}
			lines := logLines(buf)
			if len(lines) != 1 || !strings.Contains(lines[0], "⛔ 不重试 写件 因 不可重试类错误") {
				t.Fatalf("应只打一行「不重试」：%q", lines)
			}
			if strings.Contains(buf.String(), "♻️") {
				t.Fatalf("不可重试错误不应出现重试行：%q", buf.String())
			}
		})
	}
}

// ③ ZERG_RETRY_MAX=0 ⇒ 零重试（只跑首次，✗ 不是无限）。
func TestEnvZeroDisablesRetry(t *testing.T) {
	t.Setenv(EnvMax, "0")
	var delays []time.Duration
	defer stubSleep(&delays)()
	buf := captureLog(t)

	calls := 0
	err := Do("清点", func() error {
		calls++
		return errors.New("i/o timeout")
	})
	if calls != 1 {
		t.Fatalf("ZERG_RETRY_MAX=0 应零重试，实得 %d 次", calls)
	}
	if err == nil {
		t.Fatal("零重试也应返回失败")
	}
	if len(delays) != 0 {
		t.Fatalf("零重试不应退避：%v", delays)
	}
	lines := logLines(buf)
	if len(lines) != 1 || !strings.Contains(lines[0], "❌ 重试耗尽 清点（1/1）⇒ 放弃") {
		t.Fatalf("零重试应只打一行耗尽（1/1）：%q", lines)
	}
	if strings.Contains(buf.String(), "♻️") {
		t.Fatalf("零重试不应出现重试行：%q", buf.String())
	}
}

// ④ 退避递增且有 jitter（两次取值不同；封顶生效）。
func TestBackoffGrowsAndJitters(t *testing.T) {
	const base = 10 * time.Millisecond
	const capd = time.Second

	var first []time.Duration
	for i := 0; i < 32; i++ {
		d1 := Delay(base, capd, 1)
		d2 := Delay(base, capd, 2)
		if d1 < MinDelay {
			t.Fatalf("退避低于下限：%v", d1)
		}
		// 指数未触顶时应严格递增：d1∈[7.5,10]ms，d2∈[15,20]ms
		if d2 <= d1 {
			t.Fatalf("退避未递增：d1=%v d2=%v", d1, d2)
		}
		first = append(first, d1)
	}

	distinct := map[time.Duration]bool{}
	for _, d := range first {
		distinct[d] = true
	}
	if len(distinct) < 2 {
		t.Fatalf("抖动未生效：32 次取样只有 %d 个不同值（%v）", len(distinct), distinct)
	}

	// 封顶：第 8 档的指数值远超 cap ⇒ 结果必须 <= cap，且仍带抖动。
	seen := map[time.Duration]bool{}
	for i := 0; i < 32; i++ {
		d := Delay(base, capd, 8)
		if d > capd {
			t.Fatalf("退避超过封顶：%v > %v", d, capd)
		}
		seen[d] = true
	}
	if len(seen) < 2 {
		t.Fatalf("触顶后仍应有抖动：%v", seen)
	}
}

// 附：上限读侧（0=不重试 · 非法/负值回落缺省 · 硬顶）。
func TestMaxAttemptsEnvParsing(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"", DefaultMaxAttempts},
		{"0", 1},
		{"1", 1},
		{"2", 2},
		{"5", 5},
		{"-2", DefaultMaxAttempts},
		{"abc", DefaultMaxAttempts},
		{"999", HardMaxAttempts},
	}
	for _, c := range cases {
		t.Setenv(EnvMax, c.raw)
		if got := MaxAttempts(); got != c.want {
			t.Fatalf("ZERG_RETRY_MAX=%q ⇒ %d，want %d", c.raw, got, c.want)
		}
	}
}

// 附：退避基数可配 + 非法值回落。
func TestBaseBackoffEnvParsing(t *testing.T) {
	cases := []struct {
		raw  string
		want time.Duration
	}{
		{"", DefaultBase},
		{"50", 50 * time.Millisecond},
		{"0", DefaultBase},
		{"-1", DefaultBase},
		{"x", DefaultBase},
	}
	for _, c := range cases {
		t.Setenv(EnvBaseMS, c.raw)
		if got := BaseBackoff(); got != c.want {
			t.Fatalf("ZERG_RETRY_BASE_MS=%q ⇒ %v，want %v", c.raw, got, c.want)
		}
	}
}

// 附：Attempted 偏移（闸外已试过一次的点位）⇒ 总数仍受同一个上限约束。
func TestAttemptedOffsetCountsTowardCap(t *testing.T) {
	t.Setenv(EnvMax, "")
	var delays []time.Duration
	defer stubSleep(&delays)()
	captureLog(t)

	calls := 0
	err := DoWith(Policy{Op: "推理", Max: 3, Attempted: 1}, func() error {
		calls++
		return errors.New("502 bad gateway")
	})
	if calls != 2 {
		t.Fatalf("已试 1 次 ⇒ 闸内应再试 2 次（合计 3），实得 %d", calls)
	}
	if err == nil {
		t.Fatal("应返回失败")
	}
}

// 附：ctx 取消 ⇒ 不再发起下一次（不把取消当重试理由）。
func TestContextCancelStopsRetry(t *testing.T) {
	t.Setenv(EnvMax, "")
	ctx, cancel := context.WithCancel(context.Background())
	old := sleepFn
	sleepFn = func(_ context.Context, _ time.Duration) bool { return false }
	defer func() { sleepFn = old }()
	captureLog(t)

	calls := 0
	err := DoContext(ctx, Policy{Op: "写盘"}, func() error {
		calls++
		cancel()
		return errors.New("broken pipe")
	})
	if calls != 1 {
		t.Fatalf("ctx 取消后不应再试，实得 %d 次", calls)
	}
	if err == nil {
		t.Fatal("应返回失败")
	}
}

// 附：成功即返回，不重试。
func TestSuccessOnFirstAttemptLogsNothing(t *testing.T) {
	buf := captureLog(t)
	if err := Do("读件", func() error { return nil }); err != nil {
		t.Fatalf("不应失败：%v", err)
	}
	if strings.TrimSpace(buf.String()) != "" {
		t.Fatalf("成功路径不应打日志：%q", buf.String())
	}
}
