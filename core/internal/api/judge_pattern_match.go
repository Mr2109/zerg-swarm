package api

import "strings"

// JudgePatternViolation 给一条判据命令匹配模式库规则，返回命中的规则 id。
//
// 单一真源：id 一律取自 JudgePatternByID 能查到的注册表（judge_patterns.go），
// 这里只做「什么样的命令命中哪条」，不再复制规则说明。
func JudgePatternViolation(cmd string) (string, bool) {
	c := strings.TrimSpace(cmd)
	if c == "" {
		return "vacuous-list", true
	}
	// test-not-run 必须先判：它是 vacuous 的一种，但 id 要能区分（见 G14 实测）。
	if strings.Contains(c, "go test") && strings.Contains(c, "-run") &&
		(!strings.Contains(c, "-v") || !strings.Contains(c, "grep")) {
		return "test-not-run", true
	}
	// broad-suite 是"参考级"，要先于 vacuous 判：全仓测试不定位、不计绿。
	if strings.Contains(c, "go test ./...") || strings.HasPrefix(strings.TrimSpace(c), "cargo test") {
		return "broad-suite", true
	}
	if stepCheckBadTarget(c) {
		return "bad-target-tmp", true
	}
	if stepCheckVacuous(c) {
		return "vacuous-list", true
	}
	// 只验构建而 do 提到行为 —— 由调用方给 do 文本时另判，这里只看命令形态。
	if strings.HasPrefix(c, "go build") || c == "build" {
		return "proxy-metric", true
	}
	return "", false
}

