package main

import "testing"

// dedupPairs：**有序对**去重 —— 只压掉完全相同的 pair。
//
// 为什么不做无序：[2]string 是「代表件 → 被并件」，方向有语义
// （报告里要说明"谁并到谁"）。若把 (a,b) 与 (b,a) 当同一对压掉，
// 就会把代表件方向搞反，报告直接说错人。
// 既有 family_gap_dedup_test.go 覆盖 Jaccard/Plan/key/代表件，唯独没覆盖这一步。
func TestDedupPairsUniquePairs(t *testing.T) {
	in := [][2]string{{"a", "b"}, {"a", "b"}, {"c", "d"}, {"c", "d"}}
	out := dedupPairs(in)
	if len(out) != 2 {
		t.Fatalf("完全相同的 pair 应压到 2 对，实得 %d：%v", len(out), out)
	}
	if out[0] != [2]string{"a", "b"} || out[1] != [2]string{"c", "d"} {
		t.Fatalf("应保持首次出现顺序，实得 %v", out)
	}

	// 反向对**不压**：方向即"谁并到谁"，压掉会说错代表件
	rev := dedupPairs([][2]string{{"a", "b"}, {"b", "a"}})
	if len(rev) != 2 {
		t.Fatalf("反向对不应被压掉（方向有语义），实得 %d：%v", len(rev), rev)
	}

	if len(dedupPairs(nil)) != 0 {
		t.Fatal("空输入应得空")
	}
	if len(dedupPairs([][2]string{{"x", "y"}})) != 1 {
		t.Fatal("单对应原样保留")
	}
}
