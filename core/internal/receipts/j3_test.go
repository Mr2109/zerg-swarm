package receipts

import "testing"

// 稿 §16：Producer 与 Signer 同名 ⇒ 回执不合法。
func TestReceiptNotSelfSigned(t *testing.T) {
	// Producer 与 Signer 相同 ⇒ Verify 返回含 self_signed。
	r := Receipt{
		RoundID:   "r1",
		Producer:  "agent-a",
		Signer:    "agent-a",
		Artifacts: []string{"artifact.txt"},
	}
	problems := Verify(r, func(path string) bool { return true })
	if !hasCode(problems, "self_signed") {
		t.Fatalf("期望含 self_signed，得到 %+v", problems)
	}

	// Done=true 但 Artifacts 空 ⇒ 含 empty_artifacts_when_done。
	r2 := Receipt{
		RoundID:   "r2",
		Producer:  "agent-a",
		Signer:    "agent-b",
		Done:      true,
		Artifacts: []string{},
	}
	problems2 := Verify(r2, func(path string) bool { return true })
	if !hasCode(problems2, "empty_artifacts_when_done") {
		t.Fatalf("期望含 empty_artifacts_when_done，得到 %+v", problems2)
	}

	// artifacts 指向不存在的件 ⇒ 含 missing_artifact（exists 回调返回 false）。
	r3 := Receipt{
		RoundID:   "r3",
		Producer:  "agent-a",
		Signer:    "agent-b",
		Artifacts: []string{"missing.txt"},
	}
	problems3 := Verify(r3, func(path string) bool { return false })
	if !hasCode(problems3, "missing_artifact") {
		t.Fatalf("期望含 missing_artifact，得到 %+v", problems3)
	}
}

func hasCode(problems []Problem, code string) bool {
	for _, p := range problems {
		if p.Code == code {
			return true
		}
	}
	return false
}
