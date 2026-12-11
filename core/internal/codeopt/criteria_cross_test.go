package codeopt

import (
	"os/exec"
	"strings"
	"testing"
)

// TestCognitiveProfileCrossPath（R5#3：破"自证循环"）
// CognitiveProfile 走 gocognit -json 解析；这里用**纯文本输出 + 独立解析器**再算一遍，
// 两条路径互不依赖 —— 都算错才会同时错，比"sum == ΣperFunc"这种内部一致性硬得多。
func TestCognitiveProfileCrossPath(t *testing.T) {
	bin, err := findGocognit()
	if err != nil {
		t.Skip("gocognit 未安装，跳过交叉验证")
	}
	const file = "criteria.go"

	jsonSum, _, perFunc, err := CognitiveProfile(file)
	if err != nil {
		t.Fatalf("CognitiveProfile: %v", err)
	}

	out, err := exec.Command(bin, file).Output() // 默认文本格式：`<score> <pkg> <func> <path:line:col>`
	if err != nil {
		t.Fatalf("gocognit 文本模式: %v", err)
	}
	textSum, n := 0, 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		score, _, perr := parseGocognitLine(line)
		if perr != nil {
			continue
		}
		textSum += score
		n++
	}
	if n == 0 {
		t.Skip("文本模式没解析出函数，跳过（格式变更）")
	}
	if jsonSum != textSum {
		t.Fatalf("两条路径不一致：json 求和=%d，文本求和=%d（函数数 json=%d / text=%d）",
			jsonSum, textSum, len(perFunc), n)
	}
	if jsonSum <= 0 {
		t.Fatalf("认知复杂度总和应为正，得 %d", jsonSum)
	}
}
