package promptlayers

import (
	"sort"
	"unicode/utf8"
)

// CoreBudget 是常驻核心系统提示的字符预算（按 rune 计）。
const CoreBudget = 3000

// Layer 是一个可追加的提示层。Priority 小的先追加。
type Layer struct {
	Name     string
	Text     string
	Priority int
}

// Built 是一次分层拼接的结果。
type Built struct {
	Prompt        string
	Included      []string
	Dropped       []string
	CoreTruncated bool
}

// Build 按预算把核心与各层拼接成一份系统提示。
//
//   - 核心超 CoreBudget 时截断到 3000 rune（不切半个字），CoreTruncated=true。
//   - 层按 Priority 升序追加，同优先级按 name 字典序（保证确定性）。
//   - 累计字符数超 budget（总上限，budget<=0 视为不限）时，整层丢弃并记入 Dropped。
//   - 拼接格式：核心 + 每层前置
//
// ## <Name>
// <Text>。
func Build(core string, layers []Layer, budget int) Built {
	b := Built{Included: []string{}, Dropped: []string{}}

	text := core
	if utf8.RuneCountInString(text) > CoreBudget {
		text = string([]rune(text)[:CoreBudget])
		b.CoreTruncated = true
	}

	sorted := make([]Layer, len(layers))
	copy(sorted, layers)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority < sorted[j].Priority
		}
		return sorted[i].Name < sorted[j].Name
	})

	for _, l := range sorted {
		block := "\n\n## " + l.Name + "\n" + l.Text
		candidate := text + block
		if budget > 0 && utf8.RuneCountInString(candidate) > budget {
			b.Dropped = append(b.Dropped, l.Name)
			continue
		}
		text = candidate
		b.Included = append(b.Included, l.Name)
	}

	b.Prompt = text
	return b
}
