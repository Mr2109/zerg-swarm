package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestBlockedRedsParsing(t *testing.T) {
	dir := t.TempDir()
	content := "gate74\tcause_missing\t1\tsrc not found\tgo test ./...\textra\n" +
		"gate75\tcause_stale\t2\t-\t-\textra\n"
	if err := os.WriteFile(filepath.Join(dir, "results.cause.tsv"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	got := blockedReds(dir)
	if len(got) != 2 {
		t.Fatalf("want 2 items, got %d", len(got))
	}

	if got[0].Step != "gate74" || got[0].Cause != "cause_missing" || got[0].RC != "1" ||
		got[0].Why != "src not found" || got[0].Repro != "go test ./..." {
		t.Fatalf("row1 mismatch: %+v", got[0])
	}

	if got[1].Step != "gate75" || got[1].Cause != "cause_stale" || got[1].RC != "2" ||
		got[1].Why != "" || got[1].Repro != "" {
		t.Fatalf("row2 mismatch: %+v", got[1])
	}
}

func TestBlockedRedsMissingFile(t *testing.T) {
	dir := t.TempDir()
	got := blockedReds(dir)
	if got == nil {
		t.Fatal("expected non-nil empty slice, got nil")
	}
	if len(got) != 0 {
		t.Fatalf("want 0 items, got %d", len(got))
	}
}

func TestBlockedRedsSkipsGreenSteps(t *testing.T) {
	// ★ 2026-12-08 实测缺陷：侧车按**全部步**落行（真档 193 行里 41 行 rc=0 的 PASS、146 行 rc 空）
	//   ⇒ 不过滤就会把绿步写成红因（实测回执写了 44 条 blockers，真红只有 6 条）。
	dir := t.TempDir()
	content := "green1\tUNCLASSIFIED\t0\t-\tcd x && gofmt -l .\tfalse\n" + // rc=0 ⇒ 绿步，不算红
		"blank\tUNCLASSIFIED\t\t-\t-\tfalse\n" + // rc 空 ⇒ 残行，不算红
		"red1\tcause_missing\t1\tsrc not found\tgo test ./...\tfalse\n" +
		"red2\tunclassified\t2\t-\t-\tfalse\n" // rc=2（不给结论）也算红
	if err := os.WriteFile(filepath.Join(dir, "results.cause.tsv"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got := blockedReds(dir)
	if len(got) != 2 {
		t.Fatalf("只应留 2 条真红（rc=1 / rc=2），got %d：%+v", len(got), got)
	}
	for _, r := range got {
		if r.RC == "" || r.RC == "0" {
			t.Fatalf("绿步/残行混进红因：%+v", r)
		}
	}
	if got[0].Step != "red1" || got[1].Step != "red2" {
		t.Fatalf("顺序/内容不符：%+v", got)
	}
}

func TestEmitRedsJSON(t *testing.T) {
	dir := t.TempDir()
	content := "gate74\tcause_missing\t1\tsrc not found\tgo test ./...\textra\n" +
		"gate75\tcause_stale\t2\t-\t-\textra\n"
	if err := os.WriteFile(filepath.Join(dir, "results.cause.tsv"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	inv := &invocation{jsonGiven: true, fields: []string{"reds"}}
	if !emitRedsJSON(&buf, inv, dir) {
		t.Fatal("expected emitRedsJSON to return true")
	}

	var parsed map[string]any
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	reds, ok := parsed["reds"]
	if !ok {
		t.Fatal("top-level key 'reds' missing")
	}
	arr, ok := reds.([]any)
	if !ok {
		t.Fatal("'reds' is not an array")
	}
	if len(arr) != 2 {
		t.Fatalf("want 2 reds in JSON, got %d", len(arr))
	}

	buf.Reset()
	inv2 := &invocation{jsonGiven: true, fields: []string{"head"}}
	if emitRedsJSON(&buf, inv2, dir) {
		t.Fatal("expected emitRedsJSON to return false for fields=[head]")
	}
	if buf.Len() != 0 {
		t.Fatalf("expected empty stdout, got %q", buf.String())
	}
}
