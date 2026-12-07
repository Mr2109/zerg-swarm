package chat

// pipe_hint_test.go —— `|` 被拒时判词必须给**替代写法**（2026-12-07 · Q3a）。
//
// 病灶：只说「不豁免」，读方不知道下一步该干什么（MD 路两次拒执、LD 曾因此打转 36 轮）。

import (
	"strings"
	"testing"
)

func TestPipeRejectionCarriesAlternatives(t *testing.T) {
	bad, hint := zergCmdBannedInArgv([]string{"zerg", "code", "show", "a.go", "--match", "api/sched|queue_by_model"})
	if bad != "|" {
		t.Fatalf("应命中 `|`，实得 %q", bad)
	}
	for _, want := range []string{"两次", "转义", "--pat"} {
		if !strings.Contains(hint, want) {
			t.Fatalf("判词应含替代写法 %q，实得 %q", want, hint)
		}
	}
}

// 负控位：别的禁用字符不该被套上这条管道的提示（提示要指对路）。
func TestOtherBannedSeqKeepsItsOwnHint(t *testing.T) {
	bad, hint := zergCmdBannedInArgv([]string{"zerg", "code", "show", "a.go", "--match", "a;b"})
	if bad != ";" {
		t.Fatalf("应命中 `;`，实得 %q", bad)
	}
	if strings.Contains(hint, "--pat") {
		t.Fatalf("`;` 不该给管道的替代写法，实得 %q", hint)
	}
}
