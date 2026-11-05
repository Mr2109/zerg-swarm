package main

// plan_stale_test.go —— 过期校验三态：不变（过）· 已变（点名 A/B）· 件缺失（也算过期）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanStaleUnchangedChangedMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("造件：%v", err)
	}
	snap, err := planStaleSnapshotOf([]string{path})
	if err != nil {
		t.Fatalf("造快照：%v", err)
	}

	// 一态：不变 ⇒ 过。
	if err := planStaleCheck(snap); err != nil {
		t.Fatalf("件没动却判 stale：%v", err)
	}
	// 大写 sha 也认（比前归一）。
	upper := []planStaleEntry{{Path: path, SHA256: strings.ToUpper(snap[0].SHA256)}}
	if err := planStaleCheck(upper); err != nil {
		t.Fatalf("大写 sha256 该认：%v", err)
	}

	// 二态：变了 ⇒ 点名「已变」＋ 记录值 / 现值。
	if err := os.WriteFile(path, []byte("package main // 别路改过\n"), 0o644); err != nil {
		t.Fatalf("改件：%v", err)
	}
	err = planStaleCheck(snap)
	if err == nil {
		t.Fatalf("件变了却判过 —— stale 没牙")
	}
	for _, want := range []string{"已变", "记录 " + snap[0].SHA256, "现值 "} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("报话缺 %q：%v", want, err)
		}
	}

	// 三态：件没了 ⇒ 也算 stale（删件比改件更狠）。
	if err := os.Remove(path); err != nil {
		t.Fatalf("删件：%v", err)
	}
	err = planStaleCheck(snap)
	if err == nil {
		t.Fatalf("件没了却判过")
	}
	if !strings.Contains(err.Error(), "已不存在") {
		t.Fatalf("报话要点名已不存在：%v", err)
	}

	// 空快照 ⇒ 明确报错（不把「无可核」当「全都对」）。
	if err := planStaleCheck(nil); err == nil {
		t.Fatalf("空快照该报错")
	}
}

func TestPlanStaleReportsEveryBadEntry(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.txt")
	bad := filepath.Join(dir, "bad.txt")
	for _, p := range []string{ok, bad} {
		if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
			t.Fatalf("造件：%v", err)
		}
	}
	snap, err := planStaleSnapshotOf([]string{ok, bad})
	if err != nil {
		t.Fatalf("造快照：%v", err)
	}
	if err := os.WriteFile(bad, []byte("v2"), 0o644); err != nil {
		t.Fatalf("改件：%v", err)
	}
	err = planStaleCheck(snap)
	if err == nil {
		t.Fatalf("有件变了却判过")
	}
	if strings.Contains(err.Error(), ok) {
		t.Fatalf("没动的件不该被点名：%v", err)
	}
	if !strings.Contains(err.Error(), bad) {
		t.Fatalf("变了的件该被点名：%v", err)
	}
}
