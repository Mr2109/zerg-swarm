package main_test

// gap_idea_l1_test.go —— IDEA-2 片判据（2026-12-10）：L1 结构闸 + stderr 载荷 + `--check` JSON。
//
// 四条主判据 + 一条向后兼容判据（这条最容易被后来的改动打破）：
//  ① `--kind` 给了但不在闭集 ⇒ rc=2 且 **stdout 0 字节**（写面口径：话只走 stderr）
//  ② `--kind 缺陷` 缺 `--expected` ⇒ rc=2（缺陷的价值全在「期望是什么」）
//  ③ 现象 > 200 rune ⇒ rc=2 `too_long`
//  ④ `--check --json <字段>` ⇒ rc=0、**末行**是单行 JSON、`preserved=true`、池件零改动
//  ⑤ **缺 `--kind` 不拒**（既有调用方都不带它，硬拒会把扫描链/门判红一并打死）⇒ rc=0 且真落一行

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestIdea2_BadKindIsUsageError(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	before := idea1PoolSHA(t, state)
	rc, out, errb := t59Run(t, "gap", "idea", "add", "--kind", "拍脑袋", "--symptom", "现象一句", "--yes")
	if rc != 2 {
		t.Fatalf("坏 kind 应退 2，实得 %d", rc)
	}
	if out != "" {
		t.Fatalf("写面口径要求 stdout 恒 0 字节，实得 %d 字节：%q", len(out), out)
	}
	if !strings.Contains(errb, "bad_kind") {
		t.Fatalf("stderr 应点名 code=bad_kind，实得:\n%s", errb)
	}
	if after := idea1PoolSHA(t, state); after != before {
		t.Fatalf("拒执却动了池面：%s → %s", before, after)
	}
}

func TestIdea2_DefectRequiresExpected(t *testing.T) {
	f := &t59Fake{}
	t59Env(t, f)
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--kind", "缺陷", "--symptom", "现象一句", "--yes"); rc != 2 || !strings.Contains(errb, "missing_expected") {
		t.Fatalf("缺陷缺 expected 应 rc=2 且点名 missing_expected，实得 rc=%d\n%s", rc, errb)
	}
	// 反向：给了 expected 就放行（否则闸变成"缺陷永远进不来"）
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--kind", "缺陷", "--symptom", "现象一句", "--expected", "应该返回 0", "--yes"); rc != 0 {
		t.Fatalf("缺陷 + expected 应放行，实得 %d\n%s", rc, errb)
	}
}

func TestIdea2_TooLongSymptom(t *testing.T) {
	f := &t59Fake{}
	t59Env(t, f)
	long := strings.Repeat("长", 201)
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--kind", "优化", "--symptom", long, "--yes"); rc != 2 || !strings.Contains(errb, "too_long") {
		t.Fatalf("201 字应 rc=2 且点名 too_long，实得 rc=%d\n%s", rc, errb)
	}
}

func TestIdea2_CheckJSONLastLine(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	before := idea1PoolSHA(t, state)
	rc, out, errb := t59Run(t, "gap", "idea", "add", "--check", "--json", "cid,source,fp", "--kind", "优化", "--symptom", "现象一句")
	if rc != 0 {
		t.Fatalf("--check 应退 0，实得 %d\n%s", rc, errb)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	last := lines[len(lines)-1]
	var obj map[string]any
	if err := json.Unmarshal([]byte(last), &obj); err != nil {
		t.Fatalf("末行应是单行 JSON，实得 %q（err=%v）", last, err)
	}
	if obj["preserved"] != true {
		t.Fatalf("preserved 必须为 true（check 零写盘），实得 %v", obj["preserved"])
	}
	if s, _ := obj["pool_sha256"].(string); s == "" {
		t.Fatalf("pool_sha256 不能为空，实得 %v", obj["pool_sha256"])
	}
	if after := idea1PoolSHA(t, state); after != before {
		t.Fatalf("--check 动了池面：%s → %s", before, after)
	}
}

// TestIdea2_MissingKindStillAccepted —— 向后兼容：既有调用方不带 --kind，**不许被打死**。
func TestIdea2_MissingKindStillAccepted(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--symptom", "老写法一句", "--yes"); rc != 0 {
		t.Fatalf("缺 --kind 必须放行（向后兼容），实得 %d\n%s", rc, errb)
	}
	if rows := t59Pool(t, state); len(rows) != 1 {
		t.Fatalf("应落 1 行，实得 %d 行", len(rows))
	}
}
