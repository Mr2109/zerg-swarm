package api

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// handoff_selftest.go —— H 单（交接单）的校验器与自检闸（G6）。
//
// 设计：《设计-步与片交接单-20261213.md》§3.1/§3.2。
// H 单是步末由系统从账里派生的 ≤600 字简报，落在
// <状态>/zerg-tasks/<id>/handoff-<n>.md，并在下一步提示开头注入。
// 本文件只回答两个问题：
//  1. 一张 H 单文本合不合格式（ValidateHandoffBrief）；
//  2. 校验器本身有没有效（RunHandoffSelfGate —— 塞一条假 fact 必须被判红）。
//
// ★ 自检只跑临时目录与内存样本，禁止写正式任务账。

// handoffTitleRe 匹配 H 单标题行：## 交接单（第 N 步 → 第 N+1 步）
var handoffTitleRe = regexp.MustCompile(`^## 交接单（第 \d+ 步 → 第 \d+ 步）`)

// handoffFactAnchorRe 匹配「件:行」锚（如 x.go:64）。
var handoffFactAnchorRe = regexp.MustCompile(`[\w./\-]+\.(?:go|md|json|yaml|yml|sh|py|ts|js):\d+`)

// handoffFieldPrefixes 是 H 单七格的固定前缀（§3.1 总形状逐字）。
var handoffFieldPrefixes = []string{
	"改动面：",
	"判据：",
	"关键事实：",
	"负结果：",
	"没做 / 风险：",
	"待判：",
	"原始轨迹：",
}

// ValidateHandoffBrief 校验一张 H 单文本，返回问题清单（空 = 通过）。
// 判红口径（与 §3.1/§3.2 对拍）：
//   - 空文本 / 缺标题行 / 标题格式不对；
//   - 七格前缀缺任何一格（H1–H7 最小充分集）；
//   - 「关键事实」格里出现「件:行」锚但锚指向不存在的件或行号越界。
func ValidateHandoffBrief(md string) []string {
	var problems []string
	trimmed := strings.TrimSpace(md)
	if trimmed == "" {
		return []string{"H 单为空"}
	}
	lines := strings.Split(trimmed, "\n")
	if !handoffTitleRe.MatchString(strings.TrimSpace(lines[0])) {
		problems = append(problems, "缺标题行（应为「## 交接单（第 N 步 → 第 N+1 步）」）")
	}
	for _, p := range handoffFieldPrefixes {
		if !strings.Contains(trimmed, p) {
			problems = append(problems, "缺格："+p)
		}
	}
	problems = append(problems, handoffFactAnchorProblems(lines)...)
	return problems
}

// handoffFactAnchorProblems 逐行核「关键事实」格里的 件:行 锚。
// 只核锚本身（件存在 / 行号在件内）；锚缺失不算问题（§3.2 H3 缺失时留空不猜）。
func handoffFactAnchorProblems(lines []string) []string {
	var problems []string
	inFact := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "关键事实："):
			inFact = true
		case strings.Contains(line, "：") && !strings.HasPrefix(line, "关键事实：") && len(line) > 0 && line[0] != ' ' && line[0] != '\t':
			// 下一个「X：」格开始，关键事实格结束。
			if inFact && hasFieldPrefix(line) {
				inFact = false
			}
		}
		if !inFact {
			continue
		}
		for _, m := range handoffFactAnchorRe.FindAllString(line, -1) {
			if _, err := handoffFactAnchorCheck(m); err != nil {
				problems = append(problems, fmt.Sprintf("假 fact（锚指不到实处）：%s", m))
			}
		}
	}
	return problems
}

func hasFieldPrefix(line string) bool {
	for _, p := range handoffFieldPrefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

// handoffFactAnchorCheck 核一个 件:行 锚：件必须存在，行号必须落在件内。
// 件按「仓根相对」解析（H 单锚的口径，如 core/internal/api/x.go:64）。
func handoffFactAnchorCheck(anchor string) (int, error) {
	idx := strings.LastIndex(anchor, ":")
	if idx <= 0 || idx == len(anchor)-1 {
		return 0, fmt.Errorf("锚格式不对：%s", anchor)
	}
	file, lineStr := anchor[:idx], anchor[idx+1:]
	lineNum := 0
	if _, err := fmt.Sscanf(lineStr, "%d", &lineNum); err != nil || lineNum < 1 {
		return 0, fmt.Errorf("行号不对：%s", anchor)
	}
	abs, err := handoffRepoRelPath(file)
	if err != nil {
		return 0, err
	}
	n, err := handoffCountLines(abs)
	if err != nil {
		return 0, err
	}
	if lineNum > n {
		return 0, fmt.Errorf("行号越界：%s（件共 %d 行）", anchor, n)
	}
	return n, nil
}

// handoffRepoRoot 从当前工作目录向上找仓根（含 core/go.mod 的那一级）。
// 找不到 ⇒ error（自检的假 fact 因此必然判红，符合预期）。
func handoffRepoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "core", "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("找不到仓根（自 %s 向上无 core/go.mod）", wd)
		}
		dir = parent
	}
}

// handoffRepoRelPath 把 H 单里的仓根相对锚（core/internal/api/x.go）解析成绝对路径。
func handoffRepoRelPath(rel string) (string, error) {
	root, err := handoffRepoRoot()
	if err != nil {
		return "", err
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Stat(abs); err != nil {
		return "", fmt.Errorf("件不存在：%s", rel)
	}
	return abs, nil
}

// handoffCountLines 数一个件的行数（末行无换行也计一行）。
func handoffCountLines(abs string) (int, error) {
	b, err := os.ReadFile(abs)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	if n == 0 || b[len(b)-1] != '\n' {
		n++
	}
	return n, nil
}

// RunHandoffSelfGate 自检：塞一条假 fact（指向不存在的件:行）进 H 单，
// 校验器必须判红；正常样本必须判绿。任一不符 ⇒ 返回 error 说明闸无效。
// 全程内存样本，不写正式任务账。
func RunHandoffSelfGate() error {
	good := strings.Join([]string{
		"## 交接单（第 1 步 → 第 2 步）",
		"改动面：无仓库改动",
		"判据：1 条 · 过 1 · 未跑 0",
		"关键事实：留空",
		"负结果：无",
		"没做 / 风险：无",
		"待判：无",
		"原始轨迹：~/.zerg/state/task-trace/task-selftest.jsonl（要细节自己读，别复述）",
	}, "\n")
	if problems := ValidateHandoffBrief(good); len(problems) != 0 {
		return fmt.Errorf("自检失败：正常 H 单被判红（闸无效）：%v", problems)
	}
	bad := strings.Join([]string{
		"## 交接单（第 1 步 → 第 2 步）",
		"改动面：无仓库改动",
		"判据：1 条 · 过 1 · 未跑 0",
		"关键事实：probeTTLFromEnv(2 参) 存在（grep 命中 · core/internal/api/definitely-not-here.go:99999）",
		"负结果：无",
		"没做 / 风险：无",
		"待判：无",
		"原始轨迹：~/.zerg/state/task-trace/task-selftest.jsonl（要细节自己读，别复述）",
	}, "\n")
	if problems := ValidateHandoffBrief(bad); len(problems) == 0 {
		return fmt.Errorf("自检失败：假 fact 未被判红（闸无效）")
	}
	return nil
}
