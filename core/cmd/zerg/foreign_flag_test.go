package main

import "testing"

func TestForeignFlagDeterministic(t *testing.T) {
	// 1. kv 里只有 own 里的键 ⇒ 返回 ""
	inv1 := &invocation{kv: map[string][]string{"--all": {"x"}}}
	if got := foreignFlag(inv1, "--all"); got != "" {
		t.Fatalf("assert1: want \"\", got %q", got)
	}

	// 2. kv 里有一个外来键 "--zzz" ⇒ 返回 "--zzz"
	inv2 := &invocation{kv: map[string][]string{"--zzz": {"x"}}}
	if got := foreignFlag(inv2, "--all"); got != "--zzz" {
		t.Fatalf("assert2: want \"--zzz\", got %q", got)
	}

	// 3. kv 里有两个外来键 "--bbb" 与 "--aaa"，own 为空 ⇒ 返回 "--aaa"（字典序第一）
	//    连跑 10 次结果必须相同（防 map 乱序）
	inv3 := &invocation{kv: map[string][]string{"--bbb": {"x"}, "--aaa": {"y"}}}
	first := foreignFlag(inv3)
	if first != "--aaa" {
		t.Fatalf("assert3: want \"--aaa\", got %q (按实现)", first)
	}
	for i := 0; i < 10; i++ {
		if got := foreignFlag(inv3); got != first {
			t.Fatalf("assert3 determinism: iteration %d got %q, want %q", i, got, first)
		}
	}

	// 4. 若第 3 条与实现不符，以真实输出为准改写并注明「按实现」
	//    实现确认：sort.Strings(names) 后取 names[0] ⇒ "--aaa" 正确，无需改写。
}
