package compress

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// PrunerFree —— 缺省引擎：零算力、可逆（原文靠 RawPtr 软隐藏）。
//
// 规则（设计稿 v5 §4.2）：
//  1. 单条 observation 超过 Budget×PerOutputPct ⇒ 卸载为「摘要 ＋ 指针」；
//  2. 累计到 Budget×HeadroomPct 时，继续卸载最旧的可卸载观察，直到回到线内；
//  3. 完全重复的片段只留第一份（去重）；
//  4. Pinned 与最近 KeepRecent 条一律不动。
type PrunerFree struct {
	PerOutputPct float64
	HeadroomPct  float64
	KeepRecent   int
}

func (p *PrunerFree) Name() string { return "free" }

func (p *PrunerFree) Compress(ctx context.Context, segs []Segment, pol Policy) ([]Segment, string, error) {
	perOut := p.PerOutputPct
	if perOut <= 0 {
		perOut = pol.PerOutputPct
	}
	headroom := p.HeadroomPct
	if headroom <= 0 {
		headroom = pol.HeadroomPct
	}
	keep := p.KeepRecent
	if keep <= 0 {
		keep = pol.KeepRecent
	}
	if pol.Budget <= 0 {
		return segs, "none", nil
	}
	perOutLimit := int(float64(pol.Budget) * perOut)
	headroomLimit := int(float64(pol.Budget) * headroom)

	out := make([]Segment, len(segs))
	copy(out, segs)

	protectedFrom := len(out) - keep
	if protectedFrom < 0 {
		protectedFrom = 0
	}
	mechanism := "none"

	// ① 单条超限卸载（★ 硬闸：不看「最近 N 条」，因为一条 25% 的输出足够压死窗口）
	for i := 0; i < len(out); i++ {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		s := &out[i]
		if s.Pinned || s.Kind == KindIndex || s.Kind != KindObservation || s.Tokens <= perOutLimit || s.Tokens <= 0 {
			continue
		}
		if unload(s) {
			mechanism = "mask"
		}
	}

	// ② 余量闸：累计超线则从最旧的可卸载观察继续卸
	//
	// ★ 本闸曾经死循环：带 raw_ptr 的段卸过一次后 Tokens 仍 >0、段也仍在窗口里，
	// 于是每轮都被当成「候选」再卸一次 —— 而占位符里的数字位数越缩越小、token 几乎不降，
	// 循环体又不看 ctx，整批跑批就闷死在一档里。三重防呆：
	//  1. 每轮先看 ctx：上游取消/超时要能立刻收手，不许闷在循环里；
	//  2. unload 幂等：文本已是目标占位符/折叠形态就返回 false（见 unload）；
	//  3. 进展检测：一轮下来 token 没降 ⇒ break，绝不空转。
	stalled := make([]bool, len(out))
	for total := TotalTokens(out); total > headroomLimit; {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		idx := -1
		for i := 0; i < protectedFrom; i++ {
			if stalled[i] || out[i].Pinned || out[i].Kind == KindIndex || out[i].Kind != KindObservation || out[i].Tokens <= 0 {
				continue
			}
			if idx < 0 || out[i].Tokens > out[idx].Tokens {
				idx = i
			}
		}
		if idx < 0 {
			break
		}
		before := total
		if !unload(&out[idx]) {
			stalled[idx] = true // 该段已卸载到位（幂等 false）：本轮别再选它
			continue
		}
		total = TotalTokens(out)
		if total >= before {
			break // 没释放任何 token ⇒ 余下都是不可压缩面（钉住/会话段），不空转
		}
		mechanism = "mask"
	}

	// ③ 去重（保留首次出现）
	seen := map[string]bool{}
	dedup := out[:0]
	for _, s := range out {
		if !s.Pinned && s.Kind != KindIndex && s.Text != "" {
			h := Hash(s.Text)
			if seen[h] {
				mechanism = "prune"
				continue
			}
			seen[h] = true
		}
		dedup = append(dedup, s)
	}
	out = dedup

	if mechanism == "none" {
		mechanism = "prune"
	}
	return out, mechanism, nil
}

