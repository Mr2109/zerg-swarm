package loopcore

// file_spin.go —— 「按文件」的读计数与打转提示（拆墙之后补的门）。
//
// 病（2026-11-29 · 预算分池之后新开的口子）：
//
//	原防打转靠 `seenCalls[callKey]`，键是 `工具名 + "|" + 完整参数 JSON`（run.go:903）⇒
//	**换个参数就不算重复**：
//
//	    code show x.go:795 --ctx 15
//	    code show x.go:795 --ctx 16      ← callKey 不同 ⇒ 不触发
//	    code show x.go:790 --ctx 20      ← 又不触发
//
//	只读工具不再记入预算（只读幂等、记账只会饿死「采集」那一步）之后，这种「慢性消耗」
//	既没有字数墙挡、也没有门拦 ⇒ 可能无限读、轮数烧光。
//	实测：2026-11-29 有一条对话路跑了 **85 轮零写盘、撞预算 0 次** —— 墙没了，也没门。
//
// 治：按**文件路径**计数（不论参数、不论行号窗口），同一文件第 3 次起提示一次。
// ★ 只提示、不阻断、不改结果内容 —— 与 `seenCalls` 那条同性质（那条还带 sha256 指纹，
//   比字数更准；两条并存，各管各的：seenCalls 管「一模一样的调用」，本件管「同一文件」）。
//
// ★ 只对**只读**工具计数：写类工具反复改同一个文件是正常的（改-验-再改），
//   把它也计数会天天误报。

import (
	"fmt"
	"strings"
)

// fileSpinN —— 同一文件第几次起提示。
//
// 取 3 的理由：第 2 次太容易误伤（一次读签名 + 一次读实现是正常的两步）；
// 第 3 次仍没动手，多半是在同一个地方打转。
const fileSpinN = 3

// readPathTools —— 「一次调用对应**一个文件**」的只读工具。
//
// 为什么要有这张表：直接扫 args 里所有字符串值会把 `--grep CurrentModel` 里的符号名、
// `--ctx 15` 里的数字都当成路径 ⇒ 计数全乱。只认**明确的路径参数**。
var readPathTools = map[string]bool{
	"read":      true, // internal/agent/exec.go:1841 用的就是 args["path"]
	"read_file": true, // Hermes 侧同名工具
}

// noteFileRead —— 记一次读，返回（文件路径, 累计次数, 本次是否该提示）。
//
// 纯函数（不读全局状态、不写盘）：调用方传自己的 counts map 进来。
// 返回 path 为空 ⇒ 本次调用不属「按文件读」（没计数）。
func noteFileRead(counts map[string]int, toolName string, args map[string]any) (string, int, bool) {
	p := extractReadPath(toolName, args)
	if p == "" {
		return "", 0, false
	}
	counts[p]++
	n := counts[p]
	return p, n, n == fileSpinN
}

// extractReadPath —— 从一次调用里取「被读的那个文件」（取不到 ⇒ 空串）。
//
// 覆盖两种形态：
//   - 独立读工具（`read` / `read_file`）：args["path"]
//   - `zerg` 的只读子命令（`code show` / `code find`）：args["command"] + args["argv"] 里的件路径
//
// `zerg` 那一支要剥掉「件:行」的冒号尾（`x.go:795` ⇒ `x.go`），否则同一个文件的不同行
// 会被当成不同文件 —— 那正是本件要治的「换参数就绕过」。
func extractReadPath(toolName string, args map[string]any) string {
	if args == nil {
		return ""
	}
	if readPathTools[toolName] {
		if s, ok := args["path"].(string); ok {
			return cleanReadPath(s)
		}
		return ""
	}
	if toolName != "zerg" {
		return ""
	}
	cmd, _ := args["command"].(string)
	cmd = strings.TrimSpace(cmd)
	if cmd != "code show" && cmd != "code find" {
		return ""
	}
	// 优先显式件名参数（`--file <件>`），否则取第一枚非旗标 argv
	if s, ok := args["file"].(string); ok && s != "" {
		return cleanReadPath(s)
	}
	switch argv := args["argv"].(type) {
	case []any:
		for _, v := range argv {
			if s, ok := v.(string); ok && s != "" && !strings.HasPrefix(s, "-") {
				if p := cleanReadPath(s); p != "" {
					return p
				}
			}
		}
	case []string:
		for _, s := range argv {
			if s != "" && !strings.HasPrefix(s, "-") {
				if p := cleanReadPath(s); p != "" {
					return p
				}
			}
		}
	}
	return ""
}

// cleanReadPath —— 把 `x.go:795` / `x.go:795-830` / `a.go:1,b.go:2` 收成文件路径。
//
// 只取第一段（多目标取首件；多文件交叉读由调用方各自计数，这里不合并）。
func cleanReadPath(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "-") {
		return ""
	}
	// 多目标（`--batch` 的逗号形态）：取第一个
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = s[:i]
	}
	// `件:行` 或 `件:起-止`：剥冒号尾
	if i := strings.IndexByte(s, ':'); i >= 0 {
		head := s[:i]
		// 单字母头视为盘符（`C:...`）不剥；本仓全是 POSIX 路径
		if len(head) > 1 {
			s = head
		}
	}
	return strings.TrimSpace(s)
}

// fileSpinWarn —— 打转提示文案（一次，不刷屏）。
//
// 措辞要求（写死在测试里）：必须说清「换了参数也算」，否则模型会以为换个 --ctx 就绕开了。
func fileSpinWarn(path string, n int) string {
	return fmt.Sprintf(
		"【提示】本轮第 %d 次读同一个文件 `%s`（**换了行号/窗口也算**）。\n"+
			"  这不是收工：读到这里仍没动手，多半是在同一个地方打转 —— 要么现在就按已读到的内容动手，\n"+
			"  要么明说「未取证」收口；✗ 别再为换个 --ctx / --limit 再读一遍。",
		n, path)
}
