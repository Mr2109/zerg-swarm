package main

// chat_handoff.go —— 撞墙钟时的「接续文档」（机械抽取版 · 不依赖模型）。
//
// ★ 为什么要有它（2026-11-25 实测）：一个 lane 跑 20~40 分钟超时，续跑只能从检查点的
// `done_summary`（"已跑 20 轮 / 82 次工具调用"）接着走 —— 那只是计数，**没有一条可复跑的读数**，
// 于是续跑只能重读源码，把时间再烧一遍；更坏的情况是它把记忆当事实继续改。
//
// 本件只做**机械抽取**：从本轮真跑过的工具调用里，按四格落一份 markdown：
//
//	① 已完成   —— 每条带「工具 + 参数摘 + 回执摘」，可照抄复跑
//	② 触及件   —— 参数里出现过的文件路径（谁被改过/读过）
//	③ 下一步   —— **明写"未给"**：机械抽取判不了意图，不许编
//	④ 未验证   —— 回执里带失败标记的那些（rc≠0 / error / 未找到 …）
//
// ✗ 不写模型总结、✗ 不猜意图：宁可少一格，也不许把"看起来对"的话写进接续文档 ——
// 那份文档是续跑**当日唯一可信起点**，一句编的就等于污染整条链。

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	chatHandoffDirName = "chat-handoff"
	chatHandoffMaxShow = 12 // ① 最多列几条（太长反而没人读）
	chatHandoffMaxArg  = 160
	chatHandoffMaxRes  = 200
	chatHandoffKeep    = 40 // 内存里最多攒这么多（撞钟时只列最后 chatHandoffMaxShow 条）
	// chatHandoffPromptMax —— 续跑 prompt 里最多贴多少字（贴多了会把新 prompt 又撑大，反而害了续跑）。
	chatHandoffPromptMax = 4000
	// chatHandoffAskBudget —— 收口轮的独立预算：短、有界。它失败只丢 ⑤，机械文档照用。
	chatHandoffAskBudget = 90 * time.Second
)

// chatHandoffCall —— 一次真跑过的工具调用（从 turn.Tools 的完成档抽出来）。
type chatHandoffCall struct {
	Tool   string
	Args   string
	Result string
}

// chatHandoffDir —— `<状态目录>/chat-handoff/<会话>/`。
func chatHandoffDir(sid string) string {
	return filepath.Join(statepath.Dir(), chatHandoffDirName, sid)
}

