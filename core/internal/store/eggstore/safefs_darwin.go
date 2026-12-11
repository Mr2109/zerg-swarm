//go:build darwin

package eggstore

import "golang.org/x/sys/unix"

// noFollowAny ★ 本包「不跟随」的**唯一判据开关**（判据面 · 在 safefs.go 的 `noFollowStep` 上生效）。
//
// ★ 故意是 **var**：负控把它置 0 时，逐分量走法退化成「跟随」，同一个写端点必须当场能把内容
// 写到链的另一头 —— 这是「判据真的在判」的唯一证明面。
//
// ★ #93 修：它的**作用面**从「整条绝对路径一次 `open(O_NOFOLLOW_ANY)`」收窄成「边界之下的逐分量
// `openat(O_NOFOLLOW)`」—— 因为整条绝对路径的走法会把 macOS 自己的 `/var -> private/var`
// 当攻击（库在 `t.TempDir()` 下时全拒）。取值仍用 `O_NOFOLLOW_ANY`（非 0 即可当闸门开），
// 语义见文件头「根边界」。
var noFollowAny = unix.O_NOFOLLOW_ANY
