package main

// helpfind_find.go —— `zerg help --find <词>`：两级命令发现（包 B）。
//
// 设计依据：`~/.zerg/state/设计-对话命令发现-v2-20261026.md` §3.1–§3.3。
// 为什么要有它（实测）：`zerg help` 一整页 26k tokens、`--all` 68k tokens，
// 而模型找不到命令时只能一遍遍翻帮助 —— 实测一次任务的 20/20 轮全花在「找路」上（产出 0）。
//
// 三条硬要求（照设计稿）：
//  ① **中文按 bigram 切**：中文没有词边界，按空格切必崩；
//  ② **双通道**：命令路径（英文精确 token）与摘要（中文意图词）分别计权再融合；
//  ③ **两级**：先选族、再在族内排序。ToolBottleneckBench（arXiv:2610.21098）在 2048 工具下实测
//     单层词法只 19.4% 的短名单含必需工具，先族后命令是 77.8%（4 倍）。
//
// 索引**运行时现算**（不落盘、不缓存）：命令树是唯一真源，不存在过期。

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// hfFamilyAlias 族级别名表（受控词表 · 设计稿 §3.2.1）。
// 作用：用户说「会话」时，直接把 chat 族顶上来 —— 词面不同但同指，BM25 靠字面是够不到的。
var hfFamilyAlias = map[string][]string{
	"chat":   {"会话", "聊天", "对话", "记录", "历史", "发消息"},
	"gap":    {"缺口", "欠账", "待办", "账", "销案"},
	"fs":     {"文件", "读", "写", "路径", "目录"},
	"blob":   {"文件", "数据", "内容", "附件"},
	"agent":  {"机器", "节点", "子端", "主机"},
	"egg":    {"卵", "蛋", "模型包"},
	"cocoon": {"茧", "平台"},
	"model":  {"模型", "引擎", "装载", "卸载"},
	"task":   {"任务", "队列", "作业"},
	"gate":   {"门", "闸", "检查", "验收"},
	"repo":   {"提交", "仓库", "版本"},
	"code":   {"代码", "符号", "函数"},
	"debug":  {"调试", "查错", "排错"},
	"web":    {"联网", "搜索", "网页"},
}

// hfDoc 一条命令的检索文档。
//
// 三路各记各的词频与**字段长度**：BM25F 的 F 就是字段，字段长度归一必须逐字段算
// （路径平均 2 词、摘要平均 34 词 —— 混用一个长度，路径那一路永远被摘要那一路淹没）。
type hfDoc struct {
	index  int                // 在 catalog() 里的下标
	path   string             // "chat ls"
	family string             // "chat"
	tf     map[string]float64 // token → 加权和（路径 3.0 · 摘要 1.0 · 用法 0.5；df 用）
	fields map[string]hfField // 逐字段词频 ＋ 字段长度（BM25F 用）
}

// hfField 一个字段的词频与其字段长度（分词后的 token 数）。
type hfField struct {
	tf  map[string]float64
	len int
}

// hfFieldWeight 字段权：路径（身份）> 摘要（意图）> 用法（参数形态）。
var hfFieldWeight = map[string]float64{"path": 3.0, "summary": 1.0, "usage": 0.5}

const (
	hfBM25K1 = 1.2  // tf 饱和系数
	hfBM25B  = 0.75 // 字段长度归一强度
	// hfCmdBrevity 路径长度先验：同样相关度下，短路径更像用户要的那条（族＋唯一动作
	// vs 长串专用子命令）。旧三路排序本来就把「路径短者优先」当 tie-break，这里把
	// 它化成连续的**弱**先验（1% 量级），只在近同分时起作用，压不过真正的词面差。
	hfCmdBrevity = 0.01
)

// hfIsCJK 判断是否汉字（bigram 用）。
func hfIsCJK(r rune) bool { return unicode.Is(unicode.Han, r) }

