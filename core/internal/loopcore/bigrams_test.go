package loopcore

import "testing"

func TestBodyBigramsAndJaccard(t *testing.T) {
	// 1. bodyBigrams("ab") 恰含一个元素
	got := bodyBigrams("ab")
	if len(got) != 1 || !got["ab"] {
		t.Fatalf("assert1: bodyBigrams(\"ab\") = %v, want exactly {\"ab\"}", got)
	}

	// 2. bodyBigrams("a b") 与 bodyBigrams("ab") 等长（空白被去掉）
	if len(bodyBigrams("a b")) != len(bodyBigrams("ab")) {
		t.Fatalf("assert2: len(bodyBigrams(\"a b\"))=%d != len(bodyBigrams(\"ab\"))=%d",
			len(bodyBigrams("a b")), len(bodyBigrams("ab")))
	}

	// 3. jaccardSet(nil, nil) == 0（两个空集不算完全相似）
	if jaccardSet(nil, nil) != 0 {
		t.Fatalf("assert3: jaccardSet(nil,nil) = %v, want 0", jaccardSet(nil, nil))
	}

	// 4. 相同集合 Jaccard == 1.0；一个字符差异的短串 < 1.0
	a := bodyBigrams("abc")
	b := bodyBigrams("abc")
	if jaccardSet(a, b) != 1.0 {
		t.Fatalf("assert4a: jaccardSet(same,same) = %v, want 1.0", jaccardSet(a, b))
	}
	c := bodyBigrams("abd")
	if jaccardSet(a, c) >= 1.0 {
		t.Fatalf("assert4b: jaccardSet(\"abc\",\"abd\") = %v, want < 1.0", jaccardSet(a, c))
	}
}
