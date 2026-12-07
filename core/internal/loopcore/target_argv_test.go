package loopcore

// target_argv_test.go —— 族级判据的「argv 形态取目标」（2026-12-07 · MN 审计发现）。
//
// 病灶：`zerg` 单工具面走 `command`/`argv`，原 toolTargetOf 只认 path/file/target/cmd ⇒
// 目标恒空 ⇒ round_budget.go:236 的族级档整条不生效。恰好「一遍遍敲稍微改一点的命令」
// 是最会打转的会话（LD 36 轮/45 次调用），却被这条判据完全放过。

import (
	"encoding/json"
	"testing"
)

func callKeyOf(name string, args map[string]any) string {
	b, _ := json.Marshal(args)
	return name + "|" + string(b)
}

func TestToolTargetFromArgvArray(t *testing.T) {
	k := callKeyOf("zerg", map[string]any{"argv": []any{"zerg", "fs", "write", "/tmp/a.md", "--yes"}})
	if got := toolTargetOf(k); got != "fs write /tmp/a.md" {
		t.Fatalf("argv 数组应取「动词 + 首个实参」= fs write /tmp/a.md，实得 %q", got)
	}
}

func TestToolTargetFromCommandString(t *testing.T) {
	k := callKeyOf("zerg", map[string]any{"command": "zerg code show core/a.go --range 1-20"})
	if got := toolTargetOf(k); got != "code show core/a.go" {
		t.Fatalf("command 串应取 code show core/a.go，实得 %q", got)
	}
}

func TestToolTargetFromArgvJSONString(t *testing.T) {
	k := callKeyOf("zerg", map[string]any{"argv": `["zerg","gap","add","--symptom","x"]`})
	if got := toolTargetOf(k); got != "gap add x" {
		t.Fatalf("argv JSON 串应取 gap add x（动词对 + 首个实参），实得 %q", got)
	}
}

// 负控位：既没有路径类参数、也没有 command/argv ⇒ 目标必须为空（交回轮级，别乱判空转）。
func TestToolTargetEmptyWithoutRecognizableArgs(t *testing.T) {
	k := callKeyOf("some_tool", map[string]any{"q": "hello"})
	if got := toolTargetOf(k); got != "" {
		t.Fatalf("无可识别目标时应为空，实得 %q", got)
	}
}
