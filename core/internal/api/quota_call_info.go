package api

import "context"

// quota_call_info.go —— 任务⇄配额计费的上下文载体。
//
// ⚠ 重建说明（2026-12-11）：本件原定义随主树一份**未提交**的改动丢失（父代整件搬
// 工作树版本时覆盖了它），现场只剩 `step_loop.go:101` 的调用点。此处按调用签名重建
// 「纯载体」：只把 taskID / machine / sessionID 放进 ctx，供将来计费面读；**不做任何
// 行为改变**（当前全仓没有读取方，故加不加它对现行为零影响）。
// 若原始实现还有额外语义（例如就地扣费），需按下版缺口补回。

type quotaCallInfoKey struct{}

// QuotaCallInfo 一次调用的归属三元组。
type QuotaCallInfo struct {
	TaskID    string
	Machine   string
	SessionID string
}

// WithQuotaCallInfo 把调用归属挂到 ctx 上（可空串；空串表示该维未知，不冒充）。
func WithQuotaCallInfo(ctx context.Context, taskID, machine, sessionID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, quotaCallInfoKey{}, QuotaCallInfo{
		TaskID:    taskID,
		Machine:   machine,
		SessionID: sessionID,
	})
}

// QuotaCallInfoFrom 取调用归属；没有就返回零值与 false（不伪造）。
func QuotaCallInfoFrom(ctx context.Context) (QuotaCallInfo, bool) {
	if ctx == nil {
		return QuotaCallInfo{}, false
	}
	v, ok := ctx.Value(quotaCallInfoKey{}).(QuotaCallInfo)
	return v, ok
}
