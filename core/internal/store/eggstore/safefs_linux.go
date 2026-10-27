//go:build linux

package eggstore

import "golang.org/x/sys/unix"

// noFollowAny Linux 无 `O_NOFOLLOW_ANY`：不跟随全靠逐分量 `openat(O_NOFOLLOW)`。
// ★ 与 macOS 的差别只在这一个符号的取值，走法本身是同一份（`safefs.go` 的 `nofollowOpen`）；
// 负控把它置 0 ⇒ 逐分量走法退化成「跟随」⇒ 当场写穿。
var noFollowAny = unix.O_NOFOLLOW
