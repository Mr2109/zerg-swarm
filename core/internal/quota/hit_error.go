package quota

// HitError —— 撞线错误：从 Infer 层往上抛，让 loopcore 的终局分类认领成 quota_exceeded。
//
// ★ 为什么不在这里直接结账：额度是「一次模型调用」的闸，撞线的语义是
//
//	「这一轮没跑」，终局由上层（chatExitToTaskStatus）决定 —— 队列任务落
//	waiting_retry（等下一窗口），不是打死。
type HitError struct {
	Cause string // limit_exceeded / no_config / ...
	Log   string // 撞线日志行（原样带上去，观测面不丢证据）
}

func (e *HitError) Error() string { return "quota_exceeded: " + e.Cause }

// ExitKind —— 供 loopcore 的通用终局认领（接口嗅探，不产生包依赖）。
func (e *HitError) ExitKind() string { return "quota_exceeded" }
