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
	"math"
	"sort"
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
type hfDoc struct {
	index  int                // 在 catalog() 里的下标
	path   string             // "chat ls"
	family string             // "chat"
	tf     map[string]float64 // token → 权重（路径 3.0 · 摘要 1.0 · 用法 0.5）
}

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
		d := hfDoc{index: i, path: strings.Join(c.path, " "), family: c.path[0], tf: map[string]float64{}}
		add := func(text string, w float64) {
			for _, t := range hfTokens(text) {
				d.tf[t] += w
			}
		}
		add(d.path, 3.0)
		add(c.summary, 1.0)
		add(c.usage, 0.5)
		docs = append(docs, d)
	}
	return docs
}

// hfHit 一条命中。
type hfHit struct {
	doc   hfDoc
	score float64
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
	qtoks := hfTokens(q)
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

	// ── ② 别名族加分 ──
	famBoost := map[string]float64{}
	for fam, words := range hfFamilyAlias {
		for _, w := range words {
			if strings.Contains(q, w) {
				famBoost[fam] += 6.0
			}
		}
	}

	// ── ③ BM25（bigram 词袋）──
	N := float64(len(docs))
	df := map[string]float64{}
	for _, d := range docs {
		for t := range d.tf {
			df[t]++
		}
	}
	sumScore := map[string]float64{}
	countScore := map[string]int{}
	for _, d := range docs {
		var s float64
		for _, t := range qtoks {
			if tf, ok := d.tf[t]; ok {
				idf := math.Log(1 + N/(1+df[t]))
				s += tf * idf
			}
		}
		s += famBoost[d.family]
		if s > 0 {
			sumScore[d.family] += s
			countScore[d.family]++
			hits = append(hits, hfHit{doc: d, score: s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].doc.path < hits[j].doc.path
	})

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
