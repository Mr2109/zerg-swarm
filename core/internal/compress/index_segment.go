package compress

import (
	"fmt"
	"strings"
)

// BuildIndexSegment —— 把一批即将被压缩的段折成一条目录段（KindIndex）。
//
// ★ 口径（2026-12-09 父代定 · 与设计稿 §15.1 「留索引不留读后感」一致）：
//
//	· **只留指针，不留正文**。每段一行：
//	      #<i> · <段身份> · <kind> · <tokens> tok · anchors=<逗号分隔的锚点>
//	  为什么必须不留正文：目录条引用了段首 60 字时，被压掉的早期任务书开头会原样
//	  回到窗口 —— `TestCompact10StepTaskSurvivesCompaction` 断言②直接判「没有真压」。
//	  目录的用途是「让模型知道有什么、去哪儿取」，取正文靠 recall 工具。
//	· 段身份：ToolCallID → RawPtr → seq-<i>
//	· 锚点只带 `Anchors`（文件路径/命令/标识符 —— 设计上本就永不丢），不带 Text。
//	· 行数上限 40（超了写一行 "…另 N 段"）—— 索引自己也不许吃预算。
func BuildIndexSegment(segs []Segment) Segment {
	if len(segs) == 0 {
		return Segment{}
	}

	const maxLines = 40

	// ★ 2026-12-10：给目录一个显式抬头 —— 模型要能一眼认出「这是目录、原文要去取」。
	//   注意：抬头是**指令性文字**，不是任何一段的正文（正文一个字都不许进来）。
	lines := []string{"【段目录】以下内容已被压缩，可用 recall 按关键词取回原文："}
	for i, s := range segs {
		if len(lines) >= maxLines {
			lines = append(lines, fmt.Sprintf("…另 %d 段", len(segs)-i))
			break
		}

		id := s.ToolCallID
		if id == "" {
			id = s.RawPtr
		}
		if id == "" {
			id = fmt.Sprintf("seq-%d", i)
		}

		tokens := s.Tokens
		if tokens == 0 {
			tokens = EstimateTokens(s.Text)
		}

		line := fmt.Sprintf("#%d · %s · %s · %d tok", i, id, s.Kind, tokens)
		if len(s.Anchors) > 0 {
			line += " · anchors=" + strings.Join(s.Anchors, ",")
		}
		lines = append(lines, line)
	}

	text := strings.Join(lines, "\n")
	return Segment{
		Kind:   KindIndex,
		Text:   text,
		Tokens: EstimateTokens(text),
	}
}

// segmentKey —— 段的稳定身份（同一批输入的同一个段，前后两次调用必须算出同一个键）。
// 口径：ToolCallID → RawPtr → Text 的前 40 个 rune 的哈希（都不为空才落到这档）。
func segmentKey(s Segment) string {
	if s.ToolCallID != "" {
		return "tc:" + s.ToolCallID
	}
	if s.RawPtr != "" {
		return "raw:" + s.RawPtr
	}
	rs := []rune(s.Text)
	if len(rs) > 40 {
		rs = rs[:40]
	}
	return "txt:" + string(rs)
}

// AppendIndexSegmentDropped —— 只把「输入里有、压缩后正文已不在了」的段折成索引段。
//
// 为什么不能按 id/指针比对（★ 2026-12-10 实测）：压缩后保留侧的段**复用了原段的
// ToolCallID / RawPtr**，按 key 比对会把所有输入都判成「还在」⇒ dropped 恒空
// ⇒ 目录段永远不生成（端到端判据实测：压缩确实发生 effCompact=1，15 条请求里零目录行）。
// 改成按**正文**判：保留侧任何一段的正文里还能找到该段开头 40 字 ⇒ 视为「还在」。
// 另外：Pinned（必留类）与 KindIndex 自己不折 —— 折了等于把原文/目录再搬回窗口。
func AppendIndexSegmentDropped(kept []Segment, input []Segment) []Segment {
	for _, s := range kept {
		if s.Kind == KindIndex {
			return kept
		}
	}
	dropped := make([]Segment, 0, len(input))
	for _, s := range input {
		if s.Pinned || s.Kind == KindIndex {
			continue
		}
		head := s.Text
		if rs := []rune(head); len(rs) > 40 {
			head = string(rs[:40])
		}
		head = strings.TrimSpace(head)
		if head == "" {
			continue
		}
		stillThere := false
		for _, k := range kept {
			if strings.Contains(k.Text, head) {
				stillThere = true
				break
			}
		}
		if !stillThere {
			dropped = append(dropped, s)
		}
	}
	if len(dropped) == 0 {
		return kept
	}
	idx := BuildIndexSegment(dropped)
	if idx.Kind == "" {
		return kept
	}
	return append(kept, idx)
}
