package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// d3StdinIsTTY —— stdin 是不是终端（无第三方依赖：字符设备即终端）。
// 做成变量是为了单测能注入两态，不必真开 pty。
var d3StdinIsTTY = func() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// d3InteractiveConfirm —— D3 档缺 `--confirm` 时的**统一处置**（P0-9 挂起-回签）。
//
// 口径（Mr2109 2026-11-21 定）：
//   - **stdin 是终端** ⇒ 一行交互确认（y/yes 放行；其它任意输入 ⇒ 取消，退码仍按调用方）；
//   - **非终端**（脚本/管道/对话工具里跑）⇒ **明确拒绝**，并点名该给的确切值 —— 绝不默认放行。
//
// 为什么要这一层：以前缺 `--confirm` 只有一句「⇒ 不执行」，人和模型都只能猜是不是路径/权限问题；
// 现在给出**可执行的下一步**（要么输入 y，要么照抄那个值）。
func d3InteractiveConfirm(prog, want string, in io.Reader, tty bool, stderr io.Writer) bool {
	if !tty {
		fmt.Fprintf(stderr, "%s: 本动作是 D3 档 —— 缺 --confirm=%s 且**非交互环境**（stdin 不是终端）⇒ 明确拒绝，不执行\n", prog, want)
		fmt.Fprintf(stderr, "%s: 要执行请显式给：--confirm=%s --yes\n", prog, want)
		return false
	}
	fmt.Fprintf(stderr, "%s: 本动作是 D3 档 —— 需要确认：--confirm=%s\n%s: 输入 y 继续（其它任意输入取消）：", prog, want, prog)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		fmt.Fprintf(stderr, "%s: 读不到确认输入 ⇒ 取消\n", prog)
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "是", "确认":
		fmt.Fprintf(stderr, "%s: 已确认（交互）\n", prog)
		return true
	}
	fmt.Fprintf(stderr, "%s: 未确认 ⇒ 取消\n", prog)
	return false
}
