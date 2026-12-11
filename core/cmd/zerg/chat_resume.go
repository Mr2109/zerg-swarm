// chat_resume.go —— `zerg chat send --resume` 的检查点面（单轮撞墙钟后**接着跑**）。
//
// ★ 病灶（本段反复发生）：`zerg chat send --session <id> --timeout 600` 撞**单轮墙钟**
// ⇒ 派发层 `wallclock.go` 直接退 `11`，进程被杀时这一轮的进展**只落库**，人只能换新题重开
// —— 已经跑过的工具调用 / 已经产出的半截稿全白费。
//
// ★ 本件的三件事（✗ 一件不多）：
//
//	① **到点落检查点**：`<状态目录>/chat-resume/<会话id>.json`（任务原文 ＋ 已跑轮数 /
//	   工具调用数 / 工具名 / 已产出正文字数 ＋ 正文尾段 ＋ 超时时刻 ＋ 超时秒数）；
//	② **`--resume` 读回它**，翻成一段「接着做，别重头」的前导（`chatResumePreamble`）；
//	③ **正常结束清掉它**（`chatResumeClear`）—— 正常结束的会话不留残件。
//
// ★ 三条不动（逐条都是硬约束）：
//
//	· **不给 `--resume` ⇒ 行为与今天逐字节相同**：`chatResumeObserve` 在不给旗标时是空操作
//	  （`chatResumeLive == nil`），不写盘、不注入、不多打一个字；
//	· **✗ 不碰 240 秒单轮硬限**（那只加续跑入口，松弛上界不在本件）；
//	· **✗ 不碰 `chat_rotate.go`**（换血与会话续跑是两件事）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	// chatResumeDirName —— 检查点的**目录**（状态目录下 · `statepath.File` 是唯一真源）。
	chatResumeDirName = "chat-resume"
	// chatResumeSchema —— 检查点件的 schema（换代时读侧按它判可读性）。
	chatResumeSchema = 1
	// chatResumeTailRunes —— 存多长的正文尾段（够模型认出「上次写到哪」即可 · ✗ 存全稿）。
	chatResumeTailRunes = 600
	// chatResumeToolsMax —— 检查点里最多留几个工具名（再多就只记条数）。
	chatResumeToolsMax = 12
)

// chatResumeCheckpoint —— 一份检查点（JSON 落 `<状态目录>/chat-resume/<会话id>.json`）。
//
// ★ 字段就是验收格①点名的那些：任务原文（prompt）· 已完成事实（done_summary ＋ rounds/tool_calls/
// tools/output_chars/output_tail）· 已跑过的工具调用数（tool_calls）· 超时时刻（timed_out_at）。
type chatResumeCheckpoint struct {
	Schema      int      `json:"schema"`
	SessionID   string   `json:"session_id"`
	Prompt      string   `json:"prompt"`
	Rounds      int      `json:"rounds"`
	ToolCalls   int      `json:"tool_calls"`
	Tools       []string `json:"tools"`
	OutputChar  int      `json:"output_chars"`
	OutputTail  string   `json:"output_tail"`
	DoneSummary string   `json:"done_summary"`
	TodoSummary string   `json:"todo_summary"`
	TimeoutSec  int      `json:"timeout_sec"`
	TimedOutAt  string   `json:"timed_out_at"`
	ResumeCmd   string   `json:"resume_cmd"`
	// ★ 2026-11-25：撞墙钟时机械抽取的接续文档路径（`chat_handoff.go`）。
	HandoffPath string `json:"handoff_path,omitempty"`
	// HandoffCalls —— 本轮真跑过的工具调用（只在内存里攒，不落检查点；落盘的是它抽出来的 md）。
	HandoffCalls []chatHandoffCall `json:"-"`
}

// chatResumeMu / chatResumeLive —— 本趟正在跑的那一轮（nil = 不在跑 ⇒ 观察/落盘都是空操作）。
//
// ★ 为什么用全局而不是挂在 `chatTurn` 上：墙钟到点在**派发层的另一个 goroutine**里发生
// （`wallclockGuard` 的 timer 支），它够不到 `cmdChatSend` 的栈 ⇒ 只能读这份共享状态。
var (
	chatResumeMu   sync.Mutex
	chatResumeLive *chatResumeCheckpoint
)

