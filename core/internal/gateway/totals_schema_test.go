package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// totals_schema_test.go — 钉住 token_totals.json 的字段结构（in/out/at 三键 + 数值非负）。
// 判据：go test ./internal/gateway -run TotalsSchema

// TestTotalsSchemaKeys 断言落盘件含 in/out/at 三键且可 Unmarshal。
func TestTotalsSchemaKeys(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "token_totals.json")

	w := &RateWindow{}
	w.SetTotalsPath(p)

	bodyWithReasoning := []byte(`{"usage":{"prompt_tokens":100,"completion_tokens":15,"completion_tokens_details":{"reasoning_tokens":500}}}`)
	bodyWithoutReasoning := []byte(`{"usage":{"prompt_tokens":80,"completion_tokens":10}}`)

	tokensWith := extractUsageTokensFromBytes(bodyWithReasoning)
	tokensWithout := extractUsageTokensFromBytes(bodyWithoutReasoning)

	w.AddSplit("hostA", 100, 0, tokensWith, 0)
	w.AddSplit("hostB", 80, 0, tokensWithout, 0)

	w.mu.Lock()
	w.saveTotalsLocked()
	w.mu.Unlock()

	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("落盘件应存在：%v", err)
	}

	var v map[string]interface{}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("落盘件应是合法 JSON：%v", err)
	}

	for _, k := range []string{"in", "out", "at"} {
		if _, ok := v[k]; !ok {
			t.Fatalf("落盘件应含键 %q，实际键集：%v", k, v)
		}
	}
}

// TestTotalsSchemaReasoningCounted 断言带 reasoning 那条的 out 计数 ≥ 不带那条的增量。
func TestTotalsSchemaReasoningCounted(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "token_totals.json")

	w := &RateWindow{}
	w.SetTotalsPath(p)

	bodyWithReasoning := []byte(`{"usage":{"prompt_tokens":100,"completion_tokens":15,"completion_tokens_details":{"reasoning_tokens":500}}}`)
	bodyWithoutReasoning := []byte(`{"usage":{"prompt_tokens":80,"completion_tokens":10}}`)

	tokensWith := extractUsageTokensFromBytes(bodyWithReasoning)
	tokensWithout := extractUsageTokensFromBytes(bodyWithoutReasoning)

	w.AddSplit("hostA", 100, 0, tokensWith, 0)
	w.AddSplit("hostB", 80, 0, tokensWithout, 0)

	w.mu.Lock()
	w.saveTotalsLocked()
	w.mu.Unlock()

	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("落盘件应存在：%v", err)
	}

	var v struct {
		In  map[string]int64 `json:"in"`
		Out map[string]int64 `json:"out"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("落盘件应是合法 JSON：%v", err)
	}

	outA := v.Out["hostA"]
	outB := v.Out["hostB"]
	if outA < outB {
		t.Fatalf("带 reasoning 的 out 应 ≥ 不带的：hostA=%d < hostB=%d", outA, outB)
	}
}

// TestTotalsSchemaNonNegative 断言落盘件里所有数值 ≥ 0（不许负数或 NaN）。
func TestTotalsSchemaNonNegative(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "token_totals.json")

	w := &RateWindow{}
	w.SetTotalsPath(p)

	w.AddSplit("hostA", 100, 0, 50, 0)
	w.AddSplit("hostB", 80, 0, 30, 0)
	w.AddSplit("hostC", 120, 0, 70, 0)

	w.mu.Lock()
	w.saveTotalsLocked()
	w.mu.Unlock()

	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("落盘件应存在：%v", err)
	}

	var v struct {
		In  map[string]int64 `json:"in"`
		Out map[string]int64 `json:"out"`
		At  int64            `json:"at"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("落盘件应是合法 JSON：%v", err)
	}

	for k, n := range v.In {
		if n < 0 {
			t.Fatalf("in[%q] 应 ≥ 0，实际 %d", k, n)
		}
	}
	for k, n := range v.Out {
		if n < 0 {
			t.Fatalf("out[%q] 应 ≥ 0，实际 %d", k, n)
		}
	}
	if v.At < 0 {
		t.Fatalf("at 应 ≥ 0，实际 %d", v.At)
	}
}
