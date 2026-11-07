// Package write —— 写操作的公共契约（错误形状 + patch 具名错误）。
//
// 为什么存在：写失败时若只回一句「失败」，模型只能瞎猜下一步，于是反复重试同一个
// 错参数、或换错门继续撞。⇒ 错误必须自带「属于哪一类 + 要改哪个字段 + 下一步做什么」。
//
// 三分类（ErrKind）——按「调用方该做什么」分，不按「哪层报的」分：
//
//	retry       瞬时故障（锁占用、限流、对端忙）。参数没错，稍后原样重试即可，
//	            调用方 ✗ 不要改参数、✗ 不要换门。Next 只写「何时/隔多久再试」。
//	modify      参数要改。必须带 Fields（字段 / 收到 / 期望）与 Next：告诉模型
//	            哪个字段错、它收到了什么、应该是什么。可重试，但必须换值。
//	switch_tool 用错了门，或前置条件不满足（缺依赖、顺序不对、本门不适用）。
//	            重试与改参数都无效；Next 必须写明改用哪个操作（或先补哪个前置）。
//
// Error() 形态（稳定、可 grep、单行）：
//
//	<code>: <msg>（k=v，k=v）；下一步：① … ② …
//
// 硬约束：
//   - ✗ 不打 stack trace（对模型无用、吃 token，且会把内部路径漏给上游）。
//   - ✗ 不回整段文件内容（Fields 里只放定位信息：路径、行号、计数；单值超长截断）。
//   - Fields 按键名排序输出 ⇒ 同一错误多次渲染逐字节一致（便于去重/比对/测试）。
package write

import (
	"sort"
	"strconv"
	"strings"
)

// ErrKind —— 错误类别。取值只有下面三个，✗ 不要自造第四类：
// 新场景先问「调用方该做什么」，答案只可能落到 重试 / 改参数 / 换门 三者之一。
type ErrKind string

const (
	// ErrRetry —— 瞬时故障：锁占用、限流、对端忙。稍后原样重试即可。
	ErrRetry ErrKind = "retry"
	// ErrModify —— 参数要改：必须带 Fields（字段/收到/期望）与 Next。
	ErrModify ErrKind = "modify"
	// ErrSwitchTool —— 用错门或前置不满足：Next 写明改用哪个操作。
	ErrSwitchTool ErrKind = "switch_tool"
)

// String —— 便于日志直接打 Kind（零值回落 "unknown"，不 panic）。
func (k ErrKind) String() string {
	if k == "" {
		return "unknown"
	}
	return string(k)
}

// Valid —— 是否属于已定义的三类。
func (k ErrKind) Valid() bool {
	switch k {
	case ErrRetry, ErrModify, ErrSwitchTool:
		return true
	default:
		return false
	}
}

const (
	// msgLimit —— 主消息上限（rune 计），防把整段报错/文件塞进一行。
	msgLimit = 200
	// fieldLimit —— 单个字段值上限（rune 计）。路径也够用；超出即截断并加「…」。
	fieldLimit = 80
)

// Error —— 写操作的统一错误载荷。
//
// Fields 是「结构化事实」（字段名 ⇒ 值，如 字段/收到/期望、path、matches、at），
// Next 是「下一步动作」，按顺序渲染成 ①②③。两者都只放短值，✗ 不要塞文件正文。
type Error struct {
	Kind   ErrKind
	Code   string            // 机器可读错误码，如 patch_no_match
	Msg    string            // 人/模型可读一句话
	Fields map[string]string // 结构化事实；可为 nil
	Next   []string          // 下一步动作，按序编号；modify/switch_tool 必须有
}

// Error —— 实现 error。nil 安全；Fields 排序渲染；无 Fields/Next 时对应片段整段省略。
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}

	code := e.Code
	if code == "" {
		code = "write_error"
	}

	var b strings.Builder
	b.WriteString(code)
	b.WriteString(": ")
	b.WriteString(clip(e.Msg, msgLimit))

	if len(e.Fields) > 0 {
		keys := make([]string, 0, len(e.Fields))
		for k := range e.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		b.WriteString("（")
		for i, k := range keys {
			if i > 0 {
				b.WriteString("，")
			}
			b.WriteString(clip(k, fieldLimit))
			b.WriteString("=")
			b.WriteString(clip(e.Fields[k], fieldLimit))
		}
		b.WriteString("）")
	}

	if n := len(e.Next); n > 0 {
		// 只列前 9 条：宁可让调用方少看，也不让一行错误膨胀成说明书。
		if n > 9 {
			n = 9
		}
		b.WriteString("；下一步：")
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(circled(i + 1))
			b.WriteString(" ")
			b.WriteString(clip(e.Next[i], msgLimit))
		}
	}

	return b.String()
}