// unload —— 把一条观察换成「摘要引子 ＋ 指针」；无指针则保头尾折叠。
// 返回是否真改了内容；**幂等**：文本已经是目标形态就返回 false。
//
// ★ 幂等的意义不只是「省一次写」：余量闸按 Tokens 选最大段，卸载后的占位符 Tokens 仍 >0
// 且段仍在窗口里，没有这条判定就会被反复选中、反复「卸载」而一个 token 都不掉（老死循环）。
// 判定用「目标文本 == 当前文本」而不是另加标志位：目标形态由 Tokens/RawPtr/正文唯一决定，
// 一旦相等，再写一遍必然一字不变 ⇒ 天然收敛。
func unload(s *Segment) bool {
	if s.RawPtr != "" {
		next := unloadedText(s.Tokens, s.RawPtr)
		if s.Text == next {
			return false // 已卸载过：再写只换占位符里的数字，不释放 token
		}
		s.Text = next
		s.Tokens = EstimateTokens(s.Text)
		return true
	}
	// 已折叠过 ⇒ 拒。★ 折叠分支不能再用「重算一遍 == 当前文本」当幂等判定：
	// 折叠后的正文（头 + 标记 + 尾）本身仍长于门槛，重算只会把「中段 4823 字」折成
	// 「中段 21 字」（＝标记自己的长度）—— 收敛是收敛了，但字数报告从此是假的。
	if isFoldedText(s.Text) {
		return false
	}
	// 无指针 ⇒ 不许整段丢（否则不可逆）：保头尾
	r := []rune(s.Text)
	if len(r) <= unloadHeadN+unloadTailN {
		return false
	}
	next := foldedText(r, readBackPointer(s, r))
	if s.Text == next {
		return false // 已折叠过
	}
	s.Text = next
	s.Tokens = EstimateTokens(s.Text)
	return true
}

const (
	unloadHeadN = 400
	unloadTailN = 200
	// foldReadLimit —— 回读指针里给的窗口（行）。200 行 ≈ 一次 `work read` 的舒适档，
	// 读完还缺就照 `work read` 自带的「下一跳配方」翻页。
	foldReadLimit = 200
	// foldCmdPrefix —— Source 的第二形态：桥接层拿不到「输出就是件正文」的件路径时，
	// 把工具调用的**原样命令**挂在这个前缀后面（loopcore/compress_bridge.go）。
	// 折叠文案据此写出「重跑哪条命令」，而不是一句「只能重新取数」的空话。
	foldCmdPrefix = "cmd:"
)

// 折叠标记的两个**稳定**片段 —— 幂等判定只认它们（认形态，不认算出来的字数：字数本身会变）。
const (
	foldMarkOpen = "〔中段 "
	foldMarkMid  = " 字已折叠 · "
)

// unloadedText —— 带指针段的卸载形态（唯一构造点：写入与幂等判定必须同一份）。
func unloadedText(tokens int, rawPtr string) string {
	return fmt.Sprintf("〔已卸载 %d token · 原文可回查：%s〕", tokens, rawPtr)
}

// isFoldedText —— 这段正文是不是 foldedText 产出的折叠形态。
func isFoldedText(s string) bool {
	return strings.Contains(s, foldMarkOpen) && strings.Contains(s, foldMarkMid)
}

// foldedText —— 无指针段的折叠形态（同上，唯一构造点）。
//
// 形态：头 400 字 ＋ 「…〔中段 N 字已折叠 · <回读指针 | 无法回读>〕…」 ＋ 尾 200 字。
// N 一律是**真实中段 rune 数**（len(r)-头-尾），不是估算、也不含标记自身。
func foldedText(r []rune, ptr string) string {
	return string(r[:unloadHeadN]) +
		fmt.Sprintf("\n…%s%d%s%s〕…\n", foldMarkOpen, len(r)-unloadHeadN-unloadTailN, foldMarkMid, ptr) +
		string(r[len(r)-unloadTailN:])
}

