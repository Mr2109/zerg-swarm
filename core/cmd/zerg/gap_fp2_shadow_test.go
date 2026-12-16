package main

// gap_fp2_shadow_test.go —— IDEA-3b 判据（2026-12-10）：影子列**只记账、不改任何行为**。
//
// 三条主判据（对应 Mr2109 拍的 3a/3b 分治）：
//  ① 行号不归一：`:41` 与 `:97` ⇒ fp2 **必须不同**（不同落点是不同缺陷）
//  ② 序号归一：`第3条` 与 `第7条` ⇒ fp2 **必须相同**（序号不是事实的分界）
//  ③ kind 参与指纹：同文本不同 kind ⇒ fp2 **必须不同**
// 外加拿一条"池行零改动"的兜底：影子的全部产出只在 `gap-fp2-shadow.jsonl`。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFP2_LineNumberNotNormalized(t *testing.T) {
	a := gapFP2("缺陷", "gap ls 在 core/cmd/zerg/family_gap.go:41 越界")
	b := gapFP2("缺陷", "gap ls 在 core/cmd/zerg/family_gap.go:97 越界")
	if a == b {
		t.Fatalf("行号不同却算出同一 fp2（%s）—— 会把两个不同缺陷并成一条；canon=%q vs %q",
			a, gapFP2Canon("gap ls 在 core/cmd/zerg/family_gap.go:41 越界"), gapFP2Canon("gap ls 在 core/cmd/zerg/family_gap.go:97 越界"))
	}
}

func TestFP2_OrdinalNormalized(t *testing.T) {
	a := gapFP2("优化", "第3条建议的落点不清楚")
	b := gapFP2("优化", "第7条建议的落点不清楚")
	if a != b {
		t.Fatalf("序号应被归一（第3条/第7条同一件事），实得 %s vs %s", a, b)
	}
}

func TestFP2_KindParticipates(t *testing.T) {
	a := gapFP2("缺陷", "同一句话")
	b := gapFP2("优化", "同一句话")
	if a == b {
		t.Fatalf("kind 不同却同 fp2（%s）—— 指纹必须区分种类", a)
	}
}

// TestFP2_ShadowAppendWritesBypassOnly —— 影子件真有行，且**池件不因此改变**。
func TestFP2_ShadowAppendWritesBypassOnly(t *testing.T) {
	dir := t.TempDir()
	if err := gapFP2ShadowAppend(dir, "CAND-X", "缺陷", "某命令 :41 越界", "abc123"); err != nil {
		t.Fatalf("影子写入失败：%v", err)
	}
	p := filepath.Join(dir, "gap-fp2-shadow.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("影子件没生成：%v", err)
	}
	line := strings.TrimSpace(string(b))
	for _, want := range []string{`"cid":"CAND-X"`, `"fp_old":"abc123"`, `"fp2":"`} {
		if !strings.Contains(line, want) {
			t.Fatalf("影子行缺 %s：%s", want, line)
		}
	}
	// 池件必须**不存在**（影子绝不写池）
	if _, err := os.Stat(filepath.Join(dir, "zerg-cli-gap-candidates.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("影子列写了池件（越界）：err=%v", err)
	}
}
