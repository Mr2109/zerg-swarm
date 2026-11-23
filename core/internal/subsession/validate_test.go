package subsession

import "testing"

// ── 本件自带的小工具 ─────────────────────────────────────────────────────────

// lookupOf 用一张「ID → Ref」表构造 lookup 闭包。
func lookupOf(m map[string]Ref) func(string) (Ref, bool) {
	return func(id string) (Ref, bool) {
		r, ok := m[id]
		return r, ok
	}
}

// ── 表驱动用例（每条一个 t.Run）──────────────────────────────────────────────

func TestValidate(t *testing.T) {
	main := Ref{ID: "main-1", Kind: "main", Parent: ""}
	sub := Ref{ID: "sub-1", Kind: "sub", Parent: "main-1"}
	badKind := Ref{ID: "x", Kind: "weird", Parent: ""}
	mainWithParent := Ref{ID: "main-2", Kind: "main", Parent: "x"}
	subParent := Ref{ID: "sub-0", Kind: "sub", Parent: "main-1"}
	subNoParent := Ref{ID: "sub-2", Kind: "sub", Parent: ""}
	subGhost := Ref{ID: "sub-3", Kind: "sub", Parent: "ghost"}
	grandParent := Ref{ID: "main-1", Kind: "main", Parent: "grand-1"}

	cases := []struct {
		name    string
		r       Ref
		lookup  map[string]Ref
		wantErr bool
	}{
		{"合法主", main, map[string]Ref{"main-1": main}, false},
		{"合法子", sub, map[string]Ref{"main-1": main}, false},
		{"main 带父被拒", mainWithParent, map[string]Ref{"main-2": mainWithParent}, true},
		{"sub 无父被拒", subNoParent, map[string]Ref{}, true},
		{"父不存在被拒", subGhost, map[string]Ref{}, true},
		{"父是 sub 被拒（子套子）", sub, map[string]Ref{"main-1": subParent}, true},
		{"父有父被拒（深度>2）", sub, map[string]Ref{"main-1": grandParent}, true},
		{"非法 kind 被拒", badKind, map[string]Ref{}, true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.r, lookupOf(tc.lookup))
			if tc.wantErr && err == nil {
				t.Fatalf("期望报错，未报错：ref=%+v", tc.r)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("期望通过，却报错：%v", err)
			}
			if tc.wantErr && err != nil {
				t.Logf("（预期）错误文案：%v", err)
			}
		})
	}
}

// TestValidateDeep2Only 补验：深度恰好为 2 级（main→sub→sub）必须被拒。
func TestValidateDeep2Only(t *testing.T) {
	main := Ref{ID: "main-1", Kind: "main", Parent: ""}
	// sub-2 挂到 sub-1 上 → 父是 sub，应触发「子套子」。
	subs := map[string]Ref{
		"main-1": main,
		"sub-1":  {ID: "sub-1", Kind: "sub", Parent: "main-1"},
	}
	err := Validate(Ref{ID: "sub-2", Kind: "sub", Parent: "sub-1"}, lookupOf(subs))
	if err == nil {
		t.Fatalf("期望报错（子套子），未报错")
	}
}
