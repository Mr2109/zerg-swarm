package contract

import (
	"encoding/json"
	"os"
	"testing"
)

// ReceiptSchema 是 chat-receipt.json 的形状真源（只读子集）。
type ReceiptSchema struct {
	Schema         string   `json:"schema"`
	RequiredFields []string `json:"required_fields"`
	Rules          []string `json:"rules"`
}

// TestChatReceiptSchemaHasRequiredFields 校验子对话回执 schema 真源：
// schema 字符串正确、五个必填字段全在、rules 长度 == 3。
// 只读包目录下的 chat-receipt.json，不改任何既有 Go 件。
func TestChatReceiptSchemaHasRequiredFields(t *testing.T) {
	want := []string{"done", "artifacts", "rc", "evidence_ptr", "one_line"}

	raw, err := os.ReadFile("chat-receipt.json")
	if err != nil {
		t.Fatalf("读 chat-receipt.json: %v", err)
	}

	var s ReceiptSchema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("chat-receipt.json 解不动: %v", err)
	}

	if s.Schema != "zerg/chat-receipt/v1" {
		t.Fatalf("schema = %q，要 zerg/chat-receipt/v1", s.Schema)
	}

	if len(s.RequiredFields) != len(want) {
		t.Fatalf("required_fields 长度 = %d，要 %d (%v)", len(s.RequiredFields), len(want), s.RequiredFields)
	}
	for _, f := range want {
		if !strInSlice(s.RequiredFields, f) {
			t.Errorf("required_fields 缺 %q，现有 %v", f, s.RequiredFields)
		}
	}

	if len(s.Rules) != 3 {
		t.Fatalf("rules 长度 = %d，要 3 (%v)", len(s.Rules), s.Rules)
	}
}

func strInSlice(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}
