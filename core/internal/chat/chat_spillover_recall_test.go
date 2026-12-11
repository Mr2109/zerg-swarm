package chat

import (
	"os"
	"testing"
)

func TestRecallSpillRoundTrip(t *testing.T) {
	content := "甲乙丙"
	path, err := spillToolResult(content)
	if err != nil {
		t.Fatalf("spillToolResult: %v", err)
	}
	got, err := RecallSpill(path)
	if err != nil {
		t.Fatalf("RecallSpill: %v", err)
	}
	if got != content {
		t.Fatalf("got %q, want %q", got, content)
	}
}

func TestRecallSpillCollision(t *testing.T) {
	content := "甲乙丙" // 9 bytes UTF-8
	path, err := spillToolResult(content)
	if err != nil {
		t.Fatalf("spillToolResult: %v", err)
	}
	// 等长不同内容（丁戊己 = 9 bytes UTF-8）
	different := "丁戊己"
	if len(different) != len(content) {
		t.Fatalf("length mismatch: %d vs %d", len(different), len(content))
	}
	if err := os.WriteFile(path, []byte(different), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	_, err = RecallSpill(path)
	if err == nil {
		t.Fatal("expected error for content mismatch, got nil")
	}
}

func TestRecallSpillNotExist(t *testing.T) {
	_, err := RecallSpill("/nonexistent/path/abc123.txt")
	if err == nil {
		t.Fatal("expected error for non-existent path, got nil")
	}
}
