package promptlayers

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCoreTruncatedAt3000(t *testing.T) {
	core := strings.Repeat("字", 5000)
	b := Build(core, nil, 0)

	if !b.CoreTruncated {
		t.Fatalf("核心超 3000 未截断")
	}
	if got := utf8.RuneCountInString(b.Prompt); got > CoreBudget {
		t.Fatalf("截断后 rune 数 %d 仍超 %d", got, CoreBudget)
	}
	if b.Prompt == "" {
		t.Fatalf("截断后为空")
	}
	runes := []rune(b.Prompt)
	last := runes[len(runes)-1]
	if !utf8.ValidRune(last) || last == 0xFFFD {
		t.Fatalf("结尾非合法汉字: %q", last)
	}
}

func TestPriorityOrder(t *testing.T) {
	layers := []Layer{
		{Name: "prio3", Text: "three", Priority: 3},
		{Name: "prio1", Text: "one", Priority: 1},
		{Name: "prio2", Text: "two", Priority: 2},
	}
	b := Build("core", layers, 0)

	want := []string{"prio1", "prio2", "prio3"}
	if len(b.Included) != len(want) {
		t.Fatalf("Included = %v，长度不符", b.Included)
	}
	for i := range want {
		if b.Included[i] != want[i] {
			t.Fatalf("Included = %v，期望 %v", b.Included, want)
		}
	}
	// 顺序须体现在文本里。
	if strings.Index(b.Prompt, "one") > strings.Index(b.Prompt, "two") {
		t.Fatalf("one 应在 two 之前")
	}
	if strings.Index(b.Prompt, "two") > strings.Index(b.Prompt, "three") {
		t.Fatalf("two 应在 three 之前")
	}
}

func TestBudgetDropsWholeLayer(t *testing.T) {
	layers := []Layer{
		{Name: "keep", Text: "keep-me", Priority: 1},
		{Name: "drop", Text: "drop-me", Priority: 2},
	}
	// core(4) + keep 层块须够，drop 层整层丢弃。
	budget := 4 + len([]rune("\n\n## keep\nkeep-me"))
	b := Build("core", layers, budget)

	found := false
	for _, n := range b.Dropped {
		if n == "drop" {
			found = true
		}
	}
	if !found {
		t.Fatalf("第二层未进 Dropped: %v", b.Dropped)
	}
	if strings.Contains(b.Prompt, "drop-me") {
		t.Fatalf("Prompt 不应含被丢弃层文本")
	}
}

func TestBudgetZeroUnlimited(t *testing.T) {
	layers := []Layer{
		{Name: "a", Text: strings.Repeat("x", 5000), Priority: 1},
		{Name: "b", Text: strings.Repeat("y", 5000), Priority: 2},
	}
	b := Build("core", layers, 0)
	if len(b.Dropped) != 0 {
		t.Fatalf("budget=0 应全部采纳，Dropped=%v", b.Dropped)
	}
	if len(b.Included) != 2 {
		t.Fatalf("budget=0 应采纳两层，Included=%v", b.Included)
	}
}

func TestDeterministicSamePriority(t *testing.T) {
	layers := []Layer{
		{Name: "zeta", Text: "z", Priority: 1},
		{Name: "alpha", Text: "a", Priority: 1},
		{Name: "mu", Text: "m", Priority: 1},
	}
	first := Build("core", layers, 0).Prompt
	for i := 0; i < 3; i++ {
		got := Build("core", layers, 0).Prompt
		if got != first {
			t.Fatalf("同优先级结果不稳定: 第%d轮", i)
		}
	}
	if got := strings.Index(first, "alpha"); got < 0 || got > strings.Index(first, "mu") {
		t.Fatalf("alpha 应在 mu 之前")
	}
	if got := strings.Index(first, "mu"); got < 0 || got > strings.Index(first, "zeta") {
		t.Fatalf("mu 应在 zeta 之前")
	}
}