// hfTokens 把一段文本切成检索 token：
//   - 汉字连续段 ⇒ **字符二元组**（单字段落保留单字，避免「卵」这类查询落空）；
//   - ASCII ⇒ 按非字母数字切开并小写（`--json` ⇒ json，`api/fleet` ⇒ api, fleet）。
func hfTokens(s string) []string {
	var out []string
	var cjk []rune
	var ascii []rune
	flushCJK := func() {
		for i := 0; i < len(cjk); i++ {
			if i+1 < len(cjk) {
				out = append(out, string(cjk[i:i+2]))
			} else if len(cjk) == 1 {
				out = append(out, string(cjk[i]))
			}
		}
		cjk = cjk[:0]
	}
	flushASCII := func() {
		if len(ascii) > 0 {
			out = append(out, strings.ToLower(string(ascii)))
			ascii = ascii[:0]
		}
	}
	for _, r := range s {
		switch {
		case hfIsCJK(r):
			flushASCII()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			ascii = append(ascii, r)
		default:
			flushCJK()
			flushASCII()
		}
	}
	flushCJK()
	flushASCII()
	return out
}

// hfBuildIndex 从命令表现算索引。
func hfBuildIndex(cmds []*command) []hfDoc {
	docs := make([]hfDoc, 0, len(cmds))
	for i, c := range cmds {
		d := hfDoc{
			index:  i,
			path:   strings.Join(c.path, " "),
			family: c.path[0],
			tf:     map[string]float64{},
			fields: map[string]hfField{},
		}
		add := func(name, text string) {
			toks := hfTokens(text)
			f := hfField{tf: map[string]float64{}, len: len(toks)}
			w := hfFieldWeight[name]
			for _, t := range toks {
				f.tf[t]++
				d.tf[t] += w
			}
			d.fields[name] = f
		}
		add("path", d.path)
		add("summary", c.summary)
		add("usage", c.usage)
		docs = append(docs, d)
	}
	return docs
}

// hfUniqTokens 去重并保序：BM25 是词袋，同一个 bigram 出现两次不该按次数再乘一遍。
func hfUniqTokens(toks []string) []string {
	out := make([]string, 0, len(toks))
	seen := make(map[string]struct{}, len(toks))
	for _, t := range toks {
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

// hfScoreDocs BM25F 打分：逐字段长度归一 ＋ tf 饱和 ＋ 字段权，词面之外再加
// ① 族别名加分（受控词表：字面够不到的同指说法）② 路径长度弱先验。
// 返回按分降序（同分按路径字典序）的命中表；零分的文档不入表。
func hfScoreDocs(docs []hfDoc, qtoks []string, famBoost map[string]float64) []hfHit {
	N := float64(len(docs))
	qtoks = hfUniqTokens(qtoks)
	if N == 0 || len(qtoks) == 0 {
		return nil
	}
	df := map[string]float64{}
	avg := map[string]float64{}
	for _, d := range docs {
		for name, f := range d.fields {
			avg[name] += float64(f.len)
			for t := range f.tf {
				df[t]++
			}
		}
	}
	for name := range avg {
		avg[name] /= N
	}
	hits := make([]hfHit, 0, len(docs))
	for _, d := range docs {
		var s float64
		for _, t := range qtoks {
			var tf float64
			for name, f := range d.fields {
				v := f.tf[t]
				if v == 0 {
					continue
				}
				norm := 1.0
				if a := avg[name]; a > 0 {
					norm = 1 - hfBM25B + hfBM25B*float64(f.len)/a
				}
				tf += hfFieldWeight[name] * v / norm
			}
			if tf > 0 {
				s += math.Log(1+N/(1+df[t])) * tf * (hfBM25K1 + 1) / (hfBM25K1 + tf)
			}
		}
		s += famBoost[d.family]
		if s <= 0 {
			continue
		}
		s /= 1 + hfCmdBrevity*float64(len(d.path))
		hits = append(hits, hfHit{doc: d, score: s})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].doc.path < hits[j].doc.path
	})
	return hits
}