// readBackPointer —— 中段那一格的正文：能回读就给一条**模型直接可执行**的命令，
// 回读不了就照实写「无法回读」（✗ 不许留空白：留白会被读成「没有中段」）。
//
// 对话只有 `zerg` 一个工具面，所以指针必须是一条 `zerg …` 命令（设计稿 §5.2 第 2 条）；
// 复用现成 `work read`（零新命令、支持绝对路径与仓内相对件）。
func readBackPointer(s *Segment, r []rune) string {
	head := string(r[:unloadHeadN])
	if p, ok := foldOriginPath(s); ok {
		arg, ok := foldPathArg(p)
		if !ok {
			return "无法回读（原件路径含引号/换行，拼不成一条可执行命令）"
		}
		// offset 按**已保留的头部行数**算：头段逐字取自原文开头 ⇒ 中段第一行紧随其后。
		return fmt.Sprintf("可用 zerg work read --path %s --offset %d --limit %d 取回",
			arg, foldResumeLine(head), foldReadLimit)
	}
	// Source 带 cmd: ⇒ 桥接层知道原命令，但这段正文不是「某件的正文」（命令输出）。
	// 照实说回读不了，同时给出**具体**的重新取数办法：重跑那条命令。
	if cmd, ok := foldReplayCommand(s); ok {
		if !foldCmdReplayable(cmd) {
			// 命令里有未加引号的空格路径（典型：`--file /Volumes/AHZ/00 项目/…`）：
			// 原样贴回会跑成两条命令 —— 指错比不指更坏，所以这里退成「不给可执行串」。
			return "无法回读（本段是命令输出 · 中段未落盘；原命令含未加引号的空格路径，贴回去会跑错，需要时请按原参数重跑）"
		}
		return "无法回读（本段是命令输出 · 中段未落盘；重新取数：重跑 " +
			cmd + foldWindowHint(cmd) + "）"
	}
	return "无法回读（本段没有原件路径 · 中段未落盘，需要时只能重新取数）"
}

// foldReplayCommand —— Source 以 cmd: 开头 ⇒ 桥接层挂上来的原样命令。
// 空 / 含换行 ⇒ 不认（宁可说没有来历，也不写一条拼坏的命令）。
func foldReplayCommand(s *Segment) (string, bool) {
	p := strings.TrimSpace(s.Source)
	if !strings.HasPrefix(p, foldCmdPrefix) {
		return "", false
	}
	cmd := strings.TrimSpace(strings.TrimPrefix(p, foldCmdPrefix))
	if cmd == "" || strings.ContainsAny(cmd, "\n\r") {
		return "", false
	}
	return cmd, true
}

// foldCmdReplayable —— 这条命令原样贴回 shell 会不会跑错。
//
// 只查一类事故（也是唯一能机械判定的一类）：**未加引号的绝对路径被空格切开**。
// 例：`--file /Volumes/AHZ/00 项目/模型类/…` ⇒ shell 会把 `项目/模型类/…` 当成第二条命令。
// 判据：先按引号剥掉被引号包住的片段（引号内空格合法），再切词；
// 凡以 "/" 开头、却在盘上 stat 不到的词 ⇒ 认成「被空格切碎的路径碎片」⇒ 不许重放。
// （真绝对件 stat 得到；碎片 stat 不到。这不是在猜路径，是在**验**它。）
func foldCmdReplayable(cmd string) bool {
	var b strings.Builder
	var quote rune
	for _, r := range cmd {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		default:
			b.WriteRune(r)
		}
	}
	if quote != 0 {
		return false // 引号没闭合 ⇒ 拼回去一定跑错
	}
	for _, tok := range strings.Fields(b.String()) {
		if !strings.HasPrefix(tok, "/") {
			continue
		}
		if st, err := os.Stat(tok); err != nil || st.IsDir() {
			return false
		}
	}
	return true
}

// foldWindowHint —— 命令自己带的窗口旗标（只认能把窗口调大的那几个，其余一概不猜）。
func foldWindowHint(cmd string) string {
	for _, f := range []string{"--limit", "--max-chars", "--ctx"} {
		if strings.Contains(cmd, f) {
			return "（把 " + f + " 调大）"
		}
	}
	return ""
}