// chatResumePath —— 检查点落点（会话 id 直落文件名：id 形状固定 `chat_<日期>_<时刻>_<hex>`）。
func chatResumePath(sid string) string {
	return statepath.File(filepath.Join(chatResumeDirName, sid+".json"))
}

// chatResumeBegin —— 本轮开跑：记下任务原文，计数清零。**不写盘**（只有真超时才落）。
func chatResumeBegin(sid, prompt string) {
	if sid == "" {
		return
	}
	chatResumeMu.Lock()
	chatResumeLive = &chatResumeCheckpoint{
		Schema:    chatResumeSchema,
		SessionID: sid,
		Prompt:    prompt,
	}
	chatResumeMu.Unlock()
}

// chatResumeFinish —— 本轮收工（**任何**正常返回路径都清掉内存态；超时那条路进程不会返回 ⇒ 不清）。
func chatResumeFinish() {
	chatResumeMu.Lock()
	chatResumeLive = nil
	chatResumeMu.Unlock()
}

// chatResumeObserve —— 每处理完一帧 SSE 事件就把**已到手的事实**写进活状态。
//
// ★ 只读 `turn` 的既有字段（轮数 / 工具名 / 已吐正文）⇒ 不改事件语义、不改输出一个字节；
// `chatResumeLive == nil`（没走 `cmdChatSend` / 没开本轮）⇒ 空操作。
func chatResumeObserve(turn *chatTurn) {
	if turn == nil {
		return
	}
	chatResumeMu.Lock()
	defer chatResumeMu.Unlock()
	if chatResumeLive == nil {
		return
	}
	chatResumeLive.Rounds = turn.Rounds
	names, calls := chatResumeToolStats(turn.Tools)
	chatResumeLive.ToolCalls = calls
	chatResumeLive.Tools = names
	body := turn.Output.String()
	chatResumeLive.OutputChar = utf8.RuneCountInString(body)
	chatResumeLive.OutputTail = chatResumeTail(body)
	// ★ 2026-11-25：顺手攒「真跑过什么」——撞墙钟时靠它出接续文档（只留最近 chatHandoffKeep 条）。
	chatResumeLive.HandoffCalls = chatHandoffCollect(turn.Tools) // 快照重算（✗ 不再接 prev：会成倍重复）
}

// chatResumeToolStats —— 从 `turn.Tools`（`{"name":…,"status":"start"}` 与 `{"name":…,"args":…,"result":…}` 两种形态）
// 里抽「真·已发出」的调用：**只数完成档**（`tool_start` 那条只是「要调了」，数它会把每次调用记成两次）·
// 名字去重保序 · 截上限。返回 (名字, 次数)。
func chatResumeToolStats(raw []string) ([]string, int) {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	calls := 0
	for _, s := range raw {
		var o jsonObj
		if json.Unmarshal([]byte(s), &o) != nil {
			continue
		}
		if cell(o["status"]) == "start" {
			continue
		}
		calls++
		n := strings.TrimSpace(cell(o["name"]))
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		if len(out) < chatResumeToolsMax {
			out = append(out, n)
		}
	}
	return out, calls
}

// chatResumeTail —— 正文末段（按**字符**切，✗ 按字节切会把中文切成坏串）。
func chatResumeTail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= chatResumeTailRunes {
		return string(r)
	}
	return "…" + string(r[len(r)-chatResumeTailRunes:])
}

