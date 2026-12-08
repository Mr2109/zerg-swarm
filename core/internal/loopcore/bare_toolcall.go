// bare_toolcall.go —— 容忍「缺函数名」的 XML 工具调用（GAP-20261207-01 · 2026-12-07）。
//
// 病态：某些模型（实测 qwen38/strata）吐
//
//	<tool_call>
//	<parameter=command>zerg code show x.go</parameter>
//	</tool_call>
//
// 没有 `<function=...>` 前缀。单工具面时 chat 包能按面认领；**多工具**面 face=nil ⇒ 认不出，
// loopcore 连判「工具调用解析失败」两次就把整轮作废（s4/r3/r4 三次实测）。
//
// 本文件的口径：按**参数名集合**认领工具 —— 只有当「参数集合 ⊆ 某工具声明参数」且候选**唯一**时才认；
// 多义（两个工具都能吃这套参数）或零候选 ⇒ 返回 nil，交回原判定（✗ 不猜：猜错会执行错工具）。
package loopcore

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

var (
	reBareBlock = regexp.MustCompile(`(?s)<tool_call>(.*?)</tool_call>`)
	reBareFn    = regexp.MustCompile(`<function=([^>\s]+)>`)
	reBareParam = regexp.MustCompile(`(?s)<parameter=([^>]+)>(.*?)</parameter>`)
)

// HasOrphanToolCloseTag —— 正文里有**闭标签却没有 `<tool_call>` 开标签**（2026-12-08 实测形态）。
//
// 为什么要有它：修复器（`repairBareXMLToolCalls` 要求完整开闭对、`repairUnclosedToolCall` 要求
// `strings.LastIndex(content,"<tool_call>")>=0`）**都以前置开标签为条件** ⇒ 只有闭标签的残片
// 被当成普通正文 ⇒ 本轮「没有工具调用」⇒ `roundCallKeys` 空 ⇒ 判无进展 ⇒ 连续两轮同输出直接判死
// （今晚 6 次复现，lane 全空手）。检出它才能把「格式坏的调用」与「真的没调工具」分开。
func HasOrphanToolCloseTag(content string) bool {
	if strings.Contains(content, "<tool_call>") {
		return false
	}
	return strings.Contains(content, "</tool_call>") ||
		(strings.Contains(content, "</function>") && strings.Contains(content, "</parameter>"))
}

// repairBareXMLToolCalls —— 把「缺函数名」的工具块按 schema 认领。无法唯一认领 ⇒ nil（不动原文）。
func repairBareXMLToolCalls(content string, tools []map[string]any) []ToolCall {
	if len(tools) == 0 || !strings.Contains(content, "<tool_call>") {
		return nil
	}
	props := toolProps(tools)
	if len(props) == 0 {
		return nil
	}
	var out []ToolCall
	for _, m := range reBareBlock.FindAllStringSubmatch(content, -1) {
		inner := m[1]
		if reBareFn.MatchString(inner) { // 已有函数名 ⇒ 不是本文件的事
			continue
		}
		pm := reBareParam.FindAllStringSubmatch(inner, -1)
		if len(pm) == 0 {
			continue
		}
		args := map[string]any{}
		names := make([]string, 0, len(pm))
		for _, p := range pm {
			k := strings.TrimSpace(p[1])
			if k == "" {
				continue
			}
			names = append(names, k)
			args[k] = strings.TrimSpace(p[2])
		}
		if len(args) == 0 {
			continue
		}
		name, ok := soleToolFor(names, props)
		if !ok {
			return nil // 多义/零候选 —— 整块不认领（交回原判定，别猜）
		}
		raw, _ := json.Marshal(args)
		out = append(out, ToolCall{Name: name, Args: args, RawArgs: string(raw)})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// stripBareXMLToolCalls —— 认领成功后把工具块从正文里去掉（与 chat 包 stripXMLToolCalls 同口径）。
func stripBareXMLToolCalls(content string) string {
	return strings.TrimSpace(reBareBlock.ReplaceAllString(content, ""))
}

// toolProps —— 工具名 → 声明参数名集合（chat 格式：{function:{name, parameters:{properties:{...}}}}）。
func toolProps(tools []map[string]any) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, t := range tools {
		fn, _ := t["function"].(map[string]any)
		if fn == nil {
			continue
		}
		name, _ := fn["name"].(string)
		if name == "" {
			continue
		}
		set := map[string]bool{}
		if ps, ok := fn["parameters"].(map[string]any); ok {
			if pr, ok := ps["properties"].(map[string]any); ok {
				for k := range pr {
					set[k] = true
				}
			}
		}
		out[name] = set
	}
	return out
}

// soleToolFor —— 参数名全在工具声明内且候选唯一 ⇒ 认领；否则 false。
func soleToolFor(names []string, props map[string]map[string]bool) (string, bool) {
	sort.Strings(names)
	var hits []string
	for name, set := range props {
		okAll := true
		for _, n := range names {
			if !set[n] {
				okAll = false
				break
			}
		}
		if okAll {
			hits = append(hits, name)
		}
	}
	sort.Strings(hits)
	if len(hits) == 1 {
		return hits[0], true
	}
	return "", false
}

// hasBareParameterTag —— 正文里有没有「裸 parameter」块（有 <tool_call> 但块内无 <function=>）。
func hasBareParameterTag(content string) bool {
	for _, m := range reBareBlock.FindAllStringSubmatch(content, -1) {
		if reBareFn.MatchString(m[1]) {
			continue
		}
		if reBareParam.MatchString(m[1]) {
			return true
		}
	}
	return false
}
