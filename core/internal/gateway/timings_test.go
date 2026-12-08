package gateway

import (
	"encoding/json"
	"testing"
)

// TestExtractTimingsPromptNOnly locks the gap: when the engine reports
// prompt_n + prompt_per_second but NOT prompt_ms, InTokens must still be > 0.
// Current implementation gates on `PromptN > 0 && PromptMS > 0`, so this test
// is RED until the implementation is fixed.
func TestExtractTimingsPromptNOnly(t *testing.T) {
	body := []byte(`{"timings":{"prompt_n":25,"prompt_per_second":137.5,"predicted_n":32,"predicted_ms":653.8}}`)

	got, ok := extractTimings(body)
	if !ok {
		t.Fatal("extractTimings returned ok=false")
	}

	// Assert: InTokens should be 25 (from prompt_n), even without prompt_ms.
	if got.InTokens <= 0 {
		t.Fatalf("InTokens = %d, want > 0 (prompt_n=25, prompt_ms absent, prompt_per_second=137.5)", got.InTokens)
	}

	// Sanity: the JSON parsed correctly.
	var raw struct {
		Timings struct {
			PromptN         float64 `json:"prompt_n"`
			PromptPerSecond float64 `json:"prompt_per_second"`
		} `json:"timings"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("json parse error: %v", err)
	}
	if raw.Timings.PromptN != 25 || raw.Timings.PromptPerSecond != 137.5 {
		t.Fatalf("raw parse mismatch: prompt_n=%v prompt_per_second=%v", raw.Timings.PromptN, raw.Timings.PromptPerSecond)
	}
}
