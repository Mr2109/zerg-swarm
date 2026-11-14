package main

import "testing"

func TestNegCtlOverlayJSON(t *testing.T) {
	got := negCtlOverlayJSON("/a/b.go", "/tmp/c.go")
	want := `{"Replace":{"/a/b.go":"/tmp/c.go"}}`
	if got != want {
		t.Fatalf("negCtlOverlayJSON = %q, want %q", got, want)
	}
}

func TestNegCtlApplyReplaceOk(t *testing.T) {
	got, err := negCtlApplyReplace("x=true;", "x=true", "x=false")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "x=false;" {
		t.Fatalf("got %q, want %q", got, "x=false;")
	}
}

func TestNegCtlApplyReplaceZeroTimes(t *testing.T) {
	_, err := negCtlApplyReplace("x=true;", "y=false", "x=false")
	if err == nil {
		t.Fatal("expected err, got nil")
	}
	if got := err.Error(); !stringContains(got, "0 次") {
		t.Fatalf("err = %q, want contains %q", got, "0 次")
	}
}

func TestNegCtlApplyReplaceTwoTimes(t *testing.T) {
	_, err := negCtlApplyReplace("x=true; x=true;", "x=true", "x=false")
	if err == nil {
		t.Fatal("expected err, got nil")
	}
}

func TestNegCtlApplyReplaceEmptyFind(t *testing.T) {
	_, err := negCtlApplyReplace("x=true;", "", "x=false")
	if err == nil {
		t.Fatal("expected err, got nil")
	}
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
