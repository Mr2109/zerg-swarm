package api

import (
	"strings"
	"testing"
)

func TestQuickRefInjectsForCocoonTask(t *testing.T) {
	task := &Task{
		ID:          "task-test-quickref",
		Description: "【虫茧 2-3b】读 <dir>/cocoon.toml，新写 family_cocoon_onboard.go 并注册到 cmdtable_cocoon.go；cmdCocoonOnboard",
		Steps:       []TaskStep{{N: 1, Kind: "do", Do: "读 spec.go 写 family_cocoon_onboard.go"}},
	}
	kws := refKeywords(task.Description)
	if len(kws) == 0 {
		t.Fatal("应抽出关键词")
	}
	qr := quickRefText(task, 0)
	if strings.TrimSpace(qr) == "" {
		t.Fatal("速查不应为空")
	}
	if !strings.Contains(qr, "core/cmd/zerg/") && !strings.Contains(qr, "core/internal/cocoon/") {
		t.Fatalf("速查应给落点件:行，实得：%s", qr)
	}
	if !strings.Contains(qr, "zerg code show") {
		t.Fatalf("应带批量读口令：%s", qr)
	}
	if len([]rune(qr)) > 1700 {
		t.Fatalf("速查超限（>1.7k 字）：%d", len([]rune(qr)))
	}
}

func TestQuickRefEmptyWithoutKeywords(t *testing.T) {
	task := &Task{ID: "task-test-quickref-empty", Description: "仅中文说明，无任何英文标识符"}
	if qr := quickRefText(task, -1); qr != "" {
		t.Fatalf("无步/无关键词 ⇒ 不注入，实得 %q", qr)
	}
}
