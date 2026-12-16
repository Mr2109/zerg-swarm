package receipts

import (
	"strings"
	"testing"
)

// existsStub 按给定路径集合判定存在性（空集合 = 都不存在）。
func existsStub(paths ...string) func(string) bool {
	set := make(map[string]bool, len(paths))
	for _, p := range paths {
		set[p] = true
	}
	return func(path string) bool { return set[path] }
}

// 干净回执：Producer 与 Signer 不同、Done=true、1 个存在产物、OneLine 短。
func TestVerify_CleanReceipt(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "b",
		Done:      true,
		Artifacts: []string{"artifact.txt"},
		OneLine:   "ok",
	}
	problems := Verify(r, existsStub("artifact.txt"))
	if !OK(problems) {
		t.Fatalf("干净回执应 0 问题，got: %+v", problems)
	}
}

// Signer == Producer ⇒ self_signed。
func TestVerify_SelfSigned(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "a",
		Done:      true,
		Artifacts: []string{"artifact.txt"},
		OneLine:   "ok",
	}
	problems := Verify(r, existsStub("artifact.txt"))
	if len(problems) != 1 || problems[0].Code != "self_signed" {
		t.Fatalf("期望 [self_signed]，got: %+v", problems)
	}
}

// Signer 空 = 外部未签署，本轮不判自签（零问题）。
func TestVerify_EmptySignerNotSelfSigned(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "",
		Done:      true,
		Artifacts: []string{"artifact.txt"},
		OneLine:   "ok",
	}
	problems := Verify(r, existsStub("artifact.txt"))
	if !OK(problems) {
		t.Fatalf("空 Signer 不算自签，应 0 问题，got: %+v", problems)
	}
}

// Done=true 且 Artifacts 为空 ⇒ empty_artifacts_when_done。
func TestVerify_EmptyArtifactsWhenDone(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "b",
		Done:      true,
		Artifacts: nil,
		OneLine:   "ok",
	}
	problems := Verify(r, existsStub())
	if len(problems) != 1 || problems[0].Code != "empty_artifacts_when_done" {
		t.Fatalf("期望 [empty_artifacts_when_done]，got: %+v", problems)
	}
}

// artifact 不存在 ⇒ missing_artifact，且 Detail 含该路径。
func TestVerify_MissingArtifact(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "b",
		Done:      true,
		Artifacts: []string{"ghost.txt"},
		OneLine:   "ok",
	}
	problems := Verify(r, existsStub("other.txt"))
	if len(problems) != 1 || problems[0].Code != "missing_artifact" {
		t.Fatalf("期望 [missing_artifact]，got: %+v", problems)
	}
	if !strings.Contains(problems[0].Detail, "ghost.txt") {
		t.Fatalf("missing_artifact 的 Detail 应含缺失路径，got: %q", problems[0].Detail)
	}
}

// OneLine 150 个中文字符 ⇒ one_line_too_long（按 rune 算，非字节）。
func TestVerify_OneLineTooLong(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "b",
		Done:      true,
		Artifacts: []string{"artifact.txt"},
		OneLine:   strings.Repeat("字", 150),
	}
	problems := Verify(r, existsStub("artifact.txt"))
	if len(problems) != 1 || problems[0].Code != "one_line_too_long" {
		t.Fatalf("期望 [one_line_too_long]，got: %+v", problems)
	}
}

// RoundID 空 ⇒ missing_round_id。
func TestVerify_MissingRoundID(t *testing.T) {
	r := Receipt{
		Producer:  "a",
		Signer:    "b",
		Done:      true,
		Artifacts: []string{"artifact.txt"},
		OneLine:   "ok",
	}
	problems := Verify(r, existsStub("artifact.txt"))
	if len(problems) != 1 || problems[0].Code != "missing_round_id" {
		t.Fatalf("期望 [missing_round_id]，got: %+v", problems)
	}
}

// 多规则同时触发：全部命中且不遗漏。
func TestVerify_MultipleProblems(t *testing.T) {
	r := Receipt{
		RoundID:   "",
		Producer:  "a",
		Signer:    "a",
		Done:      true,
		Artifacts: nil,
		OneLine:   strings.Repeat("字", 150),
	}
	problems := Verify(r, nil)
	codes := make(map[string]bool, len(problems))
	for _, p := range problems {
		codes[p.Code] = true
	}
	want := []string{"missing_round_id", "self_signed", "empty_artifacts_when_done", "one_line_too_long"}
	if len(problems) != len(want) {
		t.Fatalf("期望 %d 个问题，got %d: %+v", len(want), len(problems), problems)
	}
	for _, w := range want {
		if !codes[w] {
			t.Fatalf("缺少问题 %q，got: %+v", w, problems)
		}
	}
}

// 边界：OneLine 恰好 120 个 rune（≤120）不算超长。
func TestVerify_OneLineExactly120RuneOK(t *testing.T) {
	r := Receipt{
		RoundID:   "round-1",
		Producer:  "a",
		Signer:    "b",
		Done:      true,
		Artifacts: []string{"artifact.txt"},
		OneLine:   strings.Repeat("字", 120),
	}
	problems := Verify(r, existsStub("artifact.txt"))
	if !OK(problems) {
		t.Fatalf("120 rune 应不算超长，got: %+v", problems)
	}
}
