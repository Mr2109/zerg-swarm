package main

import (
	"strings"
	"testing"
)

// TestGapIdeaAcceptanceFrom —— 池-薄任务 判据：建议里的可执行命令要能被抽成判据。
func TestGapIdeaAcceptanceFrom(t *testing.T) {
	// ① 含反引号命令 ⇒ 抽出来，real=true
	acc, real := gapIdeaAcceptanceFrom("把 sync 修好，判据：`zerg gap idea sync CAND-1 --yes`")
	if !real || acc != "zerg gap idea sync CAND-1 --yes" {
		t.Fatalf("应抽出 zerg 命令，实得 real=%v acc=%q", real, acc)
	}

	// ② go 命令也算
	acc, real = gapIdeaAcceptanceFrom("跑 `go test ./internal/api -run TestX -count=1`")
	if !real || acc != "go test ./internal/api -run TestX -count=1" {
		t.Fatalf("应抽出 go 命令，实得 real=%v acc=%q", real, acc)
	}

	// ③ 不含命令 ⇒ real=false（调用方会标「需人工补判据」）
	if _, real := gapIdeaAcceptanceFrom("这段话没有任何命令，只是想法"); real {
		t.Fatalf("无命令时应 real=false")
	}

	// ④ 反引号里不是命令（普通名词）⇒ 也不算
	if _, real := gapIdeaAcceptanceFrom("他说 `worktree` 这个词很关键"); real {
		t.Fatalf("反引号里不是命令，不该 real=true")
	}
}

// TestGapIdeaStepText —— 生成的 do 步文本必须非空且压成一行。
func TestGapIdeaStepText(t *testing.T) {
	got := gapIdeaStepText("第一行\n第二行\t带制表符")
	if got == "" || !strings.Contains(got, "第一行") {
		t.Fatalf("do 步文本不该为空：%q", got)
	}
	if strings.Contains(got, "\n") {
		t.Fatalf("do 步文本要压成一行：%q", got)
	}
	long := ""
	for i := 0; i < 200; i++ {
		long += "字"
	}
	if r := []rune(gapIdeaStepText(long)); len(r) > 140 {
		t.Fatalf("do 步文本要截断，实得 %d 字", len(r))
	}
}
