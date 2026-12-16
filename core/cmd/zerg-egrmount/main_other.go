//go:build !linux

package main

import (
	"fmt"
	"os"
)

// 非 Linux 无 EROFS 内核挂载面 ⇒ 明确拒执，不做假实现。
func main() {
	fmt.Fprintln(os.Stderr, "zerg-egrmount: 只有 Linux 支持 EROFS 直挂")
	os.Exit(1)
}
