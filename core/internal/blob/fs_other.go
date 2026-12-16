//go:build !darwin && !linux

package blob

import (
	"errors"
	"os"
)

// 非 darwin/linux 平台：本包的数据面**不假装可用**。硬链农场与 nlink 复核依赖 unix 语义，
// 在别的平台上「能编过但判据是假的」比编不过更坏。
var errPlatformUnsupported = errors.New("blob: 本平台没有硬链/nlink 语义 ⇒ 数据面不适用")

// openNoFollow —— 非 unix 平台**没有** O_NOFOLLOW 可用的等价面 ⇒ 不假装能防投毒。
// 返回这条错而不是退化成 os.Open：退化成跟随链接，等于把 CAS 的整个前提静默关掉。
func openNoFollow(string) (*os.File, error) { return nil, errPlatformUnsupported }

// isLinkErr — 本平台没有 O_NOFOLLOW 语义 ⇒ 不会有链接 errno（openNoFollow 已先拒）。
func isLinkErr(error) bool { return false }

func fsyncDir(string) error          { return errPlatformUnsupported }
func flockEx(*os.File) error         { return errPlatformUnsupported }
func funlock(*os.File) error         { return nil }
func devOf(string) (uint64, error)   { return 0, errPlatformUnsupported }
func nlinkOf(string) (uint64, error) { return 0, errPlatformUnsupported }