// foldResumeLine —— 中段第一行在原件里的行号（1-based，`work read --offset` 的口径）。
//
// 两种形态分开算，不拿一套近似硬凑两边：
//   - 正文直读（Source 就是件、Text 是件正文）：头段里的换行数 + 1 就是被折掉的第一行
//     （头段末尾若落在行中，中段也从这一行开始 —— --offset 只收行号、收不了列）；
//   - 工具输出包装（Text 是 [成功·N字] ＋ 响应 JSON）：真实换行只有包装那两三个，
//     数换行会算出 3 行、把中段指回件头 —— 行号得从工具输出自己的表格行里认。
func foldResumeLine(head string) int {
	if n, ok := foldTableResumeLine(head); ok {
		return n
	}
	return strings.Count(head, "\n") + 1
}

// 工具输出的行号格（响应 JSON 里的换行/制表已转义成字面的 \n、	，两种写法都认）：
//
//	work read  行 = <行号>	<正文>        ⇒ 行号紧跟换行
//	code show  行 = <件>	<行号>	<正文>  ⇒ 行号在第二格
var (
	foldRowLineRe  = regexp.MustCompile(`(?:\\n|\n)([0-9]{1,9})(?:\\t|\t)`)
	foldCellLineRe = regexp.MustCompile(`(?:\\t|\t)([0-9]{1,9})(?:\\t|\t)`)
)

// foldTableResumeLine —— 只对「工具输出包装」生效：普通正文里一个 42	 不是行号，
// 拿它当 offset 会把中段指到别处去（假指针）。表格行号递增 ⇒ 取头段里最后一条
// = 折叠切口所在那一行。
func foldTableResumeLine(head string) (int, bool) {
	if !strings.Contains(head, "<tool_response>") && !strings.Contains(head, "[EXEC ") {
		return 0, false
	}
	for _, re := range []*regexp.Regexp{foldRowLineRe, foldCellLineRe} {
		best := 0
		for _, m := range re.FindAllStringSubmatch(head, -1) {
			n, err := strconv.Atoi(m[1])
			if err != nil || n <= 0 || n > 99999999 {
				continue
			}
			best = n
		}
		if best > 0 {
			return best, true
		}
	}
	return 0, false
}

// foldOriginPath —— 折叠段的「原件」路径。
//
// 只认 Segment.Source：它是唯一的**来历**字段（会话 id / 任务 id / 件路径）。
//   - ★ 刻意不认 Anchors：锚点是**正文里提到**的路径（grep 命中、目录树、清单里全是），
//     拿它当原件会指向一个「读回来不是这段正文」的件 —— 假指针比没有指针更坏（设计稿 §5.2）。
//   - ★ 刻意不认 RawPtr：非空就走「已卸载 · 原文可回查」那条分支，根本到不了折叠。
//
// 存在性按**进程 CWD** 现读：读不到（或指向目录）就给「无法回读」，✗ 不把一条会退 1 的
// 路径写进指针（指针腐烂 = 假指针）。Source 常见值 "loopcore" / "agent-round" / 样本 id
// 不像件路径，连 stat 都不做。
func foldOriginPath(s *Segment) (string, bool) {
	p := strings.TrimSpace(s.Source)
	if p == "" || strings.ContainsAny(p, "\n\r") {
		return "", false
	}
	if !filepath.IsAbs(p) && !strings.Contains(p, "/") {
		return "", false
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return "", false
	}
	return p, true
}

// foldPathArg —— 把件路径变成一条能直接粘进命令面的实参。
//
// 仓根在本机是「/Volumes/AHZ/00 项目/模型类/Zerg」——带空格，不引就会被 argv 拆成两个参数；
// 含单引号 / 换行的路径没有可执行的引法 ⇒ 返回 false（照实报无法回读，不写一条跑不动的命令）。
func foldPathArg(p string) (string, bool) {
	if strings.ContainsAny(p, "\n\r'") {
		return "", false
	}
	if strings.ContainsAny(p, " \t") {
		return "'" + p + "'", true
	}
	return p, true
}
