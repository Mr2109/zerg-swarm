package loopcore

// compress_bridge.go — 对话轮消息 与 compress.Segment 之间的双向转换（#11 接入 compress 底座的第一步）。
//
// 为什么需要：loopcore 的对话轮历史上用 CompactToolResults(msgs, keepRecent) 做「粗压」——
// 把旧工具结果一刀切压成几行，锚点（文件路径/命令）连同证据一起丢，实测造成「对话失忆」。
// 底座 core/internal/compress 已经有正经的三段式（free 剪枝 / summary / guard 必留闸），
// 但它吃的是 []Segment，对话轮手里是 []map[string]any。
// 本件只做这一个转换，不做接线（接线在 run.go，另一步）。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// bridgeCmdSourcePrefix —— Source 的第二形态：工具结果是**命令输出**、又拿不出
// 「输出就是某件正文」的件路径时，把原样命令挂在这个前缀后面。
//
// 为什么挂在 Source 上：Segment 没有独立的「命令」字段（policy.go），Source 是唯一的
// **来历**位。折叠文案（compress/pruner_free.go 的 readBackPointer）据此写出
// 「重跑 zerg …」这条具体建议 —— 而不是一句「只能重新取数」的空话。
// ✗ 这里绝不编路径：命令拿不到、或件不在盘上，一律退回 "loopcore"，折叠文案照旧说
// 「没有原件路径」。
const bridgeCmdSourcePrefix = "cmd:"

// 三类锚点：文件路径 / 行首命令 / 反引号包裹的标识符。
// 注：正则里不写反引号字面量，统一用 \x60 表示（写面 --content 扫描不接受反引号）。
var (
	bridgeFilePathRe = regexp.MustCompile("[A-Za-z0-9_./-]+\\.(?:go|md|py|json|yaml|yml|sh|rs|toml)")
	bridgeCmdRe      = regexp.MustCompile("(?i)\\b(?:zerg|go|git|cargo|ssh|curl)\\s+[A-Za-z0-9_./-]+(?:\\s+[A-Za-z0-9_./-]+){0,3}")
	bridgeBacktickRe = regexp.MustCompile("\x60([^\x60]{1,80})\x60")
)

// msgsToSegments —— 对话轮消息 → compress.Segment。
//
// 映射（与 compress 的 Kind 闭集对齐）：
//
//	role=tool          → KindObservation   （工具输出 / 环境观察）
//	role=system        → KindMemory        （系统提示里的约束段）
//	role=user/assistant→ KindTrajectory    （对话与推理轨迹）
//
// Tokens 一律留 0：由 compress.Apply 用 EstimateTokens 补（避免两处各算一套）。
func msgsToSegments(msgs []map[string]any) []compress.Segment {
	out := make([]compress.Segment, 0, len(msgs))
	for i, m := range msgs {
		role := bridgeString(m["role"])
		text := bridgeContentText(m["content"])
		// 工具结果能说清来历就把来历带上：折叠文案据此给出可执行回读指针
		// （件路径 + offset）或「重跑哪条命令」；拿不到就照旧 "loopcore"。
		src := "loopcore"
		if role == "tool" {
			src = bridgeOriginSource(msgs, i)
		}
		sg := compress.Segment{
			Kind:    bridgeKindOfRole(role),
			Text:    text,
			Source:  src,
			Anchors: bridgeExtractAnchors(text),
		}
		sg.ToolCallID = bridgeString(m["tool_call_id"])
		if tc, ok := m["tool_calls"]; ok && tc != nil {
			if bb, err := json.Marshal(tc); err == nil {
				sg.ToolCallsRaw = string(bb)
			}
		}
		out = append(out, sg)
	}
	return out
}

// segmentsToMsgs —— compress.Segment → 对话轮消息（只带 role 与 content，不造别的字段）。
func segmentsToMsgs(segs []compress.Segment) []map[string]any {
	out := make([]map[string]any, 0, len(segs))
	for _, s := range segs {
		role := "assistant"
		switch s.Kind {
		case compress.KindObservation:
			// 带得回 id 就还原成真正的 tool 消息（结构与配对都保住）；
			// 带不回（摘要段丢了 id）就降级成带标记的 user 文本——孤立 role=tool 会被端点整轮 400。
			if s.ToolCallID != "" {
				out = append(out, map[string]any{"role": "tool", "tool_call_id": s.ToolCallID, "content": s.Text})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": "[工具结果] " + s.Text})
			continue
		case compress.KindMemory:
			role = "system"
		case compress.KindTrajectory:
			// ★ 结构优先于类别：带 tool_calls 的轨迹段其实是 assistant 的调用轮，必须回 assistant。
			// 映射成 user 会让随后的每条 tool 消息都配对不上（配对闸当孤儿丢弃）—— 压缩压过工具轮
			// 之后「工具结果静默消失」的第二个来源就是这里：段带来了 id，但父轮被压成了用户发言。
			role = "user"
			if s.ToolCallsRaw != "" {
				role = "assistant"
			}
		case compress.KindPlan, compress.KindRepresentation:
			role = "assistant"
		}
		m := map[string]any{"role": role, "content": s.Text}
		if role == "assistant" && s.ToolCallsRaw != "" {
			var tcs any
			if err := json.Unmarshal([]byte(s.ToolCallsRaw), &tcs); err == nil {
				m["tool_calls"] = tcs
			}
		}
		out = append(out, m)
	}
	return out
}

// bridgeKindOfRole —— role → Kind（闭集外的 role 一律当轨迹，不丢内容）。
func bridgeKindOfRole(role string) compress.Kind {
	switch role {
	case "tool":
		return compress.KindObservation
	case "system":
		return compress.KindMemory
	default:
		return compress.KindTrajectory
	}
}

// bridgeContentText —— content 取文本：字符串原样；其余（数组/对象）用 JSON 序列化；nil 为空串。
func bridgeContentText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(b)
	}
}

