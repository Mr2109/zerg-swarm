package api

// judgePattern 判据模式库里的一条规则（五列：id / match / action / since / evidence）。
type judgePattern struct {
	ID       string
	Match    string
	Action   string
	Since    string
	Evidence string
}

// judgePatterns 判据模式库。每条都能在 30 秒内复现，不许写"大概/应该"。
var judgePatterns = []judgePattern{
	{ID: "vacuous-list", Match: "git diff/status/log、ls、zerg show/ls/steps、zerg task diff/ls/show/steps 且无断言", Action: "reject", Since: "2026-11-19", Evidence: "git diff 无改动也 rc=0 ⇒ 空过判 done"},
	{ID: "bad-target-tmp", Match: "断言目标在 /tmp 或仓外", Action: "reject", Since: "2026-11-19", Evidence: "临时目录被清理后判据变噪声"},
	{ID: "test-not-run", Match: "go test -run 但无 -v 与 grep", Action: "reject", Since: "2026-11-19", Evidence: "用例不存在时 go test 输出 [no tests to run] 且 rc=0"},
	{ID: "broad-suite", Match: "go test ./... 或裸 cargo test", Action: "reference", Since: "2026-11-20", Evidence: "全仓测试慢且不定位 ⇒ 只作参考，不计绿"},
	{ID: "proxy-metric", Match: "只验构建（go build/build）而 do 提到行为（清理/重试/轮转/泄漏）", Action: "weak", Since: "2026-11-20", Evidence: "build 过 ≠ 行为对"},
}

// JudgePatternByID 按 id 取规则（判官层与 CLI 只读引用）。
func JudgePatternByID(id string) (judgePattern, bool) {
	for _, p := range judgePatterns {
		if p.ID == id {
			return p, true
		}
	}
	return judgePattern{}, false
}