// chatHandoffWrite —— 落一份接续文档，返回路径。文件名带时刻，多次超时各留一份（可回看演进）。
func chatHandoffWrite(sid string, calls []chatHandoffCall, cp *chatResumeCheckpoint) (string, error) {
	dir := chatHandoffDir(sid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, time.Now().Format("20060102-150405")+".md")
	body := chatHandoffMD(sid, calls, cp, time.Now())
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// chatHandoffMD —— 四格正文（纯函数：给定输入，输出逐字可复现）。
func chatHandoffMD(sid string, calls []chatHandoffCall, cp *chatResumeCheckpoint, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 接续文档 · %s\n\n", sid)
	fmt.Fprintf(&b, "生成时刻: %s ｜ 来源: **机械抽取**（模型未参与，所以只写跑过的东西）\n", now.Format("2006-01-02 15:04:05"))
	if cp != nil {
		fmt.Fprintf(&b, "本轮: 已跑 %d 轮 · 工具调用 %d 次 · 输出 %d 字 · 超时 %ds\n", cp.Rounds, cp.ToolCalls, cp.OutputChar, cp.TimeoutSec)
	}
	b.WriteString("\n")

	// ① 已完成（最近 N 条，时间序倒着取、再翻回正序：让"最后做的"在最下面）
	b.WriteString("## ① 已完成（每条可照抄复跑）\n\n")
	if len(calls) == 0 {
		b.WriteString("（本轮**没有**完成的工具调用 —— 说明时间都花在读/想上，下轮直接从「看哪几件」开始）\n")
	} else {
		start := 0
		if len(calls) > chatHandoffMaxShow {
			start = len(calls) - chatHandoffMaxShow
		}
		if start > 0 {
			fmt.Fprintf(&b, "（共 %d 次调用，这里只列最后 %d 次；更早的见 `zerg chat show %s`）\n\n", len(calls), chatHandoffMaxShow, sid)
		}
		for i := start; i < len(calls); i++ {
			c := calls[i]
			fmt.Fprintf(&b, "- `%s` %s\n  → %s\n", c.Tool, clipOneLine(c.Args, chatHandoffMaxArg), clipOneLine(chatHandoffCleanResult(c.Result), chatHandoffMaxRes))
		}
	}
	b.WriteString("\n")

	// ② 触及件
	b.WriteString("## ② 触及件\n\n")
	paths := chatHandoffPaths(calls)
	if len(paths) == 0 {
		b.WriteString("（参数里没识别到文件路径）\n")
	} else {
		for _, p := range paths {
			b.WriteString("- " + p + "\n")
		}
	}
	b.WriteString("\n")

	// ③ 下一步 —— 永远明写"未给"
	b.WriteString("## ③ 下一步第一刀\n\n")
	b.WriteString("**未给** —— 机械抽取判不了意图。续跑请看 ① 的读数自己定；✗ 不要把这里当结论（这里是空的，不是「没有下一步」）。\n\n")

	// ④ 未验证/可疑
	b.WriteString("## ④ 未验证 / 可疑（回执里带失败标记的）\n\n")
	bad := chatHandoffSuspects(calls)
	if len(bad) == 0 {
		b.WriteString("（无失败读数 —— 注意：这只说明工具没报错，**不等于结论都对**）\n")
	} else {
		for _, c := range bad {
			fmt.Fprintf(&b, "- `%s` %s\n  → %s\n", c.Tool, clipOneLine(c.Args, chatHandoffMaxArg), clipOneLine(chatHandoffCleanResult(c.Result), chatHandoffMaxRes))
		}
	}
	return b.String()
}

// chatHandoffSuspects —— 回执里带失败字样的调用（宁可多标，不许漏标）。
func chatHandoffSuspects(calls []chatHandoffCall) []chatHandoffCall {
	marks := []string{"rc=1", "rc=2", "rc=8", "error", "Error", "失败", "错误", "未找到", "no such", "FAIL", "拒绝", "panic"}
	out := make([]chatHandoffCall, 0, 4)
	seen := map[string]bool{}
	for _, c := range calls {
		if seen[c.Tool+"\x00"+c.Args] {
			continue
		}
		for _, m := range marks {
			if strings.Contains(c.Result, m) {
				out = append(out, c)
				seen[c.Tool+"\x00"+c.Args] = true
				break
			}
		}
		if len(out) >= chatHandoffMaxShow {
			break
		}
	}
	return out
}

// chatHandoffPathRE —— 参数里像"文件路径"的串（带扩展名或带目录分隔符）。
var chatHandoffPathRE = regexp.MustCompile(`(?:^|[\s"'=(])((?:[\w.\-]+/)+[\w.\-]+\.[A-Za-z0-9]{1,6}|[\w.\-]+\.[A-Za-z0-9]{1,6})`)

// chatHandoffPaths —— 去重保序的文件路径（最多 20 条）。
func chatHandoffPaths(calls []chatHandoffCall) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 8)
	for _, c := range calls {
		for _, m := range chatHandoffPathRE.FindAllStringSubmatch(c.Args, -1) {
			p := m[1]
			if len(p) < 3 || seen[p] {
				continue
			}
			// 去掉明显不是路径的（版本号 / 纯数字.数字）
			if regexp.MustCompile(`^\d+(\.\d+)+$`).MatchString(p) {
				continue
			}
			seen[p] = true
			out = append(out, p)
			if len(out) >= 20 {
				sort.Strings(out) // 排序只为稳定输出（不影响语义）
				return out
			}
		}
	}
	return out
}

// chatHandoffCleanResult —— 把工具回执里**跟内容无关的凭据前言**剥掉再截断。
//
// ★ 实测：`zerg` 族回执头三行是「[EXEC x-…] 以上结果的凭据… / [SIG] … / （共 N 字符——已截断）」，
// 直接 clip 会把接续文档写成全是凭据噪音、真正的内容一个字看不到 —— 那等于没写。
func chatHandoffCleanResult(s string) string {
	var keep []string
	for _, ln := range strings.Split(s, "\n") {
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "[EXEC "), strings.HasPrefix(t, "[SIG] "),
			strings.Contains(t, "以上结果的凭据"),
			strings.HasPrefix(t, "（共 ") && strings.Contains(t, "已截断）"),
			t == "--- stdout ---", t == "--- stderr ---":
			continue
		}
		if t != "" {
			keep = append(keep, t)
		}
		if len(keep) >= 3 {
			break
		}
	}
	if len(keep) == 0 {
		return "（仅凭据，无正文）"
	}
	return strings.Join(keep, " ⏎ ")
}

// clipOneLine —— 压成一行 + 截断（接续文档是可读件，不是 dump）。
func clipOneLine(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ⏎ ")
	s = strings.TrimSpace(s)
	if s == "" {
		return "（空）"
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// chatHandoffCollect —— 从 `turn.Tools` 的原始条目里抽「真跑过」的调用（只留最近 chatHandoffKeep 条）。
//
// ★ 2026-11-25 实测修正：`turn.Tools` 是**累计快照**（每轮都给全部），早先实现把快照再接到 prev 上
// ⇒ 同一条命令在文档里重复出现 N 次（实测 11 次调用被记成 40 次、同条列 4 遍）。现在**只按当前快照重算**，
// 并对相邻完全相同（工具+参数）的去重 —— 那是同一动作的重复记账，不是新进展。
//
// 口径与 `chatResumeToolStats` 同源：`status=start` 只是"要调了"，✗ 不能当已完成（否则每次调用记两次）。
func chatHandoffCollect(raw []string) []chatHandoffCall {
	var out []chatHandoffCall
	for _, s := range raw {
		var o jsonObj
		if json.Unmarshal([]byte(s), &o) != nil {
			continue
		}
		if cell(o["status"]) == "start" {
			continue
		}
		name := strings.TrimSpace(cell(o["name"]))
		if name == "" {
			continue
		}
		c := chatHandoffCall{
			Tool:   name,
			Args:   cell(o["args"]),
			Result: cell(o["result"]),
		}
		if n := len(out); n > 0 && out[n-1].Tool == c.Tool && out[n-1].Args == c.Args {
			continue // 相邻同一动作（同工具同参数）⇒ 只记一次
		}
		out = append(out, c)
	}
	if len(out) > chatHandoffKeep {
		out = out[len(out)-chatHandoffKeep:]
	}
	return out
}

// chatHandoffExcerpt —— 读接续文档并截到 max 字（✗ 不存在 ⇒ 空串：没有文档就当没这回事，不许编）。
func chatHandoffExcerpt(path string, max int) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "\n…（接续文档已截断，全文见 " + path + "）"
	}
	return s
}

