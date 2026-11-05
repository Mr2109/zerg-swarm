//go:build !windows

// farm_dev.go —— 跨设备判定的平台侧（硬链 EXDEV）。

package cocoon

import (
	"errors"
	"syscall"
)

// isCrossDevice —— 硬链失败是否因为源与目标不同设备（EXDEV）。
//
// ★ 判定必须按**错误本身**判、不按「先比 st_dev 再决定要不要链」判：预判与落链之间
// 卷可能被换掉（blob 侧建视图踩过同型），真链一次再兜底才是唯一可靠的。
func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
