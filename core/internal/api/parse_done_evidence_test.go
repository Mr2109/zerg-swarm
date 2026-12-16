package api

import "testing"

func TestParseDoneEvidenceRejectBoundary(t *testing.T) {
	// 1. 三格不齐（缺 rc 与 reading）⇒ error
	_, err := ParseDoneEvidence("cmd=zerg code find x --path p", "t1", "", "", "")
	if err == nil {
		t.Fatal("assertion 1: expected error for missing rc/reading, got nil")
	}

	// 2. cmd 首词不是 zerg ⇒ error
	_, err = ParseDoneEvidence("cmd=git status · rc=0 · reading=clean", "t1", "", "", "")
	if err == nil {
		t.Fatal("assertion 2: expected error for non-zerg cmd, got nil")
	}

	// 3. 测试件面命令缺「等价读数」⇒ error
	_, err = ParseDoneEvidence("cmd=go test ./x -count=1 · rc=0 · reading=ok", "t1", "", "", "")
	if err == nil {
		t.Fatal("assertion 3: expected error for test cmd without 等价读数, got nil")
	}

	// 4. 三格齐 + zerg 首词 + reading 含 firstEvidenceToken ⇒ nil error
	//    按实现改：reading 须含 cmd 首词 "zerg"（firstEvidenceToken）以通过锚检查
	ev, err := ParseDoneEvidence("cmd=zerg code find x --path p --limit 1 · rc=0 · reading=zerg 命中 1 条", "t1", "", "", "")
	if err != nil {
		t.Fatalf("assertion 4: expected nil error, got %v", err)
	}
	if ev == nil {
		t.Fatal("assertion 4: expected ev != nil, got nil")
	}
}
