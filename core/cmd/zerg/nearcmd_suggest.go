// nearcmd_suggest.go —— 未知命令 / 未知动作的「最多 3 条**真近**候选」+ 固定指路
// （`task-1793000453495801000`）。
//
// 为什么单独一件：这一面要在**两处**用到 —— 主分发的「未知命令」分支（`main.go`）与族内自判
// 「不是本族的动作」的族（如 `family_chat.go` 的 `zerg chat <动作>`）—— 形状必须**一处渲染**
// （`nearSuggestBlock`），否则两处文案会漂。退码**仍 2**（用法错）；候选只是指路，✗ 不是「成功」。
package main

import (
	"fmt"
	"sort"
	"strings"
)

// ── nearSuggest：未知命令 / 未知动作的「最多 3 条真近候选」（`task-1793000453495801000`）───────
//
// 用户口径：敲错命令（**族层与动作层都算**）⇒ stderr 给 `不知道 <输入>；你是不是要：` + **最多 3 条**
// 真近候选（编辑距离 / 前缀 / 子串），再加一行固定指引 `按说法搜：zerg help --find <词>`；
// 退码**仍 2**（用法错 —— 候选是「指路」，✗ 不是「成功了」）。
//
// 与 `nearest`（main.go · K14 第三件的旧实现）的分工：`nearest` 前缀不中时**必然**回一个名字
// （退化成登记序里第一个）⇒ 敲错就指向毫不相干的命令（实测 `zerg tsk ls` 与 `zerg frobnicate`
// 都指向 `zerg agent bench`），那是**误报**。这里宁空勿错：一条都不过阈值 ⇒ 一条都不给
// （只留固定指引 —— 见 `nearSuggestBlock`）。

const nearSuggestMax = 3

// nearSpellingAlias —— 「常见误写 → 本族真动作名」小表（`list`→`ls`）。
//
// 为什么需要它：`list`~`ls` 差 2 步且不是前缀/漏字（`list` 比 `ls` **长**两个字母），
// 编辑距离判据一律判「不近」⇒ 用户最常犯的这一类整词误写，恰好一条候选都给不出
// （实测 `zerg task list` ⇒ `没有找到相近的命令`，而族里正有 `task ls`）。
//
// ★ 它**不是**同义词泛化引擎：表很短、逐条人工登记（方向单一：误写 → 真名）——
// ✗ 表里没有的词仍走「宁空勿错」；想加常见误写就加一行（`remove`→`rm` 就是同类一枚）。
// ★ 族内**有没有**这个动作由调用侧现读命令树兜：`nearActionNames` 只遍历 `childActions`、
// `nearCommands` 只遍历 `catalog()` ⇒ 表里写了而本族没有的动作**不会**冒出来
// （如 `zerg compat list` 是真命令，走不到这里；`list` 真存在时也轮不到建议）。
var nearSpellingAlias = map[string][]string{
	"list":   {"ls"},
	"remove": {"rm"},
	// 2026-11-26（GAP-20261125-08）：执行者想查历史会敲 `zerg git log` —— git 是**动作**不是族，
	// 真名是 `repo log`（只读）。编辑距离判不出（git↔repo 差 3 步）⇒ 登记一条，让误写即指真名。
	"git": {"repo"},
}

// nearSuggestHint —— 固定指引行（逐字）：指向「按说法检索」的正门 `zerg help --find <词>`。
const nearSuggestHint = "按说法搜：zerg help --find <词>"

// nearTokenScore —— 输入词 vs 候选词的近似度（越小越近）；ok=false ⇒ 不够近，不给。
//
// 三路：前缀（`gapp`~`gap`）· 漏字（`tsk`~`task`）· 编辑距离（Damerau：**相邻换位算 1 步** ⇒
// `sedn`~`send` 才判得近）。阈值按**输入词长**收紧 —— 短词只容 1 步，这是「宁可空、不许误报」的闸。
//
// ★ 为什么**不收**「子串」：实测 `zerg task lst` ⇒ `task` ⊂ `itask` 被当近邻，冒出 `zerg itask ls`
// 这条毫不相干的候选（正是用户禁的「为凑候选引入模糊匹配误报」）；子串里真有用的那半截全被
// 前缀/漏字覆盖（`gapp` ⊃ `gap`、`task` ⊃ `tsk`），故整条撤掉。
func nearTokenScore(want, cand string) (int, bool) {
	w := strings.ToLower(strings.TrimSpace(want))
	c := strings.ToLower(strings.TrimSpace(cand))
	if w == "" || c == "" {
		return 0, false
	}
	if w == c {
		return 0, true
	}
	// 常见整词误写（`list`~`ls`）：编辑距离判不出（差 2 步），走 `nearSpellingAlias` 登记表。
	// 命中给 score 0 = 与「精确」同档 ⇒ 排首条（用户口径：`zerg task list` 的首条必须是
	// `zerg task ls`，✗ 泛泛的「你是不是要」）。
	for _, canon := range nearSpellingAlias[w] {
		if canon == c {
			return 0, true
		}
	}
	// ★ 首字母必须同：敲命令几乎不会把**第一个字母**打错/多打，但距离判据分不出「少个首字母」
	// （`task`~`itask` 只差 1 步插入）⇒ 实测 `zerg task lst` 会冒出 `zerg itask ls`（毫不相干）。
	// 这一闸把「换头」整类挡在门外（`tsk`~`task`、`sedn`~`send`、`modle`~`model` 都首字母相同）。
	if []rune(w)[0] != []rune(c)[0] {
		return 0, false
	}
	if len(w) >= 2 && len(c) >= 2 && (strings.HasPrefix(c, w) || strings.HasPrefix(w, c)) {
		return 1 + nearAbs(len([]rune(c))-len([]rune(w))), true
	}
	// 漏字（输入词恰是候选词**少一个字母**的子序列 · 至少 3 字）：`tsk`~`task`。
	// ★ 只容「漏 1 个」：`ls`~`logs` 这种漏 2 个的**必拒** —— 否则 `tsk ls` 会先指到 `task logs`。
	if nw := len([]rune(w)); nw >= 3 && len([]rune(c)) == nw+1 && isNearSubsequence(w, c) {
		return 3, true
	}
	// 阈值：短词/长词都只容 1 步（相邻换位已由 Damerau 折成 1 步）。**长词不给 2/3 步** ——
	// 实测 `zergg`~`egg`（删两个字母）会混进来，而长名真错两个字母的场合极少，宁空勿错。
	thr := 1
	d := nearDamerau([]rune(w), []rune(c))
	if d > thr {
		return 0, false
	}
	return 10 + d, true
}