func bridgeString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// bridgeExtractAnchors —— 抽三类锚点并去重（保序）。
func bridgeExtractAnchors(text string) []string {
	if text == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(s) > 200 {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, m := range bridgeFilePathRe.FindAllString(text, -1) {
		add(m)
	}
	for _, m := range bridgeCmdRe.FindAllString(text, -1) {
		add(strings.TrimSpace(m))
	}
	for _, m := range bridgeBacktickRe.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	return out
}

// bridgeOriginSource —— 一条 tool 消息的「来历」，三档，宁可退档也不编：
//
//	① 命令是「读某件」的读面（work read / code show）、且该件真在盘上 ⇒ 绝对件路径。
//	   折叠文案据此给出带 --offset 的可执行回读指针。
//	② 其余能取回命令原文的情况 ⇒ bridgeCmdSourcePrefix + 命令。折叠文案据此给出
//	   「重跑这条命令」这条具体建议。work diff 就属于这一档：它的输出是 hunk、不是
//	   某件正文，把件路径当来历会让指针读回来是另一段内容 —— 假指针比没指针更坏。
//	③ 命令取不到 ⇒ "loopcore"（旧口径：折叠文案仍说「没有原件路径」）。
func bridgeOriginSource(msgs []map[string]any, i int) string {
	cmd := bridgeToolCommand(msgs, i)
	if cmd == "" {
		return "loopcore"
	}
	if p, ok := bridgeReadPath(cmd); ok {
		if abs := bridgeExistingFile(p); abs != "" {
			return abs
		}
	}
	if one := bridgeOneLine(cmd); one != "" {
		return bridgeCmdSourcePrefix + one
	}
	return "loopcore"
}

// bridgeToolCommand —— 取回这条 tool 消息对应的命令原文。
//
// 对话轮里 assistant 的 content 就是工具调用参数原文（run.go 把 RawArgs 直接当正文），
// 形如 {"command":"zerg work read --path core/x.go"}；也见过整段包在工具标签里。
// 配对规则：回溯到最近的 assistant；tool_call_id 对得上就认它，对不上且只解析出
// 一条命令也认；多条又对不上 ⇒ 返回空（不猜 —— 猜错就是写出跑错的指针）。
func bridgeToolCommand(msgs []map[string]any, i int) string {
	if i <= 0 || i >= len(msgs) {
		return ""
	}
	wantID := bridgeString(msgs[i]["tool_call_id"])
	for j := i - 1; j >= 0; j-- {
		if bridgeString(msgs[j]["role"]) != "assistant" {
			continue
		}
		ids, cmds := bridgeCommandsIn(bridgeContentText(msgs[j]["content"]))
		if wantID != "" {
			for k, id := range ids {
				if id == wantID && k < len(cmds) {
					return cmds[k]
				}
			}
		}
		if len(cmds) == 1 {
			return cmds[0]
		}
		return ""
	}
	return ""
}

// bridgeCommandsIn —— 从一段 assistant 正文里挖出 (tool_call_id, 命令) 对。
func bridgeCommandsIn(content string) (ids, cmds []string) {
	content = strings.TrimSpace(content)
	if id, cmd, ok := bridgeOneCommand(content); ok {
		return []string{id}, []string{cmd}
	}
	for _, blk := range bridgeToolBlocks(content) {
		if id, cmd, ok := bridgeOneCommand(blk); ok {
			ids = append(ids, id)
			cmds = append(cmds, cmd)
		}
	}
	return ids, cmds
}

// bridgeToolBlocks —— 取出工具调用标签里的片段（没有标签就返回空）。
func bridgeToolBlocks(s string) []string {
	var out []string
	for _, tag := range [][2]string{
		{"<tool_call>", "</tool_call>"},
		{"<tool_calls>", "</tool_calls>"},
	} {
		rest := s
		for {
			a := strings.Index(rest, tag[0])
			if a < 0 {
				break
			}
			rest = rest[a+len(tag[0]):]
			b := strings.Index(rest, tag[1])
			if b < 0 {
				break
			}
			if blk := strings.TrimSpace(rest[:b]); blk != "" {
				out = append(out, blk)
			}
			rest = rest[b+len(tag[1]):]
		}
	}
	return out
}

// bridgeOneCommand —— 一段 JSON 里的命令。认几种常见挂法：顶层 command、
// arguments.command（对象、或再嵌一层字符串 JSON）、function.arguments。
func bridgeOneCommand(s string) (id, cmd string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || !strings.HasPrefix(s, "{") {
		return "", "", false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		return "", "", false
	}
	id = bridgeString(obj["tool_call_id"])
	if id == "" {
		id = bridgeString(obj["id"])
	}
	cmd = bridgeString(obj["command"])
	if cmd == "" {
		switch a := obj["arguments"].(type) {
		case map[string]any:
			cmd = bridgeString(a["command"])
			if id == "" {
				id = bridgeString(a["tool_call_id"])
			}
		case string:
			if _, c, ok := bridgeOneCommand(a); ok {
				cmd = c
			}
		}
	}
	if cmd == "" {
		if fn, ok := obj["function"].(map[string]any); ok {
			if a, ok := fn["arguments"].(string); ok {
				if _, c, ok := bridgeOneCommand(a); ok {
					cmd = c
				}
			}
		}
	}
	cmd = strings.TrimSpace(cmd)
	return id, cmd, cmd != ""
}

// bridgeReadPath —— 命令是不是「读某件」的读面；是就把件参数取出来。
//
//	zerg work read --path <件>
//	zerg code show <件[:起][-止]>
//
// 只认这两种：它们的输出就是某件的行窗口，回读指针指向那件才成立。
func bridgeReadPath(cmd string) (string, bool) {
	argv := bridgeSplitArgv(cmd)
	if len(argv) < 3 || filepath.Base(argv[0]) != "zerg" {
		return "", false
	}
	switch {
	case argv[1] == "work" && argv[2] == "read":
		if v := bridgeFlagValue(argv[3:], "--path"); v != "" {
			return v, true
		}
	case argv[1] == "code" && argv[2] == "show":
		if v := bridgeFirstPositional(argv[3:]); v != "" {
			return bridgeStripLineSel(v), true
		}
	}
	return "", false
}

func bridgeFlagValue(tokens []string, name string) string {
	for i, t := range tokens {
		if t == name {
			if i+1 < len(tokens) {
				return tokens[i+1]
			}
			return ""
		}
		if strings.HasPrefix(t, name+"=") {
			return strings.TrimPrefix(t, name+"=")
		}
	}
	return ""
}

// bridgeValueFlags —— 这些旗标后面跟一个值，找位置实参时要连值一起跳过。
var bridgeValueFlags = map[string]struct{}{
	"--ctx": {}, "--batch": {}, "--limit": {}, "--offset": {}, "--path": {},
	"--file": {}, "--max-chars": {}, "--kind": {}, "--since": {}, "--until": {},
}

func bridgeFirstPositional(tokens []string) string {
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		if strings.HasPrefix(t, "-") {
			if !strings.Contains(t, "=") {
				if _, ok := bridgeValueFlags[t]; ok {
					i++
				}
			}
			continue
		}
		return t
	}
	return ""
}

