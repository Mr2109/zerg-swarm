package main

import (
	"fmt"
	"io"
)

// atlas 族实现（B1 · T2 骨架）：T4/T5 填真实现前，两条命令都只报「尚未实现」并退 2。
// ★ 签名照 main.go:864 的 run 字段：func(*invocation, io.Writer, io.Writer) int。
func cmdAtlasMap(inv *invocation, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "zerg atlas map：尚未实现（T4 落地）")
	return 2
}

func cmdAtlasShow(inv *invocation, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "zerg atlas show：尚未实现（T5 落地）")
	return 2
}