// chatResumeOnTimeout —— **墙钟到点**那一档（由 `wallclockGuard` 的钩子调用）：
// 落检查点，并回一行**可照抄**的续跑命令（✗ 不再只说「先复原再报」）。
//
// ★ 落盘失败不吞：回一行显式说明「检查点没落成」—— 那一行也是人面唯一能看出「这次续不了」的地方。
func chatResumeOnTimeout(d time.Duration) []string {
	chatResumeMu.Lock()
	if chatResumeLive == nil {
		chatResumeMu.Unlock()
		return nil
	}
	cp := *chatResumeLive
	cp.Tools = append([]string(nil), chatResumeLive.Tools...)
	chatResumeMu.Unlock()

	cp.TimeoutSec = int(math.Ceil(d.Seconds())) // 向上取整：600s ⇒ 600 · 250ms ⇒ 1（✗ 不把 0 写进续跑命令）
	cp.TimedOutAt = time.Now().Format(time.RFC3339)
	cp.DoneSummary = chatResumeDoneSummary(cp)
	cp.TodoSummary = chatResumeTodoSummary(cp)
	cp.ResumeCmd = chatResumeCommand(cp.SessionID, cp.TimeoutSec)

	// ★ 2026-11-25：先落接续文档（机械抽取 · 不依赖模型 · 永远有产出），再落检查点。
	//   顺序有意为之：文档是续跑的起点，检查点只是索引；文档落不成也要让检查点带上"没落成"。
	handoffLine := ""
	if hp, herr := chatHandoffWrite(cp.SessionID, cp.HandoffCalls, &cp); herr != nil {
		handoffLine = fmt.Sprintf("  ⇒ 接续文档**没落成**（%v）—— 本轮进展只在会话库里（`zerg chat show %s`）", herr, cp.SessionID)
	} else {
		cp.HandoffPath = hp
		handoffLine = "  ⇒ 接续文档（机械抽取）：" + hp
		// ★ 第 2 层（2026-11-25）：撞钟后补一轮**无工具**收口（`chat ask --no-tools --read-only`），
		//   只答 NEXT/RISK/DONE 三行并追加成 ⑤ —— 机械抽取给不出「下一步」，这一层补的就是它。
		//   预算独立（90s）且失败不抛：⑤ 缺席不影响机械文档与续跑。
		if ans, aerr := chatHandoffAskRound(cp.SessionID, cp.Prompt, hp, chatHandoffAskBudget); aerr != nil {
			handoffLine += "\n  ⇒ 收口轮：跳过（" + aerr.Error() + "）—— 机械文档照用"
		} else if werr := chatHandoffAppendModel(hp, ans); werr != nil {
			handoffLine += "\n  ⇒ 收口轮：答了但落盘失败（" + werr.Error() + "）"
		} else {
			handoffLine += "\n  ⇒ 收口轮（无工具 · 机制禁写）：已并入文档 ⑤"
		}
	}

	if err := chatResumeWrite(&cp); err != nil {
		return []string{fmt.Sprintf("  ⇒ 续跑检查点**没落成**（%v）—— 本轮进展只在会话库里（`zerg chat show %s`）；修好落点后可 `--resume` 重试",
			err, cp.SessionID)}
	}
	return []string{
		handoffLine,
		"  ⇒ 检查点已落：" + chatResumePath(cp.SessionID) + "（" + cp.DoneSummary + "）",
		"  ⇒ 续跑（可照抄）：" + cp.ResumeCmd,
	}
}

