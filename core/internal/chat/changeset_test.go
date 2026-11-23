package chat

import "testing"

func TestBuildChangeSetFilters(t *testing.T) {
	seen := []string{"r1", "r2", "r1"}
	cur := []ReceiptRef{
		{RoundID: "r1"},
		{RoundID: "r2"},
		{RoundID: "r3"},
		{RoundID: "r3"},
		{RoundID: "r4"},
	}
	cs := BuildChangeSet(seen, cur)

	if len(cs.Fresh) != 2 {
		t.Fatalf("Fresh 长度 = %d，期望 2", len(cs.Fresh))
	}
	if cs.Fresh[0].RoundID != "r3" || cs.Fresh[1].RoundID != "r4" {
		t.Fatalf("Fresh 内容 = %+v，期望 [r3 r4]", cs.Fresh)
	}
	if cs.Count != 2 {
		t.Fatalf("Count = %d，期望 2", cs.Count)
	}
}

func TestBuildChangeSetDigestStable(t *testing.T) {
	seen := []string{}
	cur := []ReceiptRef{
		{RoundID: "a"},
		{RoundID: "b"},
	}
	cs1 := BuildChangeSet(seen, cur)
	cs2 := BuildChangeSet(seen, cur)

	if cs1.Digest != cs2.Digest {
		t.Fatalf("同一输入 Digest 不稳定：%q vs %q", cs1.Digest, cs2.Digest)
	}
	if len(cs1.Digest) != 16 {
		t.Fatalf("Digest 长度 = %d，期望 16", len(cs1.Digest))
	}

	other := []ReceiptRef{
		{RoundID: "a"},
		{RoundID: "c"},
	}
	cs3 := BuildChangeSet(seen, other)
	if cs1.Digest == cs3.Digest {
		t.Fatalf("不同输入 Digest 应不同：%q", cs1.Digest)
	}
}

func TestBuildChangeSetEmpty(t *testing.T) {
	seen := []string{"r1", "r2"}
	cur := []ReceiptRef{
		{RoundID: "r1"},
		{RoundID: "r2"},
	}
	cs := BuildChangeSet(seen, cur)

	if cs.Count != 0 {
		t.Fatalf("Count = %d，期望 0", cs.Count)
	}
	if len(cs.Fresh) != 0 {
		t.Fatalf("Fresh 长度 = %d，期望 0", len(cs.Fresh))
	}
	if cs.Digest != "" {
		t.Fatalf("Digest = %q，期望空串", cs.Digest)
	}
}
