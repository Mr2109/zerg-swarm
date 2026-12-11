//go:build unix && !darwin && !linux

package eggstore

import "golang.org/x/sys/unix"

// noFollowAny 其余 unix（FreeBSD/…）：有 `O_NOFOLLOW`、无 `O_NOFOLLOW_ANY`
// ⇒ 与 Linux 同一份逐分量走法（`safefs.go` 的 `nofollowOpen`），判据开关同在这一个符号上。
var noFollowAny = unix.O_NOFOLLOW
