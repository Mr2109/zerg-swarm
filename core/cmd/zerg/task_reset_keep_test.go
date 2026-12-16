package main

import "testing"

// TestTaskResetKeepStructureFlag —— G15 判据：`task reset --keep-structure` 必须被解析器认。
//
// 病灶：帮助串里写着这个旗标，名字表/布尔表都没登记 ⇒ 一律退 2「未知旗标」；
// 而实现读的是 flagVal（未写 kv ⇒ 永远读空），所以「保留结构」这个档实际上**不可达**。
func TestTaskResetKeepStructureFlag(t *testing.T) {
	inv, err := parseInvocation([]string{"task", "reset", "task-123", "--keep-structure", "--dry-run"})
	if err != nil {
		t.Fatalf("`task reset --keep-structure` 应被接受，实得错误：%v", err)
	}
	if got := inv.flagVal("--keep-structure"); got == "" {
		t.Fatal("--keep-structure 解析通过但值读不到 ⇒ cmdTaskResetGuarded 里 keep 恒 false（档不可达）")
	}
	if !inv.dryRun {
		t.Fatal("--dry-run 应同时被识别")
	}

	// 对照：不带该旗标时读到空（默认「连结构一起清」）
	inv2, err := parseInvocation([]string{"task", "reset", "task-123", "--dry-run"})
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if got := inv2.flagVal("--keep-structure"); got != "" {
		t.Fatalf("未给旗标时值应为空，实得 %q", got)
	}
}

// TestTaskResetKeepProgressFlag —— 治本⑥：`task reset --keep-progress` 必须被解析器认（布尔写 kv）。
func TestTaskResetKeepProgressFlag(t *testing.T) {
	inv, err := parseInvocation([]string{"task", "reset", "task-123", "--keep-progress", "--dry-run"})
	if err != nil {
		t.Fatalf("`task reset --keep-progress` 应被接受，实得错误：%v", err)
	}
	if got := inv.flagVal("--keep-progress"); got == "" {
		t.Fatal("--keep-progress 解析通过但值读不到 ⇒ 续跑档不可达")
	}
	inv2, err := parseInvocation([]string{"task", "reset", "task-123", "--dry-run"})
	if err != nil {
		t.Fatalf("parseInvocation: %v", err)
	}
	if got := inv2.flagVal("--keep-progress"); got != "" {
		t.Fatalf("未给旗标时值应为空，实得 %q", got)
	}
}