// chatHandoffAskPrompt —— 收口轮的题面（纯函数：可测、逐字可复现）。
//
// 只要三行：NEXT（下一条可执行命令）/ RISK（最可能出错的一点）/ DONE（① 里是否已能证明做完）。
// ✗ 不要它复述 ①：复述没有信息量，还会把文档撑长。
func chatHandoffAskPrompt(task, docPath string) string {
	t := strings.TrimSpace(task)
	r := []rune(t)
	if len(r) > 300 {
		t = string(r[:300]) + "…"
	}
	if t == "" {
		t = "（原任务原文不可得）"
	}
	return "上一轮撞墙钟了。下面这份《接续文档》是机械抽取的（只含跑过的工具与读数）：\n" + docPath + "\n\n" +
		"原任务：" + t + "\n\n" +
		"只回四行，不要解释、不要复述文档：\n" +
		"NEXT: <续跑第一刀：一条可直接执行的命令>\n" +
		"RISK: <最可能出错的一点，一句话>\n" +
		"DONE: <若 ① 里的读数已足以证明任务完成，写 done；否则写 no>\n" +
		"WHY: <DONE=done 时的证据是哪一条读数；否则写 - >"
}

// chatHandoffAppendModel —— 把收口轮的回答追加成 ⑤ 节（失败不抛：机械文档本身已经可用）。
func chatHandoffAppendModel(docPath, answer string) error {
	f, err := os.OpenFile(docPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "\n## ⑤ 模型收口轮（无工具 · 机制禁写）\n\n%s\n", chatHandoffCleanAnswer(answer)); err != nil {
		return err
	}
	return nil
}

// chatHandoffAskRound —— 撞钟后补一轮「无工具」收口，把 ⑤ 追加进文档。
//
// ★ 机制：`chat ask --no-tools --read-only` —— 工具面在提示层就被撤掉（不是靠"请不要调用工具"），
//
//	所以这一轮**不可能**改盘上任何东西；它只负责回答 NEXT/RISK/DONE 三行。
//
// ★ 预算：独立短超时（90s）。它失败 ⇒ 只留机械文档，✗ 不许因此拖住续跑。
func chatHandoffAskRound(sid, task, docPath string, budget time.Duration) (string, error) {
	if strings.TrimSpace(docPath) == "" {
		return "", fmt.Errorf("没有接续文档路径")
	}
	// ★ 2026-11-26（25-06 连带）：**测试态不得发起收口轮**。
	//   本函数用 os.Args[0] 起子进程；在 `go test` 下 os.Args[0] 是测试二进制，
	//   带着 "chat ask ..." 参数再跑一次 ⇒ 递归执行整个测试包 ⇒ 门禁被拖死
	//   （实测 TestChatResumeTimeoutLandsCheckpoint 单跑 90s+ 才 timeout，门禁 600s 未完）。
	if strings.HasSuffix(os.Args[0], ".test") || flag.Lookup("test.v") != nil {
		return "", fmt.Errorf("测试态不发起收口轮（os.Args[0] 是测试二进制）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget+15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0],
		"chat", "ask", "--as", "收口轮", "--no-tools", "--read-only",
		"--timeout", fmt.Sprintf("%ds", int(budget.Seconds())),
		chatHandoffAskPrompt(task, docPath))
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	ans := strings.TrimSpace(string(out))
	if ans == "" {
		return "", fmt.Errorf("收口轮空回答")
	}
	return ans, nil
}

// chatHandoffCleanAnswer —— 剥掉 `chat ask` 的包装行（【交付判】/【结束原因】/内核统计），
// 只留模型自己的 NEXT/RISK/DONE/WHY —— 否则 ⑤ 读起来像系统日志而不是结论。
func chatHandoffCleanAnswer(s string) string {
	var keep []string
	for _, ln := range strings.Split(s, "\n") {
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "【交付判】"), strings.HasPrefix(t, "【结束原因】"),
			strings.HasPrefix(t, "（内核统计："):
			continue
		}
		keep = append(keep, ln)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
