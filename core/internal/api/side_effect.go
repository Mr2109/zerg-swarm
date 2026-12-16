package api

import "fmt"

// SideEffectFromKind 按任务 kind 推导 SideEffect 布尔值。
// 闭集：do⇒true、check/done⇒false；其它 kind 报 error（不静默默认 false）。
// 零值（Kind==""）兼容旧版行为：视同 do⇒true（旧任务默认落"实现"）。
func SideEffectFromKind(kind string) (bool, error) {
	switch kind {
	case "do", "":
		return true, nil
	case "check", "done":
		return false, nil
	default:
		return false, fmt.Errorf("side_effect: unknown kind %q (closed set: do, check, done)", kind)
	}
}