// bridgeLineSelRe —— 件选择器尾部的 :行 / :起-止。
var bridgeLineSelRe = regexp.MustCompile(`^(.+):[0-9]+(?:-[0-9]+)?$`)

func bridgeStripLineSel(s string) string {
	if m := bridgeLineSelRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	return s
}

// bridgeExistingFile —— 件真在盘上才认（不存在就是指针腐烂，宁可退到命令档）。
// 相对件按仓根解析：命令是在仓里跑的，压缩这一层可能在任意 cwd 上。
func bridgeExistingFile(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	cand := filepath.FromSlash(p)
	if !filepath.IsAbs(cand) {
		if root := RepoRoot(); root != "" {
			cand = filepath.Join(root, cand)
		}
	}
	st, err := os.Stat(cand)
	if err != nil || st.IsDir() {
		return ""
	}
	return filepath.Clean(cand)
}

// bridgeOneLine —— 命令压成一行（Source 会被原样写进折叠文案，换行会把文案撑断），
// 太长就不挂：挂上去也跑不成，等于假指针。
func bridgeOneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || len([]rune(s)) > 300 {
		return ""
	}
	return s
}

// bridgeSplitArgv —— 按 shell 习惯切参数（引号内的空白不切）。命令都是单行，
// 所以只处理空白与单/双引号，不做变量展开。
func bridgeSplitArgv(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '	':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}
