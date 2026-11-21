package loopcore

import (
	"strings"
	"testing"
)

// TestEvidenceNoteTokensUnknownHonest —— 上游整程没回 usage 时，统计行必须写「未知」，
// ✗ 印 `输出 token 0` 冒充「真的没输出」（2026-11-21 Mr2109 拍：未知就写未知）。
func TestEvidenceNoteTokensUnknownHonest(t *testing.T) {
	ev := EvidenceStats{Rounds: 3, ToolCalls: 2, WriteOK: 0, TokensOut: 0, TokensUnknown: true, ElapsedSec: 9}
	s := ev.Note()
	if strings.Contains(s, "输出 token 0") {
		t.Fatalf("未知 usage 被印成 0：%q", s)
	}
	if !strings.Contains(s, "输出 token 未知") {
		t.Fatalf("缺「未知」标注：%q", s)
	}
}

// TestEvidenceNoteTokensKnown —— 有任何一轮真回过 usage ⇒ 照常印数字（不误标未知）。
func TestEvidenceNoteTokensKnown(t *testing.T) {
	ev := EvidenceStats{Rounds: 3, ToolCalls: 2, WriteOK: 1, TokensOut: 1234, TokensUnknown: false, ElapsedSec: 9}
	s := ev.Note()
	if !strings.Contains(s, "输出 token 1234") || strings.Contains(s, "未知") {
		t.Fatalf("已知 token 被误标：%q", s)
	}
}
