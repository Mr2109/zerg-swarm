//go:build windows

// farm_windows.go —— 跨设备判定的 Windows 占位（本仓不在 Windows 上跑茧）。

package cocoon

// isCrossDevice —— Windows 无 EXDEV 语义；硬链失败一律按「其它失败」记账。
func isCrossDevice(error) bool { return false }
