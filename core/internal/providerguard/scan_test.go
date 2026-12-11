package providerguard

import (
	"strings"
	"testing"
)

func TestScanAllowsRefs(t *testing.T) {
	entries := []map[string]string{
		{"id": "p1", "key_ref": "file:/Users/x/.key"},
		{"id": "p2", "key_ref": "env:DEEPSEEK_KEY"},
	}
	if fs := ScanProviders(entries); HasBlocking(fs) {
		t.Fatalf("期望 0 Finding，得到 %+v", fs)
	}
}

func TestScanRejectsPlainKeyRef(t *testing.T) {
	entries := []map[string]string{
		{"id": "p1", "key_ref": "sk-abcdef12345678"},
	}
	fs := ScanProviders(entries)
	if !HasBlocking(fs) {
		t.Fatalf("期望 ≥1 Finding，得到 %+v", fs)
	}
	for _, f := range fs {
		if f.Field != "key_ref" {
			continue
		}
		if strings.Contains(f.Why, "abc") {
			t.Fatalf("Why 不许回显值：%q", f.Why)
		}
	}
}

func TestScanRejectsKeyField(t *testing.T) {
	entries := []map[string]string{
		{"id": "p1", "api_key": "whatever"},
	}
	fs := ScanProviders(entries)
	if !HasBlocking(fs) {
		t.Fatalf("期望 ≥1 Finding，得到 %+v", fs)
	}
	found := false
	for _, f := range fs {
		if f.Field == "api_key" {
			found = true
		}
	}
	if !found {
		t.Fatalf("期望 Field==api_key 的 Finding，得到 %+v", fs)
	}
}

func TestScanDetectsSecretShaped(t *testing.T) {
	entries := []map[string]string{
		{"id": "p1", "base_url": "ghp_0123456789abcdef"},
	}
	fs := ScanProviders(entries)
	if !HasBlocking(fs) {
		t.Fatalf("期望 ≥1 Finding，得到 %+v", fs)
	}
	found := false
	for _, f := range fs {
		if f.Field == "base_url" && strings.Contains(f.Why, "ghp") {
			found = true
		}
	}
	if !found {
		t.Fatalf("期望 Field==base_url 且 Why 含 ghp，得到 %+v", fs)
	}
}

func TestHasBlocking(t *testing.T) {
	if HasBlocking(nil) {
		t.Fatal("空切片应为 false")
	}
	if !HasBlocking([]Finding{{Provider: "x", Field: "y", Why: "z"}}) {
		t.Fatal("一条 Finding 应为 true")
	}
}
