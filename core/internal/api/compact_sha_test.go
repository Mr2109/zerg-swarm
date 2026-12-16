package api

import "testing"

func TestCompactSHA256(t *testing.T) {
	// 1. 确定性：同字符串连算两次必须相等
	a := compactSHA256("hello")
	b := compactSHA256("hello")
	if a != b {
		t.Fatalf("determinism: %s != %s", a, b)
	}

	// 2. 内容敏感：不同字符串必须产生不同指纹
	if compactSHA256("甲") == compactSHA256("乙") {
		t.Fatal("content-sensitive: 甲 and 乙 produced same hash")
	}

	// 3. 空串也有 64 位 hex
	if len(compactSHA256("")) != 64 {
		t.Fatalf("empty string hash length = %d, want 64", len(compactSHA256("")))
	}
}
