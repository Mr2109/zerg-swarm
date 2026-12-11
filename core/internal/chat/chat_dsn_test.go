package chat

import "testing"

func TestChatDSN(t *testing.T) {
	if got := chatDSN("/tmp/a.db"); got != "/tmp/a.db?_pragma=busy_timeout(5000)" {
		t.Errorf("chatDSN(/tmp/a.db) = %q, want %q", got, "/tmp/a.db?_pragma=busy_timeout(5000)")
	}
	if got := chatDSN("/tmp/a.db?mode=ro"); got != "/tmp/a.db?mode=ro" {
		t.Errorf("chatDSN(/tmp/a.db?mode=ro) = %q, want %q", got, "/tmp/a.db?mode=ro")
	}
	if got := chatDSN(""); got != "?_pragma=busy_timeout(5000)" {
		t.Errorf("chatDSN(\"\") = %q, want %q", got, "?_pragma=busy_timeout(5000)")
	}
}
