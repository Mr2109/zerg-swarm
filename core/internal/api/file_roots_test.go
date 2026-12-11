package api

import "testing"

func TestFileRootsContract(t *testing.T) {
	roots := fileRoots()

	// 1. 恰好五项
	if len(roots) != 5 {
		t.Fatalf("assert1: len(fileRoots()) = %d, want 5", len(roots))
	}

	// 2. 第一项 ID=="docs" 且 Default==true
	if roots[0].ID != "docs" {
		t.Fatalf("assert2: first ID = %q, want \"docs\"", roots[0].ID)
	}
	if !roots[0].Default {
		t.Fatalf("assert2: first Default = false, want true")
	}

	// 3. 五项 ID 互不相同且都非空
	seen := make(map[string]bool)
	for i, r := range roots {
		if r.ID == "" {
			t.Fatalf("assert3: roots[%d].ID is empty", i)
		}
		if seen[r.ID] {
			t.Fatalf("assert3: duplicate ID %q at index %d", r.ID, i)
		}
		seen[r.ID] = true
	}

	// 4. 五项 Path 都非空
	for i, r := range roots {
		if r.Path == "" {
			t.Fatalf("assert4: roots[%d].Path is empty", i)
		}
	}
}
