package main

// code_show_outline.go —— `zerg code show <文件> --outline`：只出骨架（地图），不出正文。
//
// 病（2026-11-28 夜四路对话零写盘实录 · 设计稿 v0.3）：
//
//	改一个 86 KB 的 Go 文件，模型第一步就得读它。全文进上下文会撑爆工具预算；
//	系统退而把回执截成前 1500 字符 —— 模型**看不到自己读过什么**，patch 的 old 对不上，
//	rc=2，反复重试，轮数耗尽，零写盘。四路里有三路死在这，第四路（路3）自述原话：
//	「This is exactly the bug — reading run.go repeatedly clipped at 1500 chars each time,
//	 so I can never see the full file.」
//
// 本件的口径（设计稿 v0.3 §4.2 / §4.3）：
//
//   - 只读，不写盘，不改任何状态
//   - 输出「符号名 + 行号 + 签名」，行号**直接可接续** `code show <件>:<行>` 取正文
//   - **必须自报不全**：正则抽骨架必然漏符号 ⇒ 末尾恒印
//     「共 N 个符号 · M 行未归类」+「样本：正则需要，可能不全」，堵住
//     「模型把可见的几十个当成文件全部」的错觉
//   - 按**符号数**截断（不是按行数）：5,400 行的文件可能只有 30 个函数
//   - `--json` 给结构化输出
//
// 行号铁律（设计稿 §4.6 的 P0 前提）：骨架从**源文件原样字节**抽，`skeleton.Extract`
// 不做任何「标准化后重新编号」的动作 ⇒ 抽出的行号就是 `code show <件>:<行>` 认的行号。
// 已用真文件三证：manager.go 的 doStart=424 / State=778 / CurrentModel=815，sed 与
// code show 两条独立路径全部对上。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/skeleton"
)

// codeShowOutlineRun —— `--outline` 的执行体。
func codeShowOutlineRun(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "missing_target", "缺 <文件>")
		fmt.Fprintf(stderr, "%s: `--outline` 要配一个文件：zerg code show <文件> --outline ⇒ 退码 2\n", progName)
		return exitUsage
	}
	path := strings.TrimSpace(inv.args[0])
	if strings.Contains(path, ":") {
		inv.setErr("usage", "outline_with_line_target", "--outline 只配纯件名")
		fmt.Fprintf(stderr, "%s: `--outline` 只配**纯件名**（别给 件:行）：%q ⇒ 退码 2\n", progName, path)
		return exitUsage
	}

	// ★ 必须读**源文件原样字节**：任何预处理都会让行号偏移（设计稿 §4.6 P0）
	content, err := os.ReadFile(path)
	if err != nil {
		inv.setErr("failed", "read_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到 %s：%v ⇒ 退码 1\n", progName, path, err)
		return exitFail
	}

	o := skeleton.Extract(path, content)

	if inv.hasFlag("--json") || inv.flagVal("--json") != "" {
		payload := map[string]any{
			"schema":        "zerg/v1",
			"kind":          "Outline",
			"file":          path,
			"language":      o.Language,
			"total_lines":   o.TotalLines,
			"total_symbols": o.TotalSymbols,
			"unclassified":  o.Unclassified,
			"truncated":     o.Truncated,
			"truncated_at":  o.TruncatedAt,
			"symbols":       o.Symbols,
			// 自报不全：调用方/模型必须看到这一项
			"note": "正则抽取，可能不全；行号可直接用于 code show <件>:<行>",
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(payload); err != nil {
			fmt.Fprintf(stderr, "%s: 写 json 失败：%v ⇒ 退码 1\n", progName, err)
			return exitFail
		}
		return exitOK
	}

	if o.Language == "unknown" {
		fmt.Fprintf(stdout, "%s · 共 %d 行\n", filepath.Base(path), o.TotalLines)
		fmt.Fprintf(stdout, "（本类型无骨架：只认 go/rust/python/ts/markdown/yaml/toml/shell 的扩展名）\n")
		fmt.Fprintf(stdout, "取正文：zerg code show %s --offset 1 --limit 40\n", path)
		return exitOK
	}

	// 头：文件名 + 体量 + 截断状态
	if o.Truncated {
		fmt.Fprintf(stdout, "%s · 共 %d 行 · **样本：仅列前 %d 个符号，共 %d 个**\n",
			filepath.Base(path), o.TotalLines, o.TruncatedAt, o.TotalSymbols)
	} else {
		fmt.Fprintf(stdout, "%s · 共 %d 行 · %d 个符号\n", filepath.Base(path), o.TotalLines, o.TotalSymbols)
	}

	// 骨架主体：行号右对齐，便于肉眼扫
	width := len(fmt.Sprintf("%d", o.TotalLines))
	for _, s := range o.Symbols {
		sig := s.Signature
		if sig == "" {
			sig = s.Name
		}
		fmt.Fprintf(stdout, "  %*d  %s\n", width, s.Line, sig)
	}

	// ★ 自报不全（设计稿 §4.3 第 2 条）：这两行不是装饰，是防「骨架=领土错觉」
	fmt.Fprintf(stdout, "\n共 %d 个符号 · %d 行未归类（函数体/注释/空行）· 正则抽取，可能不全\n",
		o.TotalSymbols, o.Unclassified)
	// ★ 2026-11-29（Mr2109 采纳审阅意见）：**警告「骨架不是原文」**。
	//   病：上面的签名是**拼接后的一行、已去掉函数体的 `{`**（见 skeleton.joinSignature），
	//   模型若照它写 patch 的 old，必然因「少 `{` / 跨行结构不同」而 rc=2 ——
	//   那正是 2026-11-28 夜四路对话零写盘的症状。把地图当成领土，就会在领土上踩空。
	if len(o.Symbols) > 0 {
		fmt.Fprintf(stdout, "⚠ 上面的签名是拼接后的一行、已去掉函数体 `{`，**不是原文**。\n")
		fmt.Fprintf(stdout, "  改代码前必须按行号取正文；别拿骨架签名当 patch 的 old（会 rc=2）。\n")
	}
	fmt.Fprintf(stdout, "取正文：zerg code show %s:<行> --ctx 15\n", path)
	fmt.Fprintf(stdout, "找符号：zerg code show %s --symbol <名>\n", path)
	return exitOK
}