// chatResumeWrite —— 原子落盘（临时件 + rename：墙钟到点那一刻进程随时会被收走，半截 JSON 没用）。
func chatResumeWrite(cp *chatResumeCheckpoint) error {
	path := chatResumePath(cp.SessionID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// chatResumeLoad —— 读一份检查点；**没有** ⇒ `(nil, nil)`（由调用方判成用法错 2 · ✗ 不在这里定退码）。
func chatResumeLoad(sid string) (*chatResumeCheckpoint, error) {
	b, err := os.ReadFile(chatResumePath(sid))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cp chatResumeCheckpoint
	if err := json.Unmarshal(b, &cp); err != nil {
		return nil, err
	}
	if cp.Schema > chatResumeSchema {
		return nil, fmt.Errorf("检查点 schema=%d 比本版可读的 %d 新（旧客户端读不了新件）", cp.Schema, chatResumeSchema)
	}
	return &cp, nil
}

// chatResumeClear —— 正常结束 ⇒ 删检查点（✗ 失败要出声：留残件会让下一次 `--resume` 接到旧账上）。
func chatResumeClear(sid string, stderr io.Writer) {
	if sid == "" {
		return
	}
	if err := os.Remove(chatResumePath(sid)); err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(stderr, "%s: ⚠ 本轮正常结束但检查点删不掉（%s：%v）—— 下一次 `--resume` 可能接到旧账\n",
			progName, chatResumePath(sid), err)
	}
}

// chatResumeDoneSummary —— 「已完成」那一格（人面与注入段共用同一句）。
func chatResumeDoneSummary(cp chatResumeCheckpoint) string {
	s := fmt.Sprintf("已跑 %d 轮 · 已发出 %d 次工具调用", cp.Rounds, cp.ToolCalls)
	if len(cp.Tools) > 0 {
		s += "（" + strings.Join(cp.Tools, " / ")
		if cp.ToolCalls > len(cp.Tools) {
			s += fmt.Sprintf(" … 共 %d 次", cp.ToolCalls)
		}
		s += "）"
	}
	s += fmt.Sprintf(" · 已产出正文 %d 字", cp.OutputChar)
	if cp.OutputTail != "" {
		s += "（尾部：「" + chatResumeClipRunes(cp.OutputTail, 160) + "」）"
	}
	return s
}

// chatResumeTodoSummary —— 「未完成」那一格：超时前没交付的部分（**不编具体条目** —— 壳不知道服务端
// 还剩几步；能说的是「原任务里除已交付之外的全部」＋「按尾部接着写」）。
func chatResumeTodoSummary(cp chatResumeCheckpoint) string {
	return "原任务里超时前还没交付的部分（壳只知道上面那些已完成事实 —— 其余按正文尾段与工具记录接着做，别推翻重来）"
}

// chatResumeClipRunes —— 按字符截尾（注入段一行内可控）。
func chatResumeClipRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// chatResumeCommand —— 一行**可照抄**的续跑命令（带 SID 与 `--resume` ⇒ 提示复用检查点里的原文）。
//
// ★ 续跑墙钟给**两倍**（本次撞的是 N 秒 ⇒ 续跑留 2N · 下限 60 秒）：照抄同一档只会再撞一次，
//
//	而 `--timeout` 只决定「这一趟等多久」—— 给宽一点才不会在同一个地方再断一次。
func chatResumeCommand(sid string, timeoutSec int) string {
	cmd := fmt.Sprintf("%s chat send --session %s --resume", progName, sid)
	if timeoutSec > 0 {
		next := timeoutSec * 2
		if next < 60 {
			next = 60
		}
		cmd += fmt.Sprintf(" --timeout %ds", next)
	}
	return cmd
}

// chatResumePreamble —— `--resume` 注入的那段前导（★ 必须含「接着做，别重头」这句口径）。
//
// 三件事按顺序说清：① 上次在第 N 秒超时；② 已完成哪些事实；③ 未完成什么 ＋ **接着做，别重头**。
// ✗ 前导里不塞任务原文（由 `chatResumeCompose` 拼在后面 —— 那样「另给一条新题续跑」也拼得对）。
func chatResumePreamble(cp *chatResumeCheckpoint) string {
	var b strings.Builder
	b.WriteString("【续跑 · 同一会话的上一轮被墙钟掐断】\n")
	fmt.Fprintf(&b, "上次在第 %d 秒撞单轮墙钟超时（%s）：那一轮的请求被硬停，进展没有丢在服务端（会话记录里在）。\n",
		cp.TimeoutSec, orDash(cp.TimedOutAt))
	fmt.Fprintf(&b, "已完成：%s。\n", chatResumeDoneSummary(*cp))
	fmt.Fprintf(&b, "未完成：%s。\n", chatResumeTodoSummary(*cp))
	b.WriteString("接着做，别重头：不要重复上面已经跑过的命令、不要重写已经写好的文件；先核一遍已有产物还在不在，缺什么补什么，然后继续把原任务做完。")
	return b.String()
}

// chatResumeCompose —— `--resume` 真正发出去的题：前导 ＋ 原任务原文（另给了新题就发新题）。
func chatResumeCompose(cp *chatResumeCheckpoint, task string) string {
	task = strings.TrimSpace(task)
	if task == "" {
		task = strings.TrimSpace(cp.Prompt)
	}
	if task == "" {
		return chatResumePreamble(cp)
	}
	out := chatResumePreamble(cp) + "\n\n—— 原任务原文（供你对照，别当新题重做一遍）——\n" + task
	// ★ 2026-11-25：接续文档（机械抽取）放在最后、原文照贴 —— 续跑的第一件事是看「上一轮真跑过什么」，
	//   而不是从头再读一遍源码（实测：没有这份东西，续跑 30 分钟又在读同一批件）。
	if h := chatHandoffExcerpt(cp.HandoffPath, chatHandoffPromptMax); h != "" {
		out += "\n\n—— 上一轮撞钟前的《接续文档》（机械抽取 · 只写跑过的东西 · 不是模型的自我总结）——\n" +
			"用法：① 里的读数可直接照抄复跑；② 是已经被碰过的件；③ 是空的（别当「没有下一步」）；" +
			"④ 是报错过的动作 —— **先看 ④ 再动手**，别在同一个坑里再摔一次。\n\n" + h
	}
	return out
}