// isNearSubsequence —— w 是否为 c 的子序列（逐字跳过至多 1 个 · 判「漏了一个字母」）。
func isNearSubsequence(w, c string) bool {
	ws, cs := []rune(w), []rune(c)
	i := 0
	for _, r := range cs {
		if i < len(ws) && ws[i] == r {
			i++
		}
	}
	return i == len(ws)
}

func nearAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// nearDamerau —— Damerau-Levenshtein（相邻换位算 1 步 · 按 rune 走 · ✗ 不引依赖）。
func nearDamerau(a, b []rune) int {
	n, m := len(a), len(b)
	if n == 0 {
		return m
	}
	if m == 0 {
		return n
	}
	prev2 := make([]int, m+1)
	prev := make([]int, m+1)
	cur := make([]int, m+1)
	for j := 0; j <= m; j++ {
		prev[j] = j
	}
	for i := 1; i <= n; i++ {
		cur[0] = i
		for j := 1; j <= m; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = nearMin3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				if v := prev2[j-2] + 1; v < cur[j] {
					cur[j] = v
				}
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[m]
}

func nearMin3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// nearCommands —— 整条命令路径的近候选（最多 n 条 · 命令树现算 · 只读）。
//
// 逐段比：输入的每一段都要与候选的**同一段**判近（第一段 = 族名 · 最后一段 = 动作名）；候选比
// 输入多出的段（如只给族名时找动作）不加分，只作**次序**偏好（同等近似下短路径优先）。
func nearCommands(input []string, n int) []string {
	if n <= 0 || len(input) == 0 {
		return nil
	}
	type cand struct {
		path        string
		score, coda int
	}
	var hits []cand
	for _, c := range catalog() {
		if len(c.path) == 0 || len(c.path) < len(input) {
			continue
		}
		total := 0
		ok := true
		for i, w := range input {
			s, near := nearTokenScore(w, c.path[i])
			if !near {
				ok = false
				break
			}
			total += s
		}
		if !ok {
			continue
		}
		hits = append(hits, cand{path: strings.Join(c.path, " "), score: total, coda: len(c.path) - len(input)})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		if hits[i].coda != hits[j].coda {
			return hits[i].coda < hits[j].coda
		}
		if len(hits[i].path) != len(hits[j].path) {
			return len(hits[i].path) < len(hits[j].path)
		}
		return hits[i].path < hits[j].path
	})
	out := make([]string, 0, n)
	for _, h := range hits {
		if len(out) >= n {
			break
		}
		out = append(out, h.path)
	}
	return out
}

// nearActionNames —— 某族（或中间节点）**本族动作**的近候选（整条路径 · 最多 n 条）。
//
// 供族内自己判「不是本族的动作」的那些族（如 `zerg chat <动作>`）用：候选只在该族的动作集里找，
// ✗ 不跨族瞎指（`chat sedn` 该指 `chat send`，不该指到别族同名动作上）。
func nearActionNames(prefix []string, want string, n int) []string {
	if n <= 0 || want == "" {
		return nil
	}
	type cand struct {
		path  string
		score int
	}
	var hits []cand
	for _, a := range childActions(prefix) {
		if s, near := nearTokenScore(want, a); near {
			full := append(append([]string{}, prefix...), a)
			hits = append(hits, cand{path: strings.Join(full, " "), score: s})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		return hits[i].path < hits[j].path
	})
	out := make([]string, 0, n)
	for _, h := range hits {
		if len(out) >= n {
			break
		}
		out = append(out, h.path)
	}
	return out
}

// nearSuggestBlock —— 未知命令/未知动作的指路块（**唯一**渲染处：主面与族内共用同一形状）。
//
// 有候选：`不知道 <输入>；你是不是要：` + 每行 `  zerg <路径>`（最多 3 条）+ 固定指引；
// 没候选：`不知道 <输入>：没有找到相近的命令` + 固定指引（✗ 不硬凑一条「最像的」—— 那正是旧
// `nearest` 的误报源）。
func nearSuggestBlock(typed string, cands []string) string {
	var b strings.Builder
	b.WriteString("\n")
	if len(cands) == 0 {
		fmt.Fprintf(&b, "不知道 %s：没有找到相近的命令\n", typed)
	} else {
		fmt.Fprintf(&b, "不知道 %s；你是不是要：\n", typed)
		for _, c := range cands {
			fmt.Fprintf(&b, "  %s %s\n", progName, c)
		}
	}
	b.WriteString(nearSuggestHint + "\n")
	return b.String()
}
