package loopcore

// receipt_skeleton.go —— 大只读回执换「骨架清单」（设计稿 v0.3 §8 步 3 · 清单透传）。
//
// 病（2026-11-28 夜四路对话零写盘 · 2026-11-29 一条路 85 轮零写盘）：
//
//	模型读一个 86 KB 的 Go 文件，全文进上下文 ⇒ 上下文被占满 ⇒ 推理空间被挤掉 ⇒
//	只剩思辨自语 / 干脆什么都不写。**预算分池解决了「被截断失忆」，但解决不了「被挤死」。**
//
// 治：只读大回执换成「地图」—— 骨架（符号名 + 行号 + 签名）+ 取件命令。
// 模型按行号取它真正需要的那 30 行（`code show <件>:<行> --ctx 15`）。
//
// ★ 为什么不落盘（比设计稿 §4.2 更省）：
//
//	读的是**仓内文件**，路径本来就知道（`args["path"]`）⇒ 原文一直在盘上，不需要再存一份。
//	设计稿原写「全文落盘 + 给句柄」，但既然文件没被改动，原地取即可 —— 少一个机制、少一处 GC。
//
// ★ 行号铁律（设计稿 §4.6 P0）：骨架**必须从源文件本体抽**，不能用收到的 `content`。
//	理由（已查实）：`read` 的缺省参数是 `offset=1, limit=500`（internal/agent/exec.go:196 起），
//	⇒ `content` 通常是**切片**，拿它抽骨架算出来的行号会整体偏移，取件口全部错位。
//
// ★ 只在「整件读」时才换：带 `offset` / `limit` 的调用是模型**主动**要看某一段，
//	把它换成骨架等于驳回它的明确请求。

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/budget"
	"github.com/Mr2109/zerg-swarm/core/internal/skeleton"
)

// receiptHeadLines —— 清单里附带的原文件前若干行（给模型看 package / import / 文件头注释）。
//
// 为什么还留一点原文：骨架只有签名，看不到 import 与常量值。留 40 行成本极低（约 1.5 KB），
// 但能省掉一次「为了看 import 再取一次」的往返。
const receiptHeadLines = 40

// maybeSkeletonizeReceipt —— 大只读回执 ⇒ 骨架清单（纯函数，除「读源文件」外无副作用）。
//
// 返回 (新内容, true) 表示已替换；(原内容, false) 表示不动。
//
// 判据（全部满足才换）：
//  1. 工具是「读一个文件」的只读工具（`read` / `read_file`）
//  2. 回执长度 > budget.TierSkeletonChars（8000，唯一真源）
//  3. 调用**没带** `offset` / `limit`（带了说明模型就要那一段，别驳回）
//  4. 路径能解析到盘上一个**可读的普通文件**
//  5. 抽得出骨架（至少 1 个符号；抽不出说明不是源码件，保持原样）
func maybeSkeletonizeReceipt(root, toolName string, args map[string]any, content string) (string, bool) {
	raw, whole := receiptWholeFileTarget(toolName, args)
	if !whole {
		return content, false
	}
	if len([]rune(content)) <= budget.TierSkeletonChars {
		return content, false
	}

	// ④ 解析路径：仓内相对路径与绝对路径都试（读工具可能拿到任一种）
	abs := raw
	if !filepath.IsAbs(abs) {
		if root == "" {
			// root 没传 ⇒ 退回进程工作目录（对话的 cwd 通常就是仓根）。
			// ★ 拿不到就**保持原样**，绝不在猜错的根下抽一份行号错位的骨架。
			wd, err := os.Getwd()
			if err != nil {
				return content, false
			}
			root = wd
		}
		abs = filepath.Join(root, raw)
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return content, false
	}

	// ★ 行号铁律：从**源文件本体**抽，不用 content（content 可能是 500 行切片）
	full, err := os.ReadFile(abs)
	if err != nil {
		return content, false
	}
	o := skeleton.Extract(raw, full)
	if len(o.Symbols) == 0 {
		// ⑤ 抽不出骨架 ⇒ 不是源码件，保持原样（绝不给出空地图）
		return content, false
	}

	return renderReceiptManifest(raw, content, full, o), true
}

