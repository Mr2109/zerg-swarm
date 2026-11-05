// Package retry —— 统一重试闸（T-08 · 重试上限 3 次）。
//
// 为什么存在：仓内重试原先散在 6 处，各一套上限（2/3/3/5）、各一套退避（固定 1s/2s、
// 多数无 jitter），且「0」的语义互相矛盾（agent.Retry 把 0 当「用缺省 3」，
// llama 的 MaxRetries=0 直接一次都不发）。⇒ 一处实现、一条规矩：
//
//	上限  同一次操作最多 MaxAttempts 次（含首次）。缺省 3；`ZERG_RETRY_MAX` 可配：
//	      0 = 不重试（只跑首次，✗ 不是无限）；非法/负数 ⇒ 回落缺省；硬顶 HardMaxAttempts。
//	退避  指数 base·2^(n-1)，乘抖动 [0.75,1.0]（只向下抖 ⇒ 下一次仍严格大于上一次），
//	      封顶 Cap；基数 `ZERG_RETRY_BASE_MS` 可配（毫秒）。
//	日志  每次重试一行：`♻️ 重试 <n>/<max> <操作> 因 <原因> · 退避 <ms>ms`
//	      耗尽一行：      `❌ 重试耗尽 <操作>（<n>/<max>）⇒ 放弃`
//	      永久错误一行：  `⛔ 不重试 <操作> 因 不可重试类错误：<原因> ⇒ 放弃`
//	分类  参数错/权限/不存在/已存在/上下文取消 等永久错误不重试（IsRetryable 的缺省档）。
//	      调用方要保留自己的分类口径（如 agent.IsTransient）⇒ 传 Policy.Retryable，
//	      ✗ 不要为了接闸而把「可重试」改成「不可重试」（反之亦然）。
package retry

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// EnvMax — 尝试总次数上限（含首次）。0 = 不重试（只跑首次）。
	EnvMax = "ZERG_RETRY_MAX"
	// EnvBaseMS — 退避基数（毫秒）。未设 / 非法 / 非正 ⇒ DefaultBase。
	EnvBaseMS = "ZERG_RETRY_BASE_MS"

	// DefaultMaxAttempts — 缺省尝试总次数（含首次）＝ 同一次操作最多 3 次。
	DefaultMaxAttempts = 3
	// HardMaxAttempts — 环境变量也拨不上去的硬顶（杜绝「配上一个大数就等于无上限」）。
	HardMaxAttempts = 10
	// DefaultBase — 缺省退避基数。
	DefaultBase = time.Second
	// DefaultCap — 缺省退避封顶。
	DefaultCap = 10 * time.Second
	// MinDelay — 抖动后向下贴地的下限（防 0ms 忙等）。
	MinDelay = time.Millisecond
)

// permanentKeywords — 文本兜底：这些错误重试不会改变结果（参数错/权限/不存在）。
// 命中即判不可重试；与 agent.IsFatal 的关键词表同口径，但这里只用于「本闸缺省分类」。
var permanentKeywords = []string{
	"permission denied",
	"access denied",
	"not found",
	"no such file",
	"no such directory",
	"invalid argument",
	"invalid format",
	"parse error",
	"syntax error",
	"bad request",
	"unauthorized",
	"forbidden",
	"already exists",
	"unknown flag",
	"missing required",
	"model not found",
}

// permanentError — 调用方显式标注的「永久错误」包装（errors.Is/As 可穿透）。
type permanentError struct{ err error }

func (p *permanentError) Error() string { return p.err.Error() }
func (p *permanentError) Unwrap() error { return p.err }

// Permanent — 把 err 标注为「不重试」（参数错/权限/不存在等）。
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

// IsPermanent — 是否被显式标注为永久错误。
func IsPermanent(err error) bool {
	if err == nil {
		return false
	}
	var pe *permanentError
	return errors.As(err, &pe)
}

// Policy — 一次「可重试操作」的全部参数。零值可直接用（走环境旋钮与缺省分类）。
type Policy struct {
	// Op — 操作名（进日志，给人看）；空 ⇒ "操作"。
	Op string
	// Max — 尝试总次数上限（含首次）。<=0 ⇒ 读 ZERG_RETRY_MAX；1 ⇒ 不重试。
	Max int
	// Attempted — 进入本闸前已经用掉的尝试次数（调用方在闸外已试过一次时给 1）。
	Attempted int
	// Base — 退避基数；<=0 ⇒ 读 ZERG_RETRY_BASE_MS，再不行用 DefaultBase。
	Base time.Duration
	// Cap — 退避封顶；<=0 ⇒ DefaultCap。
	Cap time.Duration
	// Retryable — 分类器；nil ⇒ IsRetryable。
	Retryable func(error) bool
	// OnRetry — 每次即将重试前的回调（结构化事件用；日志由本包统一打）。
	OnRetry func(attempt int, err error, delay time.Duration)
}

// MaxAttempts — 环境旋钮 → 尝试总次数上限（含首次，恒 >=1）。
//
// 0 = 不重试 ⇒ 1（只跑首次）；非法/负数 ⇒ DefaultMaxAttempts（✗ 不因环境毒化放开上限）；
// 大于 HardMaxAttempts ⇒ HardMaxAttempts。
func MaxAttempts() int {
	raw := strings.TrimSpace(os.Getenv(EnvMax))
	if raw == "" {
		return DefaultMaxAttempts
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return DefaultMaxAttempts
	}
	if n == 0 {
		return 1 // 0 = 不重试
	}
	if n > HardMaxAttempts {
		return HardMaxAttempts
	}
	return n
}