// NewRetryErr —— 瞬时错误：锁占用/限流/对端忙。参数没问题，稍后原样重试。
// next 为空时补一句默认措辞（强调「别改参数、别换门」，否则模型会开始瞎改）。
func NewRetryErr(code, msg string, fields map[string]string, next []string) *Error {
	e := newErr(ErrRetry, code, msg, fields, next)
	if len(e.Next) == 0 {
		e.Next = []string{"稍后原样重试同一操作（瞬时故障：锁占用/限流，参数无需改动）"}
	}
	return e
}

// NewModifyErr —— 参数错误：Fields 必须说明 字段/收到/期望，Next 说明改成什么。
// 缺 Fields 时显式落一条「字段=未提供」——把「调用方漏填契约」本身暴露出来，
// 而不是让错误看起来没有可改之处（那样模型只能重试，等于白撞）。
func NewModifyErr(code, msg string, fields map[string]string, next []string) *Error {
	e := newErr(ErrModify, code, msg, fields, next)
	if len(e.Fields) == 0 {
		e.Fields = map[string]string{"字段": "未提供（契约要求：字段/收到/期望）"}
	}
	if len(e.Next) == 0 {
		e.Next = []string{"按 Fields 修正参数后重试"}
	}
	return e
}

// NewSwitchToolErr —— 门用错或前置不满足：重试/改参数都无效。
// Next 应写明「改用哪个操作」或「先补哪个前置」；缺省措辞只做兜底，✗ 别依赖它。
func NewSwitchToolErr(code, msg string, fields map[string]string, next []string) *Error {
	e := newErr(ErrSwitchTool, code, msg, fields, next)
	if len(e.Next) == 0 {
		e.Next = []string{"本门不适用：确认前置条件后改用合适的操作"}
	}
	return e
}

// PatchNoMatch —— old 在 path 里一处都没匹配上（多半是凭记忆写的 old，或文件已被改过）。
// 下一步必须是「先重读」或「加长锚」，✗ 不要让模型直接再猜一版 old 重试。
func PatchNoMatch(path string, matches int) *Error {
	return NewModifyErr(
		"patch_no_match",
		"old 未匹配到任何内容，文件未改动",
		map[string]string{
			"path":    path,
			"matches": strconv.Itoa(matches),
			"字段":      "old",
			"收到":      "未命中",
			"期望":      "与文件现有内容逐字一致（含缩进/全半角）",
		},
		[]string{
			"先重读 " + path + " 确认原文再改（✗ 凭记忆写 old）",
			"或加长锚：old 多带几行上下文，直到能在该文件中唯一匹配",
			"已知要改第几行：`zerg code show " + path + ":<行>` 看该行现文，再带 at=<行号> 重发（old 须是该行原文的一段）",
		},
	)
}

// PatchOldEmpty —— patch 的 Old 是空串：空模式在任何字节串里都「到处命中」 ⇒ 拒。
//
// 单独一格而不并进 PatchNoMatch：0 次匹配说的是「你写的 old 和盘上对不上」，
// 空 old 说的是「你没给 old」——两条判词要的下一步完全不同（一条让人重读，一条让人补参数）。
func PatchOldEmpty(path string) *Error {
	return NewModifyErr(
		"patch_old_empty",
		"old 是空串，拒写（空模式会命中任意位置 —— 那是模糊替换）",
		map[string]string{
			"path": path,
			"字段":   "old",
			"收到":   "空",
			"期望":   "要替换的那一小段原文（含缩进 · 逐字一致）",
		},
		[]string{
			"给 old 填**要改的那一小段**原文（缩进逐字带上），要改整件就用 write_file",
		},
	)
}