// receiptWholeFileTarget —— 「这次调用是不是**整件读**一个文件」，是则返回件路径。
//
// ★ 2026-11-29 补（本次事故的真凶）：原来只认 `read` / `read_file`，**漏了 `zerg code show <件>`**。
// 而写码类对话几乎都用 `code show` 读大件（89 KB 的 run.go、531 KB 的 family_gap.go）⇒
//
//	· 这种回执**不过骨架**，整件进上下文，
//	· 一条就把 `turnToolBudgetChars = 40000` 打满（run.go:1549），
//	· 之后**每一条**回执都被 `turnToolHardClipChars = 1500` 截断（run.go:1550）⇒
//	· 模型永远看不到「我要改的那段」，于是再读、换窗口、再被截 —— 40 轮零写盘。
//
// 实测：2026-11-29 10:08 三路写码对话，10 分钟内 24/41/41 轮，**全部零写盘**。
//
// 判「整件」的规矩（两类工具分开判）：
//   - `read` / `read_file`：带 offset/limit/start/end 就是切片读 ⇒ 不整件
//   - `zerg code show`：目标写成 `件:行` / `件:起-止` ⇒ 不整件；
//     带 --ctx/--symbol/--outline/--match/--batch/--json ⇒ 不整件（模型要的是别的形态）
func receiptWholeFileTarget(toolName string, args map[string]any) (string, bool) {
	if args == nil {
		return "", false
	}
	if toolName == "read" || toolName == "read_file" {
		for _, k := range []string{"offset", "limit", "start", "end"} {
			if _, ok := args[k]; ok {
				return "", false
			}
		}
		s, _ := args["path"].(string)
		s = strings.TrimSpace(s)
		return s, s != ""
	}
	if toolName != "zerg" {
		return "", false
	}
	cmd, _ := args["command"].(string)
	if strings.TrimSpace(cmd) != "code show" {
		return "", false
	}
	// 显式件名（`--file <件>`）优先；否则取 argv 里第一枚非旗标
	if s, ok := args["file"].(string); ok && strings.TrimSpace(s) != "" {
		t := strings.TrimSpace(s)
		if i := strings.IndexByte(t, ':'); i > 1 {
			return "", false
		}
		return t, true
	}
	var argv []string
	switch v := args["argv"].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				argv = append(argv, s)
			}
		}
	case []string:
		argv = v
	}
	target := ""
	for _, a := range argv {
		if strings.HasPrefix(a, "-") {
			switch a {
			case "--ctx", "--symbol", "--outline", "--match", "--batch", "--json", "--pat", "--grep":
				return "", false // 模型要的是片段/符号/别的格式 ⇒ 不换骨架
			}
			continue
		}
		if target == "" {
			target = a
		}
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return "", false
	}
	// `件:行` / `件:起-止` ⇒ 已经在取片段了
	if i := strings.IndexByte(target, ':'); i > 1 {
		return "", false
	}
	return target, true
}

// renderReceiptManifest —— 把骨架渲染成给模型看的那段文字。
func renderReceiptManifest(path, original string, full []byte, o skeleton.Outline) string {
	var b strings.Builder

	b.WriteString("【回执已换骨架】")
	b.WriteString(path)
	b.WriteString(" · ")
	b.WriteString(itoa(o.TotalLines))
	b.WriteString(" 行 · 原文 ")
	b.WriteString(itoa(len([]rune(original))))
	b.WriteString(" 字符未进上下文（**文件还在盘上，没丢**）\n")

	if o.Truncated {
		b.WriteString("  骨架是**样本**：仅列前 ")
		b.WriteString(itoa(o.TruncatedAt))
		b.WriteString(" 个符号，共 ")
		b.WriteString(itoa(o.TotalSymbols))
	} else {
		b.WriteString("  骨架：")
		b.WriteString(itoa(o.TotalSymbols))
	}
	b.WriteString(" 个符号 · ")
	b.WriteString(itoa(o.Unclassified))
	b.WriteString(" 行未归类 · 正则抽取，可能不全\n")
	b.WriteString("\n")

	width := len(itoa(o.TotalLines))
	for _, s := range o.Symbols {
		sig := s.Signature
		if sig == "" {
			sig = s.Name
		}
		b.WriteString("  ")
		for i := len(itoa(s.Line)); i < width; i++ {
			b.WriteString(" ")
		}
		b.WriteString(itoa(s.Line))
		b.WriteString("  ")
		b.WriteString(sig)
		b.WriteString("\n")
	}

	b.WriteString("\n")
	if len(o.Symbols) > 0 {
		b.WriteString("⚠ 上面是**拼接后的一行签名、已去掉函数体 `{`**，不是原文；别拿它当 patch 的 old。\n")
	}
	// ★ 2026-11-29（设计稿 v1.0 §2.3 支柱③ 第 3 条 · 岔路口指路）：
	//   这一刻正是模型已经走错（整件读）的时刻 —— 是唯一能把「新工具」和「改函数」这个意图
	//   绑定起来的窗口（实测：14 路写码对话全部扑向 read_file / code show，从不主动试新工具）。
	//   所以这一行必须出现在这里，而不是写在系统提示里。
	b.WriteString("要改某个函数：zerg code context --symbol <名> —— 一次给函数全文 + 调用点 + 类型定义，比翻文件少 3 轮\n")
	b.WriteString("取正文：zerg code show ")
	b.WriteString(path)
	b.WriteString(":<行> --ctx 15\n")
	b.WriteString("找符号：zerg code show ")
	b.WriteString(path)
	b.WriteString(" --symbol <名>\n")
	b.WriteString("\n── 原文前 ")
	b.WriteString(itoa(receiptHeadLines))
	b.WriteString(" 行（看 package / import / 文件头）──\n")
	b.WriteString(headOf(full, receiptHeadLines))
	return b.String()
}

// headOf —— 取前 n 行（不读全件的便宜做法已在调用方完成；这里只切）。
func headOf(full []byte, n int) string {
	s := string(full)
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