// BaseBackoff — 环境旋钮 → 退避基数（未设/非法/非正 ⇒ DefaultBase）。
func BaseBackoff() time.Duration {
	raw := strings.TrimSpace(os.Getenv(EnvBaseMS))
	if raw == "" {
		return DefaultBase
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms <= 0 {
		return DefaultBase
	}
	return time.Duration(ms) * time.Millisecond
}

// AlwaysRetry — 「一切错误都可重试」的分类器（供原本就全量重试的老点位保留语义）。
func AlwaysRetry(error) bool { return true }

// IsRetryable — 缺省分类：永久错误（参数/权限/不存在/已存在/取消）不重试，其余重试。
//
// 注意：这不是 agent.IsTransient（后者只认传输类关键词、其余一律不重试）；
// 需要旧口径的点位请显式传 Policy.Retryable。
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	if IsPermanent(err) {
		return false
	}
	for _, target := range []error{
		fs.ErrPermission, fs.ErrNotExist, fs.ErrExist, fs.ErrInvalid,
		os.ErrPermission, os.ErrNotExist, os.ErrExist, os.ErrInvalid,
		context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, target) {
			return false
		}
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range permanentKeywords {
		if strings.Contains(msg, kw) {
			return false
		}
	}
	return true
}

// Delay — 第 attempt 次失败后、发起第 attempt+1 次尝试前的退避。
//
// 指数：base·2^(attempt-1)，封顶 cap；再乘抖动 [0.75,1.0] ⇒ 同参数两次调用值不同，
// 且（未触顶时）下一次的取值下界 0.75·2·exp_n > exp_n ≥ 上一次的上界 ⇒ 严格递增。
func Delay(base, cap time.Duration, attempt int) time.Duration {
	if base <= 0 {
		base = DefaultBase
	}
	if cap <= 0 {
		cap = DefaultCap
	}
	if attempt < 1 {
		attempt = 1
	}
	d := float64(base) * math.Pow(2, float64(attempt-1))
	if d > float64(cap) {
		d = float64(cap)
	}
	d *= 0.75 + 0.25*rand.Float64()
	if d < float64(MinDelay) {
		d = float64(MinDelay)
	}
	return time.Duration(d)
}

// sleepFn — 可注入（测试不真等；其它包看不到）。
var sleepFn = func(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Do — 缺省策略（Op 进日志）跑一次可重试操作。
func Do(op string, fn func() error) error {
	return DoContext(context.Background(), Policy{Op: op}, fn)
}

// DoWith — 显式策略（等价 DoContext(context.Background(), p, fn)）。
func DoWith(p Policy, fn func() error) error {
	return DoContext(context.Background(), p, fn)
}

// DoContext — 带 ctx 的有界重试。返回最后一次失败（耗尽 / 分类器判不可重试 / ctx 取消）。
//
// 语义（逐条对应验收）：
//  1. 首次必跑，不管分类器怎么判；
//  2. MaxAttempts 次都失败 ⇒ 打「重试耗尽」一行并返回最后一次错误（恰好 MaxAttempts 次调用）；
//  3. 分类器判不可重试 ⇒ 立刻停（1 次调用），打「不重试」一行；
//  4. MaxAttempts==1（ZERG_RETRY_MAX=0）⇒ 零重试，只打「耗尽（1/1）」；
//  5. 退避期间 ctx 到期 ⇒ 不再发起下一次，返回最后一次错误（✗ 不把 ctx 取消当重试理由）。
func DoContext(ctx context.Context, p Policy, fn func() error) error {
	if fn == nil {
		return Permanent(errors.New("retry: nil 操作"))
	}
	op := strings.TrimSpace(p.Op)
	if op == "" {
		op = "操作"
	}
	max := p.Max
	if max <= 0 {
		max = MaxAttempts()
	}
	if max > HardMaxAttempts {
		max = HardMaxAttempts
	}
	if max < 1 {
		max = 1
	}
	base, capd := p.Base, p.Cap
	if base <= 0 {
		base = BaseBackoff()
	}
	if capd <= 0 {
		capd = DefaultCap
	}
	classify := p.Retryable
	if classify == nil {
		classify = IsRetryable
	}

	attempt := p.Attempted
	if attempt < 0 {
		attempt = 0
	}

	var lastErr error
	for {
		attempt++
		if err := ctx.Err(); err != nil && lastErr != nil {
			// 调用方已取消：不再发请求，如实返回最后一次真实失败。
			log.Printf("⛔ 不重试 %s 因 操作已取消：%v ⇒ 放弃", op, err)
			return lastErr
		}
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err

		if attempt >= max {
			log.Printf("❌ 重试耗尽 %s（%d/%d）⇒ 放弃：%s", op, attempt, max, oneLine(err))
			return err
		}
		if !classify(err) {
			log.Printf("⛔ 不重试 %s 因 不可重试类错误：%s ⇒ 放弃", op, oneLine(err))
			return err
		}

		delay := Delay(base, capd, attempt)
		log.Printf("♻️ 重试 %d/%d %s 因 %s · 退避 %dms", attempt+1, max, op, oneLine(err), delay.Milliseconds())
		if p.OnRetry != nil {
			p.OnRetry(attempt+1, err, delay)
		}
		if !sleepFn(ctx, delay) {
			log.Printf("⛔ 不重试 %s 因 退避期间操作已取消 ⇒ 放弃", op)
			return lastErr
		}
	}
}

// oneLine — 日志必须「一次重试一行」：压掉换行并截断过长的原因。
func oneLine(err error) string {
	if err == nil {
		return ""
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	const limit = 240
	if len(s) > limit {
		s = s[:limit] + "…"
	}
	return s
}

// String — 便于日志/测试断言（例：retry.Policy{...}.String()）。
func (p Policy) String() string {
	return fmt.Sprintf("retry(op=%s max=%d attempted=%d base=%v cap=%v)", p.Op, p.Max, p.Attempted, p.Base, p.Cap)
}