// PatchMultiMatch —— old 在 path 里命中多处，无法确定改哪一处（at 为调用方给的行号，
// at<=0 表示没给）。下一步二选一：收窄 old，或给 at 行号锁定其中一处。
func PatchMultiMatch(path string, matches int, at int) *Error {
	fields := map[string]string{
		"path":    path,
		"matches": strconv.Itoa(matches),
		"字段":      "old",
		"收到":      strconv.Itoa(matches) + " 处匹配",
		"期望":      "恰好 1 处（或给 at 指定行号）",
	}
	next := []string{
		"收窄 old：多带上下文行（前后各 1–2 行），使其唯一匹配",
	}
	if at > 0 {
		fields["at"] = strconv.Itoa(at)
		next = append(next, "或确认 at="+strconv.Itoa(at)+" 确实是目标行；若不对，改写 at 指向要改的那一处")
	} else {
		fields["at"] = "未给"
		next = append(next,
			"或给 at 定点行（原文件行号 · 从 1 起）：先 `zerg code find '<old片段>'` 看行号，再带 at=<行号> 重发")
	}
	return NewModifyErr("patch_multi_match", "old 匹配到多处，无法确定改哪一处，文件未改动", fields, next)
}

// PatchAtOutOfRange —— 定点行档：at 超出该件的行数（行号按改前的件算）。
//
// 下一步必须是「先看行数/行号」而不是「再猜一个行号」：越界多半是拿旧版本的行号来改新文件。
func PatchAtOutOfRange(path string, at, total int) *Error {
	return NewModifyErr(
		"patch_at_out_of_range",
		"at 行号越界，文件未改动（行号按改前的件算 · 从 1 起）",
		map[string]string{
			"path": path,
			"at":   strconv.Itoa(at),
			"行数":   strconv.Itoa(total),
			"字段":   "at",
			"收到":   strconv.Itoa(at),
			"期望":   "1 … " + strconv.Itoa(total),
		},
		[]string{
			"先 `zerg code show " + path + ":<行>` 确认现在这一行是第几行（✗ 拿旧行号硬改）",
			"或去掉 at：old 加长上下文到**整件唯一**也能改（两处逐字相同那一档除外）",
		},
	)
}

// PatchAtLineMismatch —— 定点行档：at 点的那一行里根本没有 old（内容与 old 不符）。
//
// 判词要把**该行现文**摆出来：不然调用方只会把同一个 old 再发一遍。
func PatchAtLineMismatch(path string, at int, line, old string) *Error {
	return NewModifyErr(
		"patch_at_line_mismatch",
		"at 点的那一行内容与 old 不符，文件未改动（✗ 不就近改一行）",
		map[string]string{
			"path": path,
			"at":   strconv.Itoa(at),
			"该行现文": clip(strings.TrimLeft(line, " 	"), 60),
			"old":  clip(strings.TrimLeft(old, " 	"), 60),
			"字段":   "old / at",
			"期望":   "old 必须是 at 那一行里的**一段原文**",
		},
		[]string{
			"先 `zerg code show " + path + ":" + strconv.Itoa(at) + "` 看该行现文，按现文重写 old",
			"或把 at 换成真正含 old 的那一行（行号从 1 起）",
		},
	)
}

// newErr —— 统一装配：拷一份 Fields（防调用方事后改动影响已返回的错误）、去空串 Next。
func newErr(kind ErrKind, code, msg string, fields map[string]string, next []string) *Error {
	e := &Error{Kind: kind, Code: code, Msg: msg, Next: make([]string, 0, len(next))}
	if len(fields) > 0 {
		e.Fields = make(map[string]string, len(fields))
		for k, v := range fields {
			e.Fields[k] = v
		}
	}
	for _, s := range next {
		if strings.TrimSpace(s) != "" {
			e.Next = append(e.Next, s)
		}
	}
	return e
}

// circled —— 1 ⇒ ①，用于「下一步」编号。超过 20 回落 (n)，不 panic。
func circled(n int) string {
	if n >= 1 && n <= 20 {
		return string(rune('①' - 1 + n))
	}
	return "(" + strconv.Itoa(n) + ")"
}

// clip —— 单行化 + rune 截断。换行/制表折成空格并压缩，杜绝「一行错误里塞进整段文件」。
func clip(s string, limit int) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if limit > 0 && len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}
