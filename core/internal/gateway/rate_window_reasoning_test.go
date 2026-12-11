package gateway

import "testing"

// rate_window_reasoning_test.go — S28: reasoning_tokens counted into output side.

func TestReasoningTokensAddedToOutput(t *testing.T) {
	body := []byte(`{"usage":{"prompt_tokens":100,"completion_tokens":15,"completion_tokens_details":{"reasoning_tokens":500}}}`)
	got := extractUsageTokensFromBytes(body)
	if got != 515 {
		t.Fatalf("completion(15)+reasoning(500)=515, got %d", got)
	}
}

func TestReasoningTokensAbsentDefaultsZero(t *testing.T) {
	body := []byte(`{"usage":{"prompt_tokens":100,"completion_tokens":15}}`)
	got := extractUsageTokensFromBytes(body)
	if got != 15 {
		t.Fatalf("no reasoning_tokens should return completion only (15), got %d", got)
	}
}
