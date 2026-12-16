package loopcore

import (
	"errors"
	"fmt"
	"testing"
)

type fakeKind struct{}

func (f *fakeKind) Error() string    { return "x" }
func (f *fakeKind) ExitKind() string { return "my_kind" }

func TestExitKindOf(t *testing.T) {
	// 1. 直接实现接口
	if got := exitKindOf(&fakeKind{}); got != "my_kind" {
		t.Fatalf("direct: got %q, want %q", got, "my_kind")
	}

	// 2. 包装后仍认（errors.As）
	wrapped := fmt.Errorf("wrap: %w", &fakeKind{})
	if got := exitKindOf(wrapped); got != "my_kind" {
		t.Fatalf("wrapped: got %q, want %q", got, "my_kind")
	}

	// 3. 普通错误返回空串
	if got := exitKindOf(errors.New("plain")); got != "" {
		t.Fatalf("plain: got %q, want %q", got, "")
	}
}