// hfHit 一条命中。
type hfHit struct {
	doc   hfDoc
	score float64
}

// hfRankDocs 词面排序：受控族别名加分 ＋ BM25F 打分（不含 hfSearch 的 ① 精确路径短路）。
// hfSearch 的 ③ 与 `help --find` 的档内排序共用它 —— 一份 scorer，两个面。
func hfRankDocs(docs []hfDoc, q string) []hfHit {
	famBoost := map[string]float64{}
	for fam, words := range hfFamilyAlias {
		for _, w := range words {
			if strings.Contains(q, w) {
				famBoost[fam] += 6.0
			}
		}
	}
	return hfScoreDocs(docs, hfTokens(q), famBoost)
}

// hfSearch 三级检索（精确路径 → 别名族 → BM25），返回按分排序的前 want 条，
// 以及**命中最多的族**（两级里的第一跳）。
func hfSearch(cmds []*command, query string, want int) (family string, familyCount int, hits []hfHit) {
	if want <= 0 {
		want = 5
	}
	q := strings.TrimSpace(query)
	if q == "" || len(cmds) == 0 {
		return "", 0, nil
	}
	docs := hfBuildIndex(cmds)
	qWords := strings.Fields(strings.ToLower(q))

	// ── ① 精确路径/前缀：查询本身像命令（全 ASCII）──
	allASCII := true
	for _, w := range qWords {
		for _, r := range w {
			if r > unicode.MaxASCII {
				allASCII = false
			}
		}
	}
	if allASCII && len(qWords) > 0 {
		for _, d := range docs {
			if strings.HasPrefix(d.path, strings.Join(qWords, " ")) {
				hits = append(hits, hfHit{doc: d, score: 100 - float64(len(d.path))})
			}
		}
		if len(hits) > 0 {
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
			if len(hits) > want {
				hits = hits[:want]
			}
			return hits[0].doc.family, len(hits), hits
		}
	}

	// ── ②③ 别名族 ＋ BM25F（见 hfRankDocs）──
	hits = hfRankDocs(docs, q)
	sumScore := map[string]float64{}
	countScore := map[string]int{}
	for _, h := range hits {
		sumScore[h.doc.family] += h.score
		countScore[h.doc.family]++
	}

	// 第一跳 = 总分最高的族（分相同取命中条数多的）
	bestFam, bestScore := "", -1.0
	for fam, s := range sumScore {
		if s > bestScore || (s == bestScore && countScore[fam] > countScore[bestFam]) {
			bestFam, bestScore = fam, s
		}
	}
	if len(hits) > want {
		hits = hits[:want]
	}
	return bestFam, countScore[bestFam], hits
}

// ── `zerg help --find <词>`：BM25F 排序 ＋ 子串强加权 ───────────────────────────
//
// 「忘了命令叫什么」有两种问法：记得字面（`chat ls` / `verify`），和不记得（`任务跑完没`
// / `模形列表`）。纯子串只认第一种，第二种一条都出不来。所以本面改成：
//
//	① 候选（召回）与打分都走 hfSearch 的同一套 BM25F（bigram 词袋 ＋ 逐字段长度归一
//	   ＋ tf 饱和 ＋ 族别名）—— 不另造第二个 scorer，行为可解释、可复现；
//	② 子串命中是**强加权**：命令全名 > 动作名 > 描述正文 > 仅 BM25 独中（四档之间
//	   用档位硬分，档内才比 BM25 分）；所以记得字面时排序仍与旧口径一字不差；
//	③ 每行是一条**可直接跑**的完整命令 ＋ 一句描述。
//
// 取数只读 `catalog()`（命令树唯一真源）⇒ 不新造第二套命令树、不落盘、不缓存。

const hfFindDefaultLimit = 30

// hfFindHit 一条命中（tier 越小越强：0 命令全名 · 1 动作名 · 2 描述 · 3 仅 BM25 独中）。
type hfFindHit struct {
	cmd   *command
	path  string
	tier  int
	score float64 // BM25F 分（含族别名与短路径先验）；只在**同档内**比大小
}

