package quota

import (
	"strings"
	"testing"
	"time"
)

func TestShowMentionsRelax(t *testing.T) {
	// 判据 1: 空库 ⇒ 不含「放宽」
	store1, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	_, ok1, err := store1.ActiveRelax("m1", "daily", time.Now().Unix())
	if err != nil {
		t.Fatalf("ActiveRelax: %v", err)
	}
	d1 := ShowData{
		Model: "m1", Machine: "test", Tier: "P1",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Asia/Shanghai", Used: 100, Limit: 1000,
		UsedInMemory: 100, UsedInDB: 100, HitRule: "default",
	}
	if ok1 {
		d1.RelaxLimit = 5000
	}
	out1 := FormatShow(d1)
	if strings.Contains(out1, "放宽") {
		t.Fatalf("判据1 fail: 空库不应含放宽:\n%s", out1)
	}

	// 判据 2: AddRelax 之后 ⇒ 含「临时放宽」
	store2, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := store2.AddRelax("m1", "daily", 5000, 3600, "测试", "t"); err != nil {
		t.Fatalf("AddRelax: %v", err)
	}
	limit2, ok2, err := store2.ActiveRelax("m1", "daily", time.Now().Unix())
	if err != nil {
		t.Fatalf("ActiveRelax: %v", err)
	}
	if !ok2 {
		t.Fatalf("判据2 fail: AddRelax 后应取到 relax")
	}
	d2 := ShowData{
		Model: "m1", Machine: "test", Tier: "P1",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Asia/Shanghai", Used: 100, Limit: 1000,
		UsedInMemory: 100, UsedInDB: 100, HitRule: "default",
		RelaxLimit: limit2,
	}
	out2 := FormatShow(d2)
	if !strings.Contains(out2, "临时放宽") {
		t.Fatalf("判据2 fail: 应含「临时放宽」:\n%s", out2)
	}

	// 判据 3: 过期 ⇒ 不含「放宽」
	store3, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := store3.AddRelax("m1", "daily", 5000, 1, "测试", "t"); err != nil {
		t.Fatalf("AddRelax: %v", err)
	}
	time.Sleep(1200 * time.Millisecond)
	_, ok3, err := store3.ActiveRelax("m1", "daily", time.Now().Unix())
	if err != nil {
		t.Fatalf("ActiveRelax: %v", err)
	}
	d3 := ShowData{
		Model: "m1", Machine: "test", Tier: "P1",
		Window: "daily", WindowStart: 1767139200, WindowEnd: 1767225600,
		Zone: "Asia/Shanghai", Used: 100, Limit: 1000,
		UsedInMemory: 100, UsedInDB: 100, HitRule: "default",
	}
	if ok3 {
		d3.RelaxLimit = 5000
	}
	out3 := FormatShow(d3)
	if strings.Contains(out3, "放宽") {
		t.Fatalf("判据3 fail: 过期后不应含放宽:\n%s", out3)
	}
}
