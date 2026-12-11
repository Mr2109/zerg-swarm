package decisionlog

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/receipts"
)

// TestLedgerFieldSchema 断言必填字段齐则通过，缺一即报错且点名字段名；
// 并校验机账不许执行方自签（self_signed）。
func TestLedgerFieldSchema(t *testing.T) {
	base := Entry{
		ID:       "d-1",
		Actor:    "agent-1",
		Action:   "decide",
		Why:      "need data",
		Evidence: "log://123",
	}

	// 字段齐 ⇒ 返回 nil。
	if err := base.Validate(); err != nil {
		t.Fatalf("字段齐应返回 nil，得到: %v", err)
	}

	// 逐字段负控：各清空一次，每次都必须返回错误，且文本含该字段名。

	for _, field := range []string{"ID", "Actor", "Action", "Why", "Evidence"} {
		e := base
		switch field {
		case "ID":
			e.ID = ""
		case "Actor":
			e.Actor = ""
		case "Action":
			e.Action = ""
		case "Why":
			e.Why = ""
		case "Evidence":
			e.Evidence = ""
		}
		err := e.Validate()
		if err == nil {
			t.Fatalf("清空 %s 应返回错误，得到 nil", field)
		}
		if !contains(err.Error(), field) {
			t.Fatalf("清空 %s 的错误文本应含字段名 %q，得到: %q", field, field, err.Error())
		}
	}

	// 签名独立性：Producer == Signer ⇒ Verify 的问题码里必须有 self_signed。
	r := receipts.Receipt{Producer: "sub-1", Signer: "sub-1"}
	problems := receipts.Verify(r, func(path string) bool { return true })
	hasSelfSigned := false
	for _, p := range problems {
		if p.Code == "self_signed" {
			hasSelfSigned = true
		}
	}
	if !hasSelfSigned {
		t.Fatalf("期望问题码含 self_signed，得到: %+v", problems)
	}
}

func contains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