// hfFindTier 判一条命令对 q 的命中强度；ok=false 表示三路都不中。
// q 必须已 TrimSpace + ToLower（调用方统一归一，避免每条命令重复转小写）。
func hfFindTier(c *command, q string) (int, bool) {
	if c == nil || len(c.path) == 0 || q == "" {
		return 0, false
	}
	full := strings.ToLower(strings.Join(c.path, " "))
	family := strings.ToLower(c.path[0])
	action := strings.ToLower(c.path[len(c.path)-1])
	if strings.Contains(full, q) {
		// 命中「动作名」还是「命令全名」：只有当它**只**落在动作段、且没落在族名上，
		// 才算动作名命中（`send` ⇒ 动作；`chat` / `chat send` ⇒ 全名）。
		if len(c.path) > 1 && strings.Contains(action, q) && !strings.Contains(family, q) {
			return 1, true
		}
		return 0, true
	}
	if strings.Contains(strings.ToLower(c.summary), q) {
		return 2, true
	}
	return 0, false
}

// hfFindSubstr 三路检索并按强度排序；limit<=0 用默认 30。
func hfFindSubstr(cmds []*command, query string, limit int) []hfFindHit {
	if limit <= 0 {
		limit = hfFindDefaultLimit
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	hits := make([]hfFindHit, 0, len(cmds))
	for _, c := range cmds {
		tier, ok := hfFindTier(c, q)
		if !ok {
			continue
		}
		hits = append(hits, hfFindHit{cmd: c, path: strings.Join(c.path, " "), tier: tier})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].tier != hits[j].tier {
			return hits[i].tier < hits[j].tier
		}
		if len(hits[i].path) != len(hits[j].path) {
			return len(hits[i].path) < len(hits[j].path)
		}
		return hits[i].path < hits[j].path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// hfFindRanked —— `help --find` 的唯一排序面：hfSearch（BM25F）召回打分 ＋ 子串档位强加权。
//
// 排序三键（确定性：同输入 ⇒ 同输出）：
//
//	① 档位：0 命令全名 > 1 动作名 > 2 描述正文 > 3 仅 BM25 独中（前三档沿用 hfFindTier，
//	   即旧的强度口径；第四档是纯词面相关，专门接「描述里没有原词」的口语/错别字问法）；
//	② 档内 BM25F 分降序（同档之间才比分数，跨档不比 —— 否则一条长描述能压过命令全名）；
//	③ 同分：路径短者优先，再字典序（沿用旧 tie-break，保证稳定）。
//
// limit ≤ 0 时退回默认条数；无命中返回空切片（调用方仍 rc=0 + 指路）。
func hfFindRanked(cmds []*command, q string, limit int) []hfFindHit {
	if limit <= 0 {
		limit = hfFindDefaultLimit
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || len(cmds) == 0 {
		return nil
	}
	byPath := make(map[string]hfFindHit, len(cmds))
	for _, c := range cmds {
		if c == nil || len(c.path) == 0 {
			continue
		}
		h := hfFindHit{cmd: c, path: strings.Join(c.path, " ")}
		if tier, ok := hfFindTier(c, q); ok {
			h.tier = tier
		} else {
			h.tier = hfFindTierBM25
		}
		byPath[h.path] = h
	}
	// 词面分（BM25F）：与 hfSearch 的 ③ 共用 hfRankDocs，避免两份排序口径打架。
	scored := hfRankDocs(hfBuildIndex(cmds), q)
	for _, sh := range scored {
		if h, ok := byPath[sh.doc.path]; ok {
			h.score = sh.score
			byPath[sh.doc.path] = h
		}
	}
	hits := make([]hfFindHit, 0, len(byPath))
	for _, h := range byPath {
		// 档 3 = 三路子串全不中，只有 BM25 分；零分说明连词面都不沾，直接丢。
		if h.tier == hfFindTierBM25 && h.score <= 0 {
			continue
		}
		hits = append(hits, h)
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.tier != b.tier {
			return a.tier < b.tier
		}
		if a.score != b.score {
			return a.score > b.score
		}
		if len(a.path) != len(b.path) {
			return len(a.path) < len(b.path)
		}
		return a.path < b.path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// hfFindTierBM25 第四档：三路子串都不中，只靠 BM25F 词面相关进来。
const hfFindTierBM25 = 3

// hfFindUsageMsg 用法错（缺词 / 词空 / 互斥 / limit 非法）的唯一判词。
func hfFindUsageMsg(stderr io.Writer, why string) int {
	fmt.Fprintf(stderr, "%s: `help --find` %s\n", progName, why)
	fmt.Fprintf(stderr, "用法: %s help --find <词> [--limit <N>]\n", progName)
	fmt.Fprintf(stderr, "See '%s help --help'。\n", progName)
	return exitUsage
}

// cmdHelpFind —— `zerg help --find <词>` 的命令面（人面唯一出口）。
// 三态：有命中 rc=0（stdout 逐行命令）；无命中 rc=0（stderr 一行指路）；空词/缺参/互斥 rc=2。
func cmdHelpFind(inv *invocation, stdout, stderr io.Writer) int {
	if inv.all {
		return hfFindUsageMsg(stderr, "与 `--all` 互斥 —— 一次只给一个")
	}
	if inv.hasFlag("--index") {
		return hfFindUsageMsg(stderr, "与 `--index` 互斥 —— 一次只给一个")
	}
	if inv.jsonGiven {
		return hfFindUsageMsg(stderr, "与 `--json` 互斥（`--find` 只有人面）")
	}
	if len(inv.args) > 0 {
		return hfFindUsageMsg(stderr, "不收位置参数 `"+inv.args[0]+"`（检索词跟 `--find`）")
	}
	q := strings.TrimSpace(inv.flagVal("--find"))
	if q == "" {
		return hfFindUsageMsg(stderr, "缺检索词（空词/缺参按用法错 2）")
	}
	limit := hfFindDefaultLimit
	if v := strings.TrimSpace(inv.flagVal("--limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return hfFindUsageMsg(stderr, "`--limit` 要给正整数（收到 "+v+"）")
		}
		limit = n
	}
	hits := hfFindRanked(catalog(), q, limit)
	if len(hits) == 0 {
		fmt.Fprintf(stderr, "%s: 未找到，试试 `%s help --find <更短的词>`\n", progName, progName)
		return exitOK
	}
	for _, h := range hits {
		desc := h.cmd.summary
		if i := strings.IndexByte(desc, '\n'); i >= 0 {
			desc = desc[:i]
		}
		// 组名（`cmdgroups.go` 是唯一真源）：命中行只给「命令 + 描述」时，用户还得再猜
		// 「这块该找谁」；组名把两级发现与权限档接上（同组同档 ⇒ 一次授权覆盖一组）。
		// 不在组表里 ⇒ 不加括号（**不猜**默认组；零组由判据件点名）。
		if g, ok := cmdGroupOf(h.path); ok {
			fmt.Fprintf(stdout, "%s %s —— %s〔组 %s · %s〕\n", progName, h.path, desc, g.ID, g.Title)
			continue
		}
		fmt.Fprintf(stdout, "%s %s —— %s\n", progName, h.path, desc)
	}
	return exitOK
}

// cmdHelpEntry —— help 族的入口壳：`--find` 单独一路，其余一字不动转回 cmdHelp。
func cmdHelpEntry(inv *invocation, stdout, stderr io.Writer) int {
	if inv.hasFlag("--find") {
		return cmdHelpFind(inv, stdout, stderr)
	}
	if inv.hasFlag("--limit") {
		return hfFindUsageMsg(stderr, "`--limit` 只配 `--find` 使用")
	}
	return cmdHelp(inv, stdout, stderr)
}
