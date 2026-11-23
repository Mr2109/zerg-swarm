package persona

import "testing"

func TestStampStable(t *testing.T) {
	a := Stamp("doc", 3, "hello world")
	b := Stamp("doc", 3, "hello world")
	if len(a.SHA) != 16 {
		t.Fatalf("SHA 长度 = %d，want 16", len(a.SHA))
	}
	if a.SHA != b.SHA {
		t.Fatalf("同输入两次 SHA 不同: %q vs %q", a.SHA, b.SHA)
	}
}

func TestBodyChangedWithoutBumpRejected(t *testing.T) {
	old := Stamp("doc", 1, "v1 body")
	new := Stamp("doc", 1, "v2 body")
	bumped, why := Compare(old, new)
	if bumped {
		t.Fatalf("bumped = true，want false")
	}
	if !contains(why, "提示改动必须带版本号") {
		t.Fatalf("why = %q，want 含「提示改动必须带版本号」", why)
	}
}

func TestVersionBumpAllowed(t *testing.T) {
	old := Stamp("doc", 1, "same body")
	new := Stamp("doc", 2, "same body")
	bumped, why := Compare(old, new)
	if !bumped {
		t.Fatalf("bumped = false，want true")
	}
	if why != "" {
		t.Fatalf("why = %q，want 空串", why)
	}
}

func TestDifferentNameNotComparable(t *testing.T) {
	old := Stamp("doc-a", 1, "body")
	new := Stamp("doc-b", 2, "body")
	bumped, why := Compare(old, new)
	if bumped {
		t.Fatalf("bumped = true，want false")
	}
	if !contains(why, "不可比") {
		t.Fatalf("why = %q，want 含「不可比」", why)
	}
}

func TestNoChange(t *testing.T) {
	a := Stamp("doc", 1, "body")
	b := Stamp("doc", 1, "body")
	bumped, why := Compare(a, b)
	if bumped {
		t.Fatalf("bumped = true，want false")
	}
	if !contains(why, "无变化") {
		t.Fatalf("why = %q，want 含「无变化」", why)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return len(sub) == 0
}
