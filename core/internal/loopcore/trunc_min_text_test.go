package loopcore

import (
	"strings"
	"testing"
)

func TestTruncMinTextGate(t *testing.T) {
	// 1. 常量口径锁定
	if truncRetryMinText != 200 {
		t.Fatalf("truncRetryMinText = %d, want 200", truncRetryMinText)
	}

	// 2. 空白不算字
	if meaningfulLen("   \t") != 0 {
		t.Fatalf("meaningfulLen(\"   \\t\") = %d, want 0", meaningfulLen("   \t"))
	}

	// 3. 199字 < 200, 200字 >= 200
	if meaningfulLen(strings.Repeat("字", 199)) >= truncRetryMinText {
		t.Fatalf("meaningfulLen(199字) = %d, want < %d", meaningfulLen(strings.Repeat("字", 199)), truncRetryMinText)
	}
	if meaningfulLen(strings.Repeat("字", 200)) < truncRetryMinText {
		t.Fatalf("meaningfulLen(200字) = %d, want >= %d", meaningfulLen(strings.Repeat("字", 200)), truncRetryMinText)
	}
}
